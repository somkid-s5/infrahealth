package checkerbridge

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/checker/hardware"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/security"
)

type hardwareChecker struct {
	credentials credential.Provider
}

func newHardwareChecker(provider credential.Provider) domain.Checker {
	return hardwareChecker{credentials: provider}
}

func (hardwareChecker) Metadata() domain.CheckerMetadata {
	return domain.CheckerMetadata{Key: domain.CheckerHardware, DisplayName: "Hardware Management", Version: hardware.CheckerVersion}
}

func (hardwareChecker) Validate(target domain.Target) []domain.ValidationError {
	validation := domain.ValidateTarget(target)
	local, diagnostic := hardwareTarget(target)
	if diagnostic.present() {
		return append(validation, capabilityValidation(diagnostic))
	}
	if err := local.Validate(); err != nil {
		validation = append(validation, domain.ValidationError{Field: "configuration", Code: "invalid_configuration", Message: err.Error()})
	}
	return validation
}

func (c hardwareChecker) TestConnection(ctx context.Context, target domain.Target) domain.ConnectionResult {
	material, credentialDiagnostic := resolveCredential(ctx, c.credentials, target.CredentialProfileID)
	if credentialDiagnostic.present() {
		return unknownConnection("Hardware Management", credentialDiagnostic)
	}
	return c.testConnectionWithCredentials(ctx, target, material)
}

func (c hardwareChecker) TestConnectionWithCredentials(ctx context.Context, target domain.Target, material credential.Material) domain.ConnectionResult {
	if credentialDiagnostic := requireCredential(target.CredentialProfileID, material); credentialDiagnostic.present() {
		return unknownConnection("Hardware Management", credentialDiagnostic)
	}
	return c.testConnectionWithCredentials(ctx, target, material)
}

func (c hardwareChecker) testConnectionWithCredentials(ctx context.Context, target domain.Target, material credential.Material) domain.ConnectionResult {
	local, diagnostic := hardwareTarget(target)
	if diagnostic.present() {
		return unknownConnection("Hardware Management", diagnostic)
	}
	var port *redfishHTTPPort
	var sshPort hardware.FabricSSHPort
	if local.Protocol == hardware.ProtocolSSH {
		sshPort, diagnostic = newHardwareSSHPort(local, material)
	} else {
		port, diagnostic = newHardwareHTTPPort(local, material)
	}
	if diagnostic.present() {
		return unknownConnection("Hardware Management", diagnostic)
	}
	adapter := newHardwareAdapter(local, port, sshPort)
	if adapter == nil {
		return unknownConnection("Hardware Management", capabilityDiagnostic{code: "unsupported_platform", message: "The configured Hardware Management platform has no read-only adapter"})
	}
	connection := adapter.TestConnection(ctx)
	return hardwareConnection(connection)
}

func (c hardwareChecker) Run(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) domain.Result {
	material, credentialDiagnostic := resolveCredential(ctx, c.credentials, credentialReference(request))
	if credentialDiagnostic.present() {
		return unknownResult(request, hardware.CheckerVersion, "Hardware Management", credentialDiagnostic)
	}
	local, diagnostic := hardwareTarget(request.Target)
	if diagnostic.present() {
		return unknownResult(request, hardware.CheckerVersion, "Hardware Management", diagnostic)
	}
	var port *redfishHTTPPort
	var sshPort hardware.FabricSSHPort
	if local.Protocol == hardware.ProtocolSSH {
		sshPort, diagnostic = newHardwareSSHPort(local, material)
	} else {
		port, diagnostic = newHardwareHTTPPort(local, material)
	}
	if diagnostic.present() {
		return unknownResult(request, hardware.CheckerVersion, "Hardware Management", diagnostic)
	}
	if (local.Platform == hardware.PlatformPrimera || local.Platform == hardware.PlatformThreePAR) && local.SSH.ExpectedFingerprint != "" {
		sshPort, _ = hardware.NewThreePARHealthSSHPort(local, hardware.SSHCredential{Username: material.Username, Password: material.Password, PrivateKey: []byte(material.PrivateKey)})
	}
	started := time.Now().UTC()
	adapter := newHardwareAdapter(local, port, sshPort)
	if adapter == nil {
		return unknownResult(request, hardware.CheckerVersion, "Hardware Management", capabilityDiagnostic{code: "unsupported_platform", message: "The configured Hardware Management platform has no read-only adapter"})
	}
	localResult := adapter.Run(ctx)
	if sink != nil {
		sink(domain.ProgressEvent{ProtocolVersion: domain.WorkerProtocol, RunID: request.RunID, TargetID: request.Target.ID, CheckerKey: domain.CheckerHardware, Phase: "completed", Message: localResult.Summary, Percent: 100, At: localResult.CompletedAt})
	}
	return hardwareResult(request, started, localResult)
}

