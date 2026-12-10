package nex

import (
	"os"
	"strconv"

	nexhost "github.com/openpak/nex"
	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/openpak/nex/titles/puyo-puyo-20th/globals"
)

func StartAuthenticationServer() {
	globals.AuthenticationServer = nex.NewPRUDPServer()
	globals.AuthenticationServer.ByteStreamSettings.UseStructureHeader = false

	globals.AuthenticationEndpoint = nex.NewPRUDPEndPoint(1)
	globals.AuthenticationEndpoint.ServerAccount = globals.AuthenticationServerAccount
	globals.AuthenticationEndpoint.AccountDetailsByPID = globals.AccountDetailsByPID
	globals.AuthenticationEndpoint.AccountDetailsByUsername = globals.AccountDetailsByUsername
	globals.AuthenticationServer.BindPRUDPEndPoint(globals.AuthenticationEndpoint)

	globals.AuthenticationServer.LibraryVersions.SetDefault(nex.NewLibraryVersion(2, 3, 2))
	globals.AuthenticationServer.AccessKey = nexhost.ResolveAccessKey("puyo-puyo-20th")

	globals.AuthenticationEndpoint.OnData(func(packet nex.PacketInterface) {
		request := packet.RMCMessage()
		globals.Logger.Infof("PP20 Auth - Protocol %d, Method %d\n", request.ProtocolID, request.MethodID)
	})

	globals.AuthenticationEndpoint.OnError(func(err *nex.Error) {
		globals.Logger.Errorf("Auth: %v", err)
	})

	registerCommonAuthenticationServerProtocols()

	port, _ := strconv.Atoi(os.Getenv("PN_PP20_AUTHENTICATION_SERVER_PORT"))

	globals.AuthenticationServer.Listen(port)
}
