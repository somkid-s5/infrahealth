package hardware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// HTTPResponse is the only response value exposed by hardware ports. Ports
// enforce TLS/HTTP policy and authentication before returning it; adapters do
// not receive a generic *http.Client or a method/path pair.
type HTTPResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

var (
	ErrAuthentication = errors.New("hardware endpoint authentication failed")
	ErrTimeout        = errors.New("hardware endpoint timed out")
	ErrUnsupported    = errors.New("hardware endpoint is unsupported")
	ErrMalformed      = errors.New("hardware endpoint returned malformed data")
	ErrResponseLimit  = errors.New("hardware endpoint response exceeds the configured limit")
	ErrPageLimit      = errors.New("hardware endpoint pagination exceeds the configured limit")
)

type ResponseError struct {
	StatusCode int
	Message    string
}

func (e *ResponseError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("hardware endpoint returned status %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("hardware endpoint returned status %d", e.StatusCode)
}

func (e *ResponseError) FailureKind() FailureKind {
	switch {
	case e == nil:
		return FailureTransport
	case e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden:
		return FailureAuthentication
	case e.StatusCode == http.StatusNotFound || e.StatusCode == http.StatusNotImplemented:
		return FailureUnsupported
	default:
		return FailureTransport
	}
}

// classifyPortError removes transport-specific and response-body details from
// the persisted result while preserving actionable semantics.
func classifyPortError(err error) (FailureKind, string, bool) {
	if err == nil {
		return FailureTransport, "", false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrTimeout) {
		return FailureTimeout, "Endpoint request timed out", true
	}
	if errors.Is(err, context.Canceled) {
		return FailureCancelled, "Collection cancelled", false
	}
	if errors.Is(err, ErrAuthentication) {
		return FailureAuthentication, "Authentication failed", false
	}
	if errors.Is(err, ErrUnsupported) {
		return FailureUnsupported, "Endpoint or firmware is unsupported", false
	}
	if errors.Is(err, ErrMalformed) {
		return FailureMalformed, "Endpoint returned malformed data", false
	}
	if errors.Is(err, ErrResponseLimit) {
		return FailureMalformed, "Endpoint response exceeded the configured size limit", false
	}
	if errors.Is(err, ErrPageLimit) {
		return FailureMalformed, "Endpoint pagination exceeded the configured page limit", false
	}
	var responseErr *ResponseError
	if errors.As(err, &responseErr) {
		kind := responseErr.FailureKind()
		switch kind {
		case FailureAuthentication:
			return kind, "Authentication failed", false
		case FailureUnsupported:
			return kind, "Endpoint or firmware is unsupported", false
		default:
			return kind, "Endpoint request failed", responseErr.StatusCode >= 500
		}
	}
	return FailureTransport, "Endpoint request failed", true
}

func validateResponse(resp HTTPResponse, maxBytes int) ([]byte, error) {
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrAuthentication
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNotImplemented {
		return nil, &ResponseError{StatusCode: resp.StatusCode}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &ResponseError{StatusCode: resp.StatusCode}
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseSize
	}
	if len(resp.Body) > maxBytes {
		return nil, ErrResponseLimit
	}
	return resp.Body, nil
}

// BoundedPageFetcher is used by vendor adapters to make pagination explicit.
// Page numbers, rather than server-provided URLs, are sent across the local
// port so a fixture or implementation cannot redirect collection to an
// unreviewed endpoint.
type BoundedPageFetcher func(context.Context, int) (HTTPResponse, error)

func collectPages(ctx context.Context, limits Limits, fetch BoundedPageFetcher, parse func([]byte) (hasNext bool, bytes int, err error)) (pages, responseBytes int, truncated bool, err error) {
	limits = limits.normalized()
	for page := 1; page <= limits.MaxPages; page++ {
		response, fetchErr := fetch(ctx, page)
		if fetchErr != nil {
			return pages, responseBytes, false, fetchErr
		}
		body, responseErr := validateResponse(response, limits.MaxResponseSize)
		if responseErr != nil {
			return pages, responseBytes, false, responseErr
		}
		hasNext, bytes, parseErr := parse(body)
		if parseErr != nil {
			return pages, responseBytes, false, parseErr
		}
		pages++
		responseBytes += bytes
		if !hasNext {
			return pages, responseBytes, false, nil
		}
		if page == limits.MaxPages {
			return pages, responseBytes, true, nil
		}
	}
	return pages, responseBytes, true, nil
}

// Endpoint paths are private to the concrete adapter. Exported endpoint
// values are opaque names, which lets a port implementation map them to paths
// without exposing an arbitrary request method or path to checkers.
type RedfishEndpoint string

const (
	RedfishServiceRootEndpoint RedfishEndpoint = "service-root"
	RedfishSystemsEndpoint     RedfishEndpoint = "systems"
	RedfishSystemEndpoint      RedfishEndpoint = "system"
	RedfishProcessorsEndpoint  RedfishEndpoint = "processors"
	RedfishMemoryEndpoint      RedfishEndpoint = "memory"
	RedfishChassisEndpoint     RedfishEndpoint = "chassis"
	RedfishThermalEndpoint     RedfishEndpoint = "thermal"
	RedfishPowerEndpoint       RedfishEndpoint = "power"
	RedfishStorageEndpoint     RedfishEndpoint = "storage"
	RedfishFirmwareEndpoint    RedfishEndpoint = "firmware"
)

// ReviewedRedfishPath is useful for HTTP port implementations and security
// tests. It is a fixed allowlist; callers cannot add a free-form path.
func (e RedfishEndpoint) ReviewedPath() string {
	switch e {
	case RedfishServiceRootEndpoint:
		return "/redfish/v1/"
	case RedfishSystemsEndpoint:
		return "/redfish/v1/Systems"
	case RedfishSystemEndpoint:
		return "/redfish/v1/Systems/1"
	case RedfishProcessorsEndpoint:
		return "/redfish/v1/Systems/1/Processors"
	case RedfishMemoryEndpoint:
		return "/redfish/v1/Systems/1/Memory"
	case RedfishChassisEndpoint:
		return "/redfish/v1/Chassis/1"
	case RedfishThermalEndpoint:
		return "/redfish/v1/Chassis/1/Thermal"
	case RedfishPowerEndpoint:
		return "/redfish/v1/Chassis/1/Power"
	case RedfishStorageEndpoint:
		return "/redfish/v1/Systems/1/Storage"
	case RedfishFirmwareEndpoint:
		return "/redfish/v1/UpdateService/FirmwareInventory"
	default:
		return ""
	}
}

var reviewedRedfishEndpoints = []RedfishEndpoint{
	RedfishServiceRootEndpoint, RedfishSystemsEndpoint, RedfishSystemEndpoint,
	RedfishProcessorsEndpoint, RedfishMemoryEndpoint, RedfishChassisEndpoint,
	RedfishThermalEndpoint, RedfishPowerEndpoint, RedfishStorageEndpoint,
	RedfishFirmwareEndpoint,
}

func ReviewedRedfishEndpoints() []RedfishEndpoint {
	return append([]RedfishEndpoint(nil), reviewedRedfishEndpoints...)
}

type RedfishReadPort interface {
	GetRedfish(context.Context, RedfishEndpoint, int) (HTTPResponse, error)
}

type ONTAPEndpoint string

const (
	ONTAPClusterEndpoint      ONTAPEndpoint = "cluster"
	ONTAPSystemHealthEndpoint ONTAPEndpoint = "system-health"
	ONTAPNodesEndpoint        ONTAPEndpoint = "nodes"
	ONTAPAggregatesEndpoint   ONTAPEndpoint = "aggregates"
	ONTAPVolumesEndpoint      ONTAPEndpoint = "volumes"
	ONTAPDisksEndpoint        ONTAPEndpoint = "disks"
	ONTAPSoftwareEndpoint     ONTAPEndpoint = "software"
)

func (e ONTAPEndpoint) ReviewedPath() string {
	switch e {
	case ONTAPClusterEndpoint:
		return "/api/cluster"
	case ONTAPSystemHealthEndpoint:
		return "/api/private/cli/system/health/status"
	case ONTAPNodesEndpoint:
		return "/api/cluster/nodes"
	case ONTAPAggregatesEndpoint:
		return "/api/storage/aggregates"
	case ONTAPVolumesEndpoint:
		return "/api/storage/volumes"
	case ONTAPDisksEndpoint:
		return "/api/storage/disks"
	case ONTAPSoftwareEndpoint:
		return "/api/cluster/software"
	default:
		return ""
	}
}

// LegacyFields returns the fixed health fields requested by the previous
// collector. The map is deliberately endpoint-specific; callers cannot add a
// free-form projection to the read-only transport.
func (e ONTAPEndpoint) LegacyFields() string {
	switch e {
	case ONTAPClusterEndpoint:
		return "name,version,health"
	case ONTAPNodesEndpoint:
		return "name,state,ha"
	case ONTAPVolumesEndpoint:
		return "name,state"
	case ONTAPDisksEndpoint:
		return "name,state,error,outage"
	default:
		return ""
	}
}

type ONTAPReadPort interface {
	GetONTAP(context.Context, ONTAPEndpoint, int) (HTTPResponse, error)
}

type LenovoEndpoint string

const (
	LenovoSystemsEndpoint      LenovoEndpoint = "systems"
	LenovoSystemHealthEndpoint LenovoEndpoint = "system-health"
	LenovoControllersEndpoint  LenovoEndpoint = "controllers"
	LenovoDrivesEndpoint       LenovoEndpoint = "drives"
	LenovoVolumesEndpoint      LenovoEndpoint = "volumes"
	LenovoPoolsEndpoint        LenovoEndpoint = "pools"
	LenovoFirmwareEndpoint     LenovoEndpoint = "firmware"
	LenovoInventoryEndpoint    LenovoEndpoint = "hardware-inventory"
)

func (e LenovoEndpoint) ReviewedPath() string {
	switch e {
	case LenovoSystemsEndpoint:
		return "/devmgr/v2/storage-systems"
	case LenovoSystemHealthEndpoint:
		return "/devmgr/v2/storage-systems/1/health"
	case LenovoControllersEndpoint:
		return "/devmgr/v2/storage-systems/1/controllers"
	case LenovoDrivesEndpoint:
		return "/devmgr/v2/storage-systems/1/drives"
	case LenovoVolumesEndpoint:
		return "/devmgr/v2/storage-systems/1/volumes"
	case LenovoPoolsEndpoint:
		return "/devmgr/v2/storage-systems/1/pools"
	case LenovoFirmwareEndpoint:
		return "/devmgr/v2/storage-systems/1/firmware"
	default:
		return ""
	}
}

type LenovoReadPort interface {
	GetLenovo(context.Context, LenovoEndpoint, int) (HTTPResponse, error)
}

// LenovoMemberReadPort reads health collections for a discovered storage ID.
type LenovoMemberReadPort interface {
	GetLenovoMembers(context.Context, string, LenovoEndpoint) (HTTPResponse, error)
}

type PrimeraEndpoint string

const (
	PrimeraSystemEndpoint   PrimeraEndpoint = "system"
	PrimeraDisksEndpoint    PrimeraEndpoint = "disks"
	PrimeraHardwareEndpoint PrimeraEndpoint = "hardware"
	PrimeraPortsEndpoint    PrimeraEndpoint = "ports"
	PrimeraVolumesEndpoint  PrimeraEndpoint = "volumes"
	PrimeraCPGsEndpoint     PrimeraEndpoint = "cpgs"
	PrimeraAlertsEndpoint   PrimeraEndpoint = "alerts"
	PrimeraFirmwareEndpoint PrimeraEndpoint = "firmware"
)

func (e PrimeraEndpoint) ReviewedPath() string {
	switch e {
	case PrimeraSystemEndpoint:
		return "/api/v1/system"
	case PrimeraDisksEndpoint:
		return "/api/v1/disks"
	case PrimeraHardwareEndpoint:
		return "/api/v1/hardware"
	case PrimeraPortsEndpoint:
		return "/api/v1/ports"
	case PrimeraVolumesEndpoint:
		return "/api/v1/volumes"
	case PrimeraCPGsEndpoint:
		return "/api/v1/cpgs"
	case PrimeraAlertsEndpoint:
		return "/api/v1/alerts"
	case PrimeraFirmwareEndpoint:
		return "/api/v1/firmware"
	default:
		return ""
	}
}

type PrimeraReadPort interface {
	GetPrimera(context.Context, PrimeraEndpoint, int) (HTTPResponse, error)
}

// PrimeraSessionPort is the reviewed, endpoint-specific authentication
// exception. It has no generic method/path operation and cannot be used to
// issue a state-changing request for another vendor.
type PrimeraSessionPort interface {
	CreatePrimeraSession(context.Context, PrimeraAuthRequest) (PrimeraSession, error)
}

type PrimeraAuthEndpoint string

const PrimeraCredentialsAuthEndpoint PrimeraAuthEndpoint = "credentials-session"

func (e PrimeraAuthEndpoint) ReviewedPath() string {
	if e == PrimeraCredentialsAuthEndpoint {
		return "/api/v1/credentials"
	}
	return ""
}

type PrimeraAuthRequest struct {
	Endpoint PrimeraAuthEndpoint
	Username string
	Password string
}

type PrimeraSession struct {
	Authenticated bool
	ExpiresAt     string
}

type ILOMEndpoint string

const (
	ILOMRootEndpoint             ILOMEndpoint = "root"
	ILOMSystemEndpoint           ILOMEndpoint = "system"
	ILOMProcessorsEndpoint       ILOMEndpoint = "processors"
	ILOMMemoryEndpoint           ILOMEndpoint = "memory"
	ILOMPowerEndpoint            ILOMEndpoint = "power"
	ILOMFansEndpoint             ILOMEndpoint = "fans"
	ILOMTemperaturesEndpoint     ILOMEndpoint = "temperatures"
	ILOMStorageEndpoint          ILOMEndpoint = "storage"
	ILOMFirmwareEndpoint         ILOMEndpoint = "firmware"
	ILOMFansCollectionEndpoint   ILOMEndpoint = "fans-collection"
	ILOMCPUCollectionEndpoint    ILOMEndpoint = "cpu-collection"
	ILOMMemoryCollectionEndpoint ILOMEndpoint = "memory-collection"
	ILOMPowerCollectionEndpoint  ILOMEndpoint = "power-collection"
	ILOMDiskCollectionEndpoint   ILOMEndpoint = "disk-collection"
)

func (e ILOMEndpoint) ReviewedPath() string {
	switch e {
	case ILOMRootEndpoint:
		return "/rest/v1"
	case ILOMSystemEndpoint:
		return "/rest/v1/System"
	case ILOMProcessorsEndpoint:
		return "/rest/v1/System/Processors"
	case ILOMMemoryEndpoint:
		return "/rest/v1/System/Memory"
	case ILOMPowerEndpoint:
		return "/rest/v1/System/Power"
	case ILOMFansEndpoint:
		return "/rest/v1/System/Cooling"
	case ILOMTemperaturesEndpoint:
		return "/rest/v1/System/Temperatures"
	case ILOMStorageEndpoint:
		return "/rest/v1/System/Storage"
	case ILOMFirmwareEndpoint:
		return "/rest/v1/System/Firmware"
	case ILOMFansCollectionEndpoint:
		return "/rest/v1/System/Cooling/Fans/collection"
	case ILOMCPUCollectionEndpoint:
		return "/rest/v1/System/Processors/CPUs/collection"
	case ILOMMemoryCollectionEndpoint:
		return "/rest/v1/System/Memory/DIMMs/collection"
	case ILOMPowerCollectionEndpoint:
		return "/rest/v1/System/Power/Power_Supplies/collection"
	case ILOMDiskCollectionEndpoint:
		return "/rest/v1/System/Storage/Disks/collection"
	default:
		return ""
	}
}

type ILOMReadPort interface {
	GetILOM(context.Context, ILOMEndpoint, int) (HTTPResponse, error)
}

type FabricEndpoint string

const (
	FabricSwitchEndpoint       FabricEndpoint = "switch"
	FabricSwitchHealthEndpoint FabricEndpoint = "switch-health"
	FabricFabricEndpoint       FabricEndpoint = "fabric"
	FabricPortsEndpoint        FabricEndpoint = "ports"
	FabricChassisEndpoint      FabricEndpoint = "chassis"
	FabricEnvironmentEndpoint  FabricEndpoint = "environment"
	FabricFirmwareEndpoint     FabricEndpoint = "firmware"
)

func (e FabricEndpoint) ReviewedPath() string {
	switch e {
	case FabricSwitchEndpoint:
		return "/rest/running/brocade-fabric/fabric-switch"
	case FabricSwitchHealthEndpoint:
		return "/rest/running/brocade-maps/switch-status-policy-report"
	case FabricFabricEndpoint:
		return "/rest/running/brocade-fabric/fabric"
	case FabricPortsEndpoint:
		return "/rest/running/brocade-interface/fibrechannel"
	case FabricChassisEndpoint:
		return "/rest/running/brocade-chassis/chassis"
	case FabricEnvironmentEndpoint:
		return "/rest/running/brocade-chassis/environment"
	case FabricFirmwareEndpoint:
		return "/rest/running/brocade-chassis/firmware"
	default:
		return ""
	}
}

type FabricRESTPort interface {
	GetFabric(context.Context, FabricEndpoint, int) (HTTPResponse, error)
}

type FabricSSHCommand string

const (
	CommandSwitchShow     FabricSSHCommand = "switchshow"
	CommandSwitchHealth   FabricSSHCommand = "switchstatusshow"
	CommandMapsHealth     FabricSSHCommand = "mapsdb-health"
	CommandThreePARHealth FabricSSHCommand = "3par-checkhealth"
	CommandFabricShow     FabricSSHCommand = "fabricshow"
	CommandPortShow       FabricSSHCommand = "portshow"
	CommandChassisShow    FabricSSHCommand = "chassisshow"
	CommandTempShow       FabricSSHCommand = "tempshow"
	CommandFanShow        FabricSSHCommand = "fanshow"
	CommandPowerShow      FabricSSHCommand = "psshow"
	CommandFirmwareShow   FabricSSHCommand = "firmwareshow"
)

func (c FabricSSHCommand) CommandText() string {
	switch c {
	case CommandSwitchShow:
		return "switchshow"
	case CommandSwitchHealth:
		return "switchstatusshow"
	case CommandMapsHealth:
		return "mapsdb --show"
	case CommandThreePARHealth:
		return "checkhealth"
	case CommandFabricShow:
		return "fabricshow"
	case CommandPortShow:
		return "portshow"
	case CommandChassisShow:
		return "chassisshow"
	case CommandTempShow:
		return "tempshow"
	case CommandFanShow:
		return "fanshow"
	case CommandPowerShow:
		return "psshow"
	case CommandFirmwareShow:
		return "firmwareshow"
	default:
		return ""
	}
}

func ReviewedFabricSSHCommands() []FabricSSHCommand {
	return []FabricSSHCommand{
		CommandSwitchShow, CommandChassisShow, CommandFanShow,
		CommandPowerShow, CommandTempShow, CommandFirmwareShow,
	}
}

type FabricSSHPort interface {
	Fingerprint(context.Context) (string, error)
	RunFabricCommand(context.Context, FabricSSHCommand) (string, error)
}

func validateFabricCommand(command FabricSSHCommand) error {
	if command == CommandSwitchHealth || command == CommandMapsHealth || command == CommandThreePARHealth {
		return nil
	}
	for _, reviewed := range ReviewedFabricSSHCommands() {
		if command == reviewed {
			return nil
		}
	}
	return fmt.Errorf("unsupported Fabric OS command")
}

func safeProtocol(value Protocol) Protocol {
	if value == ProtocolSSH {
		return ProtocolSSH
	}
	return ProtocolREST
}

func endpointName(endpoint interface{ ReviewedPath() string }) string {
	path := endpoint.ReviewedPath()
	if path == "" {
		return "unreviewed endpoint"
	}
	return path
}

func displaySource(protocol Protocol, endpoint string) string {
	if strings.TrimSpace(endpoint) == "" {
		return string(protocol)
	}
	return string(protocol) + ":" + endpoint
}
