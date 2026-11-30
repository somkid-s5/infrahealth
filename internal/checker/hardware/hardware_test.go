package hardware

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", "hardware", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return data
}

func validTarget(platform Platform, protocol Protocol) TargetConfig {
	return TargetConfig{
		ID: "target-1", Name: "sanitized-target", Address: "https://management.invalid",
		Platform: platform, Protocol: protocol, Timeout: time.Second,
		MaxPages: 2, MaxResponseSize: 64 * 1024, MaxItems: 32, Enabled: true,
	}
}

func response(body []byte) HTTPResponse { return HTTPResponse{StatusCode: 200, Body: body} }

func TestWorstStatusUsesKnownDegradationBeforeUnknownAndOK(t *testing.T) {
	tests := []struct {
		name  string
		input []HealthStatus
		want  HealthStatus
	}{
		{"all ok", []HealthStatus{StatusOK, StatusOK}, StatusOK},
		{"optional unknown and healthy", []HealthStatus{StatusOK, StatusUnknown}, StatusUnknown},
		{"warning beats unknown", []HealthStatus{StatusUnknown, StatusWarning}, StatusWarning},
		{"critical wins", []HealthStatus{StatusWarning, StatusCritical}, StatusCritical},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := WorstStatus(test.input...); got != test.want {
				t.Fatalf("WorstStatus() = %s, want %s", got, test.want)
			}
		})
	}
}

func TestHTTPPolicyRequiresExplicitPerTargetException(t *testing.T) {
	if err := (HTTPPolicy{}).ValidateURL("http://management.invalid"); !errors.Is(err, ErrInsecureHTTPNotAllowed) {
		t.Fatalf("expected HTTP policy rejection, got %v", err)
	}
	if err := (HTTPPolicy{AllowInsecureHTTP: true}).ValidateURL("http://management.invalid"); !errors.Is(err, ErrInsecureTransportWarning) {
		t.Fatalf("expected visible warning requirement, got %v", err)
	}
	policy := HTTPPolicy{AllowInsecureHTTP: true, Warning: "Legacy management endpoint approved for this Target"}
	if err := policy.ValidateURL("http://management.invalid"); err != nil {
		t.Fatalf("explicit HTTP policy rejected: %v", err)
	}
	if err := (HTTPPolicy{AllowInsecureTLS: true, Warning: "Legacy certificate approved for this Target"}).ValidateURL("https://management.invalid"); err != nil {
		t.Fatalf("explicit relaxed TLS policy rejected: %v", err)
	}
}

func TestVerifyFingerprintImplementsTOFU(t *testing.T) {
	if _, err := VerifyFingerprint("", "sha256:abc", false); !errors.Is(err, ErrFingerprintConfirmation) {
		t.Fatalf("expected first-use confirmation, got %v", err)
	}
	if decision, err := VerifyFingerprint("", "sha256:abc", true); err != nil || decision != FingerprintNeedsConfirm {
		t.Fatalf("confirmed first use = %s, %v", decision, err)
	}
	if decision, err := VerifyFingerprint("sha256:abc", "AA:BB", true); err == nil || decision != "" {
		t.Fatalf("expected pinned mismatch, got %s, %v", decision, err)
	}
	if decision, err := VerifyFingerprint("sha256:aabb", "AA:BB", false); err != nil || decision != FingerprintPinned {
		t.Fatalf("expected normalized pinned match, got %s, %v", decision, err)
	}
}

func TestRedfishParsesHealthyAndDegradedFixtures(t *testing.T) {
	healthy, err := ParseRedfish(readFixture(t, "redfish_healthy.json"))
	if err != nil {
		t.Fatalf("healthy Redfish parse: %v", err)
	}
	if healthy.Status != StatusOK || healthy.Vendor != "HPE" || healthy.Model != "ProLiant DL380 Gen10" {
		t.Fatalf("healthy Redfish result = %#v", healthy)
	}
	if len(healthy.Components) < 5 || len(healthy.Firmware) == 0 {
		t.Fatalf("healthy Redfish lost component/firmware evidence: %#v", healthy)
	}
	degraded, err := ParseRedfish(readFixture(t, "redfish_degraded.json"))
	if err != nil {
		t.Fatalf("degraded Redfish parse: %v", err)
	}
	if degraded.Status != StatusCritical {
		t.Fatalf("degraded Redfish status = %s, want CRITICAL", degraded.Status)
	}
}

