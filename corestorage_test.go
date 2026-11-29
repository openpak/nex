package nexhost

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PretendoNetwork/nex-go/v2/types"
	common_globals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	commonranking "github.com/PretendoNetwork/nex-protocols-common-go/v2/ranking"
	datastore "github.com/PretendoNetwork/nex-protocols-go/v2/datastore"
	messaging "github.com/PretendoNetwork/nex-protocols-go/v2/messaging"
	messaging_types "github.com/PretendoNetwork/nex-protocols-go/v2/messaging/types"
	ranking "github.com/PretendoNetwork/nex-protocols-go/v2/ranking"
	rankingtypes "github.com/PretendoNetwork/nex-protocols-go/v2/ranking/types"
	accountv1 "github.com/openpak/account-api/openpak/account/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	chatpb "github.com/openpak/nex/internal/chatpb"
	lbpb "github.com/openpak/nex/internal/leaderboardspb"
	"github.com/openpak/nex/internal/rankingsapi"
	respb "github.com/openpak/nex/internal/resolutionpb"
	"github.com/openpak/nex/internal/scoreboard"
	tspb "github.com/openpak/nex/internal/titlestoragepb"
)

func TestCoreStorageFlag(t *testing.T) {
	t.Setenv("NEX_CORE_STORAGE", "")
	if CoreStorage(CoreRankingsStore) {
		t.Fatal("off by default")
	}
	t.Setenv("NEX_CORE_STORAGE", " DataStore , rankings")
	if !CoreStorage(CoreRankingsStore) || !CoreStorage(CoreDataStoreStore) || CoreStorage(CoreMessagingStore) {
		t.Fatal("list parsing")
	}
}

func TestCoreRankingsRefusesMissingSettings(t *testing.T) {
	for _, v := range []string{"NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY"} {
		t.Setenv(v, "")
	}
	_, err := NewCoreRankings(Config{}, CoreTitle{Key: "t", Network: "wiiu"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_LEADERBOARDS_ADDR") {
		t.Fatalf("want a loud error, got %v", err)
	}
	t.Setenv("NEX_LEADERBOARDS_ADDR", "127.0.0.1:1")
	t.Setenv("LEADERBOARDS_INTERNAL_KEY", "k")
	t.Setenv("NEX_TITLE_STORAGE_ADDR", "127.0.0.1:1")
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "k")
	_, err = NewCoreRankings(Config{}, CoreTitle{Key: "t", Network: "wiiu"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_ACCOUNT_GRPC_ADDR") {
		t.Fatalf("want the nn-account error, got %v", err)
	}
}

func TestCoreDataStoreRefusesMissingSettings(t *testing.T) {
	for _, v := range []string{"NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY"} {
		t.Setenv(v, "")
	}
	_, err := NewCoreDataStore(Config{}, CoreTitle{Key: "t", Network: "wiiu"}, 0, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_TITLE_STORAGE_ADDR") {
		t.Fatalf("want a loud error, got %v", err)
	}
	t.Setenv("NEX_TITLE_STORAGE_ADDR", "127.0.0.1:1")
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "k")
	_, err = NewCoreDataStore(Config{}, CoreTitle{Key: "t", Network: "wiiu"}, 0, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_ACCOUNT_GRPC_ADDR") {
		t.Fatalf("want the nn-account error, got %v", err)
	}
}

func TestCoreMessagingRefusesMissingSettings(t *testing.T) {
	for _, v := range []string{"NEX_CHAT_ADDR", "NEX_CHAT_KEY", "CHAT_INTERNAL_KEY"} {
		t.Setenv(v, "")
	}
	t.Setenv("NEX_CORE_STORAGE", "rankings, Messaging")
	if !CoreStorage(CoreMessagingStore) {
		t.Fatal("messaging flag not parsed")
	}
	_, err := NewCoreMessaging(Config{}, CoreTitle{Key: "t", Network: "3ds"})
	if err == nil || !strings.Contains(err.Error(), "NEX_CHAT_ADDR") {
		t.Fatalf("want a loud error, got %v", err)
	}
	t.Setenv("NEX_CHAT_ADDR", "127.0.0.1:1")
	t.Setenv("CHAT_INTERNAL_KEY", "k")
	_, err = NewCoreMessaging(Config{}, CoreTitle{Key: "t", Network: "3ds"})
	if err == nil || !strings.Contains(err.Error(), "NEX_ACCOUNT_GRPC_ADDR") {
		t.Fatalf("want the nn-account error, got %v", err)
	}
}

