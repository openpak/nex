package database

import (
	"github.com/PretendoNetwork/nex-go/v2/types"
	"github.com/openpak/nex/titles/wiiu-chat/globals"
)

func GetCallInfoByCaller(caller types.PID) (caller_pid types.PID, target_pid types.PID, ringing types.Bool) {
	row := Postgres.QueryRow(`SELECT (caller_pid, target_pid, ringing) FROM ongoingcalls WHERE caller_pid = $1;`, caller)
	err := row.Scan(&caller_pid, &target_pid, &ringing)
	if err != nil {
		globals.Logger.Critical(err.Error())
		return 0, 0, false
	}
	return caller_pid, target_pid, ringing
}

// IsCallParticipant reports whether peer is the callee of an ongoing call initiated by caller.
func IsCallParticipant(caller, peer types.PID) bool {
	if Postgres == nil {
		return false
	}
	var exists bool
	if err := Postgres.QueryRow(`SELECT EXISTS(SELECT 1 FROM ongoingcalls WHERE caller_pid = $1 AND target_pid = $2);`, caller, peer).Scan(&exists); err != nil {
		globals.Logger.Warning(err.Error())
		return false
	}
	return exists
}
