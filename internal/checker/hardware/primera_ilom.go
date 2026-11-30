package hardware

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type Credential struct {
	Username string
	Password string
}

type CredentialProvider interface {
	Credentials(context.Context, string) (Credential, error)
}

type PrimeraAdapter struct {
	Target      TargetConfig
	Port        PrimeraReadPort
	Session     PrimeraSessionPort
	Credentials CredentialProvider
	StaticAuth  *Credential
	HealthSSH   FabricSSHPort
	Now         func() time.Time
}

func NewPrimeraAdapter(target TargetConfig, port PrimeraReadPort, session PrimeraSessionPort) *PrimeraAdapter {
	return &PrimeraAdapter{Target: target, Port: port, Session: session, Now: time.Now}
}

func NewHPEPrimeraAdapter(target TargetConfig, port PrimeraReadPort, session PrimeraSessionPort) *PrimeraAdapter {
	return NewPrimeraAdapter(target, port, session)
}

func (a *PrimeraAdapter) authenticate(ctx context.Context) error {
	if a.Session == nil {
		return nil // The read port may own a pre-authenticated, read-only session.
	}
	credentials := Credential{}
	var err error
	if a.Credentials != nil {
		credentials, err = a.Credentials.Credentials(ctx, a.Target.CredentialProfileID)
		if err != nil {
			return ErrAuthentication
		}
	} else if a.StaticAuth != nil {
		credentials = *a.StaticAuth
	}
	request := PrimeraAuthRequest{Endpoint: PrimeraCredentialsAuthEndpoint, Username: credentials.Username, Password: credentials.Password}
	session, err := a.Session.CreatePrimeraSession(ctx, request)
	// Do not return the session error: vendor clients sometimes echo the
	// response body. A checker result must remain display-safe.
	if err != nil || !session.Authenticated {
		return ErrAuthentication
	}
	return nil
}

func (a *PrimeraAdapter) TestConnection(ctx context.Context) ConnectionResult {
	if a == nil || a.Port == nil {
		return connectionFromFailure(FailurePolicy, "primera-port-missing", "HPE Primera read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return connectionFromFailure(FailurePolicy, "primera-target-invalid", "HPE Primera target configuration is invalid", false)
	}
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	if err := a.authenticate(ctx); err != nil {
		return connectionFromFailure(FailureAuthentication, "primera-authentication", "HPE Primera authentication failed", false)
	}
	response, err := a.Port.GetPrimera(ctx, PrimeraSystemEndpoint, 1)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "primera-connection", message, retryable)
	}
	body, err := validateResponse(response, a.Target.limits().MaxResponseSize)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "primera-connection", message, retryable)
	}
	if _, _, err := parseLegacyPrimeraSystem(body, a.Target.limits()); err != nil {
		document, parseErr := parseGenericDocument(body, a.Target.limits().MaxResponseSize, "rest:"+endpointName(PrimeraSystemEndpoint), "HPE", "Primera/3PAR")
		if parseErr != nil || !healthEvidence(document.Components) {
			return connectionFromFailure(FailureMalformed, "primera-system-malformed", "HPE Primera system discovery returned malformed data", false)
		}
	}
	return ConnectionResult{Status: StatusOK, Summary: "HPE Primera authentication and discovery succeeded", Authenticated: true, Collection: CollectionMetadata{Method: "HPE Primera system discovery", Protocol: string(ProtocolREST), EndpointCount: 1, PageCount: 1, ResponseBytes: len(body), TLSVerified: !a.Target.HTTP.AllowInsecureTLS, InsecureTransport: a.Target.HTTP.Insecure()}}
}