func hardwareTarget(target domain.Target) (hardware.TargetConfig, capabilityDiagnostic) {
	configuration := target.Configuration
	platformName := strings.ToLower(strings.TrimSpace(configurationValue(configuration, "platform")))
	var platform hardware.Platform
	switch platformName {
	case "redfish":
		platform = hardware.PlatformRedfish
	case "ilo-redfish":
		platform = hardware.PlatformHPEiLO
	case "xcc-redfish":
		platform = hardware.PlatformLenovoXCC
	case "ontap", "netapp-ontap":
		platform = hardware.PlatformONTAP
	case "lenovo-de", "lenovo-de-series":
		platform = hardware.PlatformLenovoDE
	case "lenovo-thinksystem", "thinksystem":
		platform = hardware.PlatformLenovoThinkSystem
	case "hpe-primera", "primera":
		platform = hardware.PlatformPrimera
	case "hpe-3par", "3par", "threepar":
		platform = hardware.PlatformThreePAR
	case "oracle-ilom", "ilom":
		platform = hardware.PlatformOracleILOM
	case "fabric-os", "fabric":
		platform = hardware.PlatformFabricOS
	case "":
		return hardware.TargetConfig{}, capabilityDiagnostic{code: "unsupported_platform", message: "Hardware Management requires an explicit platform configuration"}
	default:
		return hardware.TargetConfig{}, capabilityDiagnostic{code: "unsupported_platform", message: "The configured Hardware Management platform is not supported by this bridge"}
	}

	protocol := strings.ToLower(strings.TrimSpace(configurationValue(configuration, "protocol")))
	if protocol == "" {
		if platform == hardware.PlatformRedfish || platform == hardware.PlatformHPEiLO || platform == hardware.PlatformLenovoXCC {
			protocol = string(hardware.ProtocolRedfish)
		} else {
			protocol = string(hardware.ProtocolREST)
		}
	}
	if protocol == string(hardware.ProtocolSSH) && platform != hardware.PlatformFabricOS {
		return hardware.TargetConfig{}, capabilityDiagnostic{code: "unsupported_protocol", message: "SSH is only supported for the Fabric OS native read-only adapter"}
	}
	if protocol != string(hardware.ProtocolRedfish) && protocol != string(hardware.ProtocolREST) && protocol != string(hardware.ProtocolSSH) {
		return hardware.TargetConfig{}, capabilityDiagnostic{code: "unsupported_protocol", message: "Hardware Management supports only reviewed Redfish, REST, or Fabric OS SSH transports"}
	}

	transport, diagnostic := hardwareTransportPolicy(target)
	if diagnostic.present() {
		return hardware.TargetConfig{}, diagnostic
	}
	local := hardware.TargetConfig{
		OptionalNetworkWithoutAMS: platform == hardware.PlatformHPEiLO && configurationValue(configuration, "optionalNetworkWithoutAMS") == "true",
		ID:                        target.ID,
		Name:                      target.Name,
		Address:                   strings.TrimSpace(target.Endpoint),
		Platform:                  platform,
		Protocol:                  hardware.Protocol(protocol),
		CredentialProfileID:       target.CredentialProfileID,
		Timeout:                   durationFromSeconds(configuration["timeoutSeconds"]),
		MaxPages:                  integerConfiguration(configuration, "maxPages"),
		MaxResponseSize:           integerConfiguration(configuration, "maxResponseSize"),
		MaxItems:                  integerConfiguration(configuration, "maxItems"),
		HTTP:                      transport,
		SSH: hardware.SSHPolicy{
			ExpectedFingerprint:   strings.TrimSpace(target.Transport.SSHFingerprint),
			FirstUseConfirmed:     false,
			AcceptUnknownHostKeys: target.Transport.AcceptUnknownSSHHostKeys,
		},
		Enabled: target.Enabled,
	}
	if raw := strings.TrimSpace(configuration["unusedPortIds"]); raw != "" {
		if err := json.Unmarshal([]byte(raw), &local.UnusedPortIDs); err != nil {
			return hardware.TargetConfig{}, capabilityDiagnostic{code: "invalid_configuration", message: "unusedPortIds must be a JSON array of port IDs"}
		}
	}
	return local, capabilityDiagnostic{}
}

