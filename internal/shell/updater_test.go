package shell

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/BorrowedMirror/divvy/internal/app"
	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/ipc"
)

func TestCanSelfUpdate(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}
	assert.True(t, canSelfUpdate("windows", env(nil)))
	assert.True(t, canSelfUpdate("darwin", env(nil)))
	assert.True(t, canSelfUpdate("linux", env(map[string]string{"APPIMAGE": "/home/u/divvy.AppImage"})))
	assert.False(t, canSelfUpdate("linux", env(nil)))
}

type fakeUpdaterState struct {
	checkUpdates bool

	mu     sync.Mutex
	errors []string
	reads  int
}

func (f *fakeUpdaterState) Settings() config.Settings {
	f.mu.Lock()
	f.reads++
	f.mu.Unlock()
	s := config.DefaultSettings()
	s.UI.CheckUpdates = f.checkUpdates
	return s
}

func (f *fakeUpdaterState) RecordError(msg string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil {
		msg += ": " + err.Error()
	}
	f.errors = append(f.errors, msg)
}

func (f *fakeUpdaterState) settingsReads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

func (f *fakeUpdaterState) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.errors...)
}

type fakeReleases struct {
	release    *updater.Release
	checkErr   error
	dlErr      error
	restartErr error

	mu        sync.Mutex
	checks    int
	downloads int
	restarts  int
}

func (f *fakeReleases) Check(context.Context) (*updater.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	return f.release, f.checkErr
}

func (f *fakeReleases) DownloadAndInstall(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloads++
	return f.dlErr
}

func (f *fakeReleases) Restart(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restarts++
	return f.restartErr
}

func (f *fakeReleases) checkCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checks
}

type emitted struct {
	event   string
	payload any
}

func recordEmits() (func(string, any), <-chan emitted) {
	ch := make(chan emitted, 16)
	return func(event string, payload any) {
		select {
		case ch <- emitted{event, payload}:
		default:
		}
	}, ch
}

func setPublicKey(t *testing.T, key string) {
	t.Helper()
	prev := UpdaterPublicKey
	UpdaterPublicKey = key
	t.Cleanup(func() { UpdaterPublicKey = prev })
}

func testPublicKey(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(pub)
}

func TestPublicKey(t *testing.T) {
	setPublicKey(t, "  \n")
	key, err := publicKey()
	require.NoError(t, err)
	assert.Nil(t, key, "no key in this build")

	encoded := testPublicKey(t)
	setPublicKey(t, " "+encoded+"\n")
	key, err = publicKey()
	require.NoError(t, err)
	want, err := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, err)
	assert.Equal(t, want, key)

	setPublicKey(t, "not base64!")
	_, err = publicKey()
	require.ErrorContains(t, err, "updater public key")
}

func TestStartUpdaterIsOffWithoutAKey(t *testing.T) {
	setPublicKey(t, "")
	st := &fakeUpdaterState{}
	assert.Nil(t, startUpdater(t.Context(), updater.New(nil), st, nil))
	assert.Empty(t, st.recorded())
}

func TestStartUpdaterRecordsWhyItIsUnavailable(t *testing.T) {
	setKey := func(t *testing.T) {
		t.Helper()
		setPublicKey(t, testPublicKey(t))
	}
	for _, tc := range []struct {
		name    string
		setup   func(t *testing.T)
		updater func(t *testing.T) *updater.Updater
		want    string
	}{
		{
			name: "bad key",
			setup: func(t *testing.T) {
				t.Helper()
				setPublicKey(t, "%%%")
			},
			want: "updater unavailable: updater public key",
		},
		{
			name: "no manifest URL",
			setup: func(t *testing.T) {
				t.Helper()
				setKey(t)
				prev := UpdateManifestURL
				UpdateManifestURL = ""
				t.Cleanup(func() { UpdateManifestURL = prev })
			},
			want: "updater unavailable: endpoint: URL is required",
		},
		{
			name:  "already initialised",
			setup: setKey,
			updater: func(t *testing.T) *updater.Updater {
				t.Helper()
				u := updater.New(nil)
				require.NotNil(t, startUpdater(t.Context(), u, &fakeUpdaterState{}, nil))
				return u
			},
			want: "updater unavailable: " + updater.ErrAlreadyConfigured.Error(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.setup(t)
			u := updater.New(nil)
			if tc.updater != nil {
				u = tc.updater(t)
			}
			st := &fakeUpdaterState{}
			assert.Nil(t, startUpdater(t.Context(), u, st, nil))
			require.Len(t, st.recorded(), 1)
			assert.Contains(t, st.recorded()[0], tc.want)
		})
	}
}