func (a *PrimeraAdapter) Check(ctx context.Context) HardwareResult {
	started := a.now()
	if a == nil || a.Port == nil {
		return resultFromFailure(a.targetOrEmpty(), "HPE Primera", ProtocolREST, started, FailurePolicy, "primera-port-missing", "HPE Primera read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return resultFromFailure(a.Target, "HPE Primera", ProtocolREST, started, FailurePolicy, "primera-target-invalid", "HPE Primera target configuration is invalid", false)
	}
	r := newResult(a.Target, started, primeraMethod(a.Target.Platform), ProtocolREST)
	r.Vendor = "HPE"
	r.Platform = "Primera/3PAR"
	budget := a.Target.limits().Timeout
	if a.HealthSSH != nil && budget < 120*time.Second {
		budget = 120 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if a.HealthSSH != nil {
		healthCtx, healthCancel := context.WithTimeout(ctx, 90*time.Second)
		output, readErr := a.HealthSSH.RunFabricCommand(healthCtx, CommandThreePARHealth)
		healthCancel()
		findings, parseErr := parseThreePARCheckhealth(output)
		if readErr != nil || parseErr != nil {
			r.Partial = true
			r.addFinding(Finding{Code: "threepar-checkhealth-unavailable", Severity: StatusUnknown, Summary: "อ่าน 3PAR checkhealth ไม่สำเร็จหลังตั้งค่า SSH fingerprint", Detail: "ตรวจสอบการเชื่อมต่อและสิทธิ์ SSH แล้วตรวจใหม่ เทียบกับ checkhealth หน้าเครื่อง", Source: "ssh:checkhealth"})
		} else {
			r.cover("hardware", true, "ssh:checkhealth")
			status := StatusOK
			if len(findings) > 0 {
				status = StatusWarning
			}
			r.setDeviceHealth(status, "ssh:checkhealth")
			for _, finding := range findings {
				r.addFinding(finding)
			}
		}
	}
	if err := a.authenticate(ctx); err != nil {
		r.fail(FailureAuthentication, "primera-authentication", "HPE Primera authentication failed", false)
		r.finalize(a.now())
		return r
	}
	r.Collection.Authenticated = true
	limits := a.Target.limits()
	system, nodeComponent, err := a.readPrimeraEndpoint(ctx, PrimeraSystemEndpoint, &r)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		r.fail(kind, "primera-"+string(kind), message, retryable)
		r.finalize(a.now())
		return r
	}
	if model := stringValue(system, "model"); model != "" {
		r.Model = model
	}
	if r.DeviceHealth == nil {
		r.setDeviceHealth(healthFromValues(stringValue(system, "health", "healthStatus")), "/api/v1/system (health)")
	}
	r.addComponent(nodeComponent)
	r.cover("system", nodeComponent.Status != StatusUnknown, endpointName(PrimeraSystemEndpoint))
	capacity := primeraCapacityStatus(system)
	r.addComponent(ComponentHealth{ID: "capacity", Name: "capacity", Kind: ComponentStorage, Status: capacity, Source: "rest:/api/v1/system", Supported: true})
	if capacity == StatusWarning {
		r.addFinding(Finding{Code: "primera-failed-capacity", Severity: StatusWarning, Summary: "HPE Primera reports failed storage capacity", Source: "/api/v1/system"})
	}

	diskStatus := a.collectPrimeraMembers(ctx, PrimeraDisksEndpoint, limits, "disks", ComponentDisk, &r)
	cpgStatus := a.collectPrimeraMembers(ctx, PrimeraCPGsEndpoint, limits, "cpgs", ComponentStorage, &r)
	endpoints := []PrimeraEndpoint{PrimeraHardwareEndpoint, PrimeraPortsEndpoint, PrimeraVolumesEndpoint}
	if a.HealthSSH != nil {
		endpoints = []PrimeraEndpoint{PrimeraPortsEndpoint, PrimeraVolumesEndpoint}
	}
	for _, endpoint := range endpoints {
		kind := ComponentOther
		if endpoint == PrimeraPortsEndpoint {
			kind = ComponentPort
		}
		a.collectPrimeraMembers(ctx, endpoint, limits, string(endpoint), kind, &r)
	}
	if a.HealthSSH == nil {
		for _, coverage := range r.Coverage {
			if coverage.ID == "hardware" && coverage.Status != StatusOK {
				code, summary, detail := "threepar-checkhealth-fingerprint-unconfirmed", "ไม่มีผล 3PAR checkhealth และยังไม่ได้ยืนยัน SSH fingerprint", "ตรวจสอบและยืนยัน fingerprint ในหน้าตั้งค่า Target แล้วตรวจใหม่ เทียบกับ checkhealth หน้าเครื่อง"
				if strings.TrimSpace(a.Target.SSH.ExpectedFingerprint) != "" {
					code, summary, detail = "threepar-checkhealth-unavailable", "ไม่สามารถเริ่มตรวจ 3PAR checkhealth หลังตั้งค่า SSH fingerprint", "ตรวจสอบการตั้งค่าและสิทธิ์ SSH แล้วตรวจใหม่ เทียบกับ checkhealth หน้าเครื่อง"
				}
				r.addFinding(Finding{Code: code, Severity: StatusUnknown, Summary: summary, Detail: detail, Source: "ssh:checkhealth"})
				break
			}
		}
	}
	storage := WorstStatus(diskStatus, cpgStatus, capacity)
	r.addComponent(ComponentHealth{ID: "storage", Name: "storage", Kind: ComponentStorage, Status: storage, Source: "HPE Primera storage summary", Supported: true})
	overall := WorstStatus(nodeComponent.Status, storage)
	r.addComponent(ComponentHealth{ID: "overall", Name: "overall", Kind: ComponentOverall, Status: overall, Source: "HPE Primera health summary", Supported: true})
	if overall == StatusUnknown {
		r.Partial = true
	}
	r.finalizeKnownHealth(a.now())
	return r
}

func (a *PrimeraAdapter) readPrimeraEndpoint(ctx context.Context, endpoint PrimeraEndpoint, result *HardwareResult) (map[string]any, ComponentHealth, error) {
	response, err := a.Port.GetPrimera(ctx, endpoint, 1)
	result.Collection.EndpointCount++
	if err != nil {
		return nil, ComponentHealth{}, err
	}
	body, err := validateResponse(response, a.Target.limits().MaxResponseSize)
	if err != nil {
		return nil, ComponentHealth{}, err
	}
	object, node, err := parseLegacyPrimeraSystem(body, a.Target.limits())
	if err != nil {
		document, parseErr := parseGenericDocument(body, a.Target.limits().MaxResponseSize, "rest:"+endpointName(endpoint), "HPE", "Primera/3PAR")
		if parseErr != nil || !healthEvidence(document.Components) {
			return nil, ComponentHealth{}, ErrMalformed
		}
		result.mergeDocument(document)
		statuses := []HealthStatus{}
		for _, c := range document.Components {
			statuses = append(statuses, c.Status)
		}
		node = ComponentHealth{ID: "node", Name: "System health", Kind: ComponentOverall, Status: WorstStatus(statuses...), Source: endpointName(endpoint), Supported: true}
	}
	result.Collection.PageCount++
	result.Collection.ResponseBytes += len(body)
	return object, node, nil
}

func (a *PrimeraAdapter) collectPrimeraMembers(ctx context.Context, endpoint PrimeraEndpoint, limits Limits, key string, kind ComponentKind, result *HardwareResult) HealthStatus {
	response, err := a.Port.GetPrimera(ctx, endpoint, 1)
	result.Collection.EndpointCount++
	if err == nil {
		var body []byte
		body, err = validateResponse(response, limits.MaxResponseSize)
		if err == nil {
			components, parseErr := parseLegacyPrimeraMembers(body, limits, key, kind)
			if parseErr != nil {
				document, genericErr := parseGenericDocument(body, limits.MaxResponseSize, "rest:"+endpointName(endpoint), "HPE", "Primera/3PAR", limits.MaxItems)
				if genericErr == nil && healthEvidence(document.Components) {
					components = document.Components
					parseErr = nil
					if document.Truncated || document.HasNext {
						result.Partial = true
					}
				}
			}
			err = parseErr
			if err == nil {
				result.Collection.PageCount++
				result.Collection.ResponseBytes += len(body)
				for _, component := range components {
					result.addComponent(component)
					if component.Status == StatusWarning || component.Status == StatusCritical {
						result.addFinding(Finding{Code: "primera-" + key + "-degraded", Severity: component.Status, Summary: "HPE Primera reports a degraded storage component", Source: "/api/v1/" + key})
					}
				}
				status := StatusOK
				if len(components) > 0 {
					states := make([]HealthStatus, 0, len(components))
					for _, component := range components {
						states = append(states, component.Status)
					}
					status = WorstStatus(states...)
				}
				object, _ := decodeObject(body, limits.MaxResponseSize)
				members := arrayValue(object, "members")
				incomplete := len(members) > limits.MaxItems || nextPage(object)
				if endpoint == PrimeraPortsEndpoint {
					seen := map[string]bool{}
					for _, component := range components {
						if strings.HasPrefix(component.ID, "ports/unknown-") || seen[component.ID] {
							incomplete = true
						}
						seen[component.ID] = true
					}
				}
				if total, exists := object["total"]; exists && integerValue(total) != len(members) {
					incomplete = true
				}
				if incomplete {
					result.Partial = true
				}
				result.cover(string(endpoint), status != StatusUnknown && !incomplete, endpointName(endpoint))
				if endpoint != PrimeraPortsEndpoint {
					result.addComponent(ComponentHealth{ID: key, Name: key, Kind: kind, Status: status, Source: "/api/v1/" + key, Supported: true})
				}
				return status
			}
		}
	}
	kindFailure, message, _ := classifyPortError(err)
	result.Partial = true
	result.addComponent(ComponentHealth{ID: key, Name: key, Kind: kind, Status: StatusUnknown, Source: "/api/v1/" + key, Supported: true})
	result.addFinding(Finding{Code: "primera-" + key + "-" + string(kindFailure), Severity: StatusUnknown, Summary: message, Source: "/api/v1/" + key})
	return StatusUnknown
}

func ParsePrimera(data []byte) (HardwareResult, error) {
	document, err := parseGenericDocument(data, DefaultMaxResponseSize, "primera:fixture", "HPE", "Primera/3PAR")
	if err != nil {
		return HardwareResult{}, err
	}
	r := HardwareResult{SchemaVersion: SchemaVersion, CheckerVersion: CheckerVersion, Vendor: "HPE", Platform: "Primera/3PAR", Status: StatusUnknown, Collection: CollectionMetadata{Method: "HPE Primera parser", Protocol: string(ProtocolREST), Authenticated: true}}
	r.mergeDocument(document)
	r.finalize(time.Time{})
	return r, nil
}

func ParseHPEPrimera(data []byte) (HardwareResult, error) { return ParsePrimera(data) }
func Parse3PAR(data []byte) (HardwareResult, error)       { return ParsePrimera(data) }

type ILOMAdapter struct {
	Target TargetConfig
	Port   ILOMReadPort
	Now    func() time.Time
}

func NewILOMAdapter(target TargetConfig, port ILOMReadPort) *ILOMAdapter {
	return &ILOMAdapter{Target: target, Port: port, Now: time.Now}
}

func NewOracleILOMAdapter(target TargetConfig, port ILOMReadPort) *ILOMAdapter {
	return NewILOMAdapter(target, port)
}

func (a *ILOMAdapter) TestConnection(ctx context.Context) ConnectionResult {
	if a == nil || a.Port == nil {
		return connectionFromFailure(FailurePolicy, "ilom-port-missing", "Oracle ILOM read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return connectionFromFailure(FailurePolicy, "ilom-target-invalid", "Oracle ILOM target configuration is invalid", false)
	}
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	limits := a.Target.limits()
	var responseBytes int
	for _, endpoint := range []ILOMEndpoint{ILOMRootEndpoint, ILOMSystemEndpoint} {
		response, err := a.Port.GetILOM(ctx, endpoint, 1)
		if err != nil {
			kind, message, retryable := classifyPortError(err)
			return connectionFromFailure(kind, "ilom-connection", message, retryable)
		}
		body, err := validateResponse(response, limits.MaxResponseSize)
		if err != nil {
			kind, message, retryable := classifyPortError(err)
			return connectionFromFailure(kind, "ilom-connection", message, retryable)
		}
		if _, err := decodeObject(body, limits.MaxResponseSize); err != nil {
			return connectionFromFailure(FailureMalformed, "ilom-system-malformed", "Oracle ILOM discovery returned malformed data", false)
		}
		responseBytes += len(body)
	}
	return ConnectionResult{Status: StatusOK, Summary: "Oracle ILOM system discovery succeeded", Authenticated: true, Collection: CollectionMetadata{Method: "Oracle ILOM system discovery", Protocol: string(ProtocolREST), EndpointCount: 2, PageCount: 2, ResponseBytes: responseBytes, TLSVerified: !a.Target.HTTP.AllowInsecureTLS, InsecureTransport: a.Target.HTTP.Insecure()}}
}

func (a *ILOMAdapter) Check(ctx context.Context) HardwareResult {
	started := a.now()
	if a == nil || a.Port == nil {
		return resultFromFailure(a.targetOrEmpty(), "Oracle ILOM", ProtocolREST, started, FailurePolicy, "ilom-port-missing", "Oracle ILOM read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return resultFromFailure(a.Target, "Oracle ILOM", ProtocolREST, started, FailurePolicy, "ilom-target-invalid", "Oracle ILOM target configuration is invalid", false)
	}
	r := newResult(a.Target, started, "Oracle ILOM REST", ProtocolREST)
	r.Vendor = "Oracle"
	r.Platform = "ILOM"
	r.Collection.Authenticated = true
	ctx, cancel := context.WithTimeout(ctx, redfishCollectionBudget(a.Target.limits().Timeout))
	defer cancel()
	limits := a.Target.limits()
	endpoints := []ILOMEndpoint{ILOMRootEndpoint, ILOMSystemEndpoint, ILOMProcessorsEndpoint, ILOMMemoryEndpoint, ILOMPowerEndpoint, ILOMFansEndpoint, ILOMTemperaturesEndpoint, ILOMStorageEndpoint}
	systemTargetsKnown, systemHasTemperatures, coolingTemperatures := false, false, false
	for _, endpoint := range endpoints {
		if endpoint == ILOMTemperaturesEndpoint && systemTargetsKnown && !systemHasTemperatures && coolingTemperatures {
			continue
		}
		r.Collection.EndpointCount++
		requestCtx, requestCancel := context.WithTimeout(ctx, limits.Timeout)
		response, err := a.Port.GetILOM(requestCtx, endpoint, 1)
		requestCancel()
		if err != nil {
			a.recordILOMOptionalFailure(&r, endpoint, err)
			if endpoint == ILOMRootEndpoint || endpoint == ILOMSystemEndpoint {
				kind, message, retryable := classifyPortError(err)
				r.fail(kind, "ilom-"+string(kind), message, retryable)
				break
			}
			continue
		}
		body, err := validateResponse(response, limits.MaxResponseSize)
		if err != nil {
			a.recordILOMOptionalFailure(&r, endpoint, err)
			if endpoint == ILOMRootEndpoint || endpoint == ILOMSystemEndpoint {
				kind, message, retryable := classifyPortError(err)
				r.fail(kind, "ilom-"+string(kind), message, retryable)
				break
			}
			continue
		}
		object, err := decodeObject(body, limits.MaxResponseSize)
		if err != nil {
			a.recordILOMOptionalFailure(&r, endpoint, err)
			if endpoint == ILOMRootEndpoint || endpoint == ILOMSystemEndpoint {
				r.fail(FailureMalformed, "ilom-system-malformed", "Oracle ILOM discovery returned malformed data", false)
				break
			}
			continue
		}
		r.Collection.PageCount++
		r.Collection.ResponseBytes += len(body)
		if endpoint == ILOMRootEndpoint {
			continue
		}
		if endpoint == ILOMSystemEndpoint {
			if model := stringValue(object, "model", "Model"); model != "" {
				r.Model = model
			}
			r.setDeviceHealth(normalizeLegacyILOMStatus(stringValue(object, "health", "Health")), endpoint.ReviewedPath()+" (health)")
			_, systemTargetsKnown = object["Targets"].([]any)
			systemHasTemperatures = ilomHasTarget(object, "Temperatures")
		}
		if endpoint == ILOMFansEndpoint {
			_, inlet := object["inlet_temp"].(json.Number)
			_, outlet := object["exhaust_temp"].(json.Number)
			status := normalizeLegacyILOMStatus(stringValue(object, "health"))
			if inlet && outlet && status != StatusUnknown {
				coolingTemperatures = true
				r.cover("temperatures", true, endpointName(endpoint))
				r.addComponent(ComponentHealth{ID: "cooling-temperature", Name: "Cooling temperature", Kind: ComponentTemperature, Status: status, State: stringValue(object, "health"), Details: "Cooling health with inlet and exhaust temperature readings", Source: endpointName(endpoint), Supported: true})
			}
		}
		inventoryAdvertised := a.collectILOMAdvertisedItems(ctx, object, endpoint, limits, &r)
		statuses, healthErr := parseLegacyILOMHealth(body, limits)
		if healthErr != nil {
			a.recordILOMOptionalFailure(&r, endpoint, healthErr)
			if endpoint == ILOMSystemEndpoint {
				r.fail(FailureMalformed, "ilom-system-malformed", "Oracle ILOM health response was malformed", false)
				break
			}
			continue
		}
		if len(statuses) > 0 {
			name, kind := ilomComponent(endpoint)
			if inventoryAdvertised {
				kind = ComponentOther
			}
			status := WorstStatus(statuses...)
			r.cover(string(endpoint), status != StatusUnknown && !nextPage(object) && !legacyPayloadTruncated(object, limits.MaxItems), endpointName(endpoint))
			r.addComponent(ComponentHealth{ID: name, Name: name, Kind: kind, Status: status, Source: endpointName(endpoint), Supported: true})
			if status == StatusUnknown {
				r.Partial = true
			} else if status == StatusWarning || status == StatusCritical {
				r.addFinding(Finding{Code: "ilom-" + string(endpoint) + "-degraded", Severity: status, Summary: "Oracle ILOM reports a degraded system component", Source: endpointName(endpoint)})
			}
			continue
		}
		document, parseErr := parseGenericDocument(body, limits.MaxResponseSize, displaySource(ProtocolREST, endpointName(endpoint)), "Oracle", "ILOM", limits.MaxItems)
		if parseErr == nil {
			r.mergeDocument(document)
			r.cover(string(endpoint), healthEvidence(document.Components) && !document.HasNext && !document.Truncated, endpointName(endpoint))
		} else if endpoint != ILOMSystemEndpoint {
			a.recordILOMOptionalFailure(&r, endpoint, parseErr)
		}
	}
	if r.Collection.PageCount == 0 && r.Failure == nil {
		r.fail(FailureMalformed, "ilom-no-evidence", "Oracle ILOM returned no usable health evidence", false)
	}
	r.finalizeKnownHealth(a.now())
	return r
}

func (a *ILOMAdapter) recordILOMOptionalFailure(result *HardwareResult, endpoint ILOMEndpoint, err error) {
	kind, message, _ := classifyPortError(err)
	result.Partial = true
	result.addFinding(Finding{Code: "ilom-" + string(endpoint) + "-" + string(kind), Severity: StatusUnknown, Summary: message, Source: endpointName(endpoint)})
}

func ilomComponent(endpoint ILOMEndpoint) (string, ComponentKind) {
	switch endpoint {
	case ILOMProcessorsEndpoint:
		return "cpu", ComponentCPU
	case ILOMMemoryEndpoint:
		return "memory", ComponentMemory
	case ILOMPowerEndpoint:
		return "power", ComponentPower
	case ILOMFansEndpoint:
		return "fan", ComponentFan
	case ILOMStorageEndpoint:
		return "storage", ComponentStorage
	default:
		return "overall", ComponentOverall
	}
}

func ParseILOM(data []byte) (HardwareResult, error) {
	r := HardwareResult{SchemaVersion: SchemaVersion, CheckerVersion: CheckerVersion, Vendor: "Oracle", Platform: "ILOM", Status: StatusUnknown, Collection: CollectionMetadata{Method: "Oracle ILOM parser", Protocol: string(ProtocolREST), Authenticated: true}}
	statuses, healthErr := parseLegacyILOMHealth(data, Limits{})
	if healthErr != nil {
		return HardwareResult{}, healthErr
	}
	document, documentErr := parseGenericDocument(data, DefaultMaxResponseSize, "ilom:fixture", "Oracle", "ILOM")
	if documentErr == nil {
		r.mergeDocument(document)
	}
	if len(statuses) > 0 {
		r.addComponent(ComponentHealth{ID: "overall", Name: "overall", Kind: ComponentOverall, Status: WorstStatus(statuses...), Source: "ilom:fixture", Supported: true})
	}
	if len(statuses) == 0 && documentErr != nil {
		return HardwareResult{}, documentErr
	}
	r.finalizeKnownHealth(time.Time{})
	return r, nil
}

func ParseOracleILOM(data []byte) (HardwareResult, error) { return ParseILOM(data) }

func (a *PrimeraAdapter) now() time.Time {
	if a != nil && a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *PrimeraAdapter) targetOrEmpty() TargetConfig {
	if a == nil {
		return TargetConfig{ID: "unknown", Name: "unknown", Address: "https://invalid", Platform: PlatformPrimera}
	}
	return a.Target
}

func (a *ILOMAdapter) now() time.Time {
	if a != nil && a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *ILOMAdapter) targetOrEmpty() TargetConfig {
	if a == nil {
		return TargetConfig{ID: "unknown", Name: "unknown", Address: "https://invalid", Platform: PlatformOracleILOM}
	}
	return a.Target
}

func primeraMethod(platform Platform) string {
	if platform == PlatformThreePAR {
		return "HPE 3PAR REST"
	}
	return "HPE Primera REST"
}
