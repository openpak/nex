package nexhost

// The Switch ticket-granting methods.
//
// The protocol has one set of method IDs with two sets of names (Kinnay's NintendoClients
// wiki, Authentication Protocol):
//
//	ID  Wii U / 3DS       Switch (NEX 4)
//	1   Login             ValidateAndRequestTicket
//	2   LoginEx           ValidateAndRequestTicketWithCustomData
//	6   LoginWithContext  ValidateAndRequestTicketWithParam
//
// nex-protocols-common-go implements 1, 2 and 3 under the Wii U names, and nex-protocols-go
// routes to the Switch names whenever the library version is >= 4.0.0 — so on a Switch title
// none of the common handlers are reachable and the server answers "not implemented" to
// every login. That is the gap this file fills.
//
// A Switch has no NEX password. It sends a BAAS id token in AuthenticationInfo, and the
// server answers with a sourceKey field: "Kerberos key. If present, key derivation is
// skipped and this key is used to decrypt the ticket instead." So the source key is ours to
// choose, and we choose fresh random bytes per login. Nothing derived from an account
// password ever crosses the wire.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"github.com/openpak/nex/redact"
	"log"

	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	protocol_globals "github.com/PretendoNetwork/nex-protocols-go/v2/globals"
	ticket_granting "github.com/PretendoNetwork/nex-protocols-go/v2/ticket-granting"
	ticket_granting_types "github.com/PretendoNetwork/nex-protocols-go/v2/ticket-granting/types"
)

// The source key is what a Switch is handed as pSourceKey and decrypts its ticket with. Its
// length lives in Config.SourceKeyBytes, because two titles have direct evidence for two
// different values -- see the comment there.

// validateAndRequestTicketWithParam is method 6 on NEX 4.4.0 and later.
func (h *Host) validateAndRequestTicketWithParam(err error, packet nex.PacketInterface, callID uint32, param ticket_granting_types.ValidateAndRequestTicketParam) (*nex.RMCMessage, *nex.Error) {
	endpoint := packet.Sender().Endpoint().(*nex.PRUDPEndPoint)
	username := string(param.Username)
	extraData := param.ExtraData
	platformPIDRequested := param.PlatformTypeForPlatformPID != 0
	if err != nil {
		var fbUser string
		var fbExtra types.DataHolder
		var fbPlatformPID bool
		var reqVer uint8
		var tailHex string
		if fbErr := parseSwitchTicketParam(endpoint, packet.RMCMessage().Parameters, &fbUser, &fbExtra, &fbPlatformPID, &reqVer, &tailHex); fbErr != nil {
			log.Printf("[%s] login param parse failed: %v (fallback: %v)", h.Config.Title, err, fbErr)
			return nil, nex.NewError(nex.ResultCodes.Core.InvalidArgument, err.Error())
		}
		log.Printf("[%s] login param parsed via fallback after strict error: %v (reqVer=%d tail=%s platformPID=%v)", h.Config.Title, err, reqVer, tailHex, fbPlatformPID)
		username = fbUser
		extraData = fbExtra
		platformPIDRequested = fbPlatformPID
	}

	pid, sourceKey, ticket, nexErr := h.authorize(endpoint, username, extraData)
	if nexErr != nil {
		return nil, nexErr
	}

	result := ticket_granting_types.NewValidateAndRequestTicketResult()
	// The structure header matters: a client handed the flat method-2 layout, or a header
	// with the wrong version, rejects the login with Core::InvalidArgument (the console
	// shows 2306-0116) rather than failing anywhere informative.
	result.StructureVersion = 1
	result.SourcePID = types.NewPID(pid)
	result.BufResponse = types.NewBuffer(ticket)
	result.ServiceNodeURL = h.SecureStationURL
	result.CurrentUTCTime = types.NewDateTime(0).Now()
	result.ReturnMsg = types.NewString("OpenPak " + h.Config.Title)
	result.SourceKey = types.NewString(hex.EncodeToString(sourceKey))
	if platformPIDRequested {
		result.PlatformPID = types.NewPID(pid)
	}

	stream := nex.NewByteStreamOut(endpoint.LibraryVersions(), endpoint.ByteStreamSettings())
	result.WriteTo(stream)

	response := nex.NewRMCSuccess(endpoint, stream.Bytes())
	response.ProtocolID = ticket_granting.ProtocolID
	response.MethodID = ticket_granting.MethodLoginWithContext
	response.CallID = callID
	if err != nil {
		// nex-protocols-go discards the returned *nex.RMCMessage when parameter
		// extraction returned an error, so transmit the fallback reply directly.
		protocol_globals.Respond(packet, response)
		return nil, nil
	}
	return response, nil
}

