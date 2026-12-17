package mmlegacy

import (
	"bytes"
	"testing"

	"github.com/PretendoNetwork/nex-go/v2/types"
	common_globals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	match_making "github.com/PretendoNetwork/nex-protocols-go/v2/match-making"
	match_making_constants "github.com/PretendoNetwork/nex-protocols-go/v2/match-making/constants"
	match_making_types "github.com/PretendoNetwork/nex-protocols-go/v2/match-making/types"
	matchmake_extension "github.com/PretendoNetwork/nex-protocols-go/v2/matchmake-extension"
)

// TestRegisterSetsEveryMethod: an unset handler is not a compile error, it is a method that
// answers Core::NotImplemented -- silent on this side, a dead end on the console. This is
// the check that a renamed or dropped assignment is caught here rather than on hardware.
func TestRegisterSetsEveryMethod(t *testing.T) {
	matchMaking := match_making.NewProtocol()
	matchmakeExtension := matchmake_extension.NewProtocol()

	Register(matchMaking, matchmakeExtension, &common_globals.MatchmakingManager{})

	for name, set := range map[string]bool{
		"MatchMaking.FindByOwner":                                        matchMaking.FindByOwner != nil,
		"MatchmakeExtension.FindMatchmakeSessionByParticipant":           matchmakeExtension.FindMatchmakeSessionByParticipant != nil,
		"MatchmakeExtension.FindMatchmakeSessionBySingleGatheringID":     matchmakeExtension.FindMatchmakeSessionBySingleGatheringID != nil,
		"MatchmakeExtension.BrowseMatchmakeSessionNoHolderNoResultRange": matchmakeExtension.BrowseMatchmakeSessionNoHolderNoResultRange != nil,
		"MatchmakeExtension.UpdateMatchmakeSessionAttribute":             matchmakeExtension.UpdateMatchmakeSessionAttribute != nil,
		"MatchmakeExtension.UpdateMatchmakeSessionPart":                  matchmakeExtension.UpdateMatchmakeSessionPart != nil,
	} {
		if !set {
			t.Errorf("%s is still unset: the title will answer Core::NotImplemented", name)
		}
	}
}

func TestApplySessionPart(t *testing.T) {
	sess := match_making_types.NewMatchmakeSession()
	sess.Attributes = types.List[types.UInt32]{1, 2, 3}
	sess.OpenParticipation = true
	sess.ApplicationBuffer = types.NewBuffer([]byte("old"))
	sess.ProgressScore = 10
	sess.Gathering.Description = "hub"
	sess.Gathering.MaximumParticipants = 4
	sess.MatchmakeParam.Params = types.Map[types.String, types.Variant]{
		"keep": {TypeID: 1, Type: types.NewInt64(1)},
	}

	param := match_making_types.NewUpdateMatchmakeSessionParam()
	param.ModificationFlag = match_making_constants.MatchmakeSessionModificationFlagAttributes |
		match_making_constants.MatchmakeSessionModificationFlagOpenParticipation |
		match_making_constants.MatchmakeSessionModificationFlagApplicationBuffer |
		match_making_constants.MatchmakeSessionModificationFlagProgressScore |
		match_making_constants.MatchmakeSessionModificationFlagMatchmakeParamOverride |
		match_making_constants.MatchmakeSessionModificationFlagDescription |
		match_making_constants.MatchmakeSessionModificationFlagUserPassword |
		match_making_constants.MatchmakeSessionModificationFlagCodeword
	param.Attributes = types.List[types.UInt32]{7, 8}
	param.OpenParticipation = false
	param.ApplicationBuffer = types.NewBuffer([]byte("quest"))
	param.ProgressScore = 99
	param.Description = "hunt"
	param.UserPassword = "1234"
	param.Codeword = "ABCD"
	param.MatchmakeParam.Params = types.Map[types.String, types.Variant]{
		"added": {TypeID: 1, Type: types.NewInt64(2)},
	}
	// Unflagged fields must stay untouched.
	param.MaxParticipants = 2

	if err := applySessionPart(&sess, param); err != nil {
		t.Fatalf("applySessionPart: %v", err)
	}
	if sess.Attributes[0] != 7 || sess.Attributes[1] != 8 || sess.Attributes[2] != 3 {
		t.Fatalf("Attributes = %v, want [7 8 3]", sess.Attributes)
	}
	if sess.OpenParticipation {
		t.Fatal("OpenParticipation stayed true")
	}
	if !bytes.Equal(sess.ApplicationBuffer, []byte("quest")) {
		t.Fatalf("ApplicationBuffer = %q, want quest", sess.ApplicationBuffer)
	}
	if sess.ProgressScore != 99 {
		t.Fatalf("ProgressScore = %d, want 99", sess.ProgressScore)
	}
	if sess.Gathering.Description != "hunt" || sess.Gathering.MaximumParticipants != 4 {
		t.Fatalf("Gathering = (%q, max=%d), want (hunt, 4)", sess.Gathering.Description, sess.Gathering.MaximumParticipants)
	}
	if !sess.UserPasswordEnabled || sess.UserPassword != "1234" || sess.CodeWord != "ABCD" {
		t.Fatalf("password/codeword not updated")
	}
	if _, ok := sess.MatchmakeParam.Params["keep"]; !ok {
		t.Fatal("override dropped existing MatchmakeParam key")
	}
	if _, ok := sess.MatchmakeParam.Params["added"]; !ok {
		t.Fatal("override missed added MatchmakeParam key")
	}

	// Overflowing attribute count must fail.
	bad := match_making_types.NewUpdateMatchmakeSessionParam()
	bad.ModificationFlag = match_making_constants.MatchmakeSessionModificationFlagAttributes
	bad.Attributes = types.List[types.UInt32]{1, 2, 3, 4}
	if err := applySessionPart(&sess, bad); err == nil {
		t.Fatal("expected error for attribute overflow")
	}
}