func hardwareTransportPolicy(target domain.Target) (hardware.HTTPPolicy, capabilityDiagnostic) {
	transport := target.Transport
	if !transport.VerifyTLS && !transport.AllowInsecureHTTP && !transport.AllowInsecureTLS && strings.TrimSpace(transport.CustomCAPEM) == "" {
		transport.VerifyTLS = true
	}
	parsed, err := url.Parse(strings.TrimSpace(target.Endpoint))
	if err != nil {
		return hardware.HTTPPolicy{}, capabilityDiagnostic{code: "invalid_endpoint", message: "Hardware Management endpoint is not a valid URL"}
	}
	if strings.EqualFold(parsed.Scheme, "https") && !transport.VerifyTLS && !transport.AllowInsecureTLS {
		return hardware.HTTPPolicy{}, capabilityDiagnostic{code: "unsafe_transport_policy", message: "Relaxed TLS requires an explicit per-Target TLS exception"}
	}
	return hardware.HTTPPolicy{
		AllowInsecureHTTP: transport.AllowInsecureHTTP,
		AllowInsecureTLS:  transport.AllowInsecureTLS || !transport.VerifyTLS,
		CustomCAPEM:       transport.CustomCAPEM,
		Warning:           strings.TrimSpace(target.Configuration["transportWarning"]),
	}, capabilityDiagnostic{}
}

type redfishHTTPPort struct {
	client          *http.Client
	origin          *url.URL
	maxBodyBytes    int
	maxPages        int
	authorization   string
	username        string
	password        string
	sessionKey      string
	allowLenovo8443 bool
}

type hardwareAdapter interface {
	TestConnection(context.Context) hardware.ConnectionResult
	Run(context.Context) hardware.HardwareResult
}

func newHardwareAdapter(target hardware.TargetConfig, port *redfishHTTPPort, sshPort hardware.FabricSSHPort) hardwareAdapter {
	switch target.Platform {
	case hardware.PlatformRedfish, hardware.PlatformHPEiLO, hardware.PlatformLenovoXCC:
		return hardware.NewServerHardwareAdapter(target, port)
	case hardware.PlatformONTAP:
		return hardware.NewONTAPAdapter(target, port)
	case hardware.PlatformLenovoDE, hardware.PlatformLenovoThinkSystem:
		return hardware.NewLenovoStorageAdapter(target, port)
	case hardware.PlatformPrimera, hardware.PlatformThreePAR:
		var session hardware.PrimeraSessionPort
		if port != nil {
			session = port.primeraSession()
		}
		adapter := hardware.NewHPEPrimeraAdapter(target, port, session)
		adapter.HealthSSH = sshPort
		return adapter
	case hardware.PlatformOracleILOM:
		return hardware.NewOracleILOMAdapter(target, port)
	case hardware.PlatformFabricOS:
		if target.Protocol == hardware.ProtocolSSH {
			return hardware.NewFabricOSAdapter(target, nil, sshPort)
		}
		return hardware.NewFabricOSAdapter(target, port, nil)
	default:
		return nil
	}
}