func TestRedfishRetainsAssetTagAsAssetID(t *testing.T) {
	result, err := ParseRedfish([]byte(`{"Name":"Server","AssetTag":"SRV-RACK-01","Status":{"Health":"OK"}}`))
	if err != nil {
		t.Fatalf("Redfish parse: %v", err)
	}
	if got := result.Inventory["asset_id"]; got != "SRV-RACK-01" {
		t.Fatalf("asset_id = %q, want SRV-RACK-01", got)
	}
}

func TestRedfishUnknownHealthPreventsHealthyOverall(t *testing.T) {
	body := []byte(`{"RedfishVersion":"1.15","Name":"Server","Status":{"Health":"OK"},"Sensors":[{"Name":"Optional sensor","Status":{}},{"Name":"Fan 1","Status":{"Health":"OK"}}]}`)
	port := &fakeRedfishPort{responses: map[RedfishEndpoint][]HTTPResponse{
		RedfishServiceRootEndpoint: {response(body)},
	}}
	target := validTarget(PlatformRedfish, ProtocolRedfish)
	result := NewRedfishAdapter(target, port).Check(context.Background())
	if result.Status != StatusUnknown {
		t.Fatalf("Redfish status = %s, want UNKNOWN when required health is missing", result.Status)
	}
	if !result.Partial || !strings.Contains(result.Summary, "partial") {
		t.Fatalf("Redfish result should retain a visible partial-coverage marker: %#v", result)
	}
	unknownComponentFound := false
	for _, component := range result.Components {
		if component.Name == "Optional sensor" && component.Status == StatusUnknown {
			unknownComponentFound = true
			break
		}
	}
	if !unknownComponentFound {
		t.Fatalf("Redfish discarded the unknown component evidence: %#v", result.Components)
	}
}

type fakeRedfishPort struct {
	responses map[RedfishEndpoint][]HTTPResponse
	calls     []RedfishEndpoint
	err       error
}

func (f *fakeRedfishPort) GetRedfish(_ context.Context, endpoint RedfishEndpoint, page int) (HTTPResponse, error) {
	f.calls = append(f.calls, endpoint)
	if f.err != nil {
		return HTTPResponse{}, f.err
	}
	items := f.responses[endpoint]
	if len(items) == 0 {
		return HTTPResponse{StatusCode: 404}, nil
	}
	index := page - 1
	if index >= len(items) {
		return HTTPResponse{StatusCode: 404}, nil
	}
	return items[index], nil
}

func TestRedfishAuthAndTimeoutNormalizeToUnknown(t *testing.T) {
	target := validTarget(PlatformRedfish, ProtocolRedfish)
	auth := NewRedfishAdapter(target, &fakeRedfishPort{err: ErrAuthentication}).Check(context.Background())
	if auth.Status != StatusUnknown || auth.Failure == nil || auth.Failure.Kind != FailureAuthentication {
		t.Fatalf("authentication semantics = %#v", auth)
	}
	timeout := NewRedfishAdapter(target, &fakeRedfishPort{err: context.DeadlineExceeded}).Check(context.Background())
	if timeout.Status != StatusUnknown || timeout.Failure == nil || timeout.Failure.Kind != FailureTimeout || !timeout.Failure.Retryable {
		t.Fatalf("timeout semantics = %#v", timeout)
	}
}

func TestRedfishAdapterUsesReviewedReadEndpointsAndReportsOptionalMissing(t *testing.T) {
	body := readFixture(t, "redfish_partial.json")
	port := &fakeRedfishPort{responses: map[RedfishEndpoint][]HTTPResponse{
		RedfishServiceRootEndpoint: {response(body)},
		RedfishSystemsEndpoint:     {response(body)},
		RedfishSystemEndpoint:      {response(body)},
	}}
	target := validTarget(PlatformHPEiLO, ProtocolRedfish)
	adapter := NewRedfishAdapter(target, port)
	result := adapter.Check(context.Background())
	if result.Failure != nil || !result.Partial || len(result.Missing) == 0 {
		t.Fatalf("partial Redfish result = %#v", result)
	}
	for _, call := range port.calls {
		if call.ReviewedPath() == "" {
			t.Fatalf("adapter called unreviewed Redfish endpoint %q", call)
		}
	}
	connection := adapter.TestConnection(context.Background())
	if connection.Status != StatusOK || !connection.Authenticated {
		t.Fatalf("Redfish TestConnection = %#v", connection)
	}
}

