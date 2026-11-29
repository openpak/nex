package smb35

import (
	"context"
	"errors"
	"testing"

	"github.com/PretendoNetwork/nex-go/v2/types"
	ranking2_types "github.com/PretendoNetwork/nex-protocols-go/v2/ranking2/types"
	"google.golang.org/grpc"

	"github.com/openpak/nex/internal/coreid"
	tspb "github.com/openpak/nex/internal/titlestoragepb"
)

type fakeTitleStorage struct {
	tspb.TitleStorageClient
	objs   map[string]*tspb.Object
	putErr error
	getErr error
}

func (f *fakeTitleStorage) PutObject(_ context.Context, r *tspb.PutObjectRequest, _ ...grpc.CallOption) (*tspb.ObjectResponse, error) {
	if f.putErr != nil {
		return nil, f.putErr
	}
	if f.objs == nil {
		f.objs = map[string]*tspb.Object{}
	}
	key := r.GetRef().GetNetwork() + "/" + r.GetRef().GetTitle() + "/" + r.GetOwner() + "/" + r.GetCollection() + "/" + r.GetName()
	f.objs[key] = &tspb.Object{
		Owner:      r.GetOwner(),
		Collection: r.GetCollection(),
		Name:       r.GetName(),
		Body:       append([]byte(nil), r.GetBody()...),
		Visibility: r.GetVisibility(),
	}
	return &tspb.ObjectResponse{Object: f.objs[key]}, nil
}

func (f *fakeTitleStorage) GetObject(_ context.Context, r *tspb.GetObjectRequest, _ ...grpc.CallOption) (*tspb.ObjectResponse, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	key := r.GetRef().GetNetwork() + "/" + r.GetRef().GetTitle() + "/" + r.GetOwner() + "/" + r.GetCollection() + "/" + r.GetName()
	o, ok := f.objs[key]
	if !ok {
		return &tspb.ObjectResponse{Found: false}, nil
	}
	return &tspb.ObjectResponse{Found: true, Object: o}, nil
}

type fakeSwitchIDs struct {
	byPID map[uint64]string
	err   error
}

func (f fakeSwitchIDs) Account(_ context.Context, pid uint64) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	if a, ok := f.byPID[pid]; ok {
		return a, nil
	}
	return "", coreid.ErrNoLink
}

func (f fakeSwitchIDs) PID(context.Context, string) (uint64, error) { return 0, coreid.ErrNoLink }

func TestCoreRanking2CommonDataRoundTrip(t *testing.T) {
	ts := &fakeTitleStorage{}
	ids := fakeSwitchIDs{byPID: map[uint64]string{0x0000000100000077: "acct-77"}}
	store := &coreRanking2Store{title: "super-mario-bros-35", network: "switch", ts: ts, ids: ids}

	in := ranking2_types.NewRanking2CommonData()
	in.UserName = types.NewString("ann")
	in.Mii = types.NewQBuffer([]byte{1, 2, 3})
	in.BinaryData = types.NewQBuffer([]byte{9, 8})
	const uid = 0xfedcba9876543210 // above int64 max: must round-trip as decimal string

	if err := store.putCommon(0x0000000100000077, uid, in); err != nil {
		t.Fatalf("putCommon: %v", err)
	}
	got, ok, err := store.getCommon(0x0000000100000077, uid)
	if err != nil || !ok {
		t.Fatalf("getCommon: ok=%v err=%v", ok, err)
	}
	if string(got.UserName) != "ann" || len(got.Mii) != 3 || got.Mii[2] != 3 || len(got.BinaryData) != 2 || got.BinaryData[0] != 9 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	// Verify visibility and key shape in title-storage.
	key := "switch/super-mario-bros-35/acct-77/ranking2_common/18364758544493064720"
	obj := ts.objs[key]
	if obj == nil || obj.GetVisibility() != tspb.Visibility_VISIBILITY_PUBLIC {
		t.Fatalf("expected public title-storage object at %s, got %+v", key, obj)
	}

	// Missing unique ID -> not found, no error.
	if _, ok, err := store.getCommon(0x0000000100000077, 1); err != nil || ok {
		t.Fatalf("missing uid: ok=%v err=%v", ok, err)
	}
	// Unlinked PID -> get is not found, put returns error.
	if _, ok, err := store.getCommon(999, uid); err != nil || ok {
		t.Fatalf("unlinked get: ok=%v err=%v", ok, err)
	}
	if err := store.putCommon(999, uid, in); !errors.Is(err, coreid.ErrNoLink) {
		t.Fatalf("unlinked put: want ErrNoLink, got %v", err)
	}
	// Core down -> both get and put return error.
	ts.getErr = errors.New("unavailable")
	if _, _, err := store.getCommon(0x0000000100000077, uid); err == nil {
		t.Fatal("expected get error when title-storage fails")
	}
	ts.putErr = errors.New("unavailable")
	if err := store.putCommon(0x0000000100000077, uid, in); err == nil {
		t.Fatal("expected put error when title-storage fails")
	}
}