func newHardwareHTTPPort(target hardware.TargetConfig, material credential.Material) (*redfishHTTPPort, capabilityDiagnostic) {
	return newRedfishHTTPPort(target, material)
}

func newHardwareSSHPort(target hardware.TargetConfig, material credential.Material) (hardware.FabricSSHPort, capabilityDiagnostic) {
	if target.Platform != hardware.PlatformFabricOS || target.Protocol != hardware.ProtocolSSH {
		return nil, capabilityDiagnostic{code: "unsupported_protocol", message: "The native SSH adapter is only available for Fabric OS"}
	}
	port, err := hardware.NewFabricOSSSHPort(target, hardware.SSHCredential{
		Username:   material.Username,
		Password:   material.Password,
		PrivateKey: []byte(material.PrivateKey),
	})
	if err != nil {
		return nil, capabilityDiagnostic{code: "ssh_transport_unavailable", message: "Fabric OS native SSH transport is unavailable"}
	}
	return port, capabilityDiagnostic{}
}

func newRedfishHTTPPort(target hardware.TargetConfig, material credential.Material) (*redfishHTTPPort, capabilityDiagnostic) {
	if err := target.Validate(); err != nil {
		return nil, capabilityDiagnostic{code: "invalid_configuration", message: err.Error()}
	}
	origin, err := url.Parse(strings.TrimSpace(target.Address))
	if err != nil || origin.Scheme == "" || origin.Host == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" {
		return nil, capabilityDiagnostic{code: "invalid_endpoint", message: "Redfish endpoint must be an absolute HTTP(S) origin without credentials or query parameters"}
	}

	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if customCA := strings.TrimSpace(target.HTTP.CustomCAPEM); customCA != "" {
		pool, poolErr := x509.SystemCertPool()
		if poolErr != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(customCA)) {
			return nil, capabilityDiagnostic{code: "invalid_custom_ca", message: "The configured custom CA certificate could not be parsed"}
		}
		tlsConfig.RootCAs = pool
	}
	if target.HTTP.AllowInsecureTLS {
		tlsConfig.InsecureSkipVerify = true
	}
	transport := &http.Transport{TLSClientConfig: tlsConfig}
	maxBodyBytes := target.MaxResponseSize
	if maxBodyBytes <= 0 || maxBodyBytes > hardware.MaxAllowedResponseSize {
		maxBodyBytes = hardware.DefaultMaxResponseSize
	}
	maxPages := target.MaxPages
	if maxPages <= 0 || maxPages > hardware.MaxAllowedPages {
		maxPages = hardware.DefaultMaxPages
	}
	return &redfishHTTPPort{
		client:          &http.Client{Transport: transport, CheckRedirect: rejectHardwareRedirect},
		origin:          origin,
		maxBodyBytes:    maxBodyBytes,
		maxPages:        maxPages,
		authorization:   authorizationHeader(material),
		username:        material.Username,
		password:        material.Password,
		allowLenovo8443: target.Platform == hardware.PlatformLenovoDE,
	}, capabilityDiagnostic{}
}

func (p *redfishHTTPPort) GetRedfish(ctx context.Context, endpoint hardware.RedfishEndpoint, page int) (hardware.HTTPResponse, error) {
	return p.getReviewed(ctx, endpoint.ReviewedPath(), page)
}

func (p *redfishHTTPPort) GetRedfishResource(ctx context.Context, resource string) (hardware.HTTPResponse, error) {
	if !hardware.ValidRedfishResource(resource) {
		return hardware.HTTPResponse{}, hardware.ErrUnsupported
	}
	u, err := url.Parse(resource)
	if err != nil {
		return hardware.HTTPResponse{}, hardware.ErrUnsupported
	}
	return p.getReviewedWith(ctx, u.Path, 1, "application/json", u.Query())
}

func (p *redfishHTTPPort) ConcurrentRedfishReads() bool { return true }

