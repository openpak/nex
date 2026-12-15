package nex_match_making

import (
	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	match_making "github.com/PretendoNetwork/nex-protocols-go/v2/match-making"
	"github.com/openpak/nex/titles/wiiu-chat/database"
	"github.com/openpak/nex/titles/wiiu-chat/globals"
)

func UnregisterGathering(err error, packet nex.PacketInterface, callID uint32, idGathering types.UInt32) (*nex.RMCMessage, *nex.Error) {
	if err != nil {
		return nil, nex.NewError(nex.ResultCodes.Core.InvalidArgument, err.Error())
	}
	if packet == nil || packet.Sender() == nil {
		return nil, nex.NewError(nex.ResultCodes.Core.InvalidArgument, "missing sender")
	}

	caller := types.NewPID(uint64(idGathering)) // Gathering ID and caller are the same here
	if !packet.Sender().PID().Equals(caller) {
		return nil, nex.NewError(nex.ResultCodes.RendezVous.PermissionDenied, "not gathering owner")
	}

	endCall(caller)

	success := types.NewBool(true)

	rmcResponseStream := nex.NewByteStreamOut(globals.SecureServer.LibraryVersions, globals.SecureServer.ByteStreamSettings)
	success.WriteTo(rmcResponseStream)

	rmcResponse := nex.NewRMCSuccess(globals.SecureEndpoint, rmcResponseStream.Bytes())
	rmcResponse.ProtocolID = match_making.ProtocolID
	rmcResponse.CallID = callID
	rmcResponse.MethodID = match_making.MethodUnregisterGathering

	return rmcResponse, nil
}

var endCall = database.EndCall
