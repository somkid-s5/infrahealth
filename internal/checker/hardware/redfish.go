package hardware

import (
	"context"
	"errors"
	"time"
)

type RedfishAdapter struct {
	Target TargetConfig
	Port   RedfishReadPort
	Now    func() time.Time
}

// Timeout is a per-request limit; discovery can require many bounded reads.
func redfishCollectionBudget(timeout time.Duration) time.Duration {
	if timeout > 200*time.Second {
		return 10 * time.Minute
	}
	return 3 * timeout
}

func redfishTargetBudget(platform Platform, timeout time.Duration) time.Duration {
	if platform != PlatformLenovoXCC {
		return redfishCollectionBudget(timeout)
	}
	if timeout > 200*time.Second {
		return 30 * time.Minute
	}
	return 9 * timeout
}

func NewRedfishAdapter(target TargetConfig, port RedfishReadPort) *RedfishAdapter {
	return &RedfishAdapter{Target: target, Port: port, Now: time.Now}
}

// NewServerHardwareAdapter is the explicit iLO/XCC/Redfish entry point used by
// the Hardware checker. iLO and XCC are Redfish implementations with different
// identity hints, not separate write-capable clients.
func NewServerHardwareAdapter(target TargetConfig, port RedfishReadPort) *RedfishAdapter {
	return NewRedfishAdapter(target, port)
}

func (a *RedfishAdapter) TestConnection(ctx context.Context) ConnectionResult {
	if a == nil || a.Port == nil {
		return connectionFromFailure(FailurePolicy, "redfish-port-missing", "Redfish read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return connectionFromFailure(FailurePolicy, "redfish-target-invalid", "Redfish target configuration is invalid", false)
	}
	ctx, cancel := context.WithTimeout(ctx, a.Target.limits().Timeout)
	defer cancel()
	response, err := a.Port.GetRedfish(ctx, RedfishServiceRootEndpoint, 1)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "redfish-connection", message, retryable)
	}
	body, err := validateResponse(response, a.Target.limits().MaxResponseSize)
	if err != nil {
		kind, message, retryable := classifyPortError(err)
		return connectionFromFailure(kind, "redfish-connection", message, retryable)
	}
	object, err := decodeObject(body, a.Target.limits().MaxResponseSize)
	if err != nil {
		return connectionFromFailure(FailureMalformed, "redfish-root-malformed", "Redfish service discovery returned malformed data", false)
	}
	if stringValue(object, "RedfishVersion", "redfishVersion", "Name", "name") == "" && objectValue(object, "Systems", "systems") == nil {
		return connectionFromFailure(FailureUnsupported, "redfish-service-unsupported", "Redfish service discovery is unsupported", false)
	}
	return ConnectionResult{Status: StatusOK, Summary: "Redfish service discovery succeeded", Authenticated: true, Collection: CollectionMetadata{Method: "Redfish service discovery", Protocol: string(ProtocolRedfish), EndpointCount: 1, PageCount: 1, ResponseBytes: len(body), TLSVerified: !a.Target.HTTP.AllowInsecureTLS, InsecureTransport: a.Target.HTTP.Insecure()}}
}

func (a *RedfishAdapter) Check(ctx context.Context) HardwareResult {
	started := a.now()
	if a == nil || a.Port == nil {
		return resultFromFailure(a.targetOrEmpty(), "Redfish", ProtocolRedfish, started, FailurePolicy, "redfish-port-missing", "Redfish read port is not configured", false)
	}
	if err := a.Target.Validate(); err != nil {
		return resultFromFailure(a.Target, "Redfish", ProtocolRedfish, started, FailurePolicy, "redfish-target-invalid", "Redfish target configuration is invalid", false)
	}
	r := newResult(a.Target, started, redfishMethod(a.Target.Platform), ProtocolRedfish)
	r.Collection.Authenticated = true
	limits := a.Target.limits()
	ctx, cancel := context.WithTimeout(ctx, redfishTargetBudget(a.Target.Platform, limits.Timeout))
	defer cancel()
	if port, ok := a.Port.(RedfishResourceReadPort); ok {
		a.checkDiscovered(ctx, port, &r)
		r.finalize(a.now())
		return r
	}
	required := map[RedfishEndpoint]bool{RedfishServiceRootEndpoint: true}
	endpoints := []RedfishEndpoint{
		RedfishServiceRootEndpoint, RedfishSystemsEndpoint, RedfishSystemEndpoint,
		RedfishProcessorsEndpoint, RedfishMemoryEndpoint, RedfishPowerEndpoint,
		RedfishThermalEndpoint, RedfishStorageEndpoint, RedfishFirmwareEndpoint,
	}
	for _, endpoint := range endpoints {
		pages, bytes, truncated, err := a.collectEndpoint(ctx, endpoint, limits, &r)
		r.Collection.EndpointCount++
		r.Collection.PageCount += pages
		r.Collection.ResponseBytes += bytes
		if truncated {
			r.Partial = true
			r.Collection.Truncated = true
			r.addFinding(Finding{Code: "redfish-pagination-truncated", Severity: StatusUnknown, Summary: "Redfish collection was bounded by the page limit", Source: endpointName(endpoint)})
		}
		if err == nil {
			continue
		}
		if isNotFound(err) && !required[endpoint] {
			r.addMissing(string(endpoint))
			r.addComponent(ComponentHealth{ID: string(endpoint), Name: string(endpoint), Kind: kindForRedfishEndpoint(endpoint), Status: StatusUnknown, Missing: true, Optional: true, Supported: false, Source: endpointName(endpoint)})
			continue
		}
		kind, message, retryable := classifyPortError(err)
		if kind == FailureUnsupported {
			r.addUnsupported(string(endpoint))
		}
		if endpoint == RedfishServiceRootEndpoint || (kind == FailureAuthentication && r.Collection.PageCount == 0) {
			r.fail(kind, "redfish-"+string(kind), message, retryable)
			break
		}
		r.Partial = true
		r.addFinding(Finding{Code: "redfish-" + string(endpoint) + "-" + string(kind), Severity: StatusUnknown, Summary: message, Source: endpointName(endpoint)})
	}
	if r.Collection.PageCount == 0 && r.Failure == nil {
		r.fail(FailureUnknownFallback(), "redfish-no-evidence", "Redfish returned no usable health evidence", false)
	}
	r.finalizeLegacyRedfish(a.now())
	return r
}

