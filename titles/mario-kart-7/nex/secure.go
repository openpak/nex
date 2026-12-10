package nex

import (
	"encoding/hex"
	"fmt"
	nexhost "github.com/openpak/nex"
	"os"
	"strconv"

	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/openpak/nex/titles/mario-kart-7/globals"
)

func StartSecureServer() {
	globals.SecureServer = nex.NewPRUDPServer()

	globals.SecureEndpoint = nex.NewPRUDPEndPoint(1)
	go nexhost.WatchBans("mario-kart-7", globals.SecureEndpoint)
	globals.SecureEndpoint.IsSecureEndPoint = true
	globals.SecureEndpoint.ServerAccount = globals.SecureServerAccount
	globals.SecureEndpoint.AccountDetailsByPID = globals.AccountDetailsByPID
	globals.SecureEndpoint.AccountDetailsByUsername = globals.AccountDetailsByUsername
	// * The default silence time is too low for Mario Kart 7, so we set a higher value
	globals.SecureEndpoint.DefaultStreamSettings.MaxSilenceTime = 20000
	globals.SecureServer.BindPRUDPEndPoint(globals.SecureEndpoint)

	globals.SecureServer.LibraryVersions.SetDefault(nex.NewLibraryVersion(2, 4, 3))
	globals.SecureServer.AccessKey = nexhost.ResolveAccessKey("mario-kart-7")

	globals.SecureEndpoint.OnData(func(packet nex.PacketInterface) {
		request := packet.RMCMessage()

		fmt.Println("=== MK7 - Secure ===")
		fmt.Printf("Protocol ID: %#v\n", request.ProtocolID)
		fmt.Printf("Method ID: %#v\n", request.MethodID)
		fmt.Println("====================")
		// Unknown bytes are logged verbatim for the console test (ranking and DataStore only).
		if request.ProtocolID == 0x70 || request.ProtocolID == 0x73 {
			fmt.Printf("params: %s\n", hex.EncodeToString(request.Parameters))
		}
	})

	globals.SecureEndpoint.OnError(func(err *nex.Error) {
		globals.Logger.Error(err.Error())
	})

	registerCommonSecureServerProtocols()
	registerSecureServerNEXProtocols()

	port, _ := strconv.Atoi(os.Getenv("PN_MK7_SECURE_SERVER_PORT"))

	globals.SecureServer.Listen(port)
}