func TestBoundedRedfishPaginationIsDeterministic(t *testing.T) {
	page := []byte(`{"RedfishVersion":"1.15","Name":"Server","Status":{"Health":"OK"},"_links":{"next":{"href":"/not-used-by-adapter"}}}`)
	port := &fakeRedfishPort{responses: map[RedfishEndpoint][]HTTPResponse{RedfishServiceRootEndpoint: {response(page), response(page)}}}
	target := validTarget(PlatformRedfish, ProtocolRedfish)
	target.MaxPages = 1
	result := NewRedfishAdapter(target, port).Check(context.Background())
	if !result.Partial || result.Collection.PageCount != 1 {
		t.Fatalf("bounded pagination result = %#v", result)
	}
	if !strings.Contains(result.Summary, "partial") && len(result.Findings) == 0 {
		t.Fatalf("bounded pagination has no diagnostic: %#v", result)
	}
}

type fakeONTAPPort struct {
	body  []byte
	calls []ONTAPEndpoint
}

func (f *fakeONTAPPort) GetONTAP(_ context.Context, endpoint ONTAPEndpoint, _ int) (HTTPResponse, error) {
	f.calls = append(f.calls, endpoint)
	return response(f.body), nil
}

func TestONTAPAndLenovoNormalizeSharedShape(t *testing.T) {
	ontap, err := ParseONTAP(readFixture(t, "ontap_degraded.json"))
	if err != nil || ontap.Status != StatusCritical || ontap.Vendor != "NetApp" {
		t.Fatalf("ONTAP result = %#v, err=%v", ontap, err)
	}
	if len(ontap.Components) == 0 {
		t.Fatal("ONTAP result has no components")
	}
	lenovoDE, err := ParseLenovoDE(readFixture(t, "lenovo_de.json"))
	if err != nil || lenovoDE.Status != StatusOK || lenovoDE.Platform != "Lenovo DE" {
		t.Fatalf("Lenovo DE result = %#v, err=%v", lenovoDE, err)
	}
	thinkSystem, err := ParseThinkSystem(readFixture(t, "lenovo_thinksystem.json"))
	if err != nil || thinkSystem.Status != StatusWarning || thinkSystem.Platform != "ThinkSystem" {
		t.Fatalf("ThinkSystem result = %#v, err=%v", thinkSystem, err)
	}
	port := &fakeONTAPPort{body: readFixture(t, "ontap_healthy.json")}
	target := validTarget(PlatformONTAP, ProtocolREST)
	result := NewONTAPAdapter(target, port).Check(context.Background())
	if result.Status != StatusOK || result.Collection.EndpointCount != 5 {
		t.Fatalf("ONTAP adapter result = %#v", result)
	}
}

func TestLegacyLenovoDEArrayPayloadProducesArrayHealth(t *testing.T) {
	payload := []byte(`[{"name":"array-1","status":"optimal","controllers":[{"name":"controller-a","status":"optimal"}]}]`)
	result, err := ParseLenovoDE(payload)
	if err != nil {
		t.Fatalf("parse legacy Lenovo DE response: %v", err)
	}
	if result.Status != StatusOK || len(result.Components) == 0 {
		t.Fatalf("legacy Lenovo DE health = %#v, want usable OK array health", result)
	}
}

type fakeLenovoPort struct{ body []byte }

func (f *fakeLenovoPort) GetLenovo(_ context.Context, _ LenovoEndpoint, _ int) (HTTPResponse, error) {
	return response(f.body), nil
}

