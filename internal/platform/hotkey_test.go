package platform

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingHost struct {
	HotkeyHost
	registered []HotkeyAction
	failOn     HotkeyAction
}

func (h *recordingHost) Register(action HotkeyAction, _ Chord) error {
	if action == h.failOn {
		return errors.New("taken")
	}
	h.registered = append(h.registered, action)
	return nil
}

func TestRegisterEachRegistersInOrderAndStopsAtTheFirstError(t *testing.T) {
	bindings := []Binding{
		{Action: Action(PriceCheck), Chord: NewChord("KeyD")},
		{Action: ChatAction(1), Chord: NewChord("KeyE")},
		{Action: Action(OpenTrade), Chord: NewChord("KeyT")},
	}

	h := &recordingHost{}
	require.NoError(t, RegisterEach(h, bindings))
	assert.Equal(t, []HotkeyAction{Action(PriceCheck), ChatAction(1), Action(OpenTrade)}, h.registered)

	h = &recordingHost{failOn: ChatAction(1)}
	require.EqualError(t, RegisterEach(h, bindings), "taken")
	assert.Equal(t, []HotkeyAction{Action(PriceCheck)}, h.registered)

	require.NoError(t, RegisterEach(&recordingHost{}, nil))
}