func TestScoreboardRankingsDefaultLocal(t *testing.T) {
	for _, v := range []string{
		"NEX_CORE_STORAGE", "NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY",
		"NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY",
	} {
		t.Setenv(v, "")
	}
	core, src, err := ScoreboardRankings(Config{}, CoreTitle{Key: "tetris-axis", Name: "Tetris: Axis", Network: "3ds", Kind: "score"}, nil)
	if err != nil {
		t.Fatalf("default mode should succeed without core config: %v", err)
	}
	if core != nil {
		t.Fatalf("expected nil core store when NEX_CORE_STORAGE is empty, got %v", core)
	}
	if _, ok := src.(SQLRankings); !ok {
		t.Fatalf("expected SQLRankings source in default mode, got %T", src)
	}
}

func TestScoreboardRankingsRefusesMissingSettings(t *testing.T) {
	t.Setenv("NEX_CORE_STORAGE", "rankings")
	for _, v := range []string{
		"NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY",
		"NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY",
	} {
		t.Setenv(v, "")
	}
	_, _, err := ScoreboardRankings(Config{}, CoreTitle{Key: "super-smash-bros-wiiu", Name: "Super Smash Bros. for Wii U", Network: "wiiu", Kind: "score"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") || !strings.Contains(err.Error(), "NEX_LEADERBOARDS_ADDR") {
		t.Fatalf("want loud NEX_CORE_STORAGE=rankings leaderboards error, got %v", err)
	}
	t.Setenv("NEX_LEADERBOARDS_ADDR", "127.0.0.1:1")
	t.Setenv("LEADERBOARDS_INTERNAL_KEY", "k")
	_, _, err = ScoreboardRankings(Config{}, CoreTitle{Key: "super-smash-bros-wiiu", Name: "Super Smash Bros. for Wii U", Network: "wiiu", Kind: "score"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") || !strings.Contains(err.Error(), "NEX_TITLE_STORAGE_ADDR") {
		t.Fatalf("want loud NEX_CORE_STORAGE=rankings title-storage error, got %v", err)
	}
	t.Setenv("NEX_TITLE_STORAGE_ADDR", "127.0.0.1:1")
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "k")
	_, _, err = ScoreboardRankings(Config{}, CoreTitle{Key: "super-smash-bros-wiiu", Name: "Super Smash Bros. for Wii U", Network: "wiiu", Kind: "score"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") || !strings.Contains(err.Error(), "NEX_ACCOUNT_GRPC_ADDR") {
		t.Fatalf("want loud NEX_CORE_STORAGE=rankings nn-account error, got %v", err)
	}
}

type fakeCoreLBServer struct {
	lbpb.UnimplementedLeaderboardsServer
	mapped  *lbpb.MapTitleRequest
	entries []*lbpb.Entry
	lastKey string
}

func (f *fakeCoreLBServer) MapTitle(ctx context.Context, r *lbpb.MapTitleRequest) (*lbpb.MapTitleResponse, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok && len(md.Get("x-internal-key")) > 0 {
		f.lastKey = md.Get("x-internal-key")[0]
	}
	f.mapped = r
	return &lbpb.MapTitleResponse{Title: r.GetTitle()}, nil
}

func (f *fakeCoreLBServer) Submit(_ context.Context, r *lbpb.SubmitRequest) (*lbpb.SubmitResponse, error) {
	f.entries = append(f.entries, &lbpb.Entry{
		Account: r.GetAccount(), Score: r.GetScore(), Rank: 1, Position: 1,
		Info: r.GetInfo(), Groups: r.GetGroups(), Network: r.GetRef().GetNetwork(),
	})
	return &lbpb.SubmitResponse{Changed: true}, nil
}

func (f *fakeCoreLBServer) ListBoards(_ context.Context, _ *lbpb.ListBoardsRequest) (*lbpb.ListBoardsResponse, error) {
	return &lbpb.ListBoardsResponse{
		Boards: []*lbpb.Board{{Id: "1", Policy: &lbpb.Policy{Name: "Board 1", Kind: "score", Order: "desc"}}},
	}, nil
}

func (f *fakeCoreLBServer) Range(_ context.Context, _ *lbpb.RangeRequest) (*lbpb.RangeResponse, error) {
	return &lbpb.RangeResponse{Entries: f.entries, Total: int64(len(f.entries))}, nil
}

type fakeCoreTSServer struct {
	tspb.UnimplementedTitleStorageServer
	mapped   *tspb.MapTitleRequest
	upserted *tspb.UpsertTitleRequest
}

func (f *fakeCoreTSServer) MapTitle(_ context.Context, r *tspb.MapTitleRequest) (*tspb.MapTitleResponse, error) {
	f.mapped = r
	return &tspb.MapTitleResponse{}, nil
}

func (f *fakeCoreTSServer) UpsertTitle(_ context.Context, r *tspb.UpsertTitleRequest) (*tspb.TitleInfo, error) {
	f.upserted = r
	return &tspb.TitleInfo{Title: r.GetTitle()}, nil
}

type fakeResServer struct {
	respb.UnimplementedResolutionServer
}

func (fakeResServer) ResolvePid(_ context.Context, r *respb.ResolvePidRequest) (*respb.ResolvePidResponse, error) {
	return &respb.ResolvePidResponse{Found: true, AccountId: "acct-" + r.GetNamespace()}, nil
}

func TestScoreboardRankingsCoreModeEndToEnd(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	lb := &fakeCoreLBServer{}
	ts := &fakeCoreTSServer{}
	lbpb.RegisterLeaderboardsServer(srv, lb)
	tspb.RegisterTitleStorageServer(srv, ts)
	respb.RegisterResolutionServer(srv, fakeResServer{})
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)

	addr := lis.Addr().String()
	t.Setenv("NEX_CORE_STORAGE", "rankings")
	t.Setenv("NEX_LEADERBOARDS_ADDR", addr)
	t.Setenv("NEX_LEADERBOARDS_KEY", "lb-secret")
	t.Setenv("NEX_TITLE_STORAGE_ADDR", addr)
	t.Setenv("NEX_TITLE_STORAGE_KEY", "ts-secret")

	title := CoreTitle{Key: "pokken-tournament", Name: "Pokken Tournament", Network: "wiiu", Kind: "score"}
	core, src, err := ScoreboardRankings(Config{AccountGRPCAddr: addr, AccountGRPCKey: "acct-key"}, title, nil)
	if err != nil {
		t.Fatalf("ScoreboardRankings core mode: %v", err)
	}
	if core == nil || src != core {
		t.Fatalf("expected core store to also be the rankingsapi.Source: core=%v src=%T", core, src)
	}
	if lb.mapped.GetTitle() != "pokken-tournament" || lb.mapped.GetNetwork() != "wiiu" || lb.lastKey != "lb-secret" {
		t.Fatalf("leaderboards registration mismatch: mapped=%+v key=%q", lb.mapped, lb.lastKey)
	}
	if ts.mapped.GetTitle() != "pokken-tournament" || ts.upserted.GetCrossNetwork() != tspb.Tristate_TRISTATE_FALSE {
		t.Fatalf("title-storage registration mismatch: mapped=%+v upserted=%+v", ts.mapped, ts.upserted)
	}

	// Wire through scoreboard.Install with nil DB and submit a score via the NEX protocol hook.
	proto := commonranking.NewCommonProtocol(ranking.NewProtocol())
	if err := scoreboard.Install(proto, nil, nil, core); err != nil {
		t.Fatalf("scoreboard.Install core: %v", err)
	}
	d := rankingtypes.NewRankingScoreData()
	d.Category, d.Score, d.OrderBy = 1, 9001, 1
	if err := proto.InsertRankingByPIDAndRankingScoreData(types.NewPID(12345), d, types.NewUInt64(42)); err != nil {
		t.Fatalf("Insert via protocol: %v", err)
	}

	// Serve the rankingsapi contract over the returned Source and read back the submitted row.
	rec := httptest.NewRecorder()
	rankingsapi.Handler(RankingsNetwork, src).ServeHTTP(rec, httptest.NewRequest("GET", "/internal/rankings/boards/1", nil))
	if rec.Code != 200 {
		t.Fatalf("rankingsapi GET board 1: status %d body %s", rec.Code, rec.Body.String())
	}
	var page rankingsapi.Page
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].Score != 9001 || page.Rows[0].AccountID != "acct-wiiu" || page.Rows[0].PID != "12345" {
		t.Fatalf("unexpected rankingsapi page: %+v", page)
	}
}

