package histgrm

import (
	"context"
	"reflect"
	"testing"

	lbpb "github.com/openpak/nex/internal/leaderboardspb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestDistribute(t *testing.T) {
	c := Distribute(9, []uint32{10, 10, 20, 100})
	if c.Total != 4 || c.Min != 10 || c.Max != 100 {
		t.Fatalf("%+v", c)
	}
	var sum uint32
	for _, b := range c.Buckets {
		sum += b
	}
	if sum != 4 || c.Buckets[0] != 2 || c.Buckets[3] != 1 || c.Buckets[Buckets-1] != 1 {
		t.Errorf("buckets %v", c.Buckets)
	}
	one := Distribute(1, []uint32{7})
	if one.Buckets[0] != 1 {
		t.Errorf("single score %v", one.Buckets)
	}
	if e := Distribute(2, nil); e.Total != 0 || len(e.Buckets) != Buckets {
		t.Errorf("empty %+v", e)
	}
	// the extreme of the uint32 range must not overflow
	big := Distribute(3, []uint32{0, 0xFFFFFFFF})
	if big.Buckets[0] != 1 || big.Buckets[Buckets-1] != 1 {
		t.Errorf("wide %v", big.Buckets)
	}
}

func TestBuildParseRoundTrip(t *testing.T) {
	in := []Category{Distribute(5, []uint32{1, 2, 3}), Distribute(2, []uint32{50})}
	b := Build(in)
	out, err := Parse(b)
	if err != nil || len(out) != 2 || out[0].ID != 2 {
		t.Fatalf("%v %+v", err, out)
	}
	if !reflect.DeepEqual(out[1], in[0]) {
		t.Errorf("round trip %+v vs %+v", out[1], in[0])
	}
	if !reflect.DeepEqual(Build(in), Build([]Category{in[1], in[0]})) {
		t.Error("output must not depend on input order")
	}
	if _, err := Parse(b[:len(b)-1]); err == nil {
		t.Error("truncated file must fail")
	}
}

func TestAlreadyRegistered(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{status.Error(codes.AlreadyExists, "x"), true},
		{status.Error(codes.InvalidArgument, "ALREADY_EXISTS: Task histgrm already exists for BOSS app a"), true},
		{status.Error(codes.InvalidArgument, "bad id"), false},
		{status.Error(codes.Unavailable, "ALREADY_EXISTS"), false},
	} {
		if got := alreadyRegistered(c.err); got != c.want {
			t.Errorf("%v: got %v", c.err, got)
		}
	}
}

type fakeCoreLB struct {
	lbpb.LeaderboardsClient
	boards []*lbpb.Board
	rows   map[string][]*lbpb.Entry
}

func (f *fakeCoreLB) ListBoards(_ context.Context, _ *lbpb.ListBoardsRequest, _ ...grpc.CallOption) (*lbpb.ListBoardsResponse, error) {
	return &lbpb.ListBoardsResponse{Boards: f.boards}, nil
}

func (f *fakeCoreLB) Range(_ context.Context, r *lbpb.RangeRequest, _ ...grpc.CallOption) (*lbpb.RangeResponse, error) {
	all := f.rows[r.GetRef().GetBoard()]
	lo := int(r.GetStart() - 1)
	if lo < 0 || lo >= len(all) {
		return &lbpb.RangeResponse{Total: int64(len(all))}, nil
	}
	hi := lo + int(r.GetLimit())
	if hi > len(all) {
		hi = len(all)
	}
	return &lbpb.RangeResponse{Entries: all[lo:hi], Total: int64(len(all))}, nil
}

func TestGenerateFromCore(t *testing.T) {
	// Include >100 entries on board 12 to exercise paging, plus a non-numeric and an empty board.
	board12 := make([]*lbpb.Entry, 125)
	for i := range board12 {
		board12[i] = &lbpb.Entry{Score: int64((i + 1) * 10)}
	}
	lb := &fakeCoreLB{
		boards: []*lbpb.Board{
			{Id: "12"},
			{Id: "non-numeric"},
			{Id: "4"},
			{Id: "9"},
		},
		rows: map[string][]*lbpb.Entry{
			"12": board12,
			"4":  {{Score: 100}, {Score: 200}},
			"9":  nil,
		},
	}
	data, n, err := GenerateFromCore(context.Background(), lb, "wiiu", "pikmin-3")
	if err != nil {
		t.Fatalf("GenerateFromCore: %v", err)
	}
	if n != 2 {
		t.Fatalf("expected 2 populated numeric categories, got %d", n)
	}
	cats, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(cats) != 2 || cats[0].ID != 4 || cats[0].Total != 2 || cats[1].ID != 12 || cats[1].Total != 125 || cats[1].Min != 10 || cats[1].Max != 1250 {
		t.Fatalf("unexpected parsed categories: %+v", cats)
	}
}