// validateAndRequestTicketWithCustomData is method 2, the shape used before NEX 4.4.0. Same
// authorization, the older flat response with pSourceKey appended.
func (h *Host) validateAndRequestTicketWithCustomData(err error, packet nex.PacketInterface, callID uint32, strUserName types.String, oExtraData types.DataHolder) (*nex.RMCMessage, *nex.Error) {
	endpoint := packet.Sender().Endpoint().(*nex.PRUDPEndPoint)
	username := string(strUserName)
	extraData := oExtraData
	if err != nil {
		var fbUser string
		var fbExtra types.DataHolder
		if fbErr := parseSwitchLoginCustomData(endpoint, packet.RMCMessage().Parameters, &fbUser, &fbExtra); fbErr != nil {
			log.Printf("[%s] login custom-data parse failed: %v (fallback: %v)", h.Config.Title, err, fbErr)
			return nil, nex.NewError(nex.ResultCodes.Core.InvalidArgument, err.Error())
		}
		log.Printf("[%s] login custom-data parsed via fallback after strict error: %v", h.Config.Title, err)
		username = fbUser
		extraData = fbExtra
	}

	pid, sourceKey, ticket, nexErr := h.authorize(endpoint, username, extraData)
	if nexErr != nil {
		return nil, nexErr
	}

	result := ticket_granting_types.NewValidateAndRequestTicketResult()
	// The same ValidateAndRequestTicketResult structure method 6 returns, header included
	// (version 1 + content length). The previous hand-rolled flat layout here (leading
	// QResult, RVConnectionData wrapper, no structure header) could not be parsed by the
	// console: it stayed silent after the response and gave up with 2306-0112.
	result.StructureVersion = 1
	result.SourcePID = types.NewPID(pid)
	result.BufResponse = types.NewBuffer(ticket)
	result.ServiceNodeURL = h.SecureStationURL
	result.CurrentUTCTime = types.NewDateTime(0).Now()
	result.ReturnMsg = types.NewString("OpenPak " + h.Config.Title)
	result.SourceKey = types.NewString(hex.EncodeToString(sourceKey))

	stream := nex.NewByteStreamOut(endpoint.LibraryVersions(), endpoint.ByteStreamSettings())
	result.WriteTo(stream)

	response := nex.NewRMCSuccess(endpoint, stream.Bytes())
	response.ProtocolID = ticket_granting.ProtocolID
	response.MethodID = ticket_granting.MethodLoginEx
	response.CallID = callID
	if err != nil {
		// nex-protocols-go discards the returned *nex.RMCMessage when parameter
		// extraction returned an error, so transmit the fallback reply directly.
		protocol_globals.Respond(packet, response)
		return nil, nil
	}
	return response, nil
}

