package shell

import (
	"log"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestOpenURLEnvironment(t *testing.T) {
	const appDir = "/tmp/.mount_divvy"
	for _, tc := range []struct {
		name, appDir, libraryPath, dataDirs string
		want                                string
	}{
		{
			name: "AppImage", appDir: appDir,
			libraryPath: appDir + "/usr/lib:" + appDir + "/usr/lib64",
			dataDirs:    appDir + "/usr/share:/usr/local/share:/usr/share",
			want:        "libs=unset data=/usr/local/share:/usr/share",
		},
		{
			name: "AppImageKeepsTheUsersEntries", appDir: appDir,
			libraryPath: appDir + "/usr/lib:/opt/lib:" + appDir + "-other/lib",
			dataDirs:    "/usr/share",
			want:        "libs=/opt/lib:" + appDir + "-other/lib data=/usr/share",
		},
		{
			name:        "NotAnAppImage",
			libraryPath: appDir + "/usr/lib",
			dataDirs:    "/usr/share",
			want:        "libs=" + appDir + "/usr/lib data=/usr/share",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			fifo := filepath.Join(bin, "out")
			require.NoError(t, syscall.Mkfifo(fifo, 0o600))
			script := "#!/bin/sh\n" +
				`echo "$1 libs=${LD_LIBRARY_PATH-unset} data=${XDG_DATA_DIRS-unset}" > "${0%/*}/out"` + "\n"
			require.NoError(t, os.WriteFile(filepath.Join(bin, "xdg-open"), []byte(script), 0o700))

			t.Setenv("PATH", bin)
			t.Setenv("APPDIR", tc.appDir)
			t.Setenv("LD_LIBRARY_PATH", tc.libraryPath)
			t.Setenv("XDG_DATA_DIRS", tc.dataDirs)
			d := newTestDesktop(t, platform.Parts{})
			require.NoError(t, d.OpenURL("https://example.com/?a=b"))

			// Blocks until the fake xdg-open has written.
			out, err := os.ReadFile(fifo)
			require.NoError(t, err)
			assert.Equal(t, "https://example.com/?a=b "+tc.want+"\n", string(out))
		})
	}
}

func TestOpenURLReportsALauncherFailureInAnAppImage(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("APPDIR", "/tmp/.mount_divvy")
	d := newTestDesktop(t, platform.Parts{})
	require.ErrorIs(t, d.OpenURL("https://example.com"), exec.ErrNotFound)
}

type chanWriter chan string

func (c chanWriter) Write(p []byte) (int, error) {
	select {
	case c <- string(p):
	default:
	}
	return len(p), nil
}

// captureWarnings sends each warning logged during the test to the returned channel.
func captureWarnings(t *testing.T) <-chan string {
	t.Helper()
	// slog.SetDefault also redirects the log package, which restoring the logger doesn't undo.
	logger, output, flags := slog.Default(), log.Writer(), log.Flags()
	t.Cleanup(func() {
		slog.SetDefault(logger)
		log.SetOutput(output)
		log.SetFlags(flags)
	})
	logged := make(chanWriter, 1)
	slog.SetDefault(slog.New(slog.NewTextHandler(logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
	return logged
}

func TestOpenURLLogsAFailedLauncherInAnAppImage(t *testing.T) {
	for _, tc := range []struct {
		name, script, tmpDir, want string
	}{
		{name: "WithErrorText", script: "echo 'gio: symbol lookup error' >&2; exit 3", want: `err="exit status 3: gio: symbol lookup error"`},
		{name: "WithoutErrorText", script: "exit 3", want: `err="exit status 3"`},
		{name: "NoTempDir", script: "echo lost >&2; exit 3", tmpDir: "/nonexistent", want: `err="exit status 3"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\n"+tc.script+"\n"), 0o700))
			t.Setenv("PATH", bin)
			t.Setenv("APPDIR", "/tmp/.mount_divvy")
			t.Setenv("TMPDIR", tc.tmpDir)
			logged := captureWarnings(t)

			d := newTestDesktop(t, platform.Parts{})
			require.NoError(t, d.OpenURL("https://example.com"))
			assert.Contains(t, <-logged, `level=WARN msg="open link" `+tc.want+"\n")
		})
	}
}

// A browser started by xdg-open inherits its stderr and outlives it.
func TestOpenURLLeavesTheBrowsersStderrOpen(t *testing.T) {
	bin := t.TempDir()
	resume, result := filepath.Join(bin, "resume"), filepath.Join(bin, "result")
	require.NoError(t, syscall.Mkfifo(resume, 0o600))
	require.NoError(t, syscall.Mkfifo(result, 0o600))
	script := `#!/bin/sh
dir="${0%/*}"
(
	trap '' PIPE
	read -r _ < "$dir/resume"
	if echo late >&2; then echo ok > "$dir/result"; else echo broken > "$dir/result"; fi
) &
exit 3
`
	require.NoError(t, os.WriteFile(filepath.Join(bin, "xdg-open"), []byte(script), 0o700))
	t.Setenv("PATH", bin)
	t.Setenv("APPDIR", "/tmp/.mount_divvy")
	logged := captureWarnings(t)

	d := newTestDesktop(t, platform.Parts{})
	require.NoError(t, d.OpenURL("https://example.com"))
	assert.Contains(t, <-logged, "exit status 3", "logged while the browser still runs")

	require.NoError(t, os.WriteFile(resume, []byte("\n"), 0o600))
	got, err := os.ReadFile(result)
	require.NoError(t, err)
	assert.Equal(t, "ok\n", string(got))
}