func TestCoreSwitchRefusesMissingAccountCore(t *testing.T) {
	for _, v := range []string{"NEX_CORE_ADDR", "ACCOUNT_GRPC_ADDR", "NEX_CORE_KEY", "ACCOUNT_INTERNAL_KEY"} {
		t.Setenv(v, "")
	}
	t.Setenv("NEX_CHAT_ADDR", "127.0.0.1:1")
	t.Setenv("CHAT_INTERNAL_KEY", "k")
	if _, err := NewCoreMessaging(Config{}, CoreTitle{Key: "super-mario-bros-35", Network: "switch"}); err == nil || !strings.Contains(err.Error(), "NEX_CORE_ADDR") {
		t.Fatalf("want Switch account-core error for messaging, got %v", err)
	}
	t.Setenv("NEX_TITLE_STORAGE_ADDR", "127.0.0.1:1")
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "k")
	if _, err := NewCoreDataStore(Config{}, CoreTitle{Key: "monster-hunter-generations-ultimate", Network: "switch"}, 0, nil); err == nil || !strings.Contains(err.Error(), "NEX_CORE_ADDR") {
		t.Fatalf("want Switch account-core error for datastore, got %v", err)
	}
}

type fakeCoreChatServer struct {
	chatpb.UnimplementedChatServer
	sent    []*chatpb.SendTitleMessageRequest
	lastKey string
}