func (a *RedfishAdapter) collectEndpoint(ctx context.Context, endpoint RedfishEndpoint, limits Limits, result *HardwareResult) (pages, responseBytes int, truncated bool, err error) {
	for page := 1; page <= limits.MaxPages; page++ {
		response, fetchErr := a.Port.GetRedfish(ctx, endpoint, page)
		if fetchErr != nil {
			return pages, responseBytes, truncated, fetchErr
		}
		body, responseErr := validateResponse(response, limits.MaxResponseSize)
		if responseErr != nil {
			return pages, responseBytes, truncated, responseErr
		}
		document, parseErr := parseGenericDocument(body, limits.MaxResponseSize, displaySource(ProtocolRedfish, endpointName(endpoint)), redfishVendorHint(a.Target.Platform), redfishPlatformHint(a.Target.Platform), limits.MaxItems)
		if parseErr != nil {
			return pages, responseBytes, truncated, parseErr
		}
		result.mergeDocument(document)
		if endpoint == RedfishSystemEndpoint && page == 1 && !document.HasNext {
			if object, err := decodeObject(body, limits.MaxResponseSize); err == nil {
				result.setDeviceHealth(redfishDeviceStatus(object), "Redfish ComputerSystem (Status.HealthRollup)")
			}
		}
		result.cover(string(endpoint), healthEvidence(document.Components) && !document.Truncated, endpointName(endpoint))
		pages++
		responseBytes += len(body)
		if !document.HasNext {
			return pages, responseBytes, truncated, nil
		}
		if page == limits.MaxPages {
			truncated = true
			return pages, responseBytes, truncated, nil
		}
	}
	return pages, responseBytes, true, nil
}

func ParseRedfish(data []byte) (HardwareResult, error) {
	document, err := parseGenericDocument(data, DefaultMaxResponseSize, "redfish:fixture", "", "redfish")
	if err != nil {
		return HardwareResult{}, err
	}
	r := HardwareResult{SchemaVersion: SchemaVersion, CheckerVersion: CheckerVersion, Platform: "redfish", Status: StatusUnknown, Collection: CollectionMetadata{Method: "Redfish parser", Protocol: string(ProtocolRedfish), Authenticated: true}}
	r.mergeDocument(document)
	r.finalizeLegacyRedfish(time.Time{})
	return r, nil
}

func ParseRedfishResponse(data []byte) (HardwareResult, error) { return ParseRedfish(data) }

func (a *RedfishAdapter) now() time.Time {
	if a != nil && a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *RedfishAdapter) targetOrEmpty() TargetConfig {
	if a == nil {
		return TargetConfig{ID: "unknown", Name: "unknown", Address: "https://invalid", Platform: PlatformRedfish}
	}
	return a.Target
}

func redfishMethod(platform Platform) string {
	switch platform {
	case PlatformHPEiLO:
		return "iLO Redfish"
	case PlatformLenovoXCC:
		return "Lenovo XCC Redfish"
	default:
		return "Redfish"
	}
}

func redfishVendorHint(platform Platform) string {
	switch platform {
	case PlatformHPEiLO:
		return "HPE"
	case PlatformLenovoXCC:
		return "Lenovo"
	default:
		return ""
	}
}

func redfishPlatformHint(platform Platform) string {
	switch platform {
	case PlatformHPEiLO:
		return "iLO Redfish"
	case PlatformLenovoXCC:
		return "XCC Redfish"
	default:
		return "Redfish"
	}
}

func kindForRedfishEndpoint(endpoint RedfishEndpoint) ComponentKind {
	switch endpoint {
	case RedfishProcessorsEndpoint:
		return ComponentCPU
	case RedfishMemoryEndpoint:
		return ComponentMemory
	case RedfishPowerEndpoint:
		return ComponentPower
	case RedfishThermalEndpoint:
		return ComponentTemperature
	case RedfishStorageEndpoint:
		return ComponentStorage
	case RedfishFirmwareEndpoint:
		return ComponentFirmware
	default:
		return ComponentOther
	}
}

func isNotFound(err error) bool {
	var responseErr *ResponseError
	return errors.As(err, &responseErr) && responseErr.StatusCode == 404
}

func FailureUnknownFallback() FailureKind { return FailureMalformed }