func TestLenovoAdapterSupportsDEAndThinkSystemPlatformHints(t *testing.T) {
	for _, test := range []struct {
		platform Platform
		fixture  string
		want     string
	}{
		{PlatformLenovoDE, "lenovo_de.json", "Lenovo DE"},
		{PlatformLenovoThinkSystem, "lenovo_thinksystem.json", "ThinkSystem"},
	} {
		t.Run(string(test.platform), func(t *testing.T) {
			target := validTarget(test.platform, ProtocolREST)
			result := NewLenovoAdapter(target, &fakeLenovoPort{body: readFixture(t, test.fixture)}).Check(context.Background())
			if result.Platform != test.want || result.Vendor != "Lenovo" {
				t.Fatalf("result identity = %s/%s", result.Vendor, result.Platform)
			}
		})
	}
}

func TestUnsupportedVendorVersionIsNotReportedHealthy(t *testing.T) {
	result, err := ParseLenovo(readFixture(t, "lenovo_unsupported.json"))
	if err != nil {
		t.Fatalf("unsupported Lenovo fixture parse: %v", err)
	}
	if result.Status != StatusUnknown || len(result.Unsupported) == 0 || result.Failure != nil {
		t.Fatalf("unsupported Lenovo result = %#v", result)
	}
}

type fakePrimeraPort struct{ body []byte }

func (f *fakePrimeraPort) GetPrimera(_ context.Context, _ PrimeraEndpoint, _ int) (HTTPResponse, error) {
	return response(f.body), nil
}

type fakePrimeraSession struct {
	request PrimeraAuthRequest
	result  PrimeraSession
}

func (f *fakePrimeraSession) CreatePrimeraSession(_ context.Context, request PrimeraAuthRequest) (PrimeraSession, error) {
	f.request = request
	return f.result, nil
}

func TestPrimeraUsesOnlyEndpointSpecificAuthenticationAndRedactsSecrets(t *testing.T) {
	session := &fakePrimeraSession{result: PrimeraSession{Authenticated: true}}
	target := validTarget(PlatformPrimera, ProtocolREST)
	adapter := NewPrimeraAdapter(target, &fakePrimeraPort{body: readFixture(t, "primera_healthy.json")}, session)
	adapter.StaticAuth = &Credential{Username: "sanitized-user", Password: "fixture-secret-must-not-escape"}
	result := adapter.Check(context.Background())
	if result.Status != StatusOK || session.request.Endpoint != PrimeraCredentialsAuthEndpoint || session.request.Endpoint.ReviewedPath() != "/api/v1/credentials" {
		t.Fatalf("Primera result/auth endpoint = %#v/%#v", result, session.request)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), "fixture-secret-must-not-escape") || strings.Contains(string(encoded), "sanitized-user") {
		t.Fatalf("credentials leaked into result: %s", encoded)
	}
	failedSession := &fakePrimeraSession{result: PrimeraSession{Authenticated: false}}
	failed := NewPrimeraAdapter(target, &fakePrimeraPort{body: readFixture(t, "primera_healthy.json")}, failedSession).Check(context.Background())
	if failed.Status != StatusUnknown || failed.Failure == nil || failed.Failure.Kind != FailureAuthentication {
		t.Fatalf("failed Primera auth = %#v", failed)
	}
}

type fakeILOMPort struct{ body []byte }

type slowILOMPort struct {
	body  []byte
	calls int
}

func (p *slowILOMPort) GetILOM(ctx context.Context, _ ILOMEndpoint, _ int) (HTTPResponse, error) {
	p.calls++
	select {
	case <-time.After(20 * time.Millisecond):
		return response(p.body), nil
	case <-ctx.Done():
		return HTTPResponse{}, ctx.Err()
	}
}

func TestILOMPerRequestTimeoutDoesNotCutShortCompleteSequence(t *testing.T) {
	target := validTarget(PlatformOracleILOM, ProtocolREST)
	target.Timeout = 100 * time.Millisecond
	target.MaxItems = DefaultMaxItems
	p := &slowILOMPort{body: readFixture(t, "ilom_healthy.json")}
	r := NewOracleILOMAdapter(target, p).Check(context.Background())
	if r.Status != StatusOK || r.Partial || p.calls != 8 {
		t.Fatalf("multiple successful reads cut short: status=%s partial=%v calls=%d findings=%v", r.Status, r.Partial, p.calls, r.Findings)
	}
}

func (f *fakeILOMPort) GetILOM(_ context.Context, _ ILOMEndpoint, _ int) (HTTPResponse, error) {
	return response(f.body), nil
}

