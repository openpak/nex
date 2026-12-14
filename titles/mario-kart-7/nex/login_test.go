package nex

import (
	"context"
	"errors"
	"testing"

	pb "github.com/PretendoNetwork/grpc/go/account/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	common "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	secure "github.com/PretendoNetwork/nex-protocols-common-go/v2/secure-connection"
	granting "github.com/PretendoNetwork/nex-protocols-common-go/v2/ticket-granting"
	account "github.com/PretendoNetwork/nex-protocols-go/v2/account-management/types"
	"github.com/openpak/nex/titles/mario-kart-7/globals"
	"google.golang.org/grpc"
)

type loginAccount struct{ pb.AccountServiceClient }

func (loginAccount) ExchangeNEXTokenForUserData(_ context.Context, req *pb.ExchangeNEXTokenForUserDataRequest, _ ...grpc.CallOption) (*pb.ExchangeNEXTokenForUserDataResponse, error) {
	if len(req.GameServerIds) != 1 || req.GameServerIds[0] != "00030600" || req.Token != "valid" {
		return nil, errors.New("invalid token or audience")
	}
	return &pb.ExchangeNEXTokenForUserDataResponse{NexAccount: &pb.NEXAccount{Pid: 42}, TokenInfo: &pb.TokenInfo{SystemType: 2, TokenType: pb.TokenType_TOKEN_TYPE_NEX}}, nil
}

func (loginAccount) GetNEXPassword(_ context.Context, req *pb.GetNEXPasswordRequest, _ ...grpc.CallOption) (*pb.GetNEXPasswordResponse, error) {
	if req.Pid != 42 {
		return nil, errors.New("unexpected PID")
	}
	return &pb.GetNEXPasswordResponse{Password: "fixture"}, nil
}

func TestLoginEx(t *testing.T) {
	old := common.GRPCAccountClient
	t.Cleanup(func() { common.GRPCAccountClient = old })
	common.GRPCAccountClient = loginAccount{}
	if pw, code := globals.PasswordFromPID(types.NewPID(42)); code != 0 || pw != "fixture" {
		t.Fatal("v2 password lookup failed")
	}
	registration := new(secure.CommonProtocol)
	configureLogin(registration)
	protocol := new(granting.CommonProtocol)
	configureLogin(protocol)
	for _, tc := range []struct {
		pid   uint64
		token string
		allow bool
	}{{42, "valid", true}, {43, "valid", false}, {42, "expired", false}} {
		data := account.NewAccountExtraInfo()
		data.NEXToken = types.NewString(tc.token)
		holder := types.NewDataHolder()
		holder.Object = data
		if err := registration.ValidateLoginData(types.NewPID(tc.pid), holder); (err == nil) != tc.allow {
			t.Errorf("RegisterEx pid %d token %s: %v", tc.pid, tc.token, err)
		}
		err := protocol.ValidateLoginData(types.NewPID(tc.pid), holder)
		if (err == nil) != tc.allow {
			t.Errorf("pid %d token %s: %v", tc.pid, tc.token, err)
		}
	}
}