func (f *fakeCoreChatServer) SendTitleMessage(ctx context.Context, r *chatpb.SendTitleMessageRequest) (*chatpb.SendTitleMessageResponse, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok && len(md.Get("x-internal-key")) > 0 {
		f.lastKey = md.Get("x-internal-key")[0]
	}
	f.sent = append(f.sent, r)
	return &chatpb.SendTitleMessageResponse{Message: &chatpb.TitleMessage{Id: int64(len(f.sent))}}, nil
}

type fakeCoreLinksServer struct {
	accountv1.UnimplementedLinksServer
	bySubject map[string]string
}

func (f *fakeCoreLinksServer) GetLinkBySubject(_ context.Context, r *accountv1.GetLinkBySubjectRequest) (*accountv1.GetLinkBySubjectResponse, error) {
	if a, ok := f.bySubject[r.GetNamespace()+":"+r.GetSubjectId()]; ok {
		return &accountv1.GetLinkBySubjectResponse{AccountId: a, SubjectId: r.GetSubjectId()}, nil
	}
	return nil, status.Error(codes.NotFound, "not found")
}

func TestCoreMessagingAndDataStoreEndToEnd(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	chat := &fakeCoreChatServer{}
	ts := &fakeCoreTSServer{}
	links := &fakeCoreLinksServer{bySubject: map[string]string{
		"switch:0000000100000001": "acct-sw-1",
		"switch:0000000100000002": "acct-sw-2",
	}}
	chatpb.RegisterChatServer(srv, chat)
	tspb.RegisterTitleStorageServer(srv, ts)
	respb.RegisterResolutionServer(srv, fakeResServer{})
	accountv1.RegisterLinksServer(srv, links)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)

	addr := lis.Addr().String()
	t.Setenv("NEX_CHAT_ADDR", addr)
	t.Setenv("NEX_CHAT_KEY", "chat-secret")
	t.Setenv("NEX_TITLE_STORAGE_ADDR", addr)
	t.Setenv("NEX_TITLE_STORAGE_KEY", "ts-secret")
	t.Setenv("NEX_CORE_ADDR", addr)
	t.Setenv("NEX_CORE_KEY", "core-secret")

	// Wii U messaging (0x17 + 0x1B): Hook + Install.
	mh3uStore, err := NewCoreMessaging(Config{AccountGRPCAddr: addr, AccountGRPCKey: "acct-key"},
		CoreTitle{Key: "monster-hunter-3-ultimate", Name: "Monster Hunter 3 Ultimate", Network: "wiiu"})
	if err != nil {
		t.Fatalf("NewCoreMessaging wiiu: %v", err)
	}
	mm := &common_globals.MessagingManager{}
	mh3uStore.Hook(mm)
	if mm.ProcessMessage == nil {
		t.Fatal("Hook did not install ProcessMessage")
	}
	mh3uStore.Install(messaging.NewProtocol(), mm)

	um := messaging_types.NewUserMessage()
	um.PIDSender, um.StrSubject = 100, "hunt"
	var bare types.DataHolder
	bare.Object = um
	if _, _, _, ne := mm.ProcessMessage(mm, bare, types.List[types.UInt64]{200}, 1, true); ne != nil {
		t.Fatalf("MH3U ProcessMessage: %v", ne)
	}
	if len(chat.sent) != 1 || chat.sent[0].GetTitle() != "monster-hunter-3-ultimate" || chat.sent[0].GetNetwork() != "wiiu" || chat.lastKey != "chat-secret" {
		t.Fatalf("unexpected Wii U chat send: %+v key=%q", chat.sent, chat.lastKey)
	}

	// Switch messaging (64-bit PIDs through account core Links).
	swStore, err := NewCoreMessaging(Config{}, CoreTitle{Key: "super-mario-bros-35", Name: "Super Mario Bros. 35", Network: "switch"})
	if err != nil {
		t.Fatalf("NewCoreMessaging switch: %v", err)
	}
	bm := messaging_types.NewBinaryMessage()
	bm.PIDSender = types.PID(0x0000000100000001)
	bm.BinaryBody = types.QBuffer{1, 2, 3}
	var holder types.DataHolder
	holder.Object = bm.Copy().(types.DataInterface)
	if _, _, _, ne := swStore.ProcessMessage(&common_globals.MessagingManager{}, holder, types.List[types.UInt64]{0x0000000100000002}, 1, true); ne != nil {
		t.Fatalf("Switch ProcessMessage: %v", ne)
	}
	if len(chat.sent) != 2 || chat.sent[1].GetFromAccount() != "acct-sw-1" || chat.sent[1].GetToAccount() != "acct-sw-2" || chat.sent[1].GetNetwork() != "switch" {
		t.Fatalf("unexpected Switch chat send: %+v", chat.sent[1])
	}

	// DataStore registration + Install (Wii U and Switch).
	dsStore, err := NewCoreDataStore(Config{AccountGRPCAddr: addr, AccountGRPCKey: "acct-key"},
		CoreTitle{Key: "pokken-tournament", Name: "Pokken Tournament", Network: "wiiu"}, 0, nil)
	if err != nil {
		t.Fatalf("NewCoreDataStore wiiu: %v", err)
	}
	dsStore.Install(datastore.NewProtocol())
	if ts.mapped.GetTitle() != "pokken-tournament" || ts.mapped.GetNetwork() != "wiiu" || ts.upserted.GetCrossNetwork() != tspb.Tristate_TRISTATE_FALSE {
		t.Fatalf("pokken datastore registration mismatch: mapped=%+v upserted=%+v", ts.mapped, ts.upserted)
	}

	swDS, err := NewCoreDataStore(Config{}, CoreTitle{Key: "monster-hunter-generations-ultimate", Name: "Monster Hunter Generations Ultimate", Network: "switch"}, 0, nil)
	if err != nil {
		t.Fatalf("NewCoreDataStore switch: %v", err)
	}
	swDS.Install(datastore.NewProtocol())
	if ts.mapped.GetTitle() != "monster-hunter-generations-ultimate" || ts.mapped.GetNetwork() != "switch" {
		t.Fatalf("mhgu datastore registration mismatch: mapped=%+v", ts.mapped)
	}
}