// authorize proves the console's token, checks it against the username it claims, and mints
// the ticket for the secure server. Fail-closed: no token, no ticket.
func (h *Host) authorize(endpoint *nex.PRUDPEndPoint, username string, extraData types.DataHolder) (uint64, []byte, []byte, *nex.Error) {
	token, ok := authenticationToken(extraData)
	if !ok {
		// NullData, or a login data type we have never seen. Either way there is nothing
		// to prove, and a Switch title has no password path to fall back to.
		return 0, nil, nil, nex.NewError(nex.ResultCodes.Authentication.ValidationFailed, "login carried no authentication token")
	}

	player, err := h.PlayerByToken(token)
	if err != nil {
		log.Printf("[%s] login refused: %s", h.Config.Title, redact.Err(err))
		if errors.Is(err, errAccountBanned) {
			return 0, nil, nil, bannedResult()
		}
		if errors.Is(err, errTokenRejected) {
			// The console reacts to TokenExpired by fetching a fresh token, which is the
			// right move for a token we would not prove.
			return 0, nil, nil, nex.NewError(nex.ResultCodes.Authentication.TokenExpired, "id token not proven")
		}
		return 0, nil, nil, nex.NewError(nex.ResultCodes.Authentication.ValidationFailed, "no OpenPak account for this console")
	}

	// The name a Switch logs in under is its NSA id, not its NEX PID, so the two never
	// match and comparing them would refuse every real console. The token is the only
	// authority on identity. Remember the name instead: titles go on to ask for players by
	// the name they logged in with rather than by PID, and nothing else can translate it.
	h.rememberLoginName(username, player.PID)

	sourceKey := make([]byte, h.Config.SourceKeyBytes)
	if _, keyErr := rand.Read(sourceKey); keyErr != nil {
		return 0, nil, nil, nex.NewError(nex.ResultCodes.Authentication.Unknown, "failed to generate source key")
	}

	ticket, ticketErr := issueTicket(endpoint, types.NewPID(player.PID), h.secureAccount, sourceKey)
	if ticketErr != nil {
		return 0, nil, nil, nex.NewError(nex.ResultCodes.Authentication.Unknown, ticketErr.Error())
	}

	log.Printf("[%s] login pid=%s friends=%d", h.Config.Title, redact.Tag(player.PID), len(player.Friends))
	return player.PID, sourceKey, ticket, nil
}

// authenticationToken reads the id token out of the login data. Switch logins carry it in
// AuthenticationInfo; NullData means no token was sent at all.
func authenticationToken(extraData types.DataHolder) (string, bool) {
	if extraData.Object == nil {
		return "", false
	}
	info, ok := extraData.Object.Copy().(ticket_granting_types.AuthenticationInfo)
	if !ok || info.Token == "" {
		return "", false
	}
	return string(info.Token), true
}

// parseSwitchTicketParam tolerantly extracts username, AuthenticationInfo token, and optional
// PlatformTypeForPlatformPID from a raw ValidateAndRequestTicketParam body when strict struct
// decoding disagrees with a Switch title's trailing fields or AuthenticationInfo layout.
func parseSwitchTicketParam(endpoint *nex.PRUDPEndPoint, raw []byte, usernameOut *string, extraOut *types.DataHolder, platformPIDOut *bool, reqVerOut *uint8, tailHexOut *string) error {
	s := nex.NewByteStreamIn(raw, endpoint.LibraryVersions(), endpoint.ByteStreamSettings())
	var hdr types.Structure
	if err := hdr.ExtractHeaderFrom(s); err != nil {
		return err
	}
	if reqVerOut != nil {
		*reqVerOut = hdr.StructureVersion
	}
	if _, err := s.ReadUInt32LE(); err != nil { // PlatformType
		return err
	}
	var user types.String
	if err := user.ExtractFrom(s); err != nil {
		return err
	}
	holder, err := extractTolerantAuthInfo(s)
	if err != nil {
		return err
	}
	*usernameOut = string(user)
	*extraOut = holder
	// Optional trailing fields after ExtraData: IgnoreAPIVersionCheck (1B),
	// APIVersionGeneral (4B), APIVersionCustom (4B), and PlatformTypeForPlatformPID
	// (4B uint32 in nex-protocols-go, or 1B uint8 in crossplay-lineage titles such as MHGU).
	tail := s.ReadRemaining()
	if tailHexOut != nil {
		sample := tail
		if len(sample) > 32 {
			sample = sample[:32]
		}
		*tailHexOut = hex.EncodeToString(sample)
	}
	if len(tail) >= 1+4+4+4 {
		ts := nex.NewByteStreamIn(tail[9:], endpoint.LibraryVersions(), endpoint.ByteStreamSettings())
		if pt, err := ts.ReadUInt32LE(); err == nil && pt != 0 {
			*platformPIDOut = true
		}
	} else if len(tail) >= 1+4+4+1 && tail[9] != 0 {
		*platformPIDOut = true
	}
	return nil
}

