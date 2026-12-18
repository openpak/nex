package nexhost

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	chatpb "github.com/openpak/nex/internal/chatpb"
	"github.com/openpak/nex/internal/coredatastore"
	"github.com/openpak/nex/internal/coreid"
	"github.com/openpak/nex/internal/coremessaging"
	"github.com/openpak/nex/internal/coreranking"
	lbpb "github.com/openpak/nex/internal/leaderboardspb"
	"github.com/openpak/nex/internal/rankingsapi"
	tspb "github.com/openpak/nex/internal/titlestoragepb"
)

// The stores a title can move to the core, one name each in NEX_CORE_STORAGE
// (docs/core-backed-storage.md). Off by default: a title keeps its own tables until its
// container's environment names the store.
const (
	CoreRankingsStore  = "rankings"
	CoreDataStoreStore = "datastore"
	CoreMessagingStore = "messaging"
)

// CoreStorage reports whether NEX_CORE_STORAGE (comma separated) names store.
func CoreStorage(store string) bool {
	for _, s := range strings.Split(os.Getenv("NEX_CORE_STORAGE"), ",") {
		if strings.EqualFold(strings.TrimSpace(s), store) {
			return true
		}
	}
	return false
}

// CoreTitle is how a title is known to the core services.
type CoreTitle struct {
	Key     string // neutral key = native id, the NEX_TITLE name ("mario-kart-8")
	Name    string // display name
	Network string // "wiiu" or "3ds": the account link namespace and the core network
	Kind    string // rankingsapi.KindTime or KindScore
	Order   string // "asc", "desc" or "" (each board from its first score's OrderBy)
}

