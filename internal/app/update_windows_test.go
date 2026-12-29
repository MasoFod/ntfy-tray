//go:build windows

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSwapExecutableFilesSuccess(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "ntfy-tray.exe")
	sourceDir := filepath.Join(dir, ".ntfy-tray-update")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(sourceDir, "ntfy-tray.exe")
	if err := os.WriteFile(target, []byte("OLD-VERSION"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("NEW-VERSION"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := swapExecutableFiles(target, source, 3, time.Millisecond); err != nil {
		t.Fatalf("swap failed: %v", err)
	}
	gotTarget, _ := os.ReadFile(target)
	gotBackup, _ := os.ReadFile(target + ".old")
	if string(gotTarget) != "NEW-VERSION" {
		t.Fatalf("target content = %q, want NEW-VERSION", gotTarget)
	}
	if string(gotBackup) != "OLD-VERSION" {
		t.Fatalf("backup content = %q, want OLD-VERSION", gotBackup)
	}
}

func TestSwapExecutableFilesRollbackOnMissingSource(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "ntfy-tray.exe")
	missingSource := filepath.Join(dir, "does-not-exist.exe")
	if err := os.WriteFile(target, []byte("KEEP-OLD"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := swapExecutableFiles(target, missingSource, 2, time.Millisecond)
	if err == nil {
		t.Fatal("expected swap error when source is missing")
	}
	gotTarget, readErr := os.ReadFile(target)
	if readErr != nil || string(gotTarget) != "KEEP-OLD" {
		t.Fatalf("rollback did not restore old target: content=%q err=%v", gotTarget, readErr)
	}
}
