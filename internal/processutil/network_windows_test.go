//go:build windows

package processutil

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type networkChildState struct {
	SID                 string
	LogonID             windows.LUID
	Input               string
	SecretInEnvironment bool
}

func networkLogonState() networkChildState {
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		panic("token user unavailable")
	}
	// TOKEN_STATISTICS begins with TokenId followed by AuthenticationId.
	var statistics struct {
		TokenID          windows.LUID
		AuthenticationID windows.LUID
		Rest             [64]byte
	}
	var size uint32
	if windows.GetTokenInformation(token, windows.TokenStatistics, (*byte)(unsafe.Pointer(&statistics)), uint32(unsafe.Sizeof(statistics)), &size) != nil {
		panic("token statistics unavailable")
	}
	return networkChildState{SID: user.User.Sid.String(), LogonID: statistics.AuthenticationID}
}

func TestNetworkCommandChild(t *testing.T) {
	if os.Getenv("INFRAHEALTH_NETWORK_TEST_CHILD") != "1" {
		return
	}
	if os.Getenv("INFRAHEALTH_NETWORK_TEST_SLEEP") == "1" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	state := networkLogonState()
	input, _ := io.ReadAll(os.Stdin)
	state.Input = string(input)
	state.SecretInEnvironment = strings.Contains(strings.Join(os.Environ(), "\n"), "synthetic-network-password")
	json.NewEncoder(os.Stdout).Encode(state)
	os.Exit(0)
}

func TestNetworkCommandUsesIsolatedLogonAndPrivatePipes(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	creds, err := NewNetworkCredentials(`EXAMPLE\synthetic-user`, "synthetic-network-password", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var stdout, stderr bytes.Buffer
	code, err := RunNetworkCommand(ctx, creds, exe, []string{"-test.run=^TestNetworkCommandChild$"}, append(os.Environ(), "INFRAHEALTH_NETWORK_TEST_CHILD=1"), strings.NewReader("pipe-marker-สวัสดี"), &stdout, &stderr)
	if err != nil || code != 0 {
		t.Fatalf("network child failed: code=%d err=%v stderr=%s", code, err, stderr.String())
	}
	var child networkChildState
	if json.Unmarshal(stdout.Bytes(), &child) != nil {
		t.Fatalf("child output is not JSON: %q", stdout.String())
	}
	parent := networkLogonState()
	if child.SID != parent.SID || child.LogonID == parent.LogonID || child.Input != "pipe-marker-สวัสดี" || child.SecretInEnvironment {
		t.Fatalf("isolated network logon contract failed: %+v", child)
	}
}

func TestNetworkCommandCancellationReapsChild(t *testing.T) {
	exe, _ := os.Executable()
	creds, _ := NewNetworkCredentials(`EXAMPLE\synthetic-user`, "synthetic-network-password", "")
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := RunNetworkCommand(ctx, creds, exe, []string{"-test.run=^TestNetworkCommandChild$"}, append(os.Environ(), "INFRAHEALTH_NETWORK_TEST_CHILD=1", "INFRAHEALTH_NETWORK_TEST_SLEEP=1"), nil, io.Discard, io.Discard)
	if err != context.DeadlineExceeded || time.Since(started) > 10*time.Second {
		t.Fatalf("network cancellation did not stop promptly: %v", err)
	}
}
