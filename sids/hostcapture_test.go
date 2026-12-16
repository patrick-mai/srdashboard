package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The suite the isolated host runs is tools/hostsuite/dist/hostsuite.exe.
// This test only checks that the shipped runtime still exits green.
func TestHostSuiteRuntime(t *testing.T) {
	exe := filepath.Join("tools", "hostsuite", "dist", "hostsuite.exe")
	script := filepath.Join("tools", "hostsuite", "build.ps1")
	if _, err := os.Stat(exe); err != nil {
		if _, err := os.Stat(script); err != nil {
			t.Skip("hostsuite stays on the machine that has the captures")
		}
		cmd := exec.Command("powershell", "-NoProfile", "-File", script)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("build runtime: %v", err)
		}
	}
	out, err := exec.Command(exe).CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatalf("hostsuite: %v", err)
	}
}
