package hardware

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

type FabricAdapter struct {
	Target           TargetConfig
	REST             FabricRESTPort
	SSH              FabricSSHPort
	FingerprintStore FingerprintStore
	Now              func() time.Time
}

func NewFabricAdapter(target TargetConfig, rest FabricRESTPort, ssh FabricSSHPort) *FabricAdapter {
	return &FabricAdapter{Target: target, REST: rest, SSH: ssh, Now: time.Now}
}

func NewFabricOSAdapter(target TargetConfig, rest FabricRESTPort, ssh FabricSSHPort) *FabricAdapter {
	return NewFabricAdapter(target, rest, ssh)
}

func (a *FabricAdapter) validateTarget() error {
	if a == nil {
		return errors.New("Fabric OS adapter is nil")
	}
	if a.Target.Platform == "" {
		a.Target.Platform = PlatformFabricOS
	}
	if a.Target.Protocol != ProtocolSSH && a.Target.Protocol != ProtocolREST {
		return errors.New("Fabric OS protocol must be explicitly REST or SSH")
	}
	return a.Target.Validate()
}

func (a *FabricAdapter) TestConnection(ctx context.Context) ConnectionResult {
	if err := a.validateTarget(); err != nil {
		return connectionFromFailure(FailurePolicy, "fabric-target-invalid", "Fabric OS target configuration is invalid", false)
	}
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	if a.Target.Protocol == ProtocolSSH {
		if a.SSH == nil {
			return connectionFromFailure(FailurePolicy, "fabric-ssh-port-missing", "Fabric OS SSH port is not configured", false)
		}
		fingerprint, err := a.SSH.Fingerprint(ctx)
		if err != nil {
			kind, message, retryable := classifyPortError(err)
			return connectionFromFailure(kind, "fabric-ssh-fingerprint", message, retryable)
		}
		if err := a.verifyFingerprint(ctx, fingerprint); err != nil {
			return connectionFromFailure(FailureFingerprint, "fabric-ssh-fingerprint", fingerprintMessage(err), false)
		}
		output, err := a.SSH.RunFabricCommand(ctx, CommandSwitchShow)
		if err != nil {
			kind, message, retryable := classifyPortError(err)
			return connectionFromFailure(kind, "fabric-ssh-connection", message, retryable)
		}
		if _, err := ParseFabricOSSSH(output); err != nil {
			return connectionFromFailure(FailureMalformed, "fabric-ssh-malformed", "Fabric OS switchshow output was malformed", false)
		}
		return ConnectionResult{Status: StatusOK, Summary: "Fabric OS SSH fingerprint and switch discovery succeeded", Authenticated: true, Collection: CollectionMetadata{Method: "Fabric OS named SSH command", Protocol: string(ProtocolSSH), EndpointCount: 1, PageCount: 1, ResponseBytes: len(output), InsecureTransport: a.Target.SSH.AcceptUnknownHostKeys && strings.TrimSpace(a.Target.SSH.ExpectedFingerprint) == "", Fingerprint: normalizeFingerprint(fingerprint)}}
	}
	if a.REST == nil {
		return connectionFromFailure(FailurePolicy, "fabric-rest-port-missing", "Fabric OS REST port is not configured", false)
	}
	response, err := a.REST.GetFabric(ctx, FabricSwitchEndpoint, 1)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "fabric-rest-connection", message, retryable)
	}
	body, err := validateResponse(response, a.Target.limits().MaxResponseSize)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "fabric-rest-connection", message, retryable)
	}
	if _, err := parseGenericDocument(body, a.Target.limits().MaxResponseSize, "fabric:/rest/running/brocade-fabric/fabric-switch", "Brocade", "Fabric OS"); err != nil {
		return connectionFromFailure(FailureMalformed, "fabric-rest-malformed", "Fabric OS REST switch discovery returned malformed data", false)
	}
	return ConnectionResult{Status: StatusOK, Summary: "Fabric OS REST switch discovery succeeded", Authenticated: true, Collection: CollectionMetadata{Method: "Fabric OS REST switch discovery", Protocol: string(ProtocolREST), EndpointCount: 1, PageCount: 1, ResponseBytes: len(body), TLSVerified: !a.Target.HTTP.AllowInsecureTLS, InsecureTransport: a.Target.HTTP.Insecure()}}
}

