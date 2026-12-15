package nex_match_making

import (
	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	match_making "github.com/PretendoNetwork/nex-protocols-go/v2/match-making"
	"github.com/openpak/nex/titles/wiiu-chat/database"
	"github.com/openpak/nex/titles/wiiu-chat/globals"
)

var isCallParticipant = database.IsCallParticipant

func GetSessionUrls(err error, packet nex.PacketInterface, callID uint32, gid types.UInt32) (*nex.RMCMessage, *nex.Error) {
	if err != nil {
		return nil, nex.NewError(nex.ResultCodes.Core.InvalidArgument, err.Error())
	}
	if packet == nil || packet.Sender() == nil {
		return nil, nex.NewError(nex.ResultCodes.Core.InvalidArgument, "missing sender")
	}

	caller := types.NewPID(uint64(gid)) // Gathering ID and caller are the same here
	senderPID := packet.Sender().PID()
	if !senderPID.Equals(caller) && !isCallParticipant(caller, senderPID) {
		return nil, nex.NewError(nex.ResultCodes.RendezVous.PermissionDenied, "not a call participant")
	}

	targetConn := globals.SecureEndpoint.FindConnectionByPID(uint64(caller))
	if targetConn == nil {
		return nil, nex.NewError(nex.ResultCodes.RendezVous.SessionVoid, "caller not connected")
	}
	stationUrlStrings := targetConn.StationURLs

	rmcResponseStream := nex.NewByteStreamOut(globals.SecureServer.LibraryVersions, globals.SecureServer.ByteStreamSettings)
	stationUrlStrings.WriteTo(rmcResponseStream)

	rmcResponse := nex.NewRMCSuccess(globals.SecureEndpoint, rmcResponseStream.Bytes())
	rmcResponse.ProtocolID = match_making.ProtocolID
	rmcResponse.CallID = callID
	rmcResponse.MethodID = match_making.MethodGetSessionURLs

	return rmcResponse, nil
}
