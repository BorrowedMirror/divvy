package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/product"
)

// A restarted Divvy waits until the bus has dropped the old image's single-instance name.
func TestRelaunchReleasesTheSingleInstanceName(t *testing.T) {
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("dbus-daemon not installed")
	}
	addr := "unix:path=" + filepath.Join(t.TempDir(), "bus")
	daemon := exec.CommandContext(t.Context(), "dbus-daemon", "--session", "--nofork", "--address="+addr, "--print-address=1")
	out, err := daemon.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, daemon.Start())
	t.Cleanup(func() { _ = daemon.Process.Kill(); _ = daemon.Wait() })
	line := make([]byte, 256)
	n, err := out.Read(line) // the daemon prints its address once it listens
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(line[:n]), "unix:"))

	name := product.ID + ".SingleInstance"
	old, err := dbus.Connect(addr)
	require.NoError(t, err)
	reply, err := old.RequestName(name, dbus.NameFlagDoNotQueue)
	require.NoError(t, err)
	require.Equal(t, dbus.RequestNameReplyPrimaryOwner, reply)

	conn, err := dbus.Connect(addr)
	require.NoError(t, err)
	defer conn.Close()
	freed := make(chan error, 1)
	go func() { freed <- awaitNameFree(conn, name, time.Minute) }()
	select {
	case err := <-freed:
		t.Fatalf("returned while the name was owned: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	require.NoError(t, old.Close(), "as exec closes the old image's connection")
	require.NoError(t, <-freed)

	reply, err = conn.RequestName(name, dbus.NameFlagDoNotQueue)
	require.NoError(t, err)
	assert.Equal(t, dbus.RequestNameReplyPrimaryOwner, reply)
	assert.NoError(t, awaitNameFree(conn, "org.example.Unowned", time.Minute), "an unowned name is free at once")
}