func (a *FabricAdapter) Check(ctx context.Context) HardwareResult {
	started := a.now()
	if err := a.validateTarget(); err != nil {
		return resultFromFailure(a.targetOrEmpty(), "Fabric OS", safeProtocol(a.targetOrEmpty().Protocol), started, FailurePolicy, "fabric-target-invalid", "Fabric OS target configuration is invalid", false)
	}
	if a.Target.Protocol == ProtocolSSH {
		return a.checkSSH(ctx, started)
	}
	return a.checkREST(ctx, started)
}

func (a *FabricAdapter) checkREST(ctx context.Context, started time.Time) HardwareResult {
	if a.REST == nil {
		return resultFromFailure(a.Target, "Fabric OS REST", ProtocolREST, started, FailurePolicy, "fabric-rest-port-missing", "Fabric OS REST port is not configured", false)
	}
	r := newResult(a.Target, started, "Fabric OS REST", ProtocolREST)
	r.Vendor = "Brocade"
	r.Platform = "Fabric OS"
	r.Collection.Authenticated = true
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	limits := a.Target.limits()
	healthCtx, healthCancel := context.WithTimeout(ctx, min(limits.Timeout, 4*time.Second))
	healthResponse, healthErr := a.REST.GetFabric(healthCtx, FabricSwitchHealthEndpoint, 1)
	healthCancel()
	r.Collection.EndpointCount++
	if healthErr == nil {
		if body, err := validateResponse(healthResponse, limits.MaxResponseSize); err == nil {
			r.Collection.PageCount++
			r.Collection.ResponseBytes += len(body)
			r.setDeviceHealth(fabricRESTDeviceStatus(body, limits.MaxResponseSize), FabricSwitchHealthEndpoint.ReviewedPath())
		}
	}
	endpoints := []FabricEndpoint{FabricSwitchEndpoint, FabricFabricEndpoint, FabricPortsEndpoint, FabricChassisEndpoint, FabricEnvironmentEndpoint, FabricFirmwareEndpoint}
	for _, endpoint := range endpoints {
		pages, bytes, truncated, err := a.collectRESTEndpoint(ctx, endpoint, limits, &r)
		r.Collection.EndpointCount++
		r.Collection.PageCount += pages
		r.Collection.ResponseBytes += bytes
		if truncated {
			r.Partial = true
			r.Collection.Truncated = true
			r.addFinding(Finding{Code: "fabric-rest-pagination-truncated", Severity: StatusUnknown, Summary: "Fabric OS REST collection was bounded by the page limit", Source: endpointName(endpoint)})
		}
		if err == nil {
			continue
		}
		if isNotFound(err) && endpoint != FabricSwitchEndpoint {
			r.addMissing(string(endpoint))
			continue
		}
		kind, message, retryable := classifyPortError(err)
		if kind == FailureUnsupported {
			r.addUnsupported(string(endpoint))
		}
		if endpoint == FabricSwitchEndpoint {
			r.fail(kind, "fabric-rest-"+string(kind), message, retryable)
			break
		}
		r.Partial = true
		r.addFinding(Finding{Code: "fabric-rest-" + string(endpoint) + "-" + string(kind), Severity: StatusUnknown, Summary: message, Source: endpointName(endpoint)})
	}
	if r.Collection.PageCount == 0 && r.Failure == nil {
		r.fail(FailureMalformed, "fabric-rest-no-evidence", "Fabric OS REST returned no usable health evidence", false)
	}
	r.finalize(a.now())
	return r
}

func (a *FabricAdapter) collectRESTEndpoint(ctx context.Context, endpoint FabricEndpoint, limits Limits, result *HardwareResult) (pages, responseBytes int, truncated bool, err error) {
	for page := 1; page <= limits.MaxPages; page++ {
		response, fetchErr := a.REST.GetFabric(ctx, endpoint, page)
		if fetchErr != nil {
			return pages, responseBytes, truncated, fetchErr
		}
		body, responseErr := validateResponse(response, limits.MaxResponseSize)
		if responseErr != nil {
			return pages, responseBytes, truncated, responseErr
		}
		document, parseErr := parseGenericDocument(body, limits.MaxResponseSize, displaySource(ProtocolREST, endpointName(endpoint)), "Brocade", "Fabric OS", limits.MaxItems)
		if parseErr != nil {
			return pages, responseBytes, truncated, parseErr
		}
		result.mergeDocument(document)
		result.cover(string(endpoint), healthEvidence(document.Components) && !document.HasNext && !document.Truncated, endpointName(endpoint))
		pages++
		responseBytes += len(body)
		if !document.HasNext {
			return pages, responseBytes, truncated, nil
		}
		if page == limits.MaxPages {
			return pages, responseBytes, true, nil
		}
	}
	return pages, responseBytes, true, nil
}

