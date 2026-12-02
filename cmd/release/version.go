package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	modulePath = "github.com/BorrowedMirror/divvy"
	// Linked in with -ldflags -X, for diagnostics, the updater and the trade User-Agent.
	appVersionVar = modulePath + "/internal/app.Version"
	// One line, MAJOR.MINOR.PATCH[-PRE].
	versionFile = "VERSION"
	// Overrides versionFile for a package build (the release workflow sets it; the Task runner
	// inside wails3 drops arguments after --, so tasks can't pass -version).
	versionEnv = "DIVVY_RELEASE_VERSION"
)

// The updater's public key, from the release workflow. Builds without it have the updater off.
const (
	updaterKeyVar = modulePath + "/internal/shell.UpdaterPublicKey"
	updaterKeyEnv = "DIVVY_UPDATER_PUBKEY"
)

func appVersion(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, versionFile))
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(b))
	if v == "" {
		return "", fmt.Errorf("%s is empty", versionFile)
	}
	return v, validateVersion(v)
}

func validateVersion(v string) error {
	core, pre, hasPre := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return fmt.Errorf("version %q must be MAJOR.MINOR.PATCH[-PRE]", v)
	}
	for _, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return fmt.Errorf("version %q: %q is not a number", v, p)
		}
		if len(p) > 1 && p[0] == '0' {
			return fmt.Errorf("version %q: leading zero in %q", v, p)
		}
	}
	if hasPre {
		for id := range strings.SplitSeq(pre, ".") {
			if id == "" || strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-") != "" {
				return fmt.Errorf("version %q: bad pre-release identifier %q", v, id)
			}
		}
	}
	return nil
}

func numericVersion(v string) string {
	// The form Windows version resources and NSIS need.
	core, _, _ := strings.Cut(v, "-")
	return core + ".0"
}

func ldflags(version string, extra ...string) string {
	flags := []string{"-s", "-w", "-X", appVersionVar + "=" + version}
	if key := strings.TrimSpace(os.Getenv(updaterKeyEnv)); key != "" {
		flags = append(flags, "-X", updaterKeyVar+"="+key)
	}
	return strings.Join(append(flags, extra...), " ")
}
