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

func (fakeIDs) Account(context.Context, uint64) (string, error) { return "acct-pikmin", nil }
func (fakeIDs) PID(context.Context, string) (uint64, error)     { return 99, nil }

func TestInstallRankingCore(t *testing.T) {
	lb := &fakeLB{}
	core := &coreranking.Store{
		Cfg: coreranking.Config{Title: "pikmin-3", Name: "Pikmin 3", Network: "wiiu", Kind: "score"},
		LB:  lb,
		TS:  fakeTS{},
		IDs: fakeIDs{},
	}
	p := common_ranking.NewCommonProtocol(ranking.NewProtocol())
	installRanking(p, core)

	d := ranking_types.NewRankingScoreData()
	d.Category, d.Score, d.OrderBy = 7, 12345, 1
	if err := p.InsertRankingByPIDAndRankingScoreData(types.NewPID(99), d, types.NewUInt64(5)); err != nil {
		t.Fatalf("Insert failed: %v", err)
	}
	if len(lb.submits) != 1 || lb.submits[0].GetRef().GetBoard() != "7" || lb.submits[0].GetScore() != 12345 || lb.submits[0].GetCreatePolicy().GetOrder() != "desc" {
		t.Fatalf("unexpected core submit: %+v", lb.submits)
	}
}
