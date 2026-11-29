package nex

import (
	"context"
	"testing"

	"github.com/PretendoNetwork/nex-go/v2/types"
	common_ranking "github.com/PretendoNetwork/nex-protocols-common-go/v2/ranking"
	ranking "github.com/PretendoNetwork/nex-protocols-go/v2/ranking"
	ranking_types "github.com/PretendoNetwork/nex-protocols-go/v2/ranking/types"
	"google.golang.org/grpc"

	"github.com/openpak/nex/internal/coreranking"
	lbpb "github.com/openpak/nex/internal/leaderboardspb"
	tspb "github.com/openpak/nex/internal/titlestoragepb"
)

type fakeLB struct {
	lbpb.LeaderboardsClient
	submits []*lbpb.SubmitRequest
}

func (f *fakeLB) Submit(_ context.Context, r *lbpb.SubmitRequest, _ ...grpc.CallOption) (*lbpb.SubmitResponse, error) {
	f.submits = append(f.submits, r)
	return &lbpb.SubmitResponse{Changed: true}, nil
}

type fakeTS struct{ tspb.TitleStorageClient }

type fakeIDs struct{}

func (fakeIDs) Account(context.Context, uint64) (string, error) { return "acct-1", nil }
func (fakeIDs) PID(context.Context, string) (uint64, error)     { return 42, nil }

func TestInstallRankingCoreSkipsZeroScore(t *testing.T) {
	lb := &fakeLB{}
	core := &coreranking.Store{
		Cfg: coreranking.Config{Title: "dr-luigi", Name: "Dr. Luigi", Network: "wiiu", Kind: "score", Order: "desc"},
		LB:  lb,
		TS:  fakeTS{},
		IDs: fakeIDs{},
	}
	p := common_ranking.NewCommonProtocol(ranking.NewProtocol())
	installRanking(p, core)

	if p.GetOwnRankingByCategoryAndRankingOrderParam == nil || p.GetCommonData == nil {
		t.Fatal("core install did not wire full common ranking hooks")
	}

	zero := ranking_types.NewRankingScoreData()
	zero.Category, zero.Score = 3, 0
	if err := p.InsertRankingByPIDAndRankingScoreData(types.NewPID(42), zero, types.NewUInt64(1)); err != nil {
		t.Fatalf("zero score returned error: %v", err)
	}
	if len(lb.submits) != 0 {
		t.Fatalf("zero score should not submit to core, got %d submits", len(lb.submits))
	}

	nz := ranking_types.NewRankingScoreData()
	nz.Category, nz.Score = 3, 2500
	if err := p.InsertRankingByPIDAndRankingScoreData(types.NewPID(42), nz, types.NewUInt64(1)); err != nil {
		t.Fatalf("non-zero score failed: %v", err)
	}
	if len(lb.submits) != 1 || lb.submits[0].GetScore() != 2500 || lb.submits[0].GetCreatePolicy().GetOrder() != "desc" {
		t.Fatalf("unexpected core submit: %+v", lb.submits)
	}
}

func TestInstallRankingLocalDefault(t *testing.T) {
	p := common_ranking.NewCommonProtocol(ranking.NewProtocol())
	installRanking(p, nil)
	if p.InsertRankingByPIDAndRankingScoreData == nil || p.GetRankingsAndCountByCategoryAndRankingOrderParam == nil || p.UploadCommonData == nil {
		t.Fatal("local install did not wire database hooks")
	}
	if p.GetOwnRankingByCategoryAndRankingOrderParam != nil {
		t.Fatal("local install unexpectedly set core-only hooks")
	}
}
