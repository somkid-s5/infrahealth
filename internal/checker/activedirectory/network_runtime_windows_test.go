//go:build windows

package activedirectory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/processutil"
)

func TestNativeADToolIgnoresWorkingDirectoryAndPATH(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "powershell.exe"), []byte("untrusted-native-tool"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory)
	path, err := nativeExecutable("powershell.exe")
	if err != nil || !filepath.IsAbs(path) || strings.EqualFold(filepath.Dir(path), directory) {
		t.Fatal("Native AD tool came from an untrusted search path")
	}
	if _, err := nativeExecutable("cmd.exe"); err == nil {
		t.Fatal("Unrelated native tools must not be allowed")
	}
}

func TestNetworkPowerShellRunsFixedMultilineScriptOverStdin(t *testing.T) {
	credentials, err := processutil.NewNetworkCredentials(`EXAMPLE\synthetic-user`, "synthetic-network-password", "")
	if err != nil {
		t.Fatal(err)
	}
	commands := NewNativeCommandRunner()
	commands.NetworkCredentials = &credentials
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	process, err := commands.Run(ctx, CommandSpec{Executable: "powershell.exe", Args: []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", `$ErrorActionPreference = 'Stop'
$record = [ordered]@{
  total = 42
  marker = $env:ADHC_TEST_MARKER
}
$record | ConvertTo-Json -Compress
`}, Environment: map[string]string{"ADHC_TEST_MARKER": "pipe-json-marker"}})
	if err != nil || process.ExitCode != 0 || !strings.Contains(process.Stdout, `"total":42`) || !strings.Contains(process.Stdout, `"marker":"pipe-json-marker"`) {
		t.Fatalf("network PowerShell stdin failed: err=%v stdout=%q stderr=%q", err, process.Stdout, process.Stderr)
	}
}

func TestNetworkPowerShellEnforcesOutputLimit(t *testing.T) {
	credentials, _ := processutil.NewNetworkCredentials(`EXAMPLE\synthetic-user`, "synthetic-network-password", "")
	commands := NewNativeCommandRunner()
	commands.NetworkCredentials = &credentials
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	process, err := commands.Run(ctx, CommandSpec{Executable: "powershell.exe", Args: []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", `Write-Output ('X' * 4096)`}, MaxOutputBytes: 128})
	if err != ErrOutputLimit || !process.Truncated || len(process.Stdout) > 128 {
		t.Fatalf("output limit was not enforced: error=%v truncated=%v bytes=%d", err, process.Truncated, len(process.Stdout))
	}
}

func TestNetworkPowerShellStopsAfterTerminatingFailure(t *testing.T) {
	credentials, _ := processutil.NewNetworkCredentials(`EXAMPLE\synthetic-user`, "synthetic-network-password", "")
	commands := NewNativeCommandRunner()
	commands.NetworkCredentials = &credentials
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	process, err := commands.Run(ctx, CommandSpec{Executable: "powershell.exe", Args: []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference = 'Stop'\nthrow 'synthetic-collection-failure'\nWrite-Output 'must-not-return-evidence'"}})
	if err == nil || process.ExitCode == 0 || strings.Contains(process.Stdout, "must-not-return-evidence") {
		t.Fatalf("failed script continued collecting evidence: exit=%d err=%v stdout=%q", process.ExitCode, err, process.Stdout)
	}
}
