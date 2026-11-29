package smb35

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/PretendoNetwork/nex-go/v2/types"
	ranking2_types "github.com/PretendoNetwork/nex-protocols-go/v2/ranking2/types"

	"github.com/openpak/nex/internal/coreid"
	tspb "github.com/openpak/nex/internal/titlestoragepb"
)

const ranking2CommonCollection = "ranking2_common"

type ranking2Common interface {
	getCommon(pid, uniqueID uint64) (ranking2_types.Ranking2CommonData, bool, error)
	putCommon(pid, uniqueID uint64, data ranking2_types.Ranking2CommonData) error
}

// coreRanking2Store stores Super Mario Bros. 35's Ranking2 common data (the player's name,
// Mii and binary profile blob) in OpenPak's title-storage core when NEX_CORE_STORAGE names
// "rankings". Super Mario Bros. 35 has no server-side leaderboard (GetRanking is always empty),
// so title-storage is the entire Ranking2 persistent state.
type coreRanking2Store struct {
	title   string
	network string
	ts      tspb.TitleStorageClient
	ids     coreid.Resolver
	timeout time.Duration
}

type ranking2CommonPayload struct {
	UserName   string `json:"user_name"`
	Mii        []byte `json:"mii,omitempty"`
	BinaryData []byte `json:"binary_data,omitempty"`
}

func (c *coreRanking2Store) ctx() (context.Context, context.CancelFunc) {
	t := c.timeout
	if t == 0 {
		t = 3 * time.Second
	}
	return context.WithTimeout(context.Background(), t)
}

func (c *coreRanking2Store) ref() *tspb.TitleRef {
	return &tspb.TitleRef{Network: c.network, Title: c.title}
}

func (c *coreRanking2Store) getCommon(pid, uniqueID uint64) (ranking2_types.Ranking2CommonData, bool, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	acct, err := c.ids.Account(ctx, pid)
	if errors.Is(err, coreid.ErrNoLink) {
		return ranking2_types.Ranking2CommonData{}, false, nil
	}
	if err != nil {
		return ranking2_types.Ranking2CommonData{}, false, err
	}
	resp, err := c.ts.GetObject(ctx, &tspb.GetObjectRequest{
		Ref:         c.ref(),
		Owner:       acct,
		Collection:  ranking2CommonCollection,
		Name:        strconv.FormatUint(uniqueID, 10),
		IncludeBody: true,
	})
	if err != nil {
		return ranking2_types.Ranking2CommonData{}, false, err
	}
	if !resp.GetFound() {
		return ranking2_types.Ranking2CommonData{}, false, nil
	}
	var payload ranking2CommonPayload
	if err := json.Unmarshal(resp.GetObject().GetBody(), &payload); err != nil {
		return ranking2_types.Ranking2CommonData{}, false, fmt.Errorf("decode ranking2 common data: %w", err)
	}
	data := ranking2_types.NewRanking2CommonData()
	data.UserName = types.NewString(payload.UserName)
	data.Mii = types.NewQBuffer(payload.Mii)
	data.BinaryData = types.NewQBuffer(payload.BinaryData)
	return data, true, nil
}

func (c *coreRanking2Store) putCommon(pid, uniqueID uint64, data ranking2_types.Ranking2CommonData) error {
	ctx, cancel := c.ctx()
	defer cancel()
	acct, err := c.ids.Account(ctx, pid)
	if err != nil {
		return err
	}
	body, err := json.Marshal(ranking2CommonPayload{
		UserName:   string(data.UserName),
		Mii:        []byte(data.Mii),
		BinaryData: []byte(data.BinaryData),
	})
	if err != nil {
		return err
	}
	_, err = c.ts.PutObject(ctx, &tspb.PutObjectRequest{
		Ref:        c.ref(),
		Owner:      acct,
		Writer:     acct,
		Collection: ranking2CommonCollection,
		Name:       strconv.FormatUint(uniqueID, 10),
		Body:       body,
		Visibility: tspb.Visibility_VISIBILITY_PUBLIC,
	})
	return err
}
