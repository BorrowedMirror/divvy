package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var linuxArch = map[string]string{"amd64": "x86_64", "arm64": "aarch64"}

func (p packager) linux(ctx context.Context) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("package linux runs on Linux (this is %s)", runtime.GOOS)
	}
	arch, ok := linuxArch[runtime.GOARCH]
	if !ok {
		return fmt.Errorf("package linux: unsupported architecture %s", runtime.GOARCH)
	}
	if err := requireTools(
		tool{"curl", "curl"},
		tool{"ldd", "libc (glibc)"},
		tool{"file", "file (linuxdeploy needs it)"},
		tool{"readelf", "binutils"},
	); err != nil {
		return err
	}
	if err := requireWebDist(p.root); err != nil {
		return err
	}
	work, err := p.fresh("linux")
	if err != nil {
		return err
	}
	s := sh{dir: p.root}

	// Into layer/dist, which the binary embeds and installs Wayland-native.
	if err := s.run(ctx, "bash", "layer/build.sh"); err != nil {
		return err
	}
	bin := filepath.Join(work, binaryName)
	if err := s.with("CGO_ENABLED=1").run(ctx, "go", "build", "-tags", "gtk3,production", "-trimpath",
		"-ldflags", ldflags(p.version), "-o", bin, "./cmd/divvy"); err != nil {
		return err
	}
	// The generator names the icon in the AppDir after the file, so it must match Icon= in the
	// desktop entry.
	icon := filepath.Join(work, binaryName+".png")
	if err := copyFile(filepath.Join(p.root, "build/appicon.png"), icon, 0o644); err != nil {
		return err
	}
	desktop := filepath.Join(work, binaryName+".desktop")
	if err := p.render("divvy.desktop.tmpl", desktop); err != nil {
		return err
	}

	archive := p.out(p.artifact(fmt.Sprintf("linux-%s.tar.gz", arch)))
	if err := writeTarGz(archive, strings.TrimSuffix(filepath.Base(archive), ".tar.gz"), []archiveFile{
		{bin, binaryName, 0o755},
		{desktop, binaryName + ".desktop", 0o644},
		{icon, binaryName + ".png", 0o644},
		{filepath.Join(p.root, "LICENSE"), "LICENSE", 0o644},
	}); err != nil {
		return err
	}
	if err := p.done(archive); err != nil {
		return err
	}

	// Kept between runs so linuxdeploy and the AppImage runtime are downloaded once.
	build := p.out("appimage")
	if err := os.MkdirAll(build, 0o755); err != nil {
		return err
	}
	// The generator and appimagetool would download these themselves, but fail on the first error
	// GitHub returns.
	if err := fetch(ctx, s, filepath.Join(build, fmt.Sprintf("linuxdeploy-%s.AppImage", arch)),
		"https://github.com/linuxdeploy/linuxdeploy/releases/download/continuous/linuxdeploy-"+arch+".AppImage"); err != nil {
		return err
	}
	appImageRuntime := filepath.Join(build, "runtime-"+arch)
	if err := fetch(ctx, s, appImageRuntime,
		"https://github.com/AppImage/type2-runtime/releases/download/continuous/runtime-"+arch); err != nil {
		return err
	}
	// The generator copies the WebKitGTK helper processes into the AppDir and runs linuxdeploy
	// with its GTK plugin.
	if err := wails3(ctx, s.with("LDAI_RUNTIME_FILE="+appImageRuntime), p.root, "generate", "appimage", "-binary", bin, "-icon", icon, "-desktopfile", desktop,
		"-outputdir", work, "-builddir", build); err != nil {
		return err
	}
	made := filepath.Join(work, fmt.Sprintf("%s-%s.AppImage", binaryName, arch))
	final := p.out(p.artifact(fmt.Sprintf("linux-%s.AppImage", arch)))
	if err := os.Rename(made, final); err != nil {
		return err
	}
	return p.done(final)
}

// fetch downloads url to dst unless it is already there, retrying any error for about a minute.
func fetch(ctx context.Context, s sh, dst, url string) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	return s.run(ctx, "curl", "-fsSL", "--retry", "6", "--retry-all-errors", "--remove-on-error", "-o", dst, url)
}

type archiveFile struct {
	src, name string
	mode      int64
}

// writeTarGz writes files under dir/ in a gzipped tarball owned by root.
func writeTarGz(dst, dir string, files []archiveFile) (err error) {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: dir + "/", Mode: 0o755, ModTime: time.Now()}); err != nil {
		return err
	}
	for _, file := range files {
		if err := addFile(tw, dir+"/"+file.name, file.src, file.mode); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func addFile(tw *tar.Writer, name, src string, mode int64) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{
		Typeflag: tar.TypeReg, Name: name, Mode: mode, Size: st.Size(), ModTime: st.ModTime(),
	}); err != nil {
		return err
	}
	_, err = io.Copy(tw, in)
	return err
}