func TestILOMParsesReadOnlyHealthShape(t *testing.T) {
	parsed, err := ParseOracleILOM(readFixture(t, "ilom_healthy.json"))
	if err != nil || parsed.Status != StatusOK || parsed.Vendor != "Oracle" || parsed.Platform != "ILOM" {
		t.Fatalf("ILOM parse = %#v, err=%v", parsed, err)
	}
	target := validTarget(PlatformOracleILOM, ProtocolREST)
	target.MaxItems = DefaultMaxItems // This fixture embeds the whole inventory in each response.
	result := NewOracleILOMAdapter(target, &fakeILOMPort{body: readFixture(t, "ilom_healthy.json")}).Check(context.Background())
	if result.Status != StatusOK || result.Collection.EndpointCount != 8 {
		t.Fatalf("ILOM adapter = %#v", result)
	}
}

func TestLegacyILOMScalarHealthIsRetainedWithoutNamedInventory(t *testing.T) {
	result, err := ParseOracleILOM([]byte(`{"health":"OK","health_details":"All components healthy"}`))
	if err != nil {
		t.Fatalf("parse legacy ILOM health: %v", err)
	}
	if result.Status != StatusOK || len(result.Components) == 0 {
		t.Fatalf("legacy ILOM health = %#v, want overall OK evidence", result)
	}
}

type scriptedILOMPort struct {
	responses map[ILOMEndpoint]HTTPResponse
	errors    map[ILOMEndpoint]error
	calls     []ILOMEndpoint
}

func (f *scriptedILOMPort) GetILOM(_ context.Context, endpoint ILOMEndpoint, _ int) (HTTPResponse, error) {
	f.calls = append(f.calls, endpoint)
	if err := f.errors[endpoint]; err != nil {
		return HTTPResponse{}, err
	}
	if response, ok := f.responses[endpoint]; ok {
		return response, nil
	}
	return HTTPResponse{StatusCode: 404}, nil
}

func TestILOMStorageTimeoutLeavesDetailsPartialWithVendorOverall(t *testing.T) {
	port := &scriptedILOMPort{
		responses: map[ILOMEndpoint]HTTPResponse{
			ILOMRootEndpoint:       response([]byte(`{"Targets":[]}`)),
			ILOMSystemEndpoint:     response([]byte(`{"health":"OK"}`)),
			ILOMProcessorsEndpoint: response([]byte(`{"health":"OK"}`)),
			ILOMMemoryEndpoint:     response([]byte(`{"health":"OK"}`)),
			ILOMPowerEndpoint:      response([]byte(`{"health":"OK"}`)),
			ILOMFansEndpoint:       response([]byte(`{"health":"OK"}`)),
		},
		errors: map[ILOMEndpoint]error{ILOMStorageEndpoint: ErrTimeout},
	}
	result := NewILOMAdapter(validTarget(PlatformOracleILOM, ProtocolREST), port).Check(context.Background())
	if result.Status != StatusOK || !result.Partial || result.DeviceHealth == nil {
		t.Fatalf("ILOM result = %#v, want reported OK with incomplete details", result)
	}
	for _, endpoint := range port.calls {
		if endpoint == ILOMFirmwareEndpoint {
			t.Fatalf("legacy ILOM read plan should not request optional slow endpoint %q", endpoint)
		}
	}
}

type scriptedPrimeraPort struct {
	responses map[PrimeraEndpoint]HTTPResponse
}

func (f *scriptedPrimeraPort) GetPrimera(_ context.Context, endpoint PrimeraEndpoint, _ int) (HTTPResponse, error) {
	if response, ok := f.responses[endpoint]; ok {
		return response, nil
	}
	return HTTPResponse{StatusCode: 404}, nil
}

