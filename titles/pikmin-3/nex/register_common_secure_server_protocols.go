package nex

import (
	"github.com/PretendoNetwork/nex-go/v2/types"
	secureconnection "github.com/PretendoNetwork/nex-protocols-common-go/v2/secure-connection"
	secure "github.com/PretendoNetwork/nex-protocols-go/v2/secure-connection"

	common_ranking "github.com/PretendoNetwork/nex-protocols-common-go/v2/ranking"
	ranking "github.com/PretendoNetwork/nex-protocols-go/v2/ranking"
	ranking_types "github.com/PretendoNetwork/nex-protocols-go/v2/ranking/types"
	"github.com/openpak/nex/internal/coreranking"
	"github.com/openpak/nex/titles/pikmin-3/database"
	"github.com/openpak/nex/titles/pikmin-3/globals"
)

func registerCommonSecureServerProtocols() {
	secureProtocol := secure.NewProtocol()
	globals.SecureEndpoint.RegisterServiceProtocol(secureProtocol)
	secureconnection.NewCommonProtocol(secureProtocol)

	rankingProtocol := ranking.NewProtocol()
	globals.SecureEndpoint.RegisterServiceProtocol(rankingProtocol)
	commonRankingProtocol := common_ranking.NewCommonProtocol(rankingProtocol)
	installRanking(commonRankingProtocol, globals.CoreRankings)
}

func installRanking(commonRankingProtocol *common_ranking.CommonProtocol, core *coreranking.Store) {
	if core != nil {
		core.Install(commonRankingProtocol)
		commonRankingProtocol.InsertRankingByPIDAndRankingScoreData = func(pid types.PID, d ranking_types.RankingScoreData, uniqueID types.UInt64) error {
			if globals.Logger != nil {
				// The category to stage/mode map is not documented anywhere; this line is how it is learnt.
				globals.Logger.Infof("UploadScore pid=%d category=%d score=%d orderBy=%d updateMode=%d groups=%x param=%d uniqueID=%d",
					uint32(pid), uint32(d.Category), uint32(d.Score), uint8(d.OrderBy), uint8(d.UpdateMode), []byte(d.Groups), uint64(d.Param), uint64(uniqueID))
			}
			return core.Insert(pid, d, uniqueID)
		}
		return
	}
	commonRankingProtocol.GetRankingsAndCountByCategoryAndRankingOrderParam = database.GetRankingsAndCountByCategoryAndRankingOrderParam
	commonRankingProtocol.InsertRankingByPIDAndRankingScoreData = database.InsertRankingByPIDAndRankingScoreData
	commonRankingProtocol.GetNearbyRankingsAndCountByCategoryAndRankingOrderParam = database.GetNearbyRankingsAndCountByCategoryAndRankingOrderParam
	commonRankingProtocol.GetFriendsRankingsAndCountByCategoryAndRankingOrderParam = database.GetFriendsRankingsAndCountByCategoryAndRankingOrderParam
	commonRankingProtocol.GetNearbyFriendsRankingsAndCountByCategoryAndRankingOrderParam = database.GetNearbyFriendsRankingsAndCountByCategoryAndRankingOrderParam
	commonRankingProtocol.GetOwnRankingByCategoryAndRankingOrderParam = database.GetOwnRankingByCategoryAndRankingOrderParam
	commonRankingProtocol.GetCommonData = database.GetCommonData
	commonRankingProtocol.UploadCommonData = database.UploadCommonData
}