func (a *FabricAdapter) checkSSH(ctx context.Context, started time.Time) HardwareResult {
	if a.SSH == nil {
		return resultFromFailure(a.Target, "Fabric OS SSH", ProtocolSSH, started, FailurePolicy, "fabric-ssh-port-missing", "Fabric OS SSH port is not configured", false)
	}
	r := newResult(a.Target, started, "Fabric OS named SSH", ProtocolSSH)
	r.Vendor = "Brocade"
	r.Platform = "Fabric OS"
	r.Collection.Authenticated = true
	if a.Target.SSH.AcceptUnknownHostKeys && strings.TrimSpace(a.Target.SSH.ExpectedFingerprint) == "" {
		r.Evidence = append(r.Evidence, Evidence{Key: "ssh_host_key_policy", Value: "accept unknown host keys without persistence (legacy compatibility)", Source: "application transport policy"})
	}
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	fingerprint, err := a.SSH.Fingerprint(ctx)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		r.fail(kind, "fabric-ssh-fingerprint", message, retryable)
		r.finalize(a.now())
		return r
	}
	if err := a.verifyFingerprint(ctx, fingerprint); err != nil {
		r.Collection.Fingerprint = normalizeFingerprint(fingerprint)
		r.fail(FailureFingerprint, "fabric-ssh-fingerprint", fingerprintMessage(err), false)
		r.finalize(a.now())
		return r
	}
	r.Collection.Fingerprint = normalizeFingerprint(fingerprint)
	found := false
	for _, command := range []FabricSSHCommand{CommandMapsHealth, CommandSwitchHealth} {
		output, err := a.SSH.RunFabricCommand(ctx, command)
		r.Collection.EndpointCount++
		if err != nil || len(output) > a.Target.limits().MaxResponseSize {
			continue
		}
		r.Collection.PageCount++
		r.Collection.ResponseBytes += len(output)
		status, ok := parseFabricVendorHealth(output)
		if !ok {
			continue
		}
		source := "ssh:" + command.CommandText()
		r.addComponent(ComponentHealth{ID: "switch-health", Name: "Switch health", Kind: ComponentOverall, Status: status, Source: source, Supported: true})
		r.setDeviceHealth(status, source)
		r.cover("switch-health", true, source)
		found = true
		break
	}
	if !found {
		r.Partial = true
		r.addFinding(Finding{Code: "fabric-switch-health-unavailable", Severity: StatusUnknown, Summary: "Fabric OS switch health report could not be read", Source: "ssh:mapsdb --show / switchstatusshow"})
	}
	for index, command := range ReviewedFabricSSHCommands() {
		if err := validateFabricCommand(command); err != nil {
			r.fail(FailurePolicy, "fabric-ssh-command-policy", "Fabric OS command is not in the reviewed allowlist", false)
			break
		}
		output, runErr := a.SSH.RunFabricCommand(ctx, command)
		r.Collection.EndpointCount++
		r.Collection.PageCount++
		r.Collection.ResponseBytes += len(output)
		if runErr != nil {
			kind, message, retryable := classifyPortError(runErr)
			if index == 0 {
				r.fail(kind, "fabric-ssh-"+string(kind), message, retryable)
				break
			}
			r.Partial = true
			r.addFinding(Finding{Code: "fabric-ssh-" + string(command) + "-" + string(kind), Severity: StatusUnknown, Summary: message, Source: command.CommandText()})
			continue
		}
		document, parseErr := parseFabricSSHDocument(output, command)
		if parseErr != nil {
			if index == 0 {
				r.fail(FailureMalformed, "fabric-ssh-malformed", "Fabric OS switch discovery output was malformed", false)
				break
			}
			r.Partial = true
			r.addFinding(Finding{Code: "fabric-ssh-" + string(command) + "-malformed", Severity: StatusUnknown, Summary: "Fabric OS named command output was malformed", Source: command.CommandText()})
			continue
		}
		r.mergeDocument(document)
		r.cover(command.CommandText(), healthEvidence(document.Components), "ssh:"+command.CommandText())
		if command == CommandSwitchShow {
			ports := []ComponentHealth{}
			for _, c := range document.Components {
				if c.Kind == ComponentPort {
					ports = append(ports, c)
				}
			}
			r.cover("ports", healthEvidence(ports), "ssh:"+command.CommandText())
		}
	}
	if r.Collection.EndpointCount == 0 && r.Failure == nil {
		r.fail(FailureMalformed, "fabric-ssh-no-evidence", "Fabric OS SSH returned no usable health evidence", false)
	}
	r.finalize(a.now())
	return r
}

