package globals

import (
	"context"
	nexhost "github.com/openpak/nex"

	pb "github.com/PretendoNetwork/grpc/go/account/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	common "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	"google.golang.org/grpc/metadata"
)

func PasswordFromPID(pid types.PID) (string, uint32) {
	ctx := metadata.NewOutgoingContext(context.Background(), common.GRPCAccountCommonMetadata)

	response, err := common.GRPCAccountClient.GetNEXPassword(ctx, &pb.GetNEXPasswordRequest{Pid: uint32(pid)})
	if err != nil {
		common.Logger.Error(err.Error())
		return "", nexhost.NEXPasswordResult(err)
	}

	return response.Password, 0
}