// parseSwitchLoginCustomData tolerantly extracts username and AuthenticationInfo token from a
// raw ValidateAndRequestTicketWithCustomData (method 2) body.
func parseSwitchLoginCustomData(endpoint *nex.PRUDPEndPoint, raw []byte, usernameOut *string, extraOut *types.DataHolder) error {
	s := nex.NewByteStreamIn(raw, endpoint.LibraryVersions(), endpoint.ByteStreamSettings())
	var user types.String
	if err := user.ExtractFrom(s); err != nil {
		return err
	}
	holder, err := extractTolerantAuthInfo(s)
	if err != nil {
		return err
	}
	*usernameOut = string(user)
	*extraOut = holder
	return nil
}

// extractTolerantAuthInfo reads an AuthenticationInfo DataHolder up through its Token string
// and advances cleanly to the end of bufferLength regardless of trailing AuthenticationInfo
// field widths across NEX 4.x builds.
func extractTolerantAuthInfo(s *nex.ByteStreamIn) (types.DataHolder, error) {
	var id types.String
	if err := id.ExtractFrom(s); err != nil {
		return types.NewDataHolder(), err
	}
	if _, err := s.ReadUInt32LE(); err != nil { // outer length
		return types.NewDataHolder(), err
	}
	bufLen, err := s.ReadUInt32LE()
	if err != nil {
		return types.NewDataHolder(), err
	}
	if s.Remaining() < uint64(bufLen) {
		return types.NewDataHolder(), errors.New("AuthenticationInfo buffer truncated")
	}
	body, err := s.Read(uint64(bufLen))
	if err != nil {
		return types.NewDataHolder(), err
	}
	if string(id) != "AuthenticationInfo" {
		return types.NewDataHolder(), nil
	}
	inner := nex.NewByteStreamIn(body, s.LibraryVersions, s.Settings)
	var base types.Data
	if err := base.ExtractFrom(inner); err != nil {
		return types.NewDataHolder(), err
	}
	var hdr types.Structure
	if err := hdr.ExtractHeaderFrom(inner); err != nil {
		return types.NewDataHolder(), err
	}
	var tok types.String
	if err := tok.ExtractFrom(inner); err != nil {
		return types.NewDataHolder(), err
	}
	info := ticket_granting_types.NewAuthenticationInfo()
	info.Token = tok
	h := types.NewDataHolder()
	h.Object = info
	return h, nil
}

// issueTicket builds the kerberos ticket the console forwards to the secure server. The
// equivalent in nex-protocols-common-go is unexported and reachable only from the Wii U
// handlers, so this is the same construction against nex-go's primitives: a session key
// encrypted to the caller under sourceKey, wrapping an internal ticket encrypted to the
// secure server under its own key.
func issueTicket(endpoint *nex.PRUDPEndPoint, sourcePID types.PID, target *nex.Account, sourceKey []byte) ([]byte, error) {
	server := endpoint.Server

	sessionKey := make([]byte, server.SessionKeyLength)
	if _, err := rand.Read(sessionKey); err != nil {
		return nil, err
	}

	internal := nex.NewKerberosTicketInternalData(server)
	internal.Issued = types.NewDateTime(0).Now()
	internal.SourcePID = sourcePID
	internal.SessionKey = sessionKey

	targetKey := nex.DeriveKerberosKey(target.PID, []byte(target.Password))
	encryptedInternal, err := internal.Encrypt(targetKey, nex.NewByteStreamOut(endpoint.LibraryVersions(), endpoint.ByteStreamSettings()))
	if err != nil {
		return nil, err
	}

	ticket := nex.NewKerberosTicket()
	ticket.SessionKey = sessionKey
	ticket.TargetPID = target.PID
	ticket.InternalData = types.NewBuffer(encryptedInternal)
	return ticket.Encrypt(sourceKey, nex.NewByteStreamOut(endpoint.LibraryVersions(), endpoint.ByteStreamSettings()))
}
