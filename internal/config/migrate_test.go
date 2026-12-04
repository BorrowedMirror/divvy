package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewDocumentRejectsInvalidTOML(t *testing.T) {
	_, err := NewDocument([]byte("league = "))
	var parse *ParseError
	require.ErrorAs(t, err, &parse)
}

func TestMigrateNamesTheTypeOfAMalformedLeague(t *testing.T) {
	testCases := []struct {
		name     string
		have     string
		expected string
	}{
		{"Integer", "league = 3", "expected a string, found integer"},
		{"Float", "league = 1.5", "expected a string, found float"},
		{"Boolean", "league = true", "expected a string, found boolean"},
		{"Array", "league = [\"Standard\"]", "expected a string, found array"},
		{"Datetime", "league = 2026-01-02T03:04:05Z", "expected a string, found datetime"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := migrated(tc.have)
			inv := requireInvalid(t, err, "league")
			assert.Equal(t, tc.expected, inv.Reason)
		})
	}

	_, err := migrated("version = \"1\"")
	assert.Equal(t, "expected an integer, found string", requireInvalid(t, err, "version").Reason)
	_, err = migrated("[version]\na = 1")
	assert.Equal(t, "expected an integer, found table", requireInvalid(t, err, "version").Reason)
}

func TestMigrateV0RejectsANonTableHotkeysSection(t *testing.T) {
	_, err := migrated("hotkey = \"Ctrl+D\"\nhotkeys = 1")
	requireInvalid(t, err, "hotkeys")
}