func TestLegacyCoreRankingsDefaultAndRefusesMissing(t *testing.T) {
	for _, v := range []string{
		"NEX_CORE_STORAGE", "NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY",
		"NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY",
	} {
		t.Setenv(v, "")
	}
	title := CoreTitle{Key: "dr-luigi", Name: "Dr. Luigi", Network: "wiiu", Kind: "score", Order: "desc"}
	core, src, err := LegacyCoreRankings(Config{}, title, nil)
	if err != nil || core != nil {
		t.Fatalf("default mode should stay local: core=%v err=%v", core, err)
	}
	if _, ok := src.(SQLRankings); !ok {
		t.Fatalf("expected SQLRankings in default mode, got %T", src)
	}

	t.Setenv("NEX_CORE_STORAGE", "rankings")
	if _, _, err := LegacyCoreRankings(Config{}, title, nil); err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") || !strings.Contains(err.Error(), "NEX_LEADERBOARDS_ADDR") {
		t.Fatalf("want missing leaderboards error, got %v", err)
	}
	t.Setenv("NEX_LEADERBOARDS_ADDR", "127.0.0.1:1")
	t.Setenv("LEADERBOARDS_INTERNAL_KEY", "k")
	if _, _, err := LegacyCoreRankings(Config{}, title, nil); err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") || !strings.Contains(err.Error(), "NEX_TITLE_STORAGE_ADDR") {
		t.Fatalf("want missing title-storage error, got %v", err)
	}
	t.Setenv("NEX_TITLE_STORAGE_ADDR", "127.0.0.1:1")
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "k")
	if _, _, err := LegacyCoreRankings(Config{}, title, nil); err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") || !strings.Contains(err.Error(), "NEX_ACCOUNT_GRPC_ADDR") {
		t.Fatalf("want missing nn-account error, got %v", err)
	}
}

