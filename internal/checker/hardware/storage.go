package hardware

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type ONTAPAdapter struct {
	Target TargetConfig
	Port   ONTAPReadPort
	Now    func() time.Time
}

func NewONTAPAdapter(target TargetConfig, port ONTAPReadPort) *ONTAPAdapter {
	return &ONTAPAdapter{Target: target, Port: port, Now: time.Now}
}

func (a *ONTAPAdapter) TestConnection(ctx context.Context) ConnectionResult {
	if a == nil || a.Port == nil {
		return connectionFromFailure(FailurePolicy, "ontap-port-missing", "ONTAP read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return connectionFromFailure(FailurePolicy, "ontap-target-invalid", "ONTAP target configuration is invalid", false)
	}
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	response, err := a.Port.GetONTAP(ctx, ONTAPClusterEndpoint, 1)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "ontap-connection", message, retryable)
	}
	body, err := validateResponse(response, a.Target.limits().MaxResponseSize)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "ontap-connection", message, retryable)
	}
	if _, err := parseLegacyONTAPStatuses(body, a.Target.limits()); err != nil {
		return connectionFromFailure(FailureMalformed, "ontap-cluster-malformed", "ONTAP cluster discovery returned malformed data", false)
	}
	return ConnectionResult{Status: StatusOK, Summary: "ONTAP cluster discovery succeeded", Authenticated: true, Collection: CollectionMetadata{Method: "ONTAP cluster discovery", Protocol: string(ProtocolREST), EndpointCount: 1, PageCount: 1, ResponseBytes: len(body), TLSVerified: !a.Target.HTTP.AllowInsecureTLS, InsecureTransport: a.Target.HTTP.Insecure()}}
}

