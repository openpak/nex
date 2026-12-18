package nex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	accountv1 "github.com/openpak/account-api/openpak/account/v1"
	"google.golang.org/grpc"

	"github.com/openpak/nex/internal/coredatastore"
	"github.com/openpak/nex/internal/coreid"
)

type stubNameResolver struct {
	mu      sync.Mutex
	names   map[uint64]string
	errs    map[uint64]error
	calls   map[uint64]int
	delay   time.Duration
	cur     int64
	maxSeen int64
}

func (s *stubNameResolver) DisplayNameByPID(ctx context.Context, pid uint64) (string, error) {
	c := atomic.AddInt64(&s.cur, 1)
	for {
		prev := atomic.LoadInt64(&s.maxSeen)
		if c <= prev || atomic.CompareAndSwapInt64(&s.maxSeen, prev, c) {
			break
		}
	}
	defer atomic.AddInt64(&s.cur, -1)

	s.mu.Lock()
	if s.calls == nil {
		s.calls = map[uint64]int{}
	}
	s.calls[pid]++
	delay := s.delay
	name := s.names[pid]
	err := s.errs[pid]
	s.mu.Unlock()

	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if err != nil {
		return "", err
	}
	return name, nil
}

func (s *stubNameResolver) count(pid uint64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[pid]
}

type richFakeStore struct {
	fakeStore
	ghosts      []apiObject
	obj         apiObject
	communities []community
}

func (r *richFakeStore) Ghosts(context.Context, int, string, int, int) ([]apiObject, int, error) {
	out := append([]apiObject(nil), r.ghosts...)
	return out, len(out), nil
}

func (r *richFakeStore) Object(context.Context, uint64) (apiObject, error) {
	return r.obj, nil
}

func (r *richFakeStore) Communities(_ context.Context, id uint64, _, _ int) ([]community, int, error) {
	if id != 0 {
		for _, c := range r.communities {
			if uint64(c.ID) == id {
				return []community{c}, 1, nil
			}
		}
		return nil, 0, nil
	}
	out := append([]community(nil), r.communities...)
	return out, len(out), nil
}