// NewCoreRankings builds the core-backed ranking store of a title from the environment:
//
//	NEX_LEADERBOARDS_ADDR    leaderboards gRPC (host:port); key NEX_LEADERBOARDS_KEY or LEADERBOARDS_INTERNAL_KEY
//	NEX_TITLE_STORAGE_ADDR   title-storage gRPC; key NEX_TITLE_STORAGE_KEY or TITLE_STORAGE_INTERNAL_KEY
//	NEX_ACCOUNT_GRPC_ADDR/_KEY  nn-account (PID <-> account), from cfg
//
// db is the title database (pending rows); nil makes a write the core cannot take an error.
// A missing setting is an error: a title whose flag is on never quietly keeps local tables.
// The title is registered in both services now; a failure there is logged and retried by the
// pending-row loop, because the first write registers it as well.
func NewCoreRankings(cfg Config, t CoreTitle, db *sql.DB) (*coreranking.Store, error) {
	lbConn, err := coreConn("NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY")
	if err != nil {
		return nil, err
	}
	tsConn, err := coreConn("NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY")
	if err != nil {
		return nil, err
	}
	res, err := coreResolver(cfg, "core rankings", t.Network)
	if err != nil {
		return nil, err
	}
	s := &coreranking.Store{
		Cfg: coreranking.Config{Title: t.Key, Name: t.Name, Network: t.Network, Kind: t.Kind, Order: t.Order},
		LB:  lbpb.NewLeaderboardsClient(lbConn),
		TS:  tspb.NewTitleStorageClient(tsConn),
		IDs: &coreid.Cache{L: res},
		DB:  db,
	}
	if err := s.InitTables(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.Register(ctx); err != nil {
		log.Printf("[%s] core rankings: register: %v (retried with the first write)", t.Key, err)
	} else {
		log.Printf("[%s] core rankings on: leaderboards + title-storage, network %s", t.Key, t.Network)
	}
	s.StartDrain()
	return s, nil
}

// ScoreboardRankings chooses the ranking backend for a title backed by internal/scoreboard
// (or the identical ranking.scores/ranking.categories schema). When NEX_CORE_STORAGE names
// "rankings" it opens the core-backed store and returns it as both the protocol store and the
// rankingsapi.Source; otherwise it returns nil and the local ScoresRankings source over db.
// A missing core setting returns an error so the title refuses to start.
func ScoreboardRankings(cfg Config, t CoreTitle, db *sql.DB) (*coreranking.Store, rankingsapi.Source, error) {
	if CoreStorage(CoreRankingsStore) {
		s, err := NewCoreRankings(cfg, t, db)
		if err != nil {
			return nil, nil, fmt.Errorf("NEX_CORE_STORAGE=rankings: %w", err)
		}
		return s, s, nil
	}
	return nil, ScoresRankings(db, nil), nil
}

// LegacyCoreRankings chooses the ranking backend for a title backed locally by the legacy
// rankings table (Dr. Luigi, Dr. Mario: Miracle Cure). When NEX_CORE_STORAGE names "rankings"
// it opens the core-backed store and returns it as both the protocol store and the
// rankingsapi.Source; otherwise it returns nil and LegacyRankings(db, nil).
func LegacyCoreRankings(cfg Config, t CoreTitle, db *sql.DB) (*coreranking.Store, rankingsapi.Source, error) {
	if CoreStorage(CoreRankingsStore) {
		s, err := NewCoreRankings(cfg, t, db)
		if err != nil {
			return nil, nil, fmt.Errorf("NEX_CORE_STORAGE=rankings: %w", err)
		}
		return s, s, nil
	}
	return nil, LegacyRankings(db, nil), nil
}

// NewCoreLeaderboardsClient dials the leaderboards core service using NEX_LEADERBOARDS_ADDR
// and NEX_LEADERBOARDS_KEY (or LEADERBOARDS_INTERNAL_KEY). Intended for read-only jobs such
// as pikmin-3-histgrm when NEX_CORE_STORAGE names "rankings".
func NewCoreLeaderboardsClient() (lbpb.LeaderboardsClient, *grpc.ClientConn, error) {
	conn, err := coreConn("NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY")
	if err != nil {
		return nil, nil, err
	}
	return lbpb.NewLeaderboardsClient(conn), conn, nil
}

// NewCoreTitleStorage dials title-storage and the PID <-> account resolver for a title that
// stores only common data in title-storage (such as Ranking2 common data for Super Mario
// Bros. 35, which has no leaderboard). Missing settings return an error.
func NewCoreTitleStorage(cfg Config, t CoreTitle) (tspb.TitleStorageClient, coreid.Resolver, error) {
	tsConn, err := coreConn("NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY")
	if err != nil {
		return nil, nil, err
	}
	res, err := coreResolver(cfg, "core rankings", t.Network)
	if err != nil {
		return nil, nil, err
	}
	ts := tspb.NewTitleStorageClient(tsConn)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := ts.MapTitle(ctx, &tspb.MapTitleRequest{Title: t.Key, Name: t.Name, Network: t.Network, NativeId: t.Key}); err != nil {
		log.Printf("[%s] core title-storage: MapTitle: %v", t.Key, err)
	} else if _, err := ts.UpsertTitle(ctx, &tspb.UpsertTitleRequest{Title: t.Key, Name: t.Name, CrossNetwork: tspb.Tristate_TRISTATE_FALSE}); err != nil {
		log.Printf("[%s] core title-storage: UpsertTitle: %v", t.Key, err)
	} else {
		log.Printf("[%s] core rankings common data on: title-storage, network %s", t.Key, t.Network)
	}
	return ts, &coreid.Cache{L: res}, nil
}

// coreConn dials a core gRPC service whose key travels as x-internal-key.
func coreConn(addrVar, keyVar, sharedKeyVar string) (*grpc.ClientConn, error) {
	addr, key := os.Getenv(addrVar), env(keyVar, os.Getenv(sharedKeyVar))
	if addr == "" || key == "" {
		return nil, fmt.Errorf("core storage: %s and %s (or %s) are required", addrVar, keyVar, sharedKeyVar)
	}
	return grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(16<<20)),
		grpc.WithUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, inv grpc.UnaryInvoker, o ...grpc.CallOption) error {
			return inv(metadata.AppendToOutgoingContext(ctx, "x-internal-key", key), method, req, reply, cc, o...)
		}))
}

// coreResolver dials the PID <-> account resolver for network: Switch titles resolve 64-bit
// PIDs through the account core's Links service (NEX_CORE_ADDR / ACCOUNT_GRPC_ADDR), while
// Wii U and 3DS titles resolve 32-bit PIDs through nn-account's Resolution service.
func coreResolver(cfg Config, storeName, network string) (coreid.Resolver, error) {
	if network == "switch" {
		addr := env("NEX_CORE_ADDR", os.Getenv("ACCOUNT_GRPC_ADDR"))
		key := env("NEX_CORE_KEY", os.Getenv("ACCOUNT_INTERNAL_KEY"))
		if addr == "" || key == "" {
			return nil, fmt.Errorf("%s: NEX_CORE_ADDR (or ACCOUNT_GRPC_ADDR) and NEX_CORE_KEY (or ACCOUNT_INTERNAL_KEY) are required (Switch PID to account)", storeName)
		}
		return coreid.DialLinks(addr, key, network)
	}
	if cfg.AccountGRPCAddr == "" {
		return nil, fmt.Errorf("%s: NEX_ACCOUNT_GRPC_ADDR is required (PID to account)", storeName)
	}
	return coreid.DialResolution(cfg.AccountGRPCAddr, cfg.AccountGRPCKey, network)
}