func (a *ONTAPAdapter) Check(ctx context.Context) HardwareResult {
	started := a.now()
	if a == nil || a.Port == nil {
		return resultFromFailure(a.targetOrEmpty(), "ONTAP", ProtocolREST, started, FailurePolicy, "ontap-port-missing", "ONTAP read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return resultFromFailure(a.Target, "ONTAP", ProtocolREST, started, FailurePolicy, "ontap-target-invalid", "ONTAP target configuration is invalid", false)
	}
	r := newResult(a.Target, started, "ONTAP REST", ProtocolREST)
	r.Vendor = "NetApp"
	r.Platform = "ONTAP"
	r.Collection.Authenticated = true
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	limits := a.Target.limits()
	healthCtx, healthCancel := context.WithTimeout(ctx, min(limits.Timeout, 4*time.Second))
	healthResponse, healthErr := a.Port.GetONTAP(healthCtx, ONTAPSystemHealthEndpoint, 1)
	healthCancel()
	r.Collection.EndpointCount++
	if healthErr == nil {
		if body, err := validateResponse(healthResponse, limits.MaxResponseSize); err == nil {
			r.Collection.PageCount++
			r.Collection.ResponseBytes += len(body)
			r.setDeviceHealth(ontapSystemHealthStatus(body, limits.MaxResponseSize), ONTAPSystemHealthEndpoint.ReviewedPath())
		}
	}
	endpoints := []ONTAPEndpoint{ONTAPClusterEndpoint, ONTAPNodesEndpoint, ONTAPVolumesEndpoint, ONTAPDisksEndpoint}
	for _, endpoint := range endpoints {
		pages, bytes, truncated, err := a.collectEndpoint(ctx, endpoint, limits, &r)
		r.Collection.EndpointCount++
		r.Collection.PageCount += pages
		r.Collection.ResponseBytes += bytes
		if truncated {
			r.Partial = true
			r.addFinding(Finding{Code: "ontap-pagination-truncated", Severity: StatusUnknown, Summary: "ONTAP collection was bounded by the page limit", Source: endpointName(endpoint)})
		}
		if err == nil {
			continue
		}
		if isNotFound(err) && endpoint != ONTAPClusterEndpoint {
			r.addMissing(string(endpoint))
			continue
		}
		kind, message, retryable := classifyPortError(err)
		if kind == FailureUnsupported {
			r.addUnsupported(string(endpoint))
		}
		if kind == FailureAuthentication {
			r.fail(kind, "ontap-"+string(kind), message, retryable)
			break
		}
		r.Partial = true
		r.addFinding(Finding{Code: "ontap-" + string(endpoint) + "-" + string(kind), Severity: StatusUnknown, Summary: message, Source: endpointName(endpoint)})
	}
	if r.Collection.PageCount == 0 && r.Failure == nil {
		r.fail(FailureMalformed, "ontap-no-evidence", "ONTAP returned no usable health evidence", false)
	}
	r.finalizeKnownHealth(a.now())
	return r
}

func (a *ONTAPAdapter) now() time.Time {
	if a != nil && a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *ONTAPAdapter) targetOrEmpty() TargetConfig {
	if a == nil {
		return TargetConfig{ID: "unknown", Name: "unknown", Address: "https://invalid", Platform: PlatformONTAP, Protocol: ProtocolREST}
	}
	return a.Target
}

func (a *ONTAPAdapter) collectEndpoint(ctx context.Context, endpoint ONTAPEndpoint, limits Limits, result *HardwareResult) (pages, responseBytes int, truncated bool, err error) {
	response, fetchErr := a.Port.GetONTAP(ctx, endpoint, 1)
	if fetchErr != nil {
		return 0, 0, false, fetchErr
	}
	body, responseErr := validateResponse(response, limits.MaxResponseSize)
	if responseErr != nil {
		return 0, 0, false, responseErr
	}
	statuses, parseErr := parseLegacyONTAPStatuses(body, limits)
	if parseErr != nil {
		return 0, 0, false, parseErr
	}
	status := WorstStatus(statuses...)
	object, _ := decodeObject(body, limits.MaxResponseSize)
	if endpoint == ONTAPClusterEndpoint && result.DeviceHealth == nil {
		status := normalizeLegacyONTAPStatus(stringValue(object, "health", "healthy"))
		if healthy, ok := object["health"].(bool); ok {
			status = StatusCritical
			if healthy {
				status = StatusOK
			}
		}
		result.setDeviceHealth(status, "/api/cluster (health)")
	}
	incomplete := nextPage(object) || len(arrayValue(object, "records")) > limits.MaxItems
	records, isCollection := object["records"].([]any)
	if isCollection && len(records) == 0 {
		incomplete = true
	}
	if count, present := object["num_records"]; present && integerValue(count) != len(records) {
		incomplete = true
	}
	if isCollection {
		seen := map[string]bool{}
		for _, item := range boundedItems(records, limits.MaxItems) {
			record, ok := item.(map[string]any)
			if !ok {
				incomplete = true
				continue
			}
			id := stringValue(record, "uuid", "name")
			name := stringValue(record, "name", "uuid")
			if id == "" || seen[id] {
				incomplete = true
				continue
			}
			seen[id] = true
			encoded, _ := json.Marshal(record)
			memberStatuses, memberErr := parseLegacyONTAPStatuses(encoded, limits)
			memberStatus := StatusUnknown
			if memberErr == nil {
				memberStatus = WorstStatus(memberStatuses...)
			}
			if endpoint == ONTAPDisksEndpoint {
				memberStatus = WorstStatus(memberStatus, ontapDiskFault(record))
			}
			if memberStatus == StatusUnknown {
				incomplete = true
			}
			result.addComponent(ComponentHealth{ID: string(endpoint) + "/" + id, Name: name, Kind: ontapComponentKind(endpoint), Status: memberStatus, State: stringValue(record, "state"), Source: displaySource(ProtocolREST, endpointName(endpoint)), Supported: true})
			status = WorstStatus(status, memberStatus)
		}
	}
	if incomplete {
		result.Partial = true
	}
	result.cover(string(endpoint), status != StatusUnknown && !incomplete, endpointName(endpoint))
	kind := ontapComponentKind(endpoint)
	name := string(endpoint)
	if !isCollection {
		result.addComponent(ComponentHealth{ID: name, Name: name, Kind: kind, Status: status, Source: displaySource(ProtocolREST, endpointName(endpoint)), Supported: true})
	}
	if status == StatusUnknown {
		result.Partial = true
	} else if status != StatusOK {
		result.addFinding(Finding{Code: "ontap-" + name + "-degraded", Severity: status, Summary: "ONTAP reports a degraded system component", Source: endpointName(endpoint)})
	}
	return 1, len(body), false, nil
}

func ontapSystemHealthStatus(body []byte, maxBytes int) HealthStatus {
	object, err := decodeObject(body, maxBytes)
	if err != nil || nextPage(object) {
		return StatusUnknown
	}
	if records, isCollection := object["records"].([]any); isCollection {
		if len(records) != 1 || (object["num_records"] != nil && integerValue(object["num_records"]) != 1) {
			return StatusUnknown
		}
		object, _ = records[0].(map[string]any)
	}
	switch strings.ToLower(stringValue(object, "status")) {
	case "ok":
		return StatusOK
	case "ok-with-suppressed", "degraded":
		return StatusWarning
	case "unreachable":
		return StatusUnknown
	default:
		return StatusUnknown
	}
}

func ontapDiskFault(record map[string]any) HealthStatus {
	if value, exists := record["error"]; exists && value != nil {
		switch v := value.(type) {
		case []any:
			if len(v) > 0 {
				return StatusCritical
			}
		case map[string]any:
			if len(v) > 0 {
				return StatusCritical
			}
		default:
			return StatusUnknown
		}
	}
	if value, exists := record["outage"]; exists && value != nil {
		o, ok := value.(map[string]any)
		if !ok {
			return StatusUnknown
		}
		if failed, exists := o["persistently_failed"]; exists {
			b, ok := failed.(bool)
			if !ok {
				return StatusUnknown
			}
			if b {
				return StatusCritical
			}
		}
		if reason, exists := o["reason"]; exists && reason != nil {
			if obj, ok := reason.(map[string]any); !ok || len(obj) > 0 {
				return StatusCritical
			}
		}
	}
	return StatusOK
}

func ParseONTAP(data []byte) (HardwareResult, error) {
	r := HardwareResult{SchemaVersion: SchemaVersion, CheckerVersion: CheckerVersion, Vendor: "NetApp", Platform: "ONTAP", Status: StatusUnknown, Collection: CollectionMetadata{Method: "ONTAP parser", Protocol: string(ProtocolREST), Authenticated: true}}
	statuses, legacyErr := parseLegacyONTAPStatuses(data, Limits{})
	if legacyErr == nil {
		status := WorstStatus(statuses...)
		r.addComponent(ComponentHealth{ID: "cluster", Name: "cluster", Kind: ComponentController, Status: status, Source: "ontap:fixture", Supported: true})
		r.finalizeKnownHealth(time.Time{})
		return r, nil
	}
	document, err := parseGenericDocument(data, DefaultMaxResponseSize, "ontap:fixture", "NetApp", "ONTAP")
	if err != nil {
		return HardwareResult{}, err
	}
	r.mergeDocument(document)
	r.finalizeKnownHealth(time.Time{})
	return r, nil
}

func ontapComponentKind(endpoint ONTAPEndpoint) ComponentKind {
	switch endpoint {
	case ONTAPNodesEndpoint:
		return ComponentController
	case ONTAPVolumesEndpoint:
		return ComponentVolume
	case ONTAPDisksEndpoint:
		return ComponentDisk
	default:
		return ComponentOverall
	}
}

type LenovoAdapter struct {
	Target TargetConfig
	Port   LenovoReadPort
	Now    func() time.Time
}

func NewLenovoAdapter(target TargetConfig, port LenovoReadPort) *LenovoAdapter {
	return &LenovoAdapter{Target: target, Port: port, Now: time.Now}
}

func NewLenovoStorageAdapter(target TargetConfig, port LenovoReadPort) *LenovoAdapter {
	return NewLenovoAdapter(target, port)
}

func (a *LenovoAdapter) TestConnection(ctx context.Context) ConnectionResult {
	if a == nil || a.Port == nil {
		return connectionFromFailure(FailurePolicy, "lenovo-port-missing", "Lenovo storage read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return connectionFromFailure(FailurePolicy, "lenovo-target-invalid", "Lenovo storage target configuration is invalid", false)
	}
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	response, err := a.Port.GetLenovo(ctx, LenovoSystemsEndpoint, 1)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "lenovo-connection", message, retryable)
	}
	body, err := validateResponse(response, a.Target.limits().MaxResponseSize)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "lenovo-connection", message, retryable)
	}
	var parseErr error
	if a.Target.Platform == PlatformLenovoDE {
		_, parseErr = parseLegacyLenovoDE(body, a.Target.limits())
	}
	if parseErr != nil || a.Target.Platform != PlatformLenovoDE {
		_, parseErr = parseGenericDocument(body, a.Target.limits().MaxResponseSize, "lenovo:/devmgr/v2/storage-systems", "Lenovo", a.platformName())
	}
	if parseErr != nil {
		return connectionFromFailure(FailureMalformed, "lenovo-system-malformed", "Lenovo storage discovery returned malformed data", false)
	}
	return ConnectionResult{Status: StatusOK, Summary: "Lenovo storage discovery succeeded", Authenticated: true, Collection: CollectionMetadata{Method: "Lenovo storage discovery", Protocol: string(ProtocolREST), EndpointCount: 1, PageCount: 1, ResponseBytes: len(body), TLSVerified: !a.Target.HTTP.AllowInsecureTLS, InsecureTransport: a.Target.HTTP.Insecure()}}
}