func TestPrimeraMapsLegacyNodeDiskAndCPGHealth(t *testing.T) {
	port := &scriptedPrimeraPort{responses: map[PrimeraEndpoint]HTTPResponse{
		PrimeraSystemEndpoint:   response([]byte(`{"model":"Primera A670","totalNodes":2,"onlineNodes":[0,1],"clusterNodes":[0,1],"failedCapacityMiB":0}`)),
		PrimeraDisksEndpoint:    response([]byte(`{"members":[{"id":"disk-1","position":"0:0","state":1}]}`)),
		PrimeraCPGsEndpoint:     response([]byte(`{"members":[{"name":"CPG-1","state":1}]}`)),
		PrimeraHardwareEndpoint: response([]byte(`{"members":[],"total":0}`)),
		PrimeraPortsEndpoint:    response([]byte(`{"members":[],"total":0}`)),
		PrimeraVolumesEndpoint:  response([]byte(`{"members":[],"total":0}`)),
	}}
	session := &fakePrimeraSession{result: PrimeraSession{Authenticated: true}}
	adapter := NewPrimeraAdapter(validTarget(PlatformPrimera, ProtocolREST), port, session)
	adapter.StaticAuth = &Credential{Username: "reader", Password: "test-secret"}
	result := adapter.Check(context.Background())
	if result.Status != StatusOK || result.Partial {
		t.Fatalf("Primera result = %#v, want complete legacy healthy status", result)
	}
	for _, id := range []string{"node", "disk-1", "CPG-1", "storage", "overall"} {
		found := false
		for _, component := range result.Components {
			if component.ID == id && component.Status == StatusOK {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("Primera component %q missing or unhealthy: %#v", id, result.Components)
		}
	}
}

type fakeFabricREST struct{ body []byte }

func (f *fakeFabricREST) GetFabric(_ context.Context, _ FabricEndpoint, _ int) (HTTPResponse, error) {
	return response(f.body), nil
}

type fakeFabricSSH struct {
	fingerprint string
	output      string
	commands    []FabricSSHCommand
}

func (f *fakeFabricSSH) Fingerprint(context.Context) (string, error) { return f.fingerprint, nil }
func (f *fakeFabricSSH) RunFabricCommand(_ context.Context, command FabricSSHCommand) (string, error) {
	f.commands = append(f.commands, command)
	if command == CommandMapsHealth {
		return "Current Switch Policy Status: HEALTHY\n", nil
	}
	return f.output, nil
}

type memoryFingerprintStore struct {
	value string
	saves int
}

func (s *memoryFingerprintStore) LoadFingerprint(context.Context, string) (string, error) {
	return s.value, nil
}
func (s *memoryFingerprintStore) SaveFingerprint(_ context.Context, _ string, value string) error {
	s.value = value
	s.saves++
	return nil
}

func TestFabricRESTAndSSHAreExplicitAndSSHCommandsAreImmutable(t *testing.T) {
	restTarget := validTarget(PlatformFabricOS, ProtocolREST)
	rest := NewFabricOSAdapter(restTarget, &fakeFabricREST{body: readFixture(t, "fabric_rest.json")}, nil).Check(context.Background())
	if rest.Status != StatusOK || rest.Collection.Protocol != string(ProtocolREST) {
		t.Fatalf("Fabric REST result = %#v", rest)
	}
	sshPort := &fakeFabricSSH{fingerprint: "sha256:fixture-fingerprint", output: string(readFixture(t, "fabric_ssh.txt"))}
	sshTarget := validTarget(PlatformFabricOS, ProtocolSSH)
	sshTarget.Address = "switch.invalid:22"
	sshTarget.SSH.FirstUseConfirmed = true
	ssh := NewFabricOSAdapter(sshTarget, nil, sshPort)
	ssh.FingerprintStore = &memoryFingerprintStore{}
	result := ssh.Check(context.Background())
	wantCommands := []FabricSSHCommand{
		CommandMapsHealth, CommandSwitchShow, CommandChassisShow, CommandFanShow,
		CommandPowerShow, CommandTempShow, CommandFirmwareShow,
	}
	if result.Status != StatusOK || result.Collection.Protocol != string(ProtocolSSH) || len(sshPort.commands) != len(wantCommands) {
		t.Fatalf("Fabric SSH result = %#v, commands=%v", result, sshPort.commands)
	}
	for index, command := range wantCommands {
		if sshPort.commands[index] != command || command.CommandText() == "" {
			t.Fatalf("unexpected SSH command %q at %d, want %q", sshPort.commands[index], index, command)
		}
	}
	noFallback := NewFabricOSAdapter(sshTarget, nil, nil).Check(context.Background())
	if noFallback.Failure == nil || noFallback.Failure.Code != "fabric-ssh-port-missing" {
		t.Fatalf("SSH target silently fell back to REST: %#v", noFallback)
	}
}

func TestFabricSSHUnlicensedNoSyncPortIsNotHardwareFault(t *testing.T) {
	output := "Index Port Address Media Speed State Proto\n" +
		"8 8 010800 id N32 Online FC\n" +
		"9 9 010900 id N32 No_Sync FC (No Ports on Demand license) Disabled\n"

	result, err := ParseFabricOSSSH(output)
	if err != nil {
		t.Fatalf("ParseFabricOSSSH returned error: %v", err)
	}
	if result.Status != StatusOK {
		t.Fatalf("status = %s, want OK for a disconnected unlicensed port", result.Status)
	}
}

func TestFabricSSHAcceptsSuccessfulChassisAndFirmwareInventoryOutput(t *testing.T) {
	tests := []struct {
		name    string
		command FabricSSHCommand
		output  string
	}{
		{
			name:    "chassis inventory without health words",
			command: CommandChassisShow,
			output:  "Chassis Name: SW-01\nChassis Serial Num: ABC123\nChassis WWN: 10:00:00:00:00:00:00:01\n",
		},
		{
			name:    "firmware inventory without health words",
			command: CommandFirmwareShow,
			output:  "Firmware: Fabric OS v9.1.1a\nPrimary partition: active\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			document, err := parseFabricSSHDocument(test.output, test.command)
			if err != nil {
				t.Fatalf("successful %s output was rejected: %v", test.command, err)
			}
			if len(document.Components) == 0 && len(document.Firmware) == 0 && len(document.Inventory) == 0 {
				t.Fatalf("successful %s output produced no displayable evidence", test.command)
			}
		})
	}
}

