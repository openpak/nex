package coreid

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	accountv1 "github.com/openpak/account-api/openpak/account/v1"
)

const (
	defaultNameTTL         = 5 * time.Minute
	defaultNegativeNameTTL = 60 * time.Second
	defaultNameCacheSize   = 4096
)

// NameResolver resolves OpenPak display names for account IDs and NEX PIDs.
type NameResolver interface {
	DisplayName(ctx context.Context, accountID string) (string, error)
	DisplayNameByPID(ctx context.Context, pid uint64) (string, error)
}

type nameEntry struct {
	v   string
	exp time.Time
}

// NameCache resolves and caches OpenPak display names (falling back to handle when display_name
// is empty) using a PID-to-account Resolver and the account core's Identity service.
//
// Positive answers are cached for 5 minutes and not-found/unlinked/empty answers for 60 seconds,
// bounded to 4096 entries (evicting expired entries first, then the earliest-expiring entry).
// Transient errors and cancellations are not cached. All methods are nil-safe.
type NameCache struct {
	// Key, when non-empty, is attached as x-internal-key metadata on GetAccount calls.
	Key string

	id         Resolver
	accounts   accountv1.IdentityClient
	posTTL     time.Duration
	negTTL     time.Duration
	maxEntries int
	now        func() time.Time

	mu sync.Mutex
	m  map[string]nameEntry
}

// NewNameCache constructs a bounded, TTL-cached display-name resolver. Either dependency may be
// nil; lookups that lack a required dependency return "", nil.
func NewNameCache(id Resolver, accounts accountv1.IdentityClient) *NameCache {
	return &NameCache{
		id:         id,
		accounts:   accounts,
		posTTL:     defaultNameTTL,
		negTTL:     defaultNegativeNameTTL,
		maxEntries: defaultNameCacheSize,
		now:        time.Now,
		m:          map[string]nameEntry{},
	}
}

func (n *NameCache) clock() time.Time {
	if n.now != nil {
		return n.now()
	}
	return time.Now()
}

func (n *NameCache) posDuration() time.Duration {
	if n.posTTL > 0 {
		return n.posTTL
	}
	return defaultNameTTL
}

func (n *NameCache) negDuration() time.Duration {
	if n.negTTL > 0 {
		return n.negTTL
	}
	return defaultNegativeNameTTL
}

func (n *NameCache) get(k string) (string, time.Time, bool) {
	now := n.clock()
	n.mu.Lock()
	defer n.mu.Unlock()
	c, ok := n.m[k]
	if !ok || !now.Before(c.exp) {
		return "", time.Time{}, false
	}
	return c.v, c.exp, true
}

func (n *NameCache) put(k, v string, exp time.Time) {
	now := n.clock()
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.m == nil {
		n.m = map[string]nameEntry{}
	}
	if _, exists := n.m[k]; !exists && n.maxEntries > 0 && len(n.m) >= n.maxEntries {
		for ek, ec := range n.m {
			if !now.Before(ec.exp) {
				delete(n.m, ek)
			}
		}
		for len(n.m) >= n.maxEntries {
			var oldestKey string
			var oldestExp time.Time
			first := true
			for ek, ec := range n.m {
				if first || ec.exp.Before(oldestExp) {
					oldestKey, oldestExp, first = ek, ec.exp, false
				}
			}
			delete(n.m, oldestKey)
		}
	}
	n.m[k] = nameEntry{v: v, exp: exp}
}

func (n *NameCache) displayNameWithExpiry(ctx context.Context, accountID string) (string, time.Time, error) {
	if n == nil || n.accounts == nil {
		return "", time.Time{}, nil
	}
	keyID := strings.ToLower(strings.TrimSpace(accountID))
	if keyID == "" {
		return "", time.Time{}, nil
	}
	k := "a" + keyID
	if v, exp, ok := n.get(k); ok {
		return v, exp, nil
	}
	rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if n.Key != "" {
		rctx = metadata.AppendToOutgoingContext(rctx, "x-internal-key", n.Key)
	}
	resp, err := n.accounts.GetAccount(rctx, &accountv1.GetAccountRequest{AccountId: accountID})
	if status.Code(err) == codes.NotFound {
		exp := n.clock().Add(n.negDuration())
		n.put(k, "", exp)
		return "", exp, nil
	}
	if err != nil {
		return "", time.Time{}, err
	}
	name := strings.TrimSpace(resp.GetDisplayName())
	if name == "" {
		name = strings.TrimSpace(resp.GetHandle())
	}
	ttl := n.posDuration()
	if name == "" {
		ttl = n.negDuration()
	}
	exp := n.clock().Add(ttl)
	n.put(k, name, exp)
	return name, exp, nil
}

// DisplayName returns the cached display name (or handle) for an OpenPak account id.
func (n *NameCache) DisplayName(ctx context.Context, accountID string) (string, error) {
	name, _, err := n.displayNameWithExpiry(ctx, accountID)
	return name, err
}

// DisplayNameByPID returns the cached display name (or handle) for a NEX PID.
func (n *NameCache) DisplayNameByPID(ctx context.Context, pid uint64) (string, error) {
	if n == nil || pid == 0 || n.id == nil || n.accounts == nil {
		return "", nil
	}
	k := pidKey(pid)
	if v, _, ok := n.get(k); ok {
		return v, nil
	}
	acct, err := n.id.Account(ctx, pid)
	if errors.Is(err, ErrNoLink) {
		n.put(k, "", n.clock().Add(n.negDuration()))
		return "", nil
	}
	if err != nil {
		return "", err
	}
	name, exp, err := n.displayNameWithExpiry(ctx, acct)
	if err != nil {
		return "", err
	}
	if !exp.IsZero() {
		n.put(k, name, exp)
	}
	return name, nil
}