func (a *LenovoAdapter) Check(ctx context.Context) HardwareResult {
	started := a.now()
	if a == nil || a.Port == nil {
		return resultFromFailure(a.targetOrEmpty(), "Lenovo storage", ProtocolREST, started, FailurePolicy, "lenovo-port-missing", "Lenovo storage read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return resultFromFailure(a.Target, "Lenovo storage", ProtocolREST, started, FailurePolicy, "lenovo-target-invalid", "Lenovo storage target configuration is invalid", false)
	}
	r := newResult(a.Target, started, "Lenovo storage REST", ProtocolREST)
	r.Vendor = "Lenovo"
	r.Platform = a.platformName()
	r.Collection.Authenticated = true
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	limits := a.Target.limits()
	endpoints := []LenovoEndpoint{LenovoSystemsEndpoint, LenovoSystemHealthEndpoint, LenovoControllersEndpoint, LenovoDrivesEndpoint, LenovoPoolsEndpoint, LenovoVolumesEndpoint, LenovoFirmwareEndpoint}
	if a.Target.Platform == PlatformLenovoDE {
		endpoints = []LenovoEndpoint{LenovoSystemsEndpoint}
	}
	for _, endpoint := range endpoints {
		if a.Target.Platform == PlatformLenovoDE {
			response, fetchErr := a.Port.GetLenovo(ctx, endpoint, 1)
			r.Collection.EndpointCount++
			if fetchErr != nil {
				kind, message, retryable := classifyPortError(fetchErr)
				r.fail(kind, "lenovo-"+string(kind), message, retryable)
				break
			}
			body, responseErr := validateResponse(response, limits.MaxResponseSize)
			if responseErr != nil {
				kind, message, retryable := classifyPortError(responseErr)
				r.fail(kind, "lenovo-"+string(kind), message, retryable)
				break
			}
			result, decodeErr := decodeAny(body, limits.MaxResponseSize)
			if decodeErr == nil {
				r.setDeviceHealth(lenovoArrayDeviceStatus(result, limits.MaxItems), LenovoSystemsEndpoint.ReviewedPath()+" (array status)")
			}
			if port, ok := a.Port.(LenovoMemberReadPort); ok {
				a.collectLenovoDEDiscovered(ctx, port, body, limits, &r)
				r.Collection.PageCount++
				r.Collection.ResponseBytes += len(body)
				continue
			}
			components, parseErr := parseLegacyLenovoDE(body, limits)
			if parseErr == nil {
				r.cover(string(endpoint), healthEvidence(components), endpointName(endpoint))
				if object, decodeErr := decodeAny(body, limits.MaxResponseSize); decodeErr == nil && legacyPayloadTruncated(object, limits.MaxItems) {
					r.Partial = true
				}
				for _, component := range components {
					r.addComponent(component)
					if component.Status == StatusWarning || component.Status == StatusCritical {
						r.addFinding(Finding{Code: "lenovo-array-degraded", Severity: component.Status, Summary: "Lenovo DE reports a degraded array component", Source: endpointName(endpoint)})
					}
				}
				r.Collection.PageCount++
				r.Collection.ResponseBytes += len(body)
				continue
			}
			document, genericErr := parseGenericDocument(body, limits.MaxResponseSize, displaySource(ProtocolREST, endpointName(endpoint)), "Lenovo", a.platformName(), limits.MaxItems)
			if genericErr != nil {
				r.fail(FailureMalformed, "lenovo-system-malformed", "Lenovo storage response contained no recognizable array health", false)
				break
			}
			r.mergeDocument(document)
			r.Collection.PageCount++
			r.Collection.ResponseBytes += len(body)
			continue
		}
		pages, bytes, truncated, err := a.collectEndpoint(ctx, endpoint, limits, &r)
		r.Collection.EndpointCount++
		r.Collection.PageCount += pages
		r.Collection.ResponseBytes += bytes
		if truncated {
			r.Partial = true
			r.Collection.Truncated = true
			r.addFinding(Finding{Code: "lenovo-pagination-truncated", Severity: StatusUnknown, Summary: "Lenovo storage collection was bounded by the page limit", Source: endpointName(endpoint)})
		}
		if err == nil {
			continue
		}
		if isNotFound(err) && endpoint != LenovoSystemsEndpoint {
			r.addMissing(string(endpoint))
			continue
		}
		kind, message, retryable := classifyPortError(err)
		if kind == FailureUnsupported {
			r.addUnsupported(string(endpoint))
		}
		if endpoint == LenovoSystemsEndpoint {
			r.fail(kind, "lenovo-"+string(kind), message, retryable)
			break
		}
		r.Partial = true
		r.addFinding(Finding{Code: "lenovo-" + string(endpoint) + "-" + string(kind), Severity: StatusUnknown, Summary: message, Source: endpointName(endpoint)})
	}
	if r.Collection.PageCount == 0 && r.Failure == nil {
		r.fail(FailureMalformed, "lenovo-no-evidence", "Lenovo storage returned no usable health evidence", false)
	}
	if a.Target.Platform == PlatformLenovoDE {
		r.finalizeKnownHealth(a.now())
	} else {
		r.finalize(a.now())
	}
	return r
}

func (a *LenovoAdapter) collectEndpoint(ctx context.Context, endpoint LenovoEndpoint, limits Limits, result *HardwareResult) (pages, responseBytes int, truncated bool, err error) {
	for page := 1; page <= limits.MaxPages; page++ {
		response, fetchErr := a.Port.GetLenovo(ctx, endpoint, page)
		if fetchErr != nil {
			return pages, responseBytes, truncated, fetchErr
		}
		body, responseErr := validateResponse(response, limits.MaxResponseSize)
		if responseErr != nil {
			return pages, responseBytes, truncated, responseErr
		}
		if page == 1 && (endpoint == LenovoSystemHealthEndpoint || endpoint == LenovoSystemsEndpoint) {
			if object, err := decodeObject(body, limits.MaxResponseSize); err == nil && !nextPage(object) {
				result.setDeviceHealth(normalizeLegacyArrayStatus(stringValue(object, "health", "healthStatus", "status")), endpoint.ReviewedPath())
			}
		}
		document, parseErr := parseGenericDocument(body, limits.MaxResponseSize, displaySource(ProtocolREST, endpointName(endpoint)), "Lenovo", a.platformName(), limits.MaxItems)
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

func lenovoArrayDeviceStatus(value any, maxItems int) HealthStatus {
	if object, ok := value.(map[string]any); ok {
		if nextPage(object) {
			return StatusUnknown
		}
		if records, ok := object["records"].([]any); ok {
			if count, present := object["num_records"]; present && integerValue(count) != len(records) {
				return StatusUnknown
			}
			value = records
		} else {
			return normalizeLegacyArrayStatus(stringValue(object, "status", "health", "Health"))
		}
	}
	items, ok := value.([]any)
	if !ok || len(items) > maxItems {
		return StatusUnknown
	}
	var statuses []HealthStatus
	for _, item := range items {
		record, _ := item.(map[string]any)
		statuses = append(statuses, normalizeLegacyArrayStatus(stringValue(record, "status", "health", "Health")))
	}
	return completeDeviceStatus(statuses)
}

func (a *LenovoAdapter) platformName() string {
	if a != nil && a.Target.Platform == PlatformLenovoThinkSystem {
		return "ThinkSystem"
	}
	return "Lenovo DE"
}

func (a *LenovoAdapter) now() time.Time {
	if a != nil && a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *LenovoAdapter) targetOrEmpty() TargetConfig {
	if a == nil {
		return TargetConfig{ID: "unknown", Name: "unknown", Address: "https://invalid", Platform: PlatformLenovoDE}
	}
	return a.Target
}

func ParseLenovo(data []byte) (HardwareResult, error) {
	return parseLenovoWithPlatform(data, "Lenovo DE")
}

func ParseLenovoDE(data []byte) (HardwareResult, error) {
	return parseLenovoWithPlatform(data, "Lenovo DE")
}

func ParseThinkSystem(data []byte) (HardwareResult, error) {
	return parseLenovoWithPlatform(data, "ThinkSystem")
}

func ParseLenovoThinkSystem(data []byte) (HardwareResult, error) {
	return ParseThinkSystem(data)
}

func parseLenovoWithPlatform(data []byte, platform string) (HardwareResult, error) {
	if platform == "Lenovo DE" {
		if components, err := parseLegacyLenovoDE(data, Limits{}); err == nil {
			r := HardwareResult{SchemaVersion: SchemaVersion, CheckerVersion: CheckerVersion, Vendor: "Lenovo", Platform: platform, Status: StatusUnknown, Collection: CollectionMetadata{Method: "Lenovo DE parser", Protocol: string(ProtocolREST), Authenticated: true}}
			for _, component := range components {
				r.addComponent(component)
			}
			r.finalizeKnownHealth(time.Time{})
			return r, nil
		}
	}
	document, err := parseGenericDocument(data, DefaultMaxResponseSize, "lenovo:fixture", "Lenovo", platform)
	if err != nil {
		return HardwareResult{}, err
	}
	r := HardwareResult{SchemaVersion: SchemaVersion, CheckerVersion: CheckerVersion, Vendor: "Lenovo", Platform: platform, Status: StatusUnknown, Collection: CollectionMetadata{Method: "Lenovo parser", Protocol: string(ProtocolREST), Authenticated: true}}
	r.mergeDocument(document)
	r.finalize(time.Time{})
	return r, nil
}

func (a *LenovoAdapter) unsupportedVersion(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.Contains(value, "unsupported") || strings.Contains(value, "legacy-only")
}
