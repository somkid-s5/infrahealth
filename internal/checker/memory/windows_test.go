package memory

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestWindowsCollectorUsesEffectiveCIMTimeout(t *testing.T) {
	for _, action := range []WindowsAction{WindowsActionCollect, WindowsActionTest} {
		for _, protocol := range []WindowsProtocol{WindowsProtocolDCOM, WindowsProtocolWSMan} {
			for _, parentLimit := range []time.Duration{0, 5 * time.Second} {
				runner := &fakeCommandRunner{results: []ProcessResult{{Stdout: `{"total":1048576,"free":524288}`}}}
				collector := NewWindowsCollector(runner)
				ctx := context.Background()
				cancel := func() {}
				want := "100"
				if parentLimit > 0 {
					ctx, cancel = context.WithTimeout(ctx, parentLimit)
					want = "5"
				}
				request := RunRequest{Target: Target{ID: "w", Name: "w", Host: "192.0.2.10", OS: "windows", TimeoutSeconds: 30, WindowsProtocol: protocol}, Timeout: 100 * time.Second}
				if action == WindowsActionCollect {
					collector.Run(ctx, request)
				} else {
					collector.TestConnection(ctx, request)
				}
				cancel()
				if len(runner.calls) != 1 {
					t.Fatalf("action %s: got %d calls", action, len(runner.calls))
				}
				spec := runner.calls[0]
				if got := spec.Env["MEMCHECK_TIMEOUT_SECONDS"]; got != want {
					t.Errorf("%s/%s/parent=%s: CIM timeout = %q, want %s", action, protocol, parentLimit, got, want)
				}
				for _, line := range strings.Split(spec.Script, "\n") {
					if strings.Contains(line, "= New-CimSession ") && !strings.Contains(line, "-OperationTimeoutSec $operationTimeoutSeconds") {
						t.Errorf("CIM session still has a fixed timeout: %s", line)
					}
				}
			}
		}
	}
}

func TestWindowsProtocolSelectionIsDeterministic(t *testing.T) {
	for _, tt := range []struct {
		host       string
		configured WindowsProtocol
		want       WindowsProtocol
	}{
		{"192.0.2.10", WindowsProtocolAuto, WindowsProtocolDCOM},
		{"server.example.test", WindowsProtocolAuto, WindowsProtocolWSMan},
		{"server.example.test", WindowsProtocolDCOM, WindowsProtocolDCOM},
		{"server.example.test", WindowsProtocolWSMan, WindowsProtocolWSMan},
	} {
		got, err := SelectWindowsProtocol(tt.host, tt.configured)
		if err != nil {
			t.Fatalf("SelectWindowsProtocol(%q, %q): %v", tt.host, tt.configured, err)
		}
		if got != tt.want {
			t.Errorf("SelectWindowsProtocol(%q, %q) = %q, want %q", tt.host, tt.configured, got, tt.want)
		}
	}
}

func TestBuildWindowsCommandUsesOnlyAllowlistedScriptAndNoSecretArgs(t *testing.T) {
	spec, err := BuildWindowsCommand(Target{
		Host:            "192.0.2.10",
		OS:              "windows",
		WindowsProtocol: WindowsProtocolDCOM,
	}, Credential{Username: "operator", Password: "secret-marker"}, WindowsActionCollect)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(spec.Script, "Get-CimInstance Win32_OperatingSystem") {
		t.Fatal("PowerShell script does not contain the fixed CIM memory query")
	}
	if !strings.Contains(spec.Script, "[System.Security.SecureString]::new()") || strings.Contains(spec.Script, "ConvertTo-SecureString") {
		t.Fatal("PowerShell script should construct SecureString without auto-loading optional modules")
	}
	for _, forbidden := range []string{
		"Restart-Computer", "Stop-Computer", "Start-Service", "Stop-Service",
		"Restart-Service", "Set-Service", "Set-CimInstance", "Invoke-CimMethod",
		"Set-ItemProperty", "Remove-Item", "New-Item",
	} {
		if strings.Contains(spec.Script, forbidden) {
			t.Fatalf("PowerShell script contains forbidden operation %q", forbidden)
		}
	}
	if strings.Contains(strings.Join(spec.Args, " "), "secret-marker") {
		t.Fatal("secret appeared in PowerShell argument list")
	}
	if spec.Env["MEMCHECK_PROTOCOL"] != "dcom" {
		t.Fatalf("protocol env = %q, want dcom", spec.Env["MEMCHECK_PROTOCOL"])
	}
	if strings.Contains(strings.ToLower(spec.Env["PSModulePath"]), "codex-runtimes") {
		t.Fatal("Windows PowerShell inherited incompatible PowerShell 7 module locations")
	}
}

func TestParseWindowsMemoryOutputPreservesLegacyUnits(t *testing.T) {
	result, err := ParseWindowsMemoryOutput(`{"total":1048576,"free":102400,"available_bytes":161061273,"free_bytes":104857600,"hostname":"WIN-01","os_caption":"Windows Server 2022"}`, Target{ID: "w", Name: "WIN-01", Host: "192.0.2.10", OS: "windows"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Measurements.TotalBytes != 1073741824 {
		t.Fatalf("total bytes = %d, want 1073741824", result.Measurements.TotalBytes)
	}
	if result.Measurements.AvailableBytes != 161061273 {
		t.Fatalf("available bytes = %d, want 161061273", result.Measurements.AvailableBytes)
	}
	if result.Status != StatusWarning {
		t.Fatalf("status = %q, want WARNING", result.Status)
	}
}
