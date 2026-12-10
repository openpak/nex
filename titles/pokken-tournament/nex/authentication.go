package nex

import (
	"fmt"
	"os"
	"strconv"

	nexhost "github.com/openpak/nex"
	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/openpak/nex/titles/pokken-tournament/globals"
)

var serverBuildString string

func StartAuthenticationServer() {
	serverBuildString = "build:3_10_22_2006_0"

	globals.AuthenticationServer = nex.NewPRUDPServer()

	globals.AuthenticationEndpoint = nex.NewPRUDPEndPoint(1)
	globals.AuthenticationEndpoint.ServerAccount = globals.AuthenticationServerAccount
	globals.AuthenticationEndpoint.AccountDetailsByPID = globals.AccountDetailsByPID
	globals.AuthenticationEndpoint.AccountDetailsByUsername = globals.AccountDetailsByUsername
	globals.AuthenticationServer.BindPRUDPEndPoint(globals.AuthenticationEndpoint)

	globals.AuthenticationServer.LibraryVersions.SetDefault(nex.NewLibraryVersion(3, 10, 0))
	globals.AuthenticationServer.AccessKey = nexhost.ResolveAccessKey("pokken-tournament")
	globals.AuthenticationServer.ByteStreamSettings.UseStructureHeader = true

	globals.AuthenticationEndpoint.OnData(func(packet nex.PacketInterface) {
		request := packet.RMCMessage()

		fmt.Println("==Pokkén Tournament - Auth==")
		fmt.Printf("Protocol ID: %d\n", request.ProtocolID)
		fmt.Printf("Method ID: %d\n", request.MethodID)
		fmt.Println("===============")
	})

	registerCommonAuthenticationServerProtocols()

	port, _ := strconv.Atoi(os.Getenv("PN_POKKENTOURNAMENT_AUTHENTICATION_SERVER_PORT"))
	globals.AuthenticationServer.Listen(port)
}
