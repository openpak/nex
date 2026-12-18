package nex

import (
	"context"
	"encoding/hex"
	"sort"
	"strconv"

	"github.com/openpak/nex/internal/coredatastore"
)

// The game switches DataStore independently of legacy Ranking and matchmaking.
type coreGhostAPI struct {
	*pgAPI
	ds interface {
		PublicObject(context.Context, uint64) (coredatastore.Item, bool, error)
		PublicList(context.Context, coredatastore.Query) ([]coredatastore.Item, int, error)
		GhostCounts(context.Context) (map[int]int, error)
	}
	names NameResolver
}

func (c coreGhostAPI) Courses(ctx context.Context) ([]apiCourse, error) {
	counts, err := c.ds.GhostCounts(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := c.db.QueryContext(ctx, "SELECT category,count(*) FROM mk7.ranking_scores GROUP BY category")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []apiCourse
	for rows.Next() {
		var x apiCourse
		if err := rows.Scan(&x.Course, &x.Ranked); err != nil {
			return nil, err
		}
		x.Ghosts = counts[x.Course]
		delete(counts, x.Course)
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for id, n := range counts {
		out = append(out, apiCourse{Course: id, Ghosts: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Course < out[j].Course })
	return out, nil
}

func (c coreGhostAPI) Object(ctx context.Context, id uint64) (apiObject, error) {
	it, ok, err := c.ds.PublicObject(ctx, id)
	if err != nil {
		return apiObject{}, err
	}
	if !ok || it.Slot == nil {
		return apiObject{}, errAPINotFound
	}
	return ghostObject(it), nil
}

func (c coreGhostAPI) Ghosts(ctx context.Context, course int, owner string, limit, offset int) ([]apiObject, int, error) {
	var pid uint64
	if owner != "" {
		n, err := strconv.ParseUint(owner, 10, 64)
		if err != nil || n == 0 {
			return nil, 0, nil
		}
		pid = n
	}
	if course > 65535 {
		return nil, 0, nil
	}
	items, total, err := c.ds.PublicList(ctx, coredatastore.Query{OwnerPID: pid, DataType: course, Ghosts: true, Limit: limit, Offset: offset})
	if err != nil {
		return nil, 0, err
	}
	out := make([]apiObject, 0, len(items))
	for _, it := range items {
		out = append(out, ghostObject(it))
	}
	return out, total, nil
}

func ghostObject(it coredatastore.Item) apiObject {
	course := int(it.DataType)
	o := apiObject{ID: it.ID, Owner: strconv.FormatUint(it.OwnerPID, 10), Name: it.Name, Size: int64(it.Size), DataType: course, Course: &course, Tags: it.Tags, MetaSize: len(it.Info), ReferID: uint64(it.ReferID), Created: it.Created, Updated: it.Updated}
	if it.Slot != nil {
		slot := int(*it.Slot)
		o.Slot = &slot
	}
	if len(it.Info) > 0 && len(it.Info) <= 256 {
		o.MetaHex = hex.EncodeToString(it.Info)
	}
	if it.Rating0 != nil {
		o.Rating = &apiRated{Total: it.Rating0.GetTotal(), Count: int64(it.Rating0.GetCount())}
	}
	return o
}
