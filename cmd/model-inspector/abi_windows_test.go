//go:build windows && cgo

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A separate C process exercises the DLL through the public ABI. It never
// loads a server or touches a running CLIProxyAPI installation.
func TestNativeABI(t *testing.T) {
	dir := t.TempDir()
	dll := filepath.Join(dir, "inspector.dll")
	exe := filepath.Join(dir, "abi-test.exe")
	build := exec.Command("go", "build", "-buildmode=c-shared", "-o", dll, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=1")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build DLL: %v\n%s", err, out)
	}
	compile := exec.Command("gcc", "-std=c11", "-Wall", "-Wextra", "-o", exe, filepath.Join("testdata", "abi_windows.c"))
	if out, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("build ABI harness: %v\n%s", err, out)
	}
	if out, err := exec.Command(exe, dll).CombinedOutput(); err != nil {
		t.Fatalf("ABI harness: %v\n%s", err, out)
	}
}