// NewCoreNames dials the account core using the existing NEX_CORE_ADDR (or ACCOUNT_GRPC_ADDR) and
// NEX_CORE_KEY (or ACCOUNT_INTERNAL_KEY) settings and returns a cached display-name resolver.
// When ids is nil, PIDs resolve through nn-account's Resolution service (when cfg sets
// AccountGRPCAddr on non-Switch networks) or the account core's Links service. It returns nil when
// the account core is not configured or cannot be dialed.
func NewCoreNames(cfg Config, network string, ids coreid.Resolver) *coreid.NameCache {
	addr := env("NEX_CORE_ADDR", os.Getenv("ACCOUNT_GRPC_ADDR"))
	key := env("NEX_CORE_KEY", os.Getenv("ACCOUNT_INTERNAL_KEY"))
	if addr == "" || key == "" {
		return nil
	}
	links, err := coreid.DialLinks(addr, key, network)
	if err != nil {
		log.Printf("[%s] core names: %v", cfg.Title, err)
		return nil
	}
	if ids == nil {
		if network != "switch" && cfg.AccountGRPCAddr != "" {
			res, err := coreid.DialResolution(cfg.AccountGRPCAddr, cfg.AccountGRPCKey, network)
			if err != nil {
				log.Printf("[%s] core names resolution: %v", cfg.Title, err)
				return nil
			}
			ids = &coreid.Cache{L: res}
		} else {
			ids = &coreid.Cache{L: links}
		}
	}
	nc := coreid.NewNameCache(ids, links.Identity)
	nc.Key = links.Key
	return nc
}

// NewCoreDataStore builds the core-backed DataStore of a title (NEX_CORE_STORAGE=datastore):
// objects, bodies and ratings in title-storage. It needs NEX_TITLE_STORAGE_ADDR (key
// NEX_TITLE_STORAGE_KEY or TITLE_STORAGE_INTERNAL_KEY) and nn-account (PID <-> account, or
// the account core for Switch titles); a missing setting is an error. maxObjectBytes raises
// the title's per-object cap (0 keeps the service default); friends answers
// SearchTypePublicExcludeOwnAndFriends.
func NewCoreDataStore(cfg Config, t CoreTitle, maxObjectBytes uint32, friends func(pid uint32) []uint32) (*coredatastore.Store, error) {
	tsConn, err := coreConn("NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY")
	if err != nil {
		return nil, err
	}
	res, err := coreResolver(cfg, "core datastore", t.Network)
	if err != nil {
		return nil, err
	}
	s := &coredatastore.Store{
		Cfg:     coredatastore.Config{Title: t.Key, Name: t.Name, Network: t.Network, MaxObjectBytes: maxObjectBytes},
		TS:      tspb.NewTitleStorageClient(tsConn),
		IDs:     &coreid.Cache{L: res},
		Friends: friends,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.Register(ctx); err != nil {
		// The mapping is durable in title-storage once made (rankings registers the same
		// title), so a core that is down at start costs the DataStore calls, not the title.
		log.Printf("[%s] core datastore: register: %v (DataStore calls fail until title-storage answers)", t.Key, err)
	} else {
		log.Printf("[%s] core datastore on: title-storage, network %s", t.Key, t.Network)
	}
	return s, nil
}

// NewCoreMessaging builds the core-backed message store of a title (NEX_CORE_STORAGE=messaging):
// stored messages are chat's title messages. It needs NEX_CHAT_ADDR (chat gRPC; key
// NEX_CHAT_KEY or CHAT_INTERNAL_KEY) and nn-account (PID <-> account, or the account core for
// Switch titles); a missing setting is an error. Hook it on the title's MessagingManager
// before the common protocols' SetManager.
func NewCoreMessaging(cfg Config, t CoreTitle) (*coremessaging.Store, error) {
	conn, err := coreConn("NEX_CHAT_ADDR", "NEX_CHAT_KEY", "CHAT_INTERNAL_KEY")
	if err != nil {
		return nil, err
	}
	res, err := coreResolver(cfg, "core messaging", t.Network)
	if err != nil {
		return nil, err
	}
	log.Printf("[%s] core messaging on: chat title messages, network %s", t.Key, t.Network)
	return &coremessaging.Store{
		Cfg:  coremessaging.Config{Title: t.Key, Network: t.Network},
		Chat: chatpb.NewChatClient(conn),
		IDs:  &coreid.Cache{L: res},
	}, nil
}