func (a *FabricAdapter) verifyFingerprint(ctx context.Context, actual string) error {
	expected := a.Target.SSH.ExpectedFingerprint
	if a.FingerprintStore != nil {
		stored, err := a.FingerprintStore.LoadFingerprint(ctx, a.Target.ID)
		if err != nil {
			return ErrFingerprintMismatch
		}
		if strings.TrimSpace(stored) != "" {
			expected = stored
		}
	}
	if strings.TrimSpace(expected) == "" && a.Target.SSH.AcceptUnknownHostKeys {
		return nil
	}
	_, err := VerifyFingerprint(expected, actual, a.Target.SSH.FirstUseConfirmed)
	if err != nil {
		return err
	}
	if strings.TrimSpace(expected) == "" && a.FingerprintStore != nil {
		if err := a.FingerprintStore.SaveFingerprint(ctx, a.Target.ID, normalizeFingerprint(actual)); err != nil {
			return ErrFingerprintMismatch
		}
	}
	return nil
}

func ParseFabricREST(data []byte) (HardwareResult, error) {
	document, err := parseGenericDocument(data, DefaultMaxResponseSize, "fabric:rest-fixture", "Brocade", "Fabric OS")
	if err != nil {
		return HardwareResult{}, err
	}
	r := HardwareResult{SchemaVersion: SchemaVersion, CheckerVersion: CheckerVersion, Vendor: "Brocade", Platform: "Fabric OS", Status: StatusUnknown, Collection: CollectionMetadata{Method: "Fabric OS REST parser", Protocol: string(ProtocolREST), Authenticated: true}}
	r.mergeDocument(document)
	r.finalize(time.Time{})
	return r, nil
}

func ParseFabricOSREST(data []byte) (HardwareResult, error) { return ParseFabricREST(data) }

var fabricStatusWord = regexp.MustCompile(`(?i)\b(ok|healthy|online|operational|running|warning|degraded|critical|fault|failed|offline|down|error|no_sync|nosync)\b`)

func fabricSSHOutputHasError(output string) bool {
	lower := strings.ToLower(output)
	for _, marker := range []string{"command not found", "unknown command", "invalid command", "invalid input", "permission denied", "not authorized", "syntax error", "failed to execute"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func ParseFabricSSH(output string) (HardwareResult, error) {
	document, err := parseFabricSSHDocument(output, CommandSwitchShow)
	if err != nil {
		return HardwareResult{}, err
	}
	r := HardwareResult{SchemaVersion: SchemaVersion, CheckerVersion: CheckerVersion, Vendor: "Brocade", Platform: "Fabric OS", Status: StatusUnknown, Collection: CollectionMetadata{Method: "Fabric OS SSH parser", Protocol: string(ProtocolSSH), Authenticated: true}}
	r.mergeDocument(document)
	r.finalize(time.Time{})
	return r, nil
}

func ParseFabricOSSSH(output string) (HardwareResult, error) { return ParseFabricSSH(output) }

func firstVersion(value string) string {
	for _, field := range strings.FieldsFunc(value, func(r rune) bool { return r == ' ' || r == ':' || r == '=' || r == '(' || r == ')' }) {
		if strings.Count(field, ".") >= 1 && strings.ContainsAny(field, "0123456789") {
			return strings.TrimSpace(field)
		}
	}
	return ""
}

func fingerprintMessage(err error) string {
	switch {
	case errors.Is(err, ErrFingerprintConfirmation):
		return "SSH host fingerprint requires first-use confirmation"
	case errors.Is(err, ErrFingerprintMismatch):
		return "SSH host fingerprint changed or does not match the pinned value"
	default:
		return "SSH host fingerprint could not be verified"
	}
}

func (a *FabricAdapter) now() time.Time {
	if a != nil && a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *FabricAdapter) targetOrEmpty() TargetConfig {
	if a == nil {
		return TargetConfig{ID: "unknown", Name: "unknown", Address: "switch.invalid", Platform: PlatformFabricOS, Protocol: ProtocolREST}
	}
	return a.Target
}