func TestStartUpdaterConfiguresWails(t *testing.T) {
	setPublicKey(t, testPublicKey(t))
	u := updater.New(nil)
	st := &fakeUpdaterState{}

	up := startUpdater(t.Context(), u, st, nil)
	require.NotNil(t, up)
	assert.Equal(t, app.Version, u.CurrentVersion())
	assert.Equal(t, updater.StateIdle, u.State())
	assert.Equal(t, canSelfUpdate(runtime.GOOS, os.Getenv), up.selfUpdate)
	assert.Empty(t, st.recorded())
}

func TestStartUpdaterOnTheApplication(t *testing.T) {
	setPublicKey(t, "")
	st, err := app.NewState(app.StateOptions{Settings: config.DefaultSettings()})
	require.NoError(t, err)
	assert.Nil(t, StartUpdater(t.Context(), newTestApp(), st, nil))
}

func TestLoopChecksWhileEnabled(t *testing.T) {
	rel := &fakeReleases{release: &updater.Release{Version: "9.9.9"}}
	emit, emits := recordEmits()
	up := &Updater{u: rel, st: &fakeUpdaterState{checkUpdates: true}, emit: emit, selfUpdate: true}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { up.loop(ctx); close(done) }()

	for range 2 {
		select {
		case e := <-emits:
			assert.Equal(t, ipc.EventUpdateAvailable, e.event)
			assert.Equal(t, ipc.UpdateAvailable{Version: "9.9.9", Installable: true}, e.payload)
		case <-time.After(5 * time.Second):
			t.Fatal("no update announced")
		}
	}
	cancel()
	<-done
}

func TestLoopSkipsChecksWhileDisabled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rel := &fakeReleases{release: &updater.Release{Version: "9.9.9"}}
		emit, emits := recordEmits()
		st := &fakeUpdaterState{}
		up := &Updater{u: rel, st: st, emit: emit}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { up.loop(ctx); close(done) }()

		time.Sleep(firstCheckDelay + 2*checkInterval + checkInterval/2)
		synctest.Wait()
		cancel()
		<-done

		// The settings reads prove the loop reached all three checks, so the zero below is not
		// a loop that never ran.
		assert.Equal(t, 3, st.settingsReads())
		assert.Zero(t, rel.checkCount())
		assert.Empty(t, emits)
	})
}

func TestCheckAndNotify(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		st := &fakeUpdaterState{}
		up := &Updater{u: &fakeReleases{checkErr: errors.New("offline")}, st: st}
		up.checkAndNotify(t.Context())
		assert.Equal(t, []string{"update check failed: offline"}, st.recorded())
	})
	t.Run("error after shutdown", func(t *testing.T) {
		st := &fakeUpdaterState{}
		up := &Updater{u: &fakeReleases{checkErr: context.Canceled}, st: st}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		up.checkAndNotify(ctx)
		assert.Empty(t, st.recorded())
	})
	t.Run("up to date", func(t *testing.T) {
		emit, emits := recordEmits()
		up := &Updater{u: &fakeReleases{}, st: &fakeUpdaterState{}, emit: emit}
		up.checkAndNotify(t.Context())
		assert.Empty(t, emits)
		assert.Nil(t, up.pending)
	})
	t.Run("update", func(t *testing.T) {
		rel := &updater.Release{Version: "1.2.3", Notes: "Fixes"}
		emit, emits := recordEmits()
		up := &Updater{u: &fakeReleases{release: rel}, st: &fakeUpdaterState{}, emit: emit, selfUpdate: false}
		up.checkAndNotify(t.Context())
		assert.Same(t, rel, up.pending)
		require.Len(t, emits, 1)
		e := <-emits
		assert.Equal(t, ipc.EventUpdateAvailable, e.event)
		assert.Equal(t, ipc.UpdateAvailable{Version: "1.2.3", Notes: new("Fixes"), Installable: false}, e.payload)
	})
}