func TestLegacyCoreRankingsEndToEnd(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	lb := &fakeCoreLBServer{}
	ts := &fakeCoreTSServer{}
	lbpb.RegisterLeaderboardsServer(srv, lb)
	tspb.RegisterTitleStorageServer(srv, ts)
	respb.RegisterResolutionServer(srv, fakeResServer{})
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)

	addr := lis.Addr().String()
	t.Setenv("NEX_CORE_STORAGE", "rankings")
	t.Setenv("NEX_LEADERBOARDS_ADDR", addr)
	t.Setenv("NEX_LEADERBOARDS_KEY", "lb-secret")
	t.Setenv("NEX_TITLE_STORAGE_ADDR", addr)
	t.Setenv("NEX_TITLE_STORAGE_KEY", "ts-secret")

	title := CoreTitle{Key: "miracle-cure", Name: "Dr. Mario: Miracle Cure", Network: "3ds", Kind: "score", Order: "desc"}
	core, src, err := LegacyCoreRankings(Config{AccountGRPCAddr: addr, AccountGRPCKey: "acct-key"}, title, nil)
	if err != nil {
		t.Fatalf("LegacyCoreRankings core mode: %v", err)
	}
	if core == nil || src != core {
		t.Fatalf("expected core store as rankingsapi.Source: core=%v src=%T", core, src)
	}
	if lb.mapped.GetTitle() != "miracle-cure" || lb.mapped.GetNetwork() != "3ds" {
		t.Fatalf("unexpected MapTitle: %+v", lb.mapped)
	}
	d := rankingtypes.NewRankingScoreData()
	d.Category, d.Score = 1, 777
	if err := core.Insert(types.NewPID(555), d, types.NewUInt64(9)); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	rec := httptest.NewRecorder()
	rankingsapi.Handler(RankingsNetwork, src).ServeHTTP(rec, httptest.NewRequest("GET", "/internal/rankings/boards/1", nil))
	if rec.Code != 200 {
		t.Fatalf("rankingsapi status %d: %s", rec.Code, rec.Body.String())
	}
	var page rankingsapi.Page
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].Score != 777 || page.Rows[0].AccountID != "acct-3ds" {
		t.Fatalf("unexpected page: %+v", page)
	}
}

