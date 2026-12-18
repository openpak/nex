package coreid

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	accountv1 "github.com/openpak/account-api/openpak/account/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type fakeIdentityClient struct {
	accountv1.IdentityClient

	mu       sync.Mutex
	calls    int
	lastKey  string
	accounts map[string]*accountv1.GetAccountResponse
	errs     map[string]error
}

func (f *fakeIdentityClient) GetAccount(ctx context.Context, in *accountv1.GetAccountRequest, _ ...grpc.CallOption) (*accountv1.GetAccountResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if md, ok := metadata.FromOutgoingContext(ctx); ok && len(md.Get("x-internal-key")) > 0 {
		f.lastKey = md.Get("x-internal-key")[0]
	}
	if err, ok := f.errs[in.GetAccountId()]; ok {
		return nil, err
	}
	if resp, ok := f.accounts[in.GetAccountId()]; ok {
		return resp, nil
	}
	return nil, status.Error(codes.NotFound, "not found")
}

func (f *fakeIdentityClient) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeIdentityServer struct {
	accountv1.UnimplementedIdentityServer
	mu       sync.Mutex
	lastKey  string
	accounts map[string]*accountv1.GetAccountResponse
}

func (f *fakeIdentityServer) GetAccount(ctx context.Context, in *accountv1.GetAccountRequest) (*accountv1.GetAccountResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if md, ok := metadata.FromIncomingContext(ctx); ok && len(md.Get("x-internal-key")) > 0 {
		f.lastKey = md.Get("x-internal-key")[0]
	}
	if resp, ok := f.accounts[in.GetAccountId()]; ok {
		return resp, nil
	}
	return nil, status.Error(codes.NotFound, "not found")
}

func TestNameCacheNilSafeAndEmpty(t *testing.T) {
	ctx := context.Background()
	var nilCache *NameCache
	if got, err := nilCache.DisplayName(ctx, "acct-1"); err != nil || got != "" {
		t.Fatalf("nil cache DisplayName = %q, %v", got, err)
	}
	if got, err := nilCache.DisplayNameByPID(ctx, 42); err != nil || got != "" {
		t.Fatalf("nil cache DisplayNameByPID = %q, %v", got, err)
	}
	var nilLinks *Links
	if got, err := nilLinks.DisplayNameByPID(ctx, 42); err != nil || got != "" {
		t.Fatalf("nil Links DisplayNameByPID = %q, %v", got, err)
	}
	var nilIDCache *Cache
	if got, err := nilIDCache.DisplayNameByPID(ctx, 42); err != nil || got != "" {
		t.Fatalf("nil Cache DisplayNameByPID = %q, %v", got, err)
	}

	c := NewNameCache(nil, nil)
	if got, err := c.DisplayName(ctx, "acct-1"); err != nil || got != "" {
		t.Fatalf("missing deps DisplayName = %q, %v", got, err)
	}
	if got, err := c.DisplayNameByPID(ctx, 0); err != nil || got != "" {
		t.Fatalf("zero pid = %q, %v", got, err)
	}
	if got, err := c.DisplayName(ctx, "   "); err != nil || got != "" {
		t.Fatalf("blank account = %q, %v", got, err)
	}
}

func TestNameCacheHitTrimFallbackAndExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	ids := &counting{known: map[uint64]string{
		1: "acct-1",
		2: "acct-2",
		3: "acct-empty",
		4: "acct-missing",
	}}
	ident := &fakeIdentityClient{
		accounts: map[string]*accountv1.GetAccountResponse{
			"acct-1":     {DisplayName: "  Mario  ", Handle: "mario_handle"},
			"acct-2":     {DisplayName: "   ", Handle: "  luigi  "},
			"acct-empty": {DisplayName: " ", Handle: ""},
		},
	}
	c := NewNameCache(ids, ident)
	c.now = func() time.Time { return now }
	c.Key = "test-key"
	ctx := context.Background()

	// Positive cache hit + trim + key header.
	got, err := c.DisplayNameByPID(ctx, 1)
	if err != nil || got != "Mario" || ident.lastKey != "test-key" {
		t.Fatalf("pid 1 = %q, %v, key=%q", got, err, ident.lastKey)
	}
	if got, err := c.DisplayNameByPID(ctx, 1); err != nil || got != "Mario" || ident.callCount() != 1 || ids.calls != 1 {
		t.Fatalf("pid 1 cache hit failed: %q %v ident=%d ids=%d", got, err, ident.callCount(), ids.calls)
	}
	// Shared account cache hit (case-insensitive).
	if got, err := c.DisplayName(ctx, "ACCT-1"); err != nil || got != "Mario" || ident.callCount() != 1 {
		t.Fatalf("account cache hit failed: %q %v ident=%d", got, err, ident.callCount())
	}

	// Handle fallback when display_name is blank.
	if got, err := c.DisplayNameByPID(ctx, 2); err != nil || got != "luigi" {
		t.Fatalf("pid 2 = %q, %v", got, err)
	}

	// Positive TTL is 5 minutes; exact boundary expires.
	now = now.Add(4*time.Minute + 59*time.Second)
	callsBefore := ident.callCount()
	if got, err := c.DisplayNameByPID(ctx, 1); err != nil || got != "Mario" || ident.callCount() != callsBefore {
		t.Fatalf("pid 1 should still be cached at 4m59s: %q %v", got, err)
	}
	now = now.Add(1 * time.Second)
	ident.accounts["acct-1"] = &accountv1.GetAccountResponse{DisplayName: "Super Mario"}
	if got, err := c.DisplayNameByPID(ctx, 1); err != nil || got != "Super Mario" || ident.callCount() != callsBefore+1 {
		t.Fatalf("pid 1 should expire at 5m: %q %v", got, err)
	}
}

func TestNameCacheNegativeAndTransientErrors(t *testing.T) {
	now := time.Unix(2000, 0)
	transient := status.Error(codes.Unavailable, "down")
	ids := &counting{known: map[uint64]string{
		1: "acct-notfound",
		2: "acct-empty",
		3: "acct-err",
	}}
	ident := &fakeIdentityClient{
		accounts: map[string]*accountv1.GetAccountResponse{
			"acct-empty": {DisplayName: "", Handle: "   "},
		},
		errs: map[string]error{
			"acct-err": transient,
		},
	}
	c := NewNameCache(ids, ident)
	c.now = func() time.Time { return now }
	ctx := context.Background()

	// NotFound cached for 60s.
	if got, err := c.DisplayNameByPID(ctx, 1); err != nil || got != "" {
		t.Fatalf("notfound = %q, %v", got, err)
	}
	ident.accounts["acct-notfound"] = &accountv1.GetAccountResponse{DisplayName: "Later"}
	now = now.Add(30 * time.Second)
	if got, err := c.DisplayNameByPID(ctx, 1); err != nil || got != "" {
		t.Fatalf("notfound should stay cached at 30s: %q, %v", got, err)
	}
	now = now.Add(30 * time.Second)
	if got, err := c.DisplayNameByPID(ctx, 1); err != nil || got != "Later" {
		t.Fatalf("notfound should expire at 60s: %q, %v", got, err)
	}

	// Empty display_name and handle cached for 60s.
	calls := ident.callCount()
	if got, err := c.DisplayNameByPID(ctx, 2); err != nil || got != "" {
		t.Fatalf("empty = %q, %v", got, err)
	}
	if got, err := c.DisplayNameByPID(ctx, 2); err != nil || got != "" || ident.callCount() != calls+1 {
		t.Fatalf("empty should be cached: %q %v calls=%d", got, err, ident.callCount())
	}

	// ErrNoLink cached for 60s.
	idCalls := ids.calls
	if got, err := c.DisplayNameByPID(ctx, 999); err != nil || got != "" {
		t.Fatalf("nolink = %q, %v", got, err)
	}
	ids.known[999] = "acct-linked"
	if got, err := c.DisplayNameByPID(ctx, 999); err != nil || got != "" || ids.calls != idCalls+1 {
		t.Fatalf("nolink should be cached: %q %v", got, err)
	}

	// Transient error is NOT cached.
	errCalls := ident.callCount()
	if _, err := c.DisplayNameByPID(ctx, 3); !errors.Is(err, transient) {
		t.Fatalf("want transient error, got %v", err)
	}
	if _, err := c.DisplayNameByPID(ctx, 3); !errors.Is(err, transient) || ident.callCount() != errCalls+2 {
		t.Fatalf("transient error must not be cached: err=%v calls=%d", err, ident.callCount())
	}
}

