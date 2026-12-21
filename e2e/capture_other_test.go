//go:build e2e && !windows

package e2e

import "errors"

func captureWindows(string) error { return errors.New("needs Windows") }
