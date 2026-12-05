package config

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestChordKeySortsUnknownModifiersLast(t *testing.T) {
	hyper := platform.KeyModifier("hyper")
	assert.Equal(t, chordKey(platform.Chord{Modifiers: []platform.KeyModifier{platform.Ctrl, hyper}, Key: "D"}),
		chordKey(platform.Chord{Modifiers: []platform.KeyModifier{hyper, platform.Ctrl, hyper}, Key: " D "}))
	assert.Equal(t, len(modifierOrder), rank(hyper))
}

func TestValidateGameLogPath(t *testing.T) {
	s := DefaultSettings()
	s.Chat.GameLog = "/games/poe2/logs/Client.txt"
	require.NoError(t, Validate(&s))
	s.Chat.GameLog = "a\nb"
	requireInvalid(t, Validate(&s), "chat.game_log")
	s.Chat.GameLog = strings.Repeat("a", 1025)
	requireInvalid(t, Validate(&s), "chat.game_log")
}

func TestValidateCapsTheWaystoneFlags(t *testing.T) {
	s := DefaultSettings()
	s.Waystone.Flags = map[string]ModFlag{}
	for i := range 500 {
		s.Waystone.Flags[fmt.Sprintf("mod %d", i)] = FlagWarn
	}
	require.NoError(t, Validate(&s))
	s.Waystone.Flags["one more"] = FlagWarn
	requireInvalid(t, Validate(&s), "waystone.flags")
}
