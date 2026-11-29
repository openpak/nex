package globals

import (
	"database/sql"

	pb_friends "github.com/PretendoNetwork/grpc/go/friends"
	"github.com/PretendoNetwork/nex-go/v2"
	common_globals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	mmextension "github.com/PretendoNetwork/nex-protocols-common-go/v2/matchmake-extension"
	"github.com/PretendoNetwork/plogger-go"
	"github.com/minio/minio-go/v7"
	"github.com/openpak/nex/internal/coreranking"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

var Logger *plogger.Logger
var KerberosPassword = "password" // * Default password

var AuthenticationServer *nex.PRUDPServer
var AuthenticationEndpoint *nex.PRUDPEndPoint

var SecureServer *nex.PRUDPServer
var SecureEndpoint *nex.PRUDPEndPoint

var HPPServer *nex.HPPServer

var GRPCFriendsClientConnection *grpc.ClientConn
var GRPCFriendsClient pb_friends.FriendsClient
var GRPCFriendsCommonMetadata metadata.MD

var S3Bucket string
var S3Key string
var S3Secret string
var S3Url string
var MinIOClient *minio.Client
var Presigner *S3Presigner

var Postgres *sql.DB

// CoreRankings is set when NEX_CORE_STORAGE names "rankings": scores go to leaderboards.
var CoreRankings *coreranking.Store
var MatchmakeExtensionCommonProtocol *mmextension.CommonProtocol
var MatchmakingManager *common_globals.MatchmakingManager

var LocalAuthMode bool