func TestAnnouncement(t *testing.T) {
	published := time.Date(2026, 5, 1, 12, 30, 0, 0, time.FixedZone("CEST", 2*60*60))
	for _, tc := range []struct {
		name        string
		rel         updater.Release
		installable bool
		want        ipc.UpdateAvailable
	}{
		{
			name: "bare",
			rel:  updater.Release{Version: "1.0.0"},
			want: ipc.UpdateAvailable{Version: "1.0.0"},
		},
		{
			name: "blank notes are dropped",
			rel:  updater.Release{Version: "1.0.0", Notes: " \n\t"},
			want: ipc.UpdateAvailable{Version: "1.0.0"},
		},
		{
			name:        "notes and date in UTC",
			rel:         updater.Release{Version: "1.0.0", Notes: "## Fixes\n", PublishedAt: published},
			installable: true,
			want:        ipc.UpdateAvailable{Version: "1.0.0", Notes: new("## Fixes\n"), Date: new("2026-05-01T10:30:00Z"), Installable: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, announcement(&tc.rel, tc.installable))
		})
	}
}

func TestInstallUpdate(t *testing.T) {
	pending := &updater.Release{Version: "2.0.0"}
	for _, tc := range []struct {
		name          string
		selfUpdate    bool
		pending       *updater.Release
		dlErr         error
		restartErr    error
		wantErr       string
		wantCanceled  bool
		wantDownloads int
		wantRestarts  int
	}{
		{name: "package manager install", pending: pending, wantErr: "update Divvy with the package manager that installed it"},
		{name: "nothing announced", selfUpdate: true, wantErr: "no update is available"},
		{name: "cancelled", selfUpdate: true, pending: pending, dlErr: context.Canceled, wantCanceled: true, wantDownloads: 1},
		{name: "download fails", selfUpdate: true, pending: pending, dlErr: errors.New("bad signature"), wantErr: "update failed: bad signature", wantDownloads: 1},
		{name: "restart fails", selfUpdate: true, pending: pending, restartErr: errors.New("exec"), wantErr: "restart into the update: exec", wantDownloads: 1, wantRestarts: 1},
		{name: "installs and restarts", selfUpdate: true, pending: pending, wantDownloads: 1, wantRestarts: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel := &fakeReleases{dlErr: tc.dlErr, restartErr: tc.restartErr}
			up := &Updater{u: rel, st: &fakeUpdaterState{}, selfUpdate: tc.selfUpdate, pending: tc.pending}
			err := up.InstallUpdate(t.Context())
			var ipcErr *ipc.Error
			switch {
			case tc.wantCanceled:
				require.ErrorIs(t, err, context.Canceled)
				assert.NotErrorAs(t, err, &ipcErr, "a cancelled install is not reported as a failure")
			case tc.wantErr != "":
				require.ErrorAs(t, err, &ipcErr)
				assert.Equal(t, ipc.KindUpdate, ipcErr.Kind)
				assert.Equal(t, tc.wantErr, ipcErr.Message)
			default:
				require.NoError(t, err)
			}
			assert.Equal(t, tc.wantDownloads, rel.downloads)
			assert.Equal(t, tc.wantRestarts, rel.restarts)
		})
	}
}