func TestNameCacheEviction(t *testing.T) {
	now := time.Unix(3000, 0)
	c := NewNameCache(nil, nil)
	c.maxEntries = 3
	c.now = func() time.Time { return now }

	c.put("expired", "old", now.Add(10*time.Second))
	c.put("soon", "a", now.Add(60*time.Second))
	c.put("later", "b", now.Add(120*time.Second))

	// Advance so "expired" is expired; inserting "new1" should drop "expired" first, keeping "soon" and "later".
	now = now.Add(20 * time.Second)
	c.put("new1", "c", now.Add(180*time.Second))
	if _, _, ok := c.get("expired"); ok {
		t.Fatal("expired entry should be gone")
	}
	if _, _, ok := c.get("soon"); !ok {
		t.Fatal("soon entry should remain when expired entry was evicted")
	}

	// Now all 3 are live; inserting "new2" should evict earliest-expiring ("soon").
	c.put("new2", "d", now.Add(240*time.Second))
	if _, _, ok := c.get("soon"); ok {
		t.Fatal("earliest-expiring entry should be evicted")
	}
	for _, k := range []string{"later", "new1", "new2"} {
		if _, _, ok := c.get(k); !ok {
			t.Fatalf("expected %s to remain cached", k)
		}
	}
	if len(c.m) != 3 {
		t.Fatalf("len(m) = %d, want 3", len(c.m))
	}

	// Default maxEntries is 4096.
	if def := NewNameCache(nil, nil); def.maxEntries != 4096 {
		t.Fatalf("default maxEntries = %d, want 4096", def.maxEntries)
	}
}

func TestDialLinksExposesNameCacheOnSharedConn(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	linksSrv := &fakeLinksServer{bySubject: map[string]string{"wiiu:1800000005": "acct-wiiu-5"}}
	identSrv := &fakeIdentityServer{accounts: map[string]*accountv1.GetAccountResponse{
		"acct-wiiu-5": {DisplayName: "Toad"},
	}}
	accountv1.RegisterLinksServer(srv, linksSrv)
	accountv1.RegisterIdentityServer(srv, identSrv)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)

	l, err := DialLinks(lis.Addr().String(), "core-secret", "wiiu")
	if err != nil {
		t.Fatal(err)
	}
	if l.Identity == nil || l.Names == nil {
		t.Fatal("expected Identity and Names to be initialized by DialLinks")
	}
	got, err := l.DisplayNameByPID(context.Background(), 1800000005)
	if err != nil || got != "Toad" {
		t.Fatalf("DisplayNameByPID = %q, %v", got, err)
	}
	if linksSrv.lastKey != "core-secret" || identSrv.lastKey != "core-secret" {
		t.Fatalf("x-internal-key mismatch: links=%q ident=%q", linksSrv.lastKey, identSrv.lastKey)
	}
	// Cache wrapper delegates to Links when Cache.Names is nil.
	wrapped := &Cache{L: l}
	if got, err := wrapped.DisplayNameByPID(context.Background(), 1800000005); err != nil || got != "Toad" {
		t.Fatalf("Cache.DisplayNameByPID = %q, %v", got, err)
	}
	// Verify Cache.Names takes precedence when set.
	override := NewNameCache(l, l.Identity)
	override.put(pidKey(1800000005), "Override", time.Now().Add(time.Minute))
	wrapped.Names = override
	if got, err := wrapped.DisplayNameByPID(context.Background(), 1800000005); err != nil || got != "Override" {
		t.Fatalf("Cache.Names override = %q, %v", got, err)
	}
}
