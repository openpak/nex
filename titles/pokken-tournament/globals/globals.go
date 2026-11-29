package globals

import (
	"database/sql"

	pb_account "github.com/PretendoNetwork/grpc/go/account"
	pb_friends "github.com/PretendoNetwork/grpc/go/friends"
	"github.com/PretendoNetwork/nex-go/v2"
	datastore "github.com/PretendoNetwork/nex-protocols-common-go/v2/datastore"
	"github.com/PretendoNetwork/plogger-go"
	"github.com/minio/minio-go/v7"
	"github.com/openpak/nex/internal/coredatastore"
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
var MinIOClient *minio.Client
var Presigner *S3Presigner
var GRPCAccountClientConnection *grpc.ClientConn
var GRPCAccountClient pb_account.AccountClient
var GRPCAccountCommonMetadata metadata.MD
var GRPCFriendsClientConnection *grpc.ClientConn
var GRPCFriendsClient pb_friends.FriendsClient
var GRPCFriendsCommonMetadata metadata.MD
var DatastoreCommon *datastore.CommonProtocol

var PostgresDB *sql.DB

// CoreRankings is set when NEX_CORE_STORAGE names "rankings": scores go to leaderboards.
var CoreRankings *coreranking.Store

// CoreDataStore is set when NEX_CORE_STORAGE names "datastore": DataStore objects go to title-storage.
var CoreDataStore *coredatastore.Store
