//go:build headless
// +build headless

package main

import "context"

func runtimeEventsEmit(ctx context.Context, eventName string, optionalData ...interface{}) {
	// No-op in headless mode
}

// FileFilter mirrors wails runtime.FileFilter for headless builds
type FileFilter struct {
	DisplayName string
	Pattern     string
}

// SaveDialogOptions mirrors wails runtime.SaveDialogOptions for headless builds
type SaveDialogOptions struct {
	DefaultDirectory           string
	DefaultFilename            string
	Title                      string
	Filters                    []FileFilter
	ShowHiddenFiles            bool
	CanCreateDirectories       bool
	TreatPackagesAsDirectories bool
}

func runtimeSaveFileDialog(ctx context.Context, opts SaveDialogOptions) (string, error) {
	// Not supported in headless mode - return empty to indicate cancelled
	return "", nil
}
