//go:build !headless
// +build !headless

package main

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func runtimeEventsEmit(ctx context.Context, eventName string, optionalData ...interface{}) {
	runtime.EventsEmit(ctx, eventName, optionalData...)
}

// Type aliases for wails runtime types
type SaveDialogOptions = runtime.SaveDialogOptions
type FileFilter = runtime.FileFilter

func runtimeSaveFileDialog(ctx context.Context, opts SaveDialogOptions) (string, error) {
	return runtime.SaveFileDialog(ctx, opts)
}