func TestNewCoreLeaderboardsClientAndTitleStorage(t *testing.T) {
	for _, v := range []string{
		"NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY",
		"NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY",
		"NEX_CORE_ADDR", "ACCOUNT_GRPC_ADDR", "NEX_CORE_KEY", "ACCOUNT_INTERNAL_KEY",
	} {
		t.Setenv(v, "")
	}
	if _, _, err := NewCoreLeaderboardsClient(); err == nil || !strings.Contains(err.Error(), "NEX_LEADERBOARDS_ADDR") {
		t.Fatalf("want missing NEX_LEADERBOARDS_ADDR error, got %v", err)
	}
	if _, _, err := NewCoreTitleStorage(Config{}, CoreTitle{Key: "super-mario-bros-35", Network: "switch"}); err == nil || !strings.Contains(err.Error(), "NEX_TITLE_STORAGE_ADDR") {
		t.Fatalf("want missing NEX_TITLE_STORAGE_ADDR error, got %v", err)
	}
	t.Setenv("NEX_TITLE_STORAGE_ADDR", "127.0.0.1:1")
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "k")
	if _, _, err := NewCoreTitleStorage(Config{}, CoreTitle{Key: "super-mario-bros-35", Network: "switch"}); err == nil || !strings.Contains(err.Error(), "NEX_CORE_ADDR") {
		t.Fatalf("want missing Switch NEX_CORE_ADDR error, got %v", err)
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	ts := &fakeCoreTSServer{}
	links := &fakeCoreLinksServer{bySubject: map[string]string{"switch:0000000100000042": "acct-smb35"}}
	tspb.RegisterTitleStorageServer(srv, ts)
	accountv1.RegisterLinksServer(srv, links)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)

	addr := lis.Addr().String()
	t.Setenv("NEX_LEADERBOARDS_ADDR", addr)
	t.Setenv("LEADERBOARDS_INTERNAL_KEY", "lb-k")
	lb, conn, err := NewCoreLeaderboardsClient()
	if err != nil || lb == nil || conn == nil {
		t.Fatalf("NewCoreLeaderboardsClient: lb=%v conn=%v err=%v", lb, conn, err)
	}
	conn.Close()

	t.Setenv("NEX_TITLE_STORAGE_ADDR", addr)
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "ts-k")
	t.Setenv("NEX_CORE_ADDR", addr)
	t.Setenv("ACCOUNT_INTERNAL_KEY", "acct-k")
	client, ids, err := NewCoreTitleStorage(Config{}, CoreTitle{Key: "super-mario-bros-35", Name: "Super Mario Bros. 35", Network: "switch"})
	if err != nil || client == nil || ids == nil {
		t.Fatalf("NewCoreTitleStorage: client=%v ids=%v err=%v", client, ids, err)
	}
	if ts.mapped.GetTitle() != "super-mario-bros-35" || ts.mapped.GetNetwork() != "switch" || ts.upserted.GetCrossNetwork() != tspb.Tristate_TRISTATE_FALSE {
		t.Fatalf("title-storage registration mismatch: mapped=%+v upserted=%+v", ts.mapped, ts.upserted)
	}
	acct, err := ids.Account(context.Background(), 0x0000000100000042)
	if err != nil || acct != "acct-smb35" {
		t.Fatalf("Switch PID resolve: acct=%q err=%v", acct, err)
	}
}