func TestFabricFingerprintChangeBlocksBeforeCommands(t *testing.T) {
	sshPort := &fakeFabricSSH{fingerprint: "sha256:new", output: string(readFixture(t, "fabric_ssh.txt"))}
	target := validTarget(PlatformFabricOS, ProtocolSSH)
	target.Address = "switch.invalid:22"
	target.SSH.ExpectedFingerprint = "sha256:pinned"
	adapter := NewFabricAdapter(target, nil, sshPort)
	result := adapter.Check(context.Background())
	if result.Status != StatusUnknown || result.Failure == nil || result.Failure.Kind != FailureFingerprint || len(sshPort.commands) != 0 {
		t.Fatalf("fingerprint mismatch result = %#v, commands=%v", result, sshPort.commands)
	}
}

func TestLegacyUnknownHostKeyPolicyAcceptsWithoutPersistingFingerprint(t *testing.T) {
	sshPort := &fakeFabricSSH{fingerprint: "sha256:legacy-key", output: string(readFixture(t, "fabric_ssh.txt"))}
	target := validTarget(PlatformFabricOS, ProtocolSSH)
	target.Address = "switch.invalid:22"
	target.SSH.AcceptUnknownHostKeys = true
	store := &memoryFingerprintStore{}
	adapter := NewFabricAdapter(target, nil, sshPort)
	adapter.FingerprintStore = store

	result := adapter.Check(context.Background())
	if result.Status != StatusOK || result.Collection.Fingerprint != "legacy-key" {
		t.Fatalf("result = %#v, want successful unpinned legacy SSH result", result)
	}
	if store.saves != 0 || store.value != "" {
		t.Fatalf("unknown host key was persisted: saves=%d value=%q", store.saves, store.value)
	}
	if !result.Collection.InsecureTransport {
		t.Fatal("legacy unknown-key result did not carry an insecure-transport marker")
	}
}

func TestNativeFabricSSHFactoryRequiresPinnedFingerprint(t *testing.T) {
	target := validTarget(PlatformFabricOS, ProtocolSSH)
	target.Address = "switch.invalid:22"
	if _, err := NewFabricOSSSHPort(target, SSHCredential{Username: "reader", Password: "secret"}); !errors.Is(err, ErrFingerprintConfirmation) {
		t.Fatalf("unpinned native SSH target error = %v, want fingerprint confirmation", err)
	}
}

