package nex

import (
	"context"
	"github.com/openpak/nex/internal/coredatastore"
	"io"
	"strings"
	"testing"
)

type testGhosts struct{ q coredatastore.Query }

func (f *testGhosts) PublicObject(_ context.Context, id uint64) (coredatastore.Item, bool, error) {
	slot := uint16(4)
	it := coredatastore.Item{ID: id, DataType: 4, OwnerPID: 7, Size: 5}
	if id == 9 {
		it.Slot = &slot
	}
	return it, id != 11, nil
}
func (f *testGhosts) PublicList(ctx context.Context, q coredatastore.Query) ([]coredatastore.Item, int, error) {
	f.q = q
	it, _, _ := f.PublicObject(ctx, 9)
	return []coredatastore.Item{it}, 3, nil
}
func (f *testGhosts) GhostCounts(context.Context) (map[int]int, error) { return map[int]int{4: 1}, nil }
func TestCoreGhosts(t *testing.T) {
	f := &testGhosts{}
	h := newAPI(coreGhostAPI{ds: f}, func(_ context.Context, id uint64) (io.ReadCloser, error) {
		if id != 9 {
			t.Fatal(id)
		}
		return io.NopCloser(strings.NewReader("ghost")), nil
	})
	w := get(t, h, "/api/v1/courses/4/ghosts?owner=7&offset=2&limit=1")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"course":4`) || !f.q.Ghosts || f.q.OwnerPID != 7 || f.q.DataType != 4 || f.q.Offset != 2 || f.q.Limit != 1 {
		t.Fatal(f.q, w.Body.String())
	}
	if w := get(t, h, "/api/v1/objects/9/body"); w.Code != 200 || w.Body.String() != "ghost" {
		t.Fatal(w.Code)
	}
	for _, id := range []string{"10", "11"} {
		if get(t, h, "/api/v1/objects/"+id+"/body").Code != 404 {
			t.Fatal(id)
		}
	}
}