func (p *redfishHTTPPort) GetONTAP(ctx context.Context, endpoint hardware.ONTAPEndpoint, page int) (hardware.HTTPResponse, error) {
	query := make(url.Values)
	if fields := endpoint.LegacyFields(); fields != "" {
		query.Set("fields", fields)
	}
	return p.getReviewedWith(ctx, endpoint.ReviewedPath(), page, "application/hal+json", query)
}

func (p *redfishHTTPPort) GetLenovo(ctx context.Context, endpoint hardware.LenovoEndpoint, page int) (hardware.HTTPResponse, error) {
	if p == nil {
		return hardware.HTTPResponse{}, errors.New("hardware HTTP capability unavailable")
	}
	if !p.allowLenovo8443 {
		return p.getReviewed(ctx, endpoint.ReviewedPath(), page)
	}
	var lastResponse hardware.HTTPResponse
	var lastErr error
	for _, origin := range lenovoCandidateOrigins(p.origin) {
		response, err := p.getReviewedAt(ctx, origin, endpoint.ReviewedPath(), page, "application/json", nil)
		if lenovoResponseUsable(response, err) {
			selected := *origin
			p.origin = &selected
			return response, nil
		}
		lastResponse, lastErr = response, err
	}
	return lastResponse, lastErr
}

func (p *redfishHTTPPort) GetLenovoMembers(ctx context.Context, id string, endpoint hardware.LenovoEndpoint) (hardware.HTTPResponse, error) {
	if p == nil || !p.allowLenovo8443 || !hardware.ValidLenovoSystemID(id) {
		return hardware.HTTPResponse{}, hardware.ErrUnsupported
	}
	var collection string
	switch endpoint {
	case hardware.LenovoControllersEndpoint:
		collection = "controllers"
	case hardware.LenovoDrivesEndpoint:
		collection = "drives"
	case hardware.LenovoInventoryEndpoint:
		collection = "hardware-inventory"
	default:
		return hardware.HTTPResponse{}, hardware.ErrUnsupported
	}
	return p.getReviewed(ctx, "/devmgr/v2/storage-systems/"+id+"/"+collection, 1)
}

func lenovoResponseUsable(response hardware.HTTPResponse, err error) bool {
	return err == nil && response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices && hardware.IsLegacyLenovoDEHealthPayload(response.Body)
}

func lenovoCandidateOrigins(origin *url.URL) []*url.URL {
	if origin == nil {
		return nil
	}
	primary := *origin
	candidates := []*url.URL{&primary}
	if !strings.EqualFold(origin.Scheme, "https") || origin.Port() == "8443" {
		return candidates
	}
	fallback := *origin
	fallback.Host = net.JoinHostPort(origin.Hostname(), "8443")
	return append(candidates, &fallback)
}

func (p *redfishHTTPPort) GetPrimera(ctx context.Context, endpoint hardware.PrimeraEndpoint, page int) (hardware.HTTPResponse, error) {
	return p.getReviewed(ctx, endpoint.ReviewedPath(), page)
}

func (p *redfishHTTPPort) GetILOM(ctx context.Context, endpoint hardware.ILOMEndpoint, page int) (hardware.HTTPResponse, error) {
	return p.getReviewed(ctx, endpoint.ReviewedPath(), page)
}

func (p *redfishHTTPPort) GetFabric(ctx context.Context, endpoint hardware.FabricEndpoint, page int) (hardware.HTTPResponse, error) {
	if endpoint == hardware.FabricSwitchHealthEndpoint {
		return p.getReviewedWith(ctx, endpoint.ReviewedPath(), page, "application/yang-data+json, application/yang-data+xml", nil)
	}
	return p.getReviewed(ctx, endpoint.ReviewedPath(), page)
}

func (p *redfishHTTPPort) getReviewed(ctx context.Context, path string, page int) (hardware.HTTPResponse, error) {
	return p.getReviewedWith(ctx, path, page, "application/json", nil)
}

