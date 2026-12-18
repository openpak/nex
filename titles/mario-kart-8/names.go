package mk8wiiu

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/openpak/nex/internal/coreid"
)

const (
	nameResolveConcurrency = 8
	nameResolveTimeout     = 1500 * time.Millisecond
)

// NameResolver resolves OpenPak display names for NEX PIDs.
type NameResolver interface {
	DisplayNameByPID(ctx context.Context, pid uint64) (string, error)
}

func coreidNames(r coreid.Resolver) NameResolver {
	switch v := r.(type) {
	case *coreid.Cache:
		if v == nil {
			return nil
		}
		if v.Names != nil {
			return v.Names
		}
		return coreidNames(v.L)
	case *coreid.Links:
		if v != nil && v.Names != nil {
			return v.Names
		}
	}
	return nil
}

func (a *apiServer) nameResolver() NameResolver {
	if a == nil {
		return nil
	}
	if a.names != nil {
		return a.names
	}
	switch s := a.store.(type) {
	case coreAPI:
		if s.names != nil {
			return s.names
		}
		if s.pgAPI != nil && s.pgAPI.names != nil {
			return s.pgAPI.names
		}
		if s.core != nil {
			if r := coreidNames(s.core.IDs); r != nil {
				return r
			}
		}
		if s.ds != nil {
			if r := coreidNames(s.ds.IDs); r != nil {
				return r
			}
		}
	case *coreAPI:
		if s == nil {
			return nil
		}
		if s.names != nil {
			return s.names
		}
		if s.pgAPI != nil && s.pgAPI.names != nil {
			return s.pgAPI.names
		}
		if s.core != nil {
			if r := coreidNames(s.core.IDs); r != nil {
				return r
			}
		}
		if s.ds != nil {
			if r := coreidNames(s.ds.IDs); r != nil {
				return r
			}
		}
	case *pgAPI:
		if s != nil && s.names != nil {
			return s.names
		}
	}
	return nil
}

func parsePID(s string) uint64 {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// resolvePIDs resolves unique non-zero PIDs to OpenPak display names with bounded concurrency
// and a short overall timeout. Errors and timeouts are ignored so read API responses never fail
// due to account-core lookups.
func (a *apiServer) resolvePIDs(ctx context.Context, pids []uint64) map[uint64]string {
	r := a.nameResolver()
	if r == nil || len(pids) == 0 {
		return nil
	}
	uniq := make([]uint64, 0, len(pids))
	seen := make(map[uint64]struct{}, len(pids))
	for _, pid := range pids {
		if pid == 0 {
			continue
		}
		if _, ok := seen[pid]; ok {
			continue
		}
		seen[pid] = struct{}{}
		uniq = append(uniq, pid)
	}
	if len(uniq) == 0 {
		return nil
	}
	timeout := a.nameTimeout
	if timeout <= 0 {
		timeout = nameResolveTimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out := make(map[uint64]string, len(uniq))
	if len(uniq) == 1 {
		if name, err := r.DisplayNameByPID(rctx, uniq[0]); err == nil && name != "" {
			out[uniq[0]] = name
		}
		return out
	}

	workers := min(nameResolveConcurrency, len(uniq))
	jobs := make(chan uint64, len(uniq))
	for _, pid := range uniq {
		jobs <- pid
	}
	close(jobs)

	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for pid := range jobs {
				if rctx.Err() != nil {
					return
				}
				if name, err := r.DisplayNameByPID(rctx, pid); err == nil && name != "" {
					mu.Lock()
					out[pid] = name
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	return out
}

func (a *apiServer) fillObjectOwnerNames(ctx context.Context, items []apiObject) {
	if len(items) == 0 {
		return
	}
	pids := make([]uint64, 0, len(items))
	for i := range items {
		if pid := parsePID(items[i].Owner); pid != 0 {
			pids = append(pids, pid)
		}
	}
	names := a.resolvePIDs(ctx, pids)
	if len(names) == 0 {
		return
	}
	for i := range items {
		if pid := parsePID(items[i].Owner); pid != 0 {
			items[i].OwnerName = names[pid]
		}
	}
}

func (a *apiServer) fillTournamentOwnerNames(ctx context.Context, ts []apiTournament) {
	if len(ts) == 0 {
		return
	}
	var pids []uint64
	for i := range ts {
		if ts[i].Official {
			continue
		}
		if pid := parsePID(ts[i].Owner); pid != 0 {
			pids = append(pids, pid)
		}
	}
	names := a.resolvePIDs(ctx, pids)
	if len(names) == 0 {
		return
	}
	for i := range ts {
		if ts[i].Official {
			continue
		}
		if pid := parsePID(ts[i].Owner); pid != 0 {
			ts[i].OwnerName = names[pid]
		}
	}
}

func (a *apiServer) fillTournamentNames(ctx context.Context, t *apiTournament) {
	if t == nil {
		return
	}
	pids := make([]uint64, 0, len(t.Scores)+2)
	if !t.Official {
		if pid := parsePID(t.Owner); pid != 0 {
			pids = append(pids, pid)
		}
	}
	for i := range t.Scores {
		if pid := parsePID(t.Scores[i].Player); pid != 0 {
			pids = append(pids, pid)
		}
	}
	if t.MyScore != nil {
		if pid := parsePID(t.MyScore.Player); pid != 0 {
			pids = append(pids, pid)
		}
	}
	names := a.resolvePIDs(ctx, pids)
	if len(names) == 0 {
		return
	}
	if !t.Official {
		if pid := parsePID(t.Owner); pid != 0 {
			t.OwnerName = names[pid]
		}
	}
	for i := range t.Scores {
		if pid := parsePID(t.Scores[i].Player); pid != 0 {
			t.Scores[i].Name = names[pid]
		}
	}
	if t.MyScore != nil {
		if pid := parsePID(t.MyScore.Player); pid != 0 {
			t.MyScore.Name = names[pid]
		}
	}
}
