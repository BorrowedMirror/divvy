package ipc

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestPermissionInfoEqual(t *testing.T) {
	base := PermissionInfo{Kind: "accessibility", Granted: true, Required: true, SettingsURL: new("x-apple:a")}

	testCases := []struct {
		name     string
		other    PermissionInfo
		expected bool
	}{
		{"Same", base, true},
		{"SameURLTextDifferentPointer", PermissionInfo{Kind: "accessibility", Granted: true, Required: true, SettingsURL: new("x-apple:a")}, true},
		{"Kind", PermissionInfo{Kind: "screen_recording", Granted: true, Required: true, SettingsURL: base.SettingsURL}, false},
		{"Granted", PermissionInfo{Kind: "accessibility", Required: true, SettingsURL: base.SettingsURL}, false},
		{"Required", PermissionInfo{Kind: "accessibility", Granted: true, SettingsURL: base.SettingsURL}, false},
		{"URLText", PermissionInfo{Kind: "accessibility", Granted: true, Required: true, SettingsURL: new("x-apple:b")}, false},
		{"URLNil", PermissionInfo{Kind: "accessibility", Granted: true, Required: true}, false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, base.Equal(tc.other))
			assert.Equal(t, tc.expected, tc.other.Equal(base))
		})
	}

	assert.True(t, PermissionInfo{Kind: "a"}.Equal(PermissionInfo{Kind: "a"}))
}

func TestPermissionReportBlocked(t *testing.T) {
	testCases := []struct {
		name     string
		missing  []PermissionInfo
		expected bool
	}{
		{"None", nil, false},
		{"AllGranted", []PermissionInfo{{Kind: "accessibility", Granted: true, Required: true}}, false},
		{"OptionalMissing", []PermissionInfo{{Kind: "input_monitoring", Required: false}}, false},
		{"RequiredMissing", []PermissionInfo{
			{Kind: "input_monitoring"},
			{Kind: "accessibility", Required: true},
		}, true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, PermissionReport{Missing: tc.missing}.Blocked())
		})
	}
}

func TestPermissionReportEqual(t *testing.T) {
	base := PermissionReport{
		Platform: platform.BackendMacOS,
		Missing:  []PermissionInfo{{Kind: "accessibility", Required: true, SettingsURL: new("x-apple:a")}},
		Notes:    []string{"note"},
		GNOME:    false,
	}

	testCases := []struct {
		name     string
		other    PermissionReport
		expected bool
	}{
		{"Same", PermissionReport{
			Platform: platform.BackendMacOS,
			Missing:  []PermissionInfo{{Kind: "accessibility", Required: true, SettingsURL: new("x-apple:a")}},
			Notes:    []string{"note"},
		}, true},
		{"Platform", PermissionReport{Platform: platform.BackendX11, Missing: base.Missing, Notes: base.Notes}, false},
		{"GNOME", PermissionReport{Platform: platform.BackendMacOS, Missing: base.Missing, Notes: base.Notes, GNOME: true}, false},
		{"Notes", PermissionReport{Platform: platform.BackendMacOS, Missing: base.Missing, Notes: []string{"other"}}, false},
		{"MissingGranted", PermissionReport{
			Platform: platform.BackendMacOS,
			Missing:  []PermissionInfo{{Kind: "accessibility", Granted: true, Required: true, SettingsURL: new("x-apple:a")}},
			Notes:    base.Notes,
		}, false},
		{"MissingLength", PermissionReport{Platform: platform.BackendMacOS, Notes: base.Notes}, false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, base.Equal(tc.other))
		})
	}

	assert.True(t, PermissionReport{Platform: platform.BackendX11}.Equal(
		PermissionReport{Platform: platform.BackendX11, Missing: []PermissionInfo{}, Notes: []string{}}))
}

func TestPermissionsChangedJSON(t *testing.T) {
	assert.JSONEq(t, `{"report":{"platform":"macos","missing":[{"kind":"accessibility","granted":false,"required":true,`+
		`"settings_url":"x-apple:a"}],"notes":["n"],"gnome":true}}`,
		wailsJSON(t, PermissionsChanged{Report: PermissionReport{
			Platform: platform.BackendMacOS,
			Missing:  []PermissionInfo{{Kind: "accessibility", Required: true, SettingsURL: new("x-apple:a")}},
			Notes:    []string{"n"},
			GNOME:    true,
		}}))
	assert.JSONEq(t, `{"duration_ms":2500}`, wailsJSON(t, ReadyNotice{DurationMS: 2500}))
}
