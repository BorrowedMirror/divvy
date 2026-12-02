//go:build !testhook

package main

import (
	"context"

	"github.com/BorrowedMirror/divvy/internal/app"
	"github.com/BorrowedMirror/divvy/internal/shell"
)

func startTestHook(context.Context, *shell.Shell, *app.Flow) {}