func (p *redfishHTTPPort) getReviewedWith(ctx context.Context, path string, page int, accept string, query url.Values) (hardware.HTTPResponse, error) {
	return p.getReviewedAt(ctx, p.origin, path, page, accept, query)
}

func (p *redfishHTTPPort) getReviewedAt(ctx context.Context, origin *url.URL, path string, page int, accept string, query url.Values) (hardware.HTTPResponse, error) {
	if p == nil || p.client == nil || origin == nil {
		return hardware.HTTPResponse{}, errors.New("hardware HTTP capability unavailable")
	}
	if page < 1 || page > p.maxPages {
		return hardware.HTTPResponse{}, hardware.ErrPageLimit
	}
	if path == "" {
		return hardware.HTTPResponse{}, hardware.ErrUnsupported
	}
	requestURL := *origin
	requestURL.Path = path
	requestURL.RawPath = ""
	requestURL.RawQuery = query.Encode()
	requestURL.Fragment = ""
	if page > 1 {
		values := requestURL.Query()
		values.Set("page", strconv.Itoa(page))
		requestURL.RawQuery = values.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return hardware.HTTPResponse{}, errors.New("could not create read-only hardware request")
	}
	request.Header.Set("Accept", accept)
	if p.authorization != "" {
		request.Header.Set("Authorization", p.authorization)
	}
	if p.sessionKey != "" {
		request.Header.Set("X-HP3PAR-WSAPI-SessionKey", p.sessionKey)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return hardware.HTTPResponse{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, int64(p.maxBodyBytes)+1))
	if err != nil {
		return hardware.HTTPResponse{}, errors.New("could not read bounded hardware response")
	}
	if len(body) > p.maxBodyBytes {
		return hardware.HTTPResponse{}, hardware.ErrResponseLimit
	}
	headers := make(http.Header, 3)
	for _, name := range []string{"Content-Type", "Retry-After", "WWW-Authenticate"} {
		if value := response.Header.Values(name); len(value) > 0 {
			headers[name] = append([]string(nil), value...)
		}
	}
	return hardware.HTTPResponse{StatusCode: response.StatusCode, Headers: headers, Body: body}, nil
}

func hardwareConnection(result hardware.ConnectionResult) domain.ConnectionResult {
	capabilityCode := ""
	if result.Failure != nil {
		capabilityCode = result.Failure.Code
	}
	return domain.ConnectionResult{
		Status:           domain.HealthStatus(result.Status),
		Summary:          result.Summary,
		CapabilityCode:   capabilityCode,
		CollectionMethod: result.Collection.Method,
		CheckedAt:        time.Now().UTC(),
	}
}

func authorizationHeader(material credential.Material) string {
	if strings.TrimSpace(material.Token) != "" {
		return "Bearer " + material.Token
	}
	if material.Username == "" && material.Password == "" {
		return ""
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(material.Username+":"+material.Password))
}

