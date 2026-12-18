package mk8wiiu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	accountv1 "github.com/openpak/account-api/openpak/account/v1"
	"google.golang.org/grpc"

	"github.com/openpak/nex/internal/coredatastore"
	"github.com/openpak/nex/internal/coreid"
	"github.com/openpak/nex/internal/coreranking"
)

type stubNameResolver struct {
	mu      sync.Mutex
	names   map[uint64]string
	errs    map[uint64]error
	calls   map[uint64]int
	delay   time.Duration
	cur     int64
	maxSeen int64
	fn      func(ctx context.Context, pid uint64) (string, error)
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
	fn := s.fn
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
	if fn != nil {
		return fn(ctx, pid)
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
	highlights  []apiObject
	ghosts      []apiObject
	obj         apiObject
	tournaments []apiTournament
	tournament  apiTournament
}

func (r *richFakeStore) Highlights(context.Context, string, int, int) ([]apiObject, int, error) {
	out := append([]apiObject(nil), r.highlights...)
	return out, len(out), nil
}

func (r *richFakeStore) Ghosts(context.Context, int, string, int, int) ([]apiObject, int, error) {
	out := append([]apiObject(nil), r.ghosts...)
	return out, len(out), nil
}

func (r *richFakeStore) Object(context.Context, uint64) (apiObject, error) {
	return r.obj, nil
}

func (r *richFakeStore) Tournaments(context.Context, int, int) ([]apiTournament, int, error) {
	out := append([]apiTournament(nil), r.tournaments...)
	return out, len(out), nil
}

func (r *richFakeStore) Tournament(context.Context, uint32, int64, int, int, string) (apiTournament, error) {
	t := r.tournament
	t.Scores = append([]apiScore(nil), r.tournament.Scores...)
	if r.tournament.MyScore != nil {
		cp := *r.tournament.MyScore
		t.MyScore = &cp
	}
	return t, nil
}

func TestAPIDisplayNames(t *testing.T) {
	store := &richFakeStore{
		highlights: []apiObject{
			{ID: 1, Owner: "101", Name: "Highlight One", Tags: []string{}},
			{ID: 2, Owner: "101", Name: "Highlight Two", Tags: []string{}},
			{ID: 3, Owner: "0", Name: "Anonymous", Tags: []string{}},
		},
		ghosts: []apiObject{
			{ID: 10, Owner: "102", Name: "ghost", Tags: []string{}},
		},
		obj: apiObject{ID: 10, Owner: "102", Name: "ghost", Tags: []string{}},
		tournaments: []apiTournament{
			{ID: 1, Owner: "999", Name: "Official Cup", Official: true},
			{ID: 2, Owner: "101", Name: "Community Cup", Official: false},
			{ID: 3, Owner: "0", Name: "Orphan Cup", Official: false},
		},
		tournament: apiTournament{
			ID:       2,
			Owner:    "101",
			Name:     "Community Cup",
			Official: false,
			Scores: []apiScore{
				{Rank: 1, Player: "101", Score: 50},
				{Rank: 2, Player: "102", Score: 40},
				{Rank: 3, Player: "103", Score: 30},
			},
			MyScore: &apiScore{Rank: 12, Player: "104", Score: 5},
		},
	}
	names := &stubNameResolver{
		names: map[uint64]string{
			101: "Mario",
			102: "Luigi",
			104: "Peach",
			999: "ShouldNotBeLookedUp",
		},
		errs: map[uint64]error{
			103: errors.New("temporary failure"),
		},
	}
	h := newAPIWithNames(store, nil, names)

	// Highlights: deduplicates owner 101, skips 0, preserves object Name.
	w := get(t, h, "/api/v1/mktv")
	if w.Code != 200 {
		t.Fatalf("mktv status %d: %s", w.Code, w.Body)
	}
	var hp apiPage[apiObject]
	if err := json.Unmarshal(w.Body.Bytes(), &hp); err != nil {
		t.Fatal(err)
	}
	if hp.Items[0].OwnerName != "Mario" || hp.Items[0].Name != "Highlight One" {
		t.Fatalf("highlight 0 = %+v", hp.Items[0])
	}
	if hp.Items[1].OwnerName != "Mario" || hp.Items[1].Name != "Highlight Two" {
		t.Fatalf("highlight 1 = %+v", hp.Items[1])
	}
	if hp.Items[2].OwnerName != "" {
		t.Fatalf("highlight 2 should have empty OwnerName, got %+v", hp.Items[2])
	}
	if names.count(101) != 1 || names.count(0) != 0 {
		t.Fatalf("unexpected lookup counts: 101=%d 0=%d", names.count(101), names.count(0))
	}

	// Ghosts: populates OwnerName, preserves object Name.
	w = get(t, h, "/api/v1/courses/1/ghosts")
	var gp apiPage[apiObject]
	if err := json.Unmarshal(w.Body.Bytes(), &gp); err != nil {
		t.Fatal(err)
	}
	if gp.Items[0].OwnerName != "Luigi" || gp.Items[0].Name != "ghost" {
		t.Fatalf("ghost = %+v", gp.Items[0])
	}

	// Single object: populates OwnerName, preserves object Name.
	w = get(t, h, "/api/v1/objects/10")
	var obj apiObject
	if err := json.Unmarshal(w.Body.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	if obj.OwnerName != "Luigi" || obj.Name != "ghost" {
		t.Fatalf("object = %+v", obj)
	}

	// Tournaments list: skips official cup owner, populates non-official.
	w = get(t, h, "/api/v1/tournaments")
	var tp apiPage[apiTournament]
	if err := json.Unmarshal(w.Body.Bytes(), &tp); err != nil {
		t.Fatal(err)
	}
	if tp.Items[0].OwnerName != "" || names.count(999) != 0 {
		t.Fatalf("official cup must skip owner lookup: item=%+v count=%d", tp.Items[0], names.count(999))
	}
	if tp.Items[1].OwnerName != "Mario" || tp.Items[2].OwnerName != "" {
		t.Fatalf("tournaments = %+v", tp.Items)
	}

	// Single tournament: populates OwnerName, Scores[i].Name (gracefully skipping errors), and MyScore.Name.
	names.mu.Lock()
	names.calls = map[uint64]int{}
	names.mu.Unlock()
	w = get(t, h, "/api/v1/tournaments/2?player=104")
	if w.Code != 200 {
		t.Fatalf("tournament status %d: %s", w.Code, w.Body)
	}
	var got apiTournament
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.OwnerName != "Mario" {
		t.Fatalf("OwnerName = %q", got.OwnerName)
	}
	if got.Scores[0].Name != "Mario" || got.Scores[1].Name != "Luigi" || got.Scores[2].Name != "" {
		t.Fatalf("scores = %+v", got.Scores)
	}
	if got.MyScore == nil || got.MyScore.Name != "Peach" {
		t.Fatalf("my_score = %+v", got.MyScore)
	}
	if names.count(101) != 1 {
		t.Fatalf("owner + score pid 101 should be deduplicated to 1 call, got %d", names.count(101))
	}

	// Official single tournament skips OwnerName but still resolves score names.
	store.tournament.Official = true
	store.tournament.Owner = "999"
	w = get(t, h, "/api/v1/tournaments/2?player=104")
	got = apiTournament{}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.OwnerName != "" || names.count(999) != 0 {
		t.Fatalf("official tournament detail must skip owner lookup: owner=%q count=%d", got.OwnerName, names.count(999))
	}
	if got.Scores[0].Name != "Mario" {
		t.Fatalf("official tournament scores should still resolve names: %+v", got.Scores)
	}
}

func TestAPIResolvePIDsBoundedConcurrencyAndTimeout(t *testing.T) {
	const total = 32
	scores := make([]apiScore, total)
	nameMap := make(map[uint64]string, total)
	for i := range total {
		pid := uint64(1000 + i)
		scores[i] = apiScore{Rank: i + 1, Player: strconv.FormatUint(pid, 10), Score: int64(100 - i)}
		nameMap[pid] = fmt.Sprintf("P%d", i)
	}
	store := &richFakeStore{
		tournament: apiTournament{ID: 1, Official: true, Scores: scores},
	}
	res := &stubNameResolver{names: nameMap, delay: 15 * time.Millisecond}
	h := newAPIWithNames(store, nil, res)

	w := get(t, h, "/api/v1/tournaments/1")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if peak := atomic.LoadInt64(&res.maxSeen); peak > nameResolveConcurrency {
		t.Fatalf("peak concurrency = %d, want <= %d", peak, nameResolveConcurrency)
	}
	var got apiTournament
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for i, s := range got.Scores {
		if s.Name != fmt.Sprintf("P%d", i) {
			t.Fatalf("score %d name = %q", i, s.Name)
		}
	}

	// Timeout returns 200 with omitted names rather than failing.
	slow := &stubNameResolver{names: nameMap, delay: 500 * time.Millisecond}
	hs := newAPIWithNames(store, nil, slow)
	hs.nameTimeout = 25 * time.Millisecond
	w = get(t, hs, "/api/v1/tournaments/1")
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

	if r := newAPIWithNames(&pgAPI{names: pgRes}, nil, nil).nameResolver(); r != pgRes {
		t.Fatalf("expected pgAPI.names fallback, got %v", r)
	}
	if r := newAPIWithNames(coreAPI{pgAPI: &pgAPI{names: pgRes}}, nil, nil).nameResolver(); r != pgRes {
		t.Fatalf("expected coreAPI -> pgAPI.names fallback, got %v", r)
	}
	if r := newAPIWithNames(coreAPI{pgAPI: &pgAPI{names: pgRes}, names: coreRes}, nil, nil).nameResolver(); r != coreRes {
		t.Fatalf("expected coreAPI.names precedence, got %v", r)
	}
	if r := newAPIWithNames(coreAPI{core: &coreranking.Store{IDs: &coreid.Cache{Names: nc}}}, nil, nil).nameResolver(); r != nc {
		t.Fatalf("expected core.IDs.Names fallback, got %v", r)
	}
	if r := newAPIWithNames(&coreAPI{ds: &coredatastore.Store{IDs: &coreid.Cache{Names: nc}}}, nil, nil).nameResolver(); r != nc {
		t.Fatalf("expected ds.IDs.Names fallback, got %v", r)
	}
	if r := newAPIWithNames(coreAPI{}, nil, nil).nameResolver(); r != nil {
		t.Fatalf("expected nil resolver, got %v", r)
	}
}
