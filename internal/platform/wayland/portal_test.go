//go:build linux

package wayland

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// privateSessionBus starts a dbus-daemon of the test's own and makes it the session bus.
func privateSessionBus(t *testing.T) {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed")
	}
	dir, err := os.MkdirTemp("", "divvy-bus-") //nolint:usetesting // a unix socket path is limited to about 100 bytes, which t.TempDir can exceed
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "bus")
	config := filepath.Join(dir, "bus.conf")
	require.NoError(t, os.WriteFile(config, []byte(`<busconfig>
	<type>session</type>
	<listen>unix:path=`+socket+`</listen>
	<auth>EXTERNAL</auth>
	<policy context="default">
		<allow send_destination="*" eavesdrop="true"/>
		<allow eavesdrop="true"/>
		<allow own="*"/>
	</policy>
</busconfig>
`), 0o600))
	cmd := exec.CommandContext(t.Context(), daemon, "--config-file="+config, "--nofork", "--nopidfile")
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Wait() })
	require.Eventually(t, func() bool {
		_, err := os.Stat(socket)
		return err == nil
	}, 5*time.Second, 10*time.Millisecond, "dbus-daemon did not start")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+socket)
}

type portalShortcut struct {
	ID    string
	Props map[string]dbus.Variant
}

// fakePortal is the GlobalShortcuts portal (and its app registry) on the private session bus.
// Each request is answered with a Response signal on the request path the portal derives from
// the caller's handle_token, unless the hooks below say otherwise.
type fakePortal struct {
	t    *testing.T
	conn *dbus.Conn

	mu sync.Mutex
	// createCode and bindCode are the Response codes; createResults the CreateSession results
	// (nil: a session handle).
	createCode, bindCode uint32
	createResults        map[string]dbus.Variant
	// bindErr fails the BindShortcuts call itself.
	bindErr *dbus.Error
	// otherHandle returns, and answers on, a request path other than the derived one.
	otherHandle  bool
	registered   []string
	creates      int
	binds        [][]portalShortcut
	lastSession  dbus.ObjectPath
	lastBindOpts map[string]dbus.Variant
}

type portalShortcuts struct{ p *fakePortal }

type portalRegistry struct{ p *fakePortal }

type portalProperties struct{}

func startFakePortal(t *testing.T) *fakePortal {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	p := &fakePortal{t: t, conn: conn}
	require.NoError(t, conn.Export(portalShortcuts{p}, portalPath, shortcutsIface))
	require.NoError(t, conn.Export(portalRegistry{p}, portalPath, "org.freedesktop.host.portal.Registry"))
	require.NoError(t, conn.Export(portalProperties{}, portalPath, "org.freedesktop.DBus.Properties"))
	reply, err := conn.RequestName(portalService, dbus.NameFlagDoNotQueue)
	require.NoError(t, err)
	require.Equal(t, dbus.RequestNameReplyPrimaryOwner, reply)
	return p
}

func (p *fakePortal) respond(sender dbus.Sender, options map[string]dbus.Variant, code uint32, results map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	token, _ := options["handle_token"].Value().(string)
	path := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" +
		strings.ReplaceAll(strings.TrimPrefix(string(sender), ":"), ".", "_") + "/" + token)
	p.mu.Lock()
	other := p.otherHandle
	p.mu.Unlock()
	if !other {
		// Sent before the call returns, as a real portal may: the caller waits on this path
		// from the start.
		assert.NoError(p.t, p.conn.Emit(path, requestIface+".Response", code, results))
		return path, nil
	}
	// The caller only knows this path once the call returns, so keep answering until it has
	// had the chance to wait on it.
	path += "_other"
	go func() {
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for range 200 {
			if p.conn.Emit(path, requestIface+".Response", code, results) != nil {
				return
			}
			<-tick.C
		}
	}()
	return path, nil
}

func (s portalShortcuts) CreateSession(sender dbus.Sender, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	p := s.p
	p.mu.Lock()
	p.creates++
	code, results := p.createCode, p.createResults
	if results == nil {
		token, _ := options["session_handle_token"].Value().(string)
		results = map[string]dbus.Variant{"session_handle": dbus.MakeVariant("/org/freedesktop/portal/desktop/session/1/" + token)}
	}
	p.mu.Unlock()
	return p.respond(sender, options, code, results)
}

func (s portalShortcuts) BindShortcuts(sender dbus.Sender, session dbus.ObjectPath, shortcuts []portalShortcut, _ string, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	p := s.p
	p.mu.Lock()
	p.binds = append(p.binds, shortcuts)
	p.lastSession, p.lastBindOpts = session, options
	code, err := p.bindCode, p.bindErr
	p.mu.Unlock()
	if err != nil {
		return "", err
	}
	return p.respond(sender, options, code, map[string]dbus.Variant{})
}

func (r portalRegistry) Register(appID string, _ map[string]dbus.Variant) *dbus.Error {
	r.p.mu.Lock()
	defer r.p.mu.Unlock()
	r.p.registered = append(r.p.registered, appID)
	return nil
}

func (portalProperties) Get(iface, prop string) (dbus.Variant, *dbus.Error) {
	if iface == shortcutsIface && prop == "version" {
		return dbus.MakeVariant(uint32(1)), nil
	}
	return dbus.Variant{}, dbus.MakeFailedError(os.ErrNotExist)
}

func (p *fakePortal) bindCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.binds)
}

func (p *fakePortal) lastBind() []portalShortcut {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.binds[len(p.binds)-1]
}

// activate sends the portal's Activated or Deactivated signal for shortcut id.
func (p *fakePortal) activate(member, id string) {
	p.t.Helper()
	require.NoError(p.t, p.conn.Emit("/org/freedesktop/portal/desktop/session/1/divvy_1", shortcutsIface+"."+member,
		dbus.ObjectPath("/org/freedesktop/portal/desktop/session/1/divvy_1"), id, uint64(0), map[string]dbus.Variant{}))
}

func TestGlobalHotkeysAsksThePortal(t *testing.T) {
	privateSessionBus(t)
	kde := platform.EnvProbe{OS: "linux", WaylandDisplay: "wayland-0", Desktop: "KDE"}

	ok, notes := GlobalHotkeys(t.Context(), kde)
	assert.False(t, ok, "no portal on the bus")
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0], "--trigger")

	startFakePortal(t)
	ok, notes = GlobalHotkeys(t.Context(), kde)
	assert.True(t, ok)
	assert.Empty(t, notes)
	require.NoError(t, probePortal(t.Context()))
}

func TestProbePortalWithoutASessionBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/divvy-test-bus")
	err := probePortal(t.Context())
	require.ErrorIs(t, err, platform.ErrBackend)
	assert.ErrorContains(t, err, "GlobalShortcuts portal")
}