func hardwareResult(request domain.RunRequest, started time.Time, result hardware.HardwareResult) domain.Result {
	converted := domain.Result{
		SchemaVersion:    domain.ResultSchemaVersion,
		CheckerVersion:   result.CheckerVersion,
		RunID:            request.RunID,
		TargetID:         request.Target.ID,
		CheckerKey:       domain.CheckerHardware,
		Status:           domain.HealthStatus(result.Status),
		StartedAt:        result.StartedAt,
		CompletedAt:      result.CompletedAt,
		DurationMillis:   result.Duration.Milliseconds(),
		Summary:          result.Summary,
		CollectionMethod: result.Collection.Method,
		Partial:          result.Partial,
	}
	if converted.StartedAt.IsZero() {
		converted.StartedAt = started
	}
	if converted.CompletedAt.IsZero() {
		converted.CompletedAt = time.Now().UTC()
	}
	if result.DeviceHealth != nil {
		converted.Evidence = append(converted.Evidence, domain.Evidence{Label: "hardware.overall-source", Value: result.DeviceHealth.Source})
		if result.DeviceHealth.Status == hardware.StatusWarning || result.DeviceHealth.Status == hardware.StatusCritical {
			converted.Findings = append(converted.Findings, domain.Finding{
				Code: "hardware-device-health", Severity: domain.HealthStatus(result.DeviceHealth.Status),
				Title: "Device reported " + string(result.DeviceHealth.Status) + " overall health", Detail: result.DeviceHealth.Source,
			})
		}
	}
	for _, identity := range []struct{ name, value string }{
		{name: "vendor", value: result.Vendor},
		{name: "model", value: result.Model},
		{name: "platform", value: result.Platform},
	} {
		if value := strings.TrimSpace(identity.value); value != "" {
			converted.Measurements = append(converted.Measurements, domain.Measurement{Name: identity.name, Value: value})
		}
	}
	for _, finding := range result.Findings {
		detail := strings.TrimSpace(finding.Detail)
		if source := strings.TrimSpace(finding.Source); source != "" {
			source = strings.SplitN(source, "?", 2)[0]
			if detail != "" {
				detail += "\n"
			}
			detail += "Source: " + source
		}
		converted.Findings = append(converted.Findings, domain.Finding{Code: finding.Code, Title: finding.Summary, Detail: detail, Severity: domain.HealthStatus(finding.Severity)})
	}
	if result.Failure != nil {
		converted.Findings = append(converted.Findings, domain.Finding{Code: result.Failure.Code, Title: "Hardware collection failed", Detail: result.Failure.Message, Severity: domain.StatusUnknown})
	}
	for _, component := range result.Components {
		converted.Evidence = append(converted.Evidence,
			domain.Evidence{Label: "component." + component.ID + ".status", Value: string(component.Status)},
			domain.Evidence{Label: "component." + component.ID + ".name", Value: component.Name},
			domain.Evidence{Label: "component." + component.ID + ".kind", Value: string(component.Kind)},
			domain.Evidence{Label: "component." + component.ID + ".state", Value: component.State},
			domain.Evidence{Label: "component." + component.ID + ".details", Value: component.Details},
			domain.Evidence{Label: "component." + component.ID + ".link_status", Value: component.LinkStatus},
			domain.Evidence{Label: "component." + component.ID + ".unused", Value: strconv.FormatBool(component.Unused)},
			domain.Evidence{Label: "component." + component.ID + ".missing", Value: strconv.FormatBool(component.Missing)},
			domain.Evidence{Label: "component." + component.ID + ".informational", Value: strconv.FormatBool(component.Informational)},
		)
		if len(component.Aliases) > 0 {
			encoded, _ := json.Marshal(component.Aliases)
			converted.Evidence = append(converted.Evidence, domain.Evidence{Label: "component." + component.ID + ".aliases", Value: string(encoded)})
		}
		if !(component.Optional && component.Missing) && (!component.Informational || component.Status == hardware.StatusWarning || component.Status == hardware.StatusCritical) && (component.Status != hardware.StatusOK || component.Missing || !component.Supported) {
			converted.Findings = append(converted.Findings, domain.Finding{Code: "component_" + component.ID, Title: component.Name, Detail: component.Details, Severity: domain.HealthStatus(component.Status), Context: &domain.FindingContext{Actual: component}})
		}
	}
	if result.Coverage != nil {
		encoded, _ := json.Marshal(result.Coverage)
		converted.Evidence = append(converted.Evidence, domain.Evidence{Label: "hardware.coverage", Value: string(encoded)})
	}
	for key, value := range result.Inventory {
		converted.Measurements = append(converted.Measurements, domain.Measurement{Name: "inventory." + key, Value: value})
	}
	for _, firmware := range result.Firmware {
		converted.Evidence = append(converted.Evidence, domain.Evidence{Label: "firmware." + firmware.Name, Value: firmware.Version})
	}
	for _, evidence := range result.Evidence {
		converted.Evidence = append(converted.Evidence, domain.Evidence{Label: evidence.Key, Value: evidence.Value})
	}
	return security.DefaultRedactor().SafeResult(converted)
}
