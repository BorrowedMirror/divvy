package config

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestErrorsDescribeAndUnwrapTheirCause(t *testing.T) {
	testCases := []struct {
		name     string
		have     error
		expected string
	}{
		{"IO", &IOError{Path: "/x/settings.toml", Err: fs.ErrPermission}, "io error at /x/settings.toml: permission denied"},
		{"Parse", &ParseError{Err: fs.ErrPermission}, "invalid settings toml: permission denied"},
		{"Serialise", &SerialiseError{Err: fs.ErrPermission}, "cannot serialise settings: permission denied"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.EqualError(t, tc.have, tc.expected)
			require.ErrorIs(t, tc.have, fs.ErrPermission)
			assert.Equal(t, fs.ErrPermission, errors.Unwrap(tc.have))
		})
	}
}