func TestAPIDisplayNames(t *testing.T) {
	store := &richFakeStore{
		ghosts: []apiObject{
			{ID: 1, Owner: "101", Name: "Ghost One", Tags: []string{}},
			{ID: 2, Owner: "101", Name: "Ghost Two", Tags: []string{}},
			{ID: 3, Owner: "0", Name: "Anonymous", Tags: []string{}},
			{ID: 4, Owner: "103", Name: "Errored", Tags: []string{}},
		},
		obj: apiObject{ID: 10, Owner: "102", Name: "My Ghost", Tags: []string{}},
		communities: []community{
			{ID: 1, Owner: "101", Name: "Friday GP"},
			{ID: 2, Owner: "101", Name: "Sunday GP"},
			{ID: 3, Owner: "0", Name: "Official Cup"},
			{ID: 4, Owner: "103", Name: "Flaky Club"},
		},
	}
	names := &stubNameResolver{
		names: map[uint64]string{
			101: "Mario",
			102: "Luigi",
		},
		errs: map[uint64]error{
			103: errors.New("temporary failure"),
		},
	}
	h := newAPIWithNames(store, nil, names)

	// Ghosts: deduplicates owner 101, skips 0, preserves object Name, swallows errors.
	w := get(t, h, "/api/v1/courses/1/ghosts")
	if w.Code != 200 {
		t.Fatalf("ghosts status %d: %s", w.Code, w.Body)
	}
	var gp apiPage[apiObject]
	if err := json.Unmarshal(w.Body.Bytes(), &gp); err != nil {
		t.Fatal(err)
	}
	if gp.Items[0].OwnerName != "Mario" || gp.Items[0].Name != "Ghost One" {
		t.Fatalf("ghost 0 = %+v", gp.Items[0])
	}
	if gp.Items[1].OwnerName != "Mario" || gp.Items[1].Name != "Ghost Two" {
		t.Fatalf("ghost 1 = %+v", gp.Items[1])
	}
	if gp.Items[2].OwnerName != "" || gp.Items[3].OwnerName != "" {
		t.Fatalf("expected empty owner_name on zero/error ghosts: %+v %+v", gp.Items[2], gp.Items[3])
	}
	if names.count(101) != 1 || names.count(0) != 0 {
		t.Fatalf("unexpected lookup counts: 101=%d 0=%d", names.count(101), names.count(0))
	}

	// Single object: populates OwnerName, preserves object Name.
	w = get(t, h, "/api/v1/objects/10")
	if w.Code != 200 {
		t.Fatalf("object status %d: %s", w.Code, w.Body)
	}
	var obj apiObject
	if err := json.Unmarshal(w.Body.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if obj.OwnerName != "Luigi" || obj.Name != "My Ghost" {
		t.Fatalf("object = %+v", obj)
	}

	// Communities list: deduplicates owner 101, skips 0, swallows errors.
	names.mu.Lock()
	names.calls = map[uint64]int{}
	names.mu.Unlock()
	w = get(t, h, "/api/v1/tournaments")
	if w.Code != 200 {
		t.Fatalf("tournaments status %d: %s", w.Code, w.Body)
	}
	var cp apiPage[community]
	if err := json.Unmarshal(w.Body.Bytes(), &cp); err != nil {
		t.Fatal(err)
	}
	if cp.Items[0].OwnerName != "Mario" || cp.Items[0].Name != "Friday GP" {
		t.Fatalf("community 0 = %+v", cp.Items[0])
	}
	if cp.Items[1].OwnerName != "Mario" || cp.Items[1].Name != "Sunday GP" {
		t.Fatalf("community 1 = %+v", cp.Items[1])
	}
	if cp.Items[2].OwnerName != "" || cp.Items[3].OwnerName != "" {
		t.Fatalf("expected empty owner_name on zero/error communities: %+v %+v", cp.Items[2], cp.Items[3])
	}
	if names.count(101) != 1 || names.count(0) != 0 {
		t.Fatalf("unexpected community lookup counts: 101=%d 0=%d", names.count(101), names.count(0))
	}

	// Single community: populates OwnerName.
	w = get(t, h, "/api/v1/tournaments/1")
	if w.Code != 200 {
		t.Fatalf("tournament status %d: %s", w.Code, w.Body)
	}
	var got community
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.OwnerName != "Mario" || got.Name != "Friday GP" {
		t.Fatalf("community = %+v", got)
	}

	// Nil resolver omits owner_name from JSON.
	hn := newAPI(store, nil)
	for _, path := range []string{"/api/v1/objects/10", "/api/v1/courses/1/ghosts", "/api/v1/tournaments", "/api/v1/tournaments/1"} {
		if body := get(t, hn, path).Body.String(); strings.Contains(body, "owner_name") {
			t.Fatalf("%s: expected owner_name omitted without resolver, got %s", path, body)
		}
	}
}

func TestAPIResolvePIDsBoundedConcurrencyAndTimeout(t *testing.T) {
	const total = 32
	ghosts := make([]apiObject, total)
	nameMap := make(map[uint64]string, total)
	for i := range total {
		pid := uint64(1000 + i)
		ghosts[i] = apiObject{ID: uint64(i + 1), Owner: strconv.FormatUint(pid, 10), Name: "ghost", Tags: []string{}}
		nameMap[pid] = fmt.Sprintf("P%d", i)
	}
	store := &richFakeStore{ghosts: ghosts}
	res := &stubNameResolver{names: nameMap, delay: 15 * time.Millisecond}
	h := newAPIWithNames(store, nil, res)

	w := get(t, h, "/api/v1/courses/1/ghosts")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if peak := atomic.LoadInt64(&res.maxSeen); peak > nameResolveConcurrency {
		t.Fatalf("peak concurrency = %d, want <= %d", peak, nameResolveConcurrency)
	}
	var got apiPage[apiObject]
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for i, g := range got.Items {
		if g.OwnerName != fmt.Sprintf("P%d", i) {
			t.Fatalf("ghost %d owner_name = %q", i, g.OwnerName)
		}
	}

	// Timeout returns 200 with omitted names rather than failing.
	slow := &stubNameResolver{names: nameMap, delay: 500 * time.Millisecond}
	hs := newAPIWithNames(store, nil, slow)
	hs.nameTimeout = 25 * time.Millisecond
	w = get(t, hs, "/api/v1/courses/1/ghosts")
	if w.Code != 200 {
		t.Fatalf("timeout status %d, want 200", w.Code)
	}
}

type noopIdentityClient struct {
	accountv1.IdentityClient
}

func (noopIdentityClient) GetAccount(context.Context, *accountv1.GetAccountRequest, ...grpc.CallOption) (*accountv1.GetAccountResponse, error) {
	return &accountv1.GetAccountResponse{}, nil
}

func TestAPINameResolverFallback(t *testing.T) {
	pgRes := &stubNameResolver{names: map[uint64]string{1: "PG"}}
	coreRes := &stubNameResolver{names: map[uint64]string{1: "Core"}}
	nc := coreid.NewNameCache(nil, noopIdentityClient{})

	if r := (*apiServer)(nil).nameResolver(); r != nil {
		t.Fatalf("expected nil for nil server, got %v", r)
	}
	if r := newAPIWithNames(&pgAPI{names: pgRes}, nil, nil).nameResolver(); r != pgRes {
		t.Fatalf("expected pgAPI.names fallback, got %v", r)
	}
	if r := newAPIWithNames(coreGhostAPI{pgAPI: &pgAPI{names: pgRes}}, nil, nil).nameResolver(); r != pgRes {
		t.Fatalf("expected coreGhostAPI -> pgAPI.names fallback, got %v", r)
	}
	if r := newAPIWithNames(coreGhostAPI{pgAPI: &pgAPI{names: pgRes}, names: coreRes}, nil, nil).nameResolver(); r != coreRes {
		t.Fatalf("expected coreGhostAPI.names precedence, got %v", r)
	}
	if r := newAPIWithNames(&coreGhostAPI{ds: &coredatastore.Store{IDs: &coreid.Cache{Names: nc}}}, nil, nil).nameResolver(); r != nc {
		t.Fatalf("expected ds.IDs.Names fallback, got %v", r)
	}
	if r := newAPIWithNames(coreGhostAPI{ds: &testGhosts{}}, nil, nil).nameResolver(); r != nil {
		t.Fatalf("expected nil resolver for non-store ds, got %v", r)
	}
	if r := newAPIWithNames((*coreGhostAPI)(nil), nil, nil).nameResolver(); r != nil {
		t.Fatalf("expected nil resolver for nil *coreGhostAPI, got %v", r)
	}
	if r := newAPIWithNames(coreGhostAPI{}, nil, nil).nameResolver(); r != nil {
		t.Fatalf("expected nil resolver, got %v", r)
	}
}
