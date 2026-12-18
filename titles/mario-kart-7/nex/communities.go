package nex

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"
)

// OpenKart uses its tournaments URL for MK7 communities. Persistent gatherings
// have membership, but no tournament seasons or competition scores.
type community struct {
	ID           uint32     `json:"id"`
	Name         string     `json:"name"`
	Owner        string     `json:"owner"`
	OwnerName    string     `json:"owner_name,omitempty"`
	Participants int        `json:"participants"`
	Created      *time.Time `json:"created,omitempty"`
}

func (a *apiServer) communities(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := paging(w, r)
	if !ok {
		return
	}
	var id uint64
	if r.PathValue("id") != "" {
		id, ok = pathUint(w, r, "id", 32)
		if !ok {
			return
		}
		if id == 0 {
			writeAPIError(w, errAPINotFound)
			return
		}
		limit, offset = 1, 0
	}
	// MK7 has no official Weekend Cups; honor ?official=true with an empty list.
	if id == 0 && strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("official")), "true") {
		writeJSON(w, http.StatusOK, page([]community{}, 0, offset, limit))
		return
	}
	list, total, err := a.store.Communities(r.Context(), id, limit, offset)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if id != 0 {
		if len(list) == 0 {
			writeAPIError(w, errAPINotFound)
			return
		}
		a.fillCommunityOwnerNames(r.Context(), list[:1])
		writeJSON(w, http.StatusOK, list[0])
		return
	}
	a.fillCommunityOwnerNames(r.Context(), list)
	writeJSON(w, http.StatusOK, page(list, total, offset, limit))
}

// Explicitly open participation (8 or 95), or an official community (type 2)
// with community policy (97). Never publish code-only player gatherings,
// passwords, member IDs or application buffers, including on direct ID lookup.
const publicCommunities = ` FROM matchmaking.gatherings g
 JOIN matchmaking.persistent_gatherings p USING(id)
 WHERE g.registered AND g.type='PersistentGathering' AND p.password=''
 AND (g.participation_policy IN (8,95) OR (g.participation_policy=97 AND p.community_type=2))
 AND ($1::bigint=0 OR g.id=$1)`

func (p *pgAPI) Communities(ctx context.Context, id uint64, limit, offset int) ([]community, int, error) {
	var total int
	if err := p.db.QueryRowContext(ctx, "SELECT count(*)"+publicCommunities, id).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := p.db.QueryContext(ctx, `SELECT g.id,coalesce(nullif(btrim(g.description),''),'Community '||g.id),g.owner_pid::text,cardinality(g.participants),g.started_time`+publicCommunities+` ORDER BY g.id DESC LIMIT $2 OFFSET $3`, id, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []community
	for rows.Next() {
		var c community
		var created sql.NullTime
		if err := rows.Scan(&c.ID, &c.Name, &c.Owner, &c.Participants, &created); err != nil {
			return nil, 0, err
		}
		if created.Valid {
			t := created.Time.UTC()
			c.Created = &t
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}
