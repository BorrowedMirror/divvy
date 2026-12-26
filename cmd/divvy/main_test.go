package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestArgsPressTheirHotkey(t *testing.T) {
	testCases := []struct {
		name     string
		have     []string
		expected platform.HotkeyAction
		ok       bool
	}{
		{"None", nil, platform.HotkeyAction{}, false},
		{"Trigger", []string{"--trigger"}, platform.Action(platform.ItemSummary), true},
		{"TriggerPinned", []string{"--trigger", "--pinned"}, platform.Action(platform.ItemSummaryPinned), true},
		{"Settings", []string{"--settings"}, platform.Action(platform.OpenSettings), true},
		{"PinnedAlone", []string{"--pinned"}, platform.HotkeyAction{}, false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			action, ok := parseArgs(tc.have).hotkey()
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.expected, action)
		})
	}
}