func TestNativeFabricSSHFactoryAllowsExplicitLegacyHostKeyPolicy(t *testing.T) {
	target := validTarget(PlatformFabricOS, ProtocolSSH)
	target.Address = "switch.invalid:22"
	target.SSH.AcceptUnknownHostKeys = true
	if _, err := NewFabricOSSSHPort(target, SSHCredential{Username: "reader", Password: "secret"}); err != nil {
		t.Fatalf("legacy-compatible SSH port construction error = %v, want success", err)
	}
}

func TestNativeFabricSSHRejectsUnreviewedCommandBeforeDial(t *testing.T) {
	target := validTarget(PlatformFabricOS, ProtocolSSH)
	target.Address = "switch.invalid:22"
	target.SSH.ExpectedFingerprint = "sha256:pinned"
	port := &NativeFabricOSSSHPort{
		target:     target,
		credential: SSHCredential{Username: "reader", Password: "secret"},
		dial: func(context.Context) (*ssh.Client, string, error) {
			t.Fatal("unreviewed command attempted a network dial")
			return nil, "", nil
		},
	}
	for _, command := range []FabricSSHCommand{
		FabricSSHCommand("configure terminal"), CommandFabricShow, CommandPortShow,
	} {
		if _, err := port.RunFabricCommand(context.Background(), command); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("unreviewed command %q error = %v, want unsupported", command, err)
		}
	}
}

func TestPinnedFabricHostKeyCallbackUsesCanonicalFingerprint(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate test host key: %v", err)
	}
	public, err := ssh.NewPublicKey(private.Public())
	if err != nil {
		t.Fatalf("marshal test host key: %v", err)
	}
	expected := ssh.FingerprintSHA256(public)
	var actual string
	callback := pinnedFabricHostKeyCallback(expected, false, &actual)
	if err := callback("switch.invalid:22", nil, public); err != nil {
		t.Fatalf("pinned host key callback: %v", err)
	}
	if actual != expected {
		t.Fatalf("captured fingerprint = %q, want %q", actual, expected)
	}
	if err := pinnedFabricHostKeyCallback("sha256:changed", false, nil)("switch.invalid:22", nil, public); !errors.Is(err, ErrFingerprintMismatch) {
		t.Fatalf("mismatched host key error = %v, want fingerprint mismatch", err)
	}
	if err := pinnedFabricHostKeyCallback("", true, nil)("switch.invalid:22", nil, public); err != nil {
		t.Fatalf("legacy unknown-key callback error = %v, want acceptance", err)
	}
	if err := pinnedFabricHostKeyCallback("sha256:changed", true, nil)("switch.invalid:22", nil, public); !errors.Is(err, ErrFingerprintMismatch) {
		t.Fatalf("legacy callback with an existing pin error = %v, want mismatch rejection", err)
	}
}

func TestBoundedSSHOutputStopsAtConfiguredLimit(t *testing.T) {
	output := &boundedSSHOutput{limit: 4}
	if written, err := output.Write([]byte("12345")); written != 4 || !errors.Is(err, errNativeSSHOutput) || !output.overflow {
		t.Fatalf("bounded output write = written %d, err %v, overflow %t", written, err, output.overflow)
	}
	if output.String() != "1234" {
		t.Fatalf("bounded output = %q, want %q", output.String(), "1234")
	}
}

func TestResponseAndMalformedDataStayBoundedAndDisplaySafe(t *testing.T) {
	target := validTarget(PlatformRedfish, ProtocolRedfish)
	marker := "SECRET_RESPONSE_MARKER"
	port := &fakeRedfishPort{responses: map[RedfishEndpoint][]HTTPResponse{
		RedfishServiceRootEndpoint: {{StatusCode: 200, Body: []byte(strings.Repeat(marker, 128))}},
	}}
	target.MaxResponseSize = 64
	result := NewRedfishAdapter(target, port).Check(context.Background())
	if result.Failure == nil || result.Failure.Kind != FailureMalformed || result.Status != StatusUnknown {
		t.Fatalf("oversized response result = %#v", result)
	}
	if strings.Contains(result.Failure.Message, marker) {
		t.Fatalf("response body leaked in failure: %#v", result.Failure)
	}
	if _, err := ParseRedfish([]byte(`{"not":"a hardware result"}`)); err == nil {
		t.Fatal("malformed/empty health document unexpectedly parsed")
	}
}
