package globals

import (
	"database/sql"

	pbaccount "github.com/PretendoNetwork/grpc/go/account"
	pbfriends "github.com/PretendoNetwork/grpc/go/friends"
	"github.com/PretendoNetwork/nex-go/v2"
	common_globals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	"github.com/PretendoNetwork/plogger-go"
	"github.com/minio/minio-go/v7"
	"github.com/openpak/nex/internal/coredatastore"
	"github.com/openpak/nex/internal/coreranking"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

var Postgres *sql.DB
var MatchmakingManager *common_globals.MatchmakingManager

var Logger *plogger.Logger
var KerberosPassword = "password" // * Default password

var AuthenticationServer *nex.PRUDPServer
var AuthenticationEndpoint *nex.PRUDPEndPoint

var SecureServer *nex.PRUDPServer
var SecureEndpoint *nex.PRUDPEndPoint

var GRPCAccountClientConnection *grpc.ClientConn
var GRPCAccountClient pbaccount.AccountClient
var GRPCAccountCommonMetadata metadata.MD

var GRPCFriendsClientConnection *grpc.ClientConn
var GRPCFriendsClient pbfriends.FriendsClient
var GRPCFriendsCommonMetadata metadata.MD

var MinIOClient *minio.Client
var S3Bucket string
var S3KeyBase string

var LocalAuthMode bool

// CoreDataStore is set when NEX_CORE_STORAGE names "datastore": DataStore objects go to title-storage.
var CoreDataStore *coredatastore.Store

// CoreRankings is set when NEX_CORE_STORAGE names "rankings": scores go to leaderboards + title-storage.
var CoreRankings *coreranking.Store
