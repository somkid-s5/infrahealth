package activedirectory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

type NetTCPProber struct{}

func (NetTCPProber) Probe(ctx context.Context, host string, port int) ProbeResult {
	started := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	if !validHost(host) || port < 1 || port > 65535 {
		return ProbeResult{Status: StatusUnknown, Message: "controller address or port is invalid", Duration: time.Since(started)}
	}
	dialer := net.Dialer{}
	connection, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(strings.TrimSuffix(strings.TrimSpace(host), "."), fmt.Sprintf("%d", port)))
	if err != nil {
		message := "TCP endpoint is unavailable"
		if errors.Is(err, context.DeadlineExceeded) {
			message = "TCP probe exceeded its deadline"
		}
		return ProbeResult{Status: StatusCritical, Known: true, Reachable: false, Message: message, Duration: time.Since(started)}
	}
	_ = connection.Close()
	return ProbeResult{Status: StatusOK, Known: true, Reachable: true, Message: "TCP endpoint is available", Duration: time.Since(started)}
}

type PowerShellServiceProber struct {
	Commands   CommandRunner
	Config     Config
	Clock      Clock
	Executable string
}

func NewPowerShellServiceProber(commands CommandRunner, config Config) *PowerShellServiceProber {
	if commands == nil {
		commands = NewNativeCommandRunner()
	}
	return &PowerShellServiceProber{Commands: commands, Config: config.normalized(), Clock: time.Now}
}

func (p *PowerShellServiceProber) ProbeService(ctx context.Context, host, service string) ServiceResult {
	started := time.Now()
	result := ServiceResult{Name: SafeText(service, 64), Status: StatusUnknown}
	if !validHost(host) || strings.TrimSpace(service) == "" {
		result.Message = "service target is invalid"
		return result
	}
	executable := p.Executable
	if executable == "" {
		executable = p.Config.PowerShellExecutable
	}
	if executable == "" {
		executable = "powershell.exe"
	}
	deadline, cancel := boundedContext(ctx, p.Config.normalized().Timeout)
	defer cancel()
	process, err := p.Commands.Run(deadline, CommandSpec{
		Executable: executable,
		Args:       []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", serviceProbeScript},
		Environment: map[string]string{
			"ADHC_CONTROLLER": SafeText(host, 253),
			"ADHC_SERVICE":    SafeText(service, 64),
		},
		MaxOutputBytes: p.Config.normalized().MaxOutputBytes,
	})
	result.Duration = time.Since(started)
	if err != nil || process.ExitCode != 0 {
		result.Message = "service evidence is unavailable"
		return result
	}
	var payload struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(process.Stdout)), &payload) != nil || payload.Status == "" {
		result.Message = "service evidence was malformed"
		return result
	}
	result.Known = true
	result.State = SafeText(payload.Status, 64)
	result.Running = strings.EqualFold(payload.Status, "Running")
	if result.Running {
		result.Status = StatusOK
		result.Message = "service is running"
	} else {
		result.Status = StatusCritical
		result.Message = "service is not running"
	}
	return result
}

type PowerShellShareProber struct {
	Commands   CommandRunner
	Config     Config
	Executable string
}

func NewPowerShellShareProber(commands CommandRunner, config Config) *PowerShellShareProber {
	if commands == nil {
		commands = NewNativeCommandRunner()
	}
	return &PowerShellShareProber{Commands: commands, Config: config.normalized()}
}

func (p *PowerShellShareProber) ProbeShare(ctx context.Context, host, share string) ShareResult {
	started := time.Now()
	result := ShareResult{Name: SafeText(share, 64), Status: StatusUnknown}
	if !validHost(host) || (share != "SYSVOL" && share != "NETLOGON") {
		result.Message = "share target is invalid"
		return result
	}
	executable := p.Executable
	if executable == "" {
		executable = p.Config.PowerShellExecutable
	}
	if executable == "" {
		executable = "powershell.exe"
	}
	deadline, cancel := boundedContext(ctx, p.Config.normalized().Timeout)
	defer cancel()
	process, err := p.Commands.Run(deadline, CommandSpec{
		Executable: executable,
		Args:       []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", shareProbeScript},
		Environment: map[string]string{
			"ADHC_SHARE_PATH": `\\` + strings.TrimSuffix(strings.TrimSpace(host), ".") + `\` + share,
		},
		MaxOutputBytes: p.Config.normalized().MaxOutputBytes,
	})
	result.Duration = time.Since(started)
	if err != nil || process.ExitCode != 0 {
		result.Message = "share evidence is unavailable"
		return result
	}
	var payload struct {
		Available *bool `json:"available"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(process.Stdout)), &payload) != nil || payload.Available == nil {
		result.Message = "share evidence was malformed"
		return result
	}
	result.Known = true
	result.Available = *payload.Available
	if result.Available {
		result.Status = StatusOK
		result.Message = "share is available"
	} else {
		result.Status = StatusCritical
		result.Message = "share is unavailable"
	}
	return result
}

const serviceProbeScript = `$ErrorActionPreference = 'Stop'
$service = Get-Service -ComputerName $env:ADHC_CONTROLLER -Name $env:ADHC_SERVICE -ErrorAction Stop
[ordered]@{ name = [string]$service.Name; status = [string]$service.Status } | ConvertTo-Json -Compress`

const shareProbeScript = `$ErrorActionPreference = 'Stop'
[ordered]@{ available = [bool](Test-Path -LiteralPath $env:ADHC_SHARE_PATH -PathType Container) } | ConvertTo-Json -Compress`

type Probes struct {
	TCP      TCPProber
	Services ServiceProber
	Shares   ShareProber
}

func DefaultProbes(commands CommandRunner, config Config) Probes {
	return Probes{
		TCP:      NetTCPProber{},
		Services: NewPowerShellServiceProber(commands, config),
		Shares:   NewPowerShellShareProber(commands, config),
	}
}

func EvaluateStatus(result ControllerResult, config Config) Status {
	config = config.normalized()
	result = applyLegacyFields(result)
	statuses := make([]Status, 0, 8)
	for _, probe := range []ProbeResult{result.LDAP, result.SMB} {
		if !probe.Known {
			statuses = append(statuses, StatusUnknown)
		} else if !probe.Reachable {
			statuses = append(statuses, StatusCritical)
		} else {
			statuses = append(statuses, StatusOK)
		}
	}
	for _, name := range sortedMapKeys(result.Services) {
		service := result.Services[name]
		if !service.Known {
			statuses = append(statuses, StatusUnknown)
		} else if !service.Running {
			statuses = append(statuses, StatusCritical)
		} else {
			statuses = append(statuses, StatusOK)
		}
	}
	for _, name := range []string{"SYSVOL", "NETLOGON"} {
		share, ok := result.Shares[name]
		if !ok || !share.Known {
			statuses = append(statuses, StatusUnknown)
		} else if !share.Available {
			statuses = append(statuses, StatusCritical)
		} else {
			statuses = append(statuses, StatusOK)
		}
	}

	replication := result.Replication
	if !replication.Available {
		statuses = append(statuses, StatusUnknown)
	} else if replication.Failures > 0 {
		statuses = append(statuses, StatusCritical)
	} else if replication.LargestDeltaMinutes == nil || !finite(*replication.LargestDeltaMinutes) {
		statuses = append(statuses, StatusUnknown)
	} else if *replication.LargestDeltaMinutes >= float64(config.CriticalAge/time.Minute) {
		statuses = append(statuses, StatusCritical)
	} else if *replication.LargestDeltaMinutes >= float64(config.WarningAge/time.Minute) {
		statuses = append(statuses, StatusWarning)
	} else if replication.Partial {
		statuses = append(statuses, StatusUnknown)
	} else {
		statuses = append(statuses, StatusOK)
	}
	return AggregateStatus(statuses...)
}

func applyLegacyFields(result ControllerResult) ControllerResult {
	if !result.LDAP.Known && result.LDAPOK != nil {
		result.LDAP = ProbeResult{Status: statusForBool(*result.LDAPOK), Known: true, Reachable: *result.LDAPOK}
	}
	if !result.SMB.Known && result.SMBOK != nil {
		result.SMB = ProbeResult{Status: statusForBool(*result.SMBOK), Known: true, Reachable: *result.SMBOK}
	}
	if result.Shares == nil {
		result.Shares = make(map[string]ShareResult)
	}
	if _, ok := result.Shares["SYSVOL"]; !ok && result.SYSVOLOK != nil {
		result.Shares["SYSVOL"] = ShareResult{Name: "SYSVOL", Status: statusForBool(*result.SYSVOLOK), Known: true, Available: *result.SYSVOLOK}
	}
	if _, ok := result.Shares["NETLOGON"]; !ok && result.NETLOGONOK != nil {
		result.Shares["NETLOGON"] = ShareResult{Name: "NETLOGON", Status: statusForBool(*result.NETLOGONOK), Known: true, Available: *result.NETLOGONOK}
	}
	if !result.Replication.Available && result.ReplicationFailures != nil {
		result.Replication.Available = true
		result.Replication.Failures = *result.ReplicationFailures
		result.Replication.Partners = result.ReplicationPartners
		result.Replication.Details = result.ReplicationDetails
		result.Replication.LargestDeltaMinutes = result.ReplicationAgeMinutes
	}
	return result
}

func statusForBool(value bool) Status {
	if value {
		return StatusOK
	}
	return StatusCritical
}

func AssessController(ctx context.Context, controller Controller, config Config, probes Probes, replication ReplicationCollector, clock Clock) ControllerResult {
	config = config.normalized()
	if clock == nil {
		clock = time.Now
	}
	started := clock()
	result := ControllerResult{
		SchemaVersion:    ResultSchemaVersion,
		CheckerVersion:   CheckerVersion,
		Controller:       controller,
		StartedAt:        started,
		CollectionMethod: "PowerShell/RSAT + TCP/share probes + repadmin /showrepl",
		Services:         make(map[string]ServiceResult),
		Shares:           make(map[string]ShareResult),
	}
	if !validHost(controller.Hostname) {
		result.Status = StatusUnknown
		result.ErrorCode = "invalid_controller"
		result.Findings = []Finding{safeFinding("invalid_controller", "Controller evidence unavailable", "The controller address did not pass the safe host validation", StatusUnknown)}
		return finishController(result, clock(), config)
	}
	deadline, cancel := boundedContext(ctx, config.Timeout)
	defer cancel()
	if probes.TCP == nil {
		probes.TCP = NetTCPProber{}
	}
	result.LDAP = probes.TCP.Probe(deadline, controller.Hostname, 389)
	result.SMB = probes.TCP.Probe(deadline, controller.Hostname, 445)
	if result.SMB.Known && !result.SMB.Reachable {
		for _, share := range []string{"SYSVOL", "NETLOGON"} {
			result.Shares[share] = ShareResult{Name: share, Status: StatusCritical, Known: true, Available: false, Message: "SMB 445 is unavailable"}
		}
	} else if !result.SMB.Known {
		for _, share := range []string{"SYSVOL", "NETLOGON"} {
			result.Shares[share] = ShareResult{Name: share, Status: StatusUnknown, Message: "SMB evidence is unavailable"}
		}
	} else if probes.Shares == nil {
		for _, share := range []string{"SYSVOL", "NETLOGON"} {
			result.Shares[share] = ShareResult{Name: share, Status: StatusUnknown, Message: "share probe capability is unavailable"}
		}
	} else {
		for _, share := range []string{"SYSVOL", "NETLOGON"} {
			result.Shares[share] = probes.Shares.ProbeShare(deadline, controller.Hostname, share)
		}
	}
	if probes.Services != nil {
		for _, service := range sortedServiceNames(config.ServiceNames) {
			result.Services[service] = probes.Services.ProbeService(deadline, controller.Hostname, service)
		}
	}
	if replication == nil {
		result.Replication.Diagnostic = "replication collector capability is unavailable"
	} else {
		evidence, err := replication.Collect(deadline, controller.Hostname)
		result.Replication = evidence
		if err != nil {
			result.Replication.Available = false
			result.Replication.Diagnostic = SafeText(err.Error(), DefaultMaxEvidence)
		}
	}
	result.ReplicationFailures = optionalInt(result.Replication.Available, result.Replication.Failures)
	result.ReplicationAgeMinutes = result.Replication.LargestDeltaMinutes
	result.ReplicationPartners = result.Replication.Partners
	result.ReplicationDetails = append([]ReplicationPartner(nil), result.Replication.Details...)
	result.LDAPOK = optionalBool(result.LDAP.Known, result.LDAP.Reachable)
	result.SMBOK = optionalBool(result.SMB.Known, result.SMB.Reachable)
	if share, ok := result.Shares["SYSVOL"]; ok {
		result.SYSVOLOK = optionalBool(share.Known, share.Available)
	}
	if share, ok := result.Shares["NETLOGON"]; ok {
		result.NETLOGONOK = optionalBool(share.Known, share.Available)
	}
	result.Status = EvaluateStatus(result, config)
	result.Partial = result.Status == StatusUnknown || result.Replication.Partial || !result.Replication.Available
	result.Findings = controllerFindings(result, config)
	result.Summary = controllerSummary(result)
	return finishController(result, clock(), config)
}

func AssessControllers(ctx context.Context, controllers []Controller, config Config, probes Probes, replication ReplicationCollector, clock Clock) []ControllerResult {
	config = config.normalized()
	if clock == nil {
		clock = time.Now
	}
	controllers = parseControllers(controllersToAny(controllers), config.MaxControllers)
	if len(controllers) == 0 {
		return nil
	}
	workers := config.MaxConcurrency
	if workers > len(controllers) {
		workers = len(controllers)
	}
	if workers < 1 {
		workers = 1
	}
	type item struct {
		index  int
		result ControllerResult
	}
	jobs := make(chan int)
	items := make(chan item, len(controllers))
	var wait sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for index := range jobs {
				items <- item{index: index, result: safeAssessController(ctx, controllers[index], config, probes, replication, clock)}
			}
		}()
	}
	go func() {
		for index := range controllers {
			jobs <- index
		}
		close(jobs)
		wait.Wait()
		close(items)
	}()
	results := make([]ControllerResult, len(controllers))
	for value := range items {
		results[value.index] = value.result
	}
	sort.SliceStable(results, func(i, j int) bool {
		return strings.ToLower(results[i].Controller.Hostname) < strings.ToLower(results[j].Controller.Hostname)
	})
	return results
}

func Scan(ctx context.Context, controllers []Controller, config Config, probes Probes, replication ReplicationCollector, clock Clock) []ControllerResult {
	return AssessControllers(ctx, controllers, config, probes, replication, clock)
}

func safeAssessController(ctx context.Context, controller Controller, config Config, probes Probes, replication ReplicationCollector, clock Clock) (result ControllerResult) {
	defer func() {
		if recover() != nil {
			result = ControllerResult{
				SchemaVersion:    ResultSchemaVersion,
				CheckerVersion:   CheckerVersion,
				Controller:       controller,
				Status:           StatusUnknown,
				Summary:          "Controller assessment failed before reliable evidence was collected",
				Partial:          true,
				ErrorCode:        "assessment_failed",
				CollectionMethod: "PowerShell/RSAT + TCP/share probes + repadmin /showrepl",
			}
		}
	}()
	return AssessController(ctx, controller, config, probes, replication, clock)
}

func finishController(result ControllerResult, completed time.Time, config Config) ControllerResult {
	result.CompletedAt = completed
	if !completed.Before(result.StartedAt) {
		result.Duration = completed.Sub(result.StartedAt)
	}
	result.Status = NormalizeStatus(string(result.Status))
	result.Summary = SafeText(result.Summary, config.MaxEvidenceBytes)
	if result.Summary == "" {
		result.Summary = "No health conclusion was reached"
	}
	for index := range result.Findings {
		result.Findings[index].Code = safeErrorCode(result.Findings[index].Code)
		result.Findings[index].Title = SafeText(result.Findings[index].Title, 120)
		result.Findings[index].Detail = SafeText(result.Findings[index].Detail, config.MaxEvidenceBytes)
		result.Findings[index].Severity = NormalizeStatus(string(result.Findings[index].Severity))
	}
	result.Evidence = SafeEvidenceMap(map[string]string{
		"controller":      result.Controller.Hostname,
		"ldap":            displayStatus(result.LDAP.Status),
		"smb":             displayStatus(result.SMB.Status),
		"replication_age": formatAge(result.Replication.LargestDeltaMinutes),
	}, config.MaxEvidenceBytes)
	return result
}

func controllerFindings(result ControllerResult, config Config) []Finding {
	findings := make([]Finding, 0)
	if result.LDAP.Known && !result.LDAP.Reachable {
		findings = append(findings, safeFinding("ldap_unreachable", "LDAP unavailable", "TCP 389 did not accept a connection", StatusCritical))
	}
	if result.SMB.Known && !result.SMB.Reachable {
		findings = append(findings, safeFinding("smb_unreachable", "SMB unavailable", "TCP 445 did not accept a connection", StatusCritical))
	}
	for _, name := range sortedMapKeys(result.Services) {
		service := result.Services[name]
		if !service.Known {
			findings = append(findings, safeFinding("service_unknown", "Service evidence unavailable", name+" could not be read with the current identity", StatusUnknown))
		} else if !service.Running {
			findings = append(findings, safeFinding("service_not_running", "AD service is not running", name+" is "+SafeText(service.State, 64), StatusCritical))
		}
	}
	for _, name := range []string{"SYSVOL", "NETLOGON"} {
		share := result.Shares[name]
		if !share.Known {
			findings = append(findings, safeFinding("share_unknown", "Share evidence unavailable", name+" could not be inspected", StatusUnknown))
		} else if !share.Available {
			findings = append(findings, safeFinding("share_unavailable", name+" unavailable", "The read-only share probe did not find the expected share", StatusCritical))
		}
	}
	if !result.Replication.Available {
		findings = append(findings, safeFinding("replication_unknown", "Replication evidence unavailable", "repadmin did not provide reliable partner evidence", StatusUnknown))
	} else if result.Replication.Failures > 0 {
		findings = append(findings, safeFinding("replication_failures", "Replication failures detected", fmt.Sprintf("%d replication failure(s) were reported", result.Replication.Failures), StatusCritical))
	} else if result.Replication.LargestDeltaMinutes == nil {
		findings = append(findings, safeFinding("replication_age_unknown", "Replication age unavailable", "No parseable successful replication time was reported", StatusUnknown))
	} else if *result.Replication.LargestDeltaMinutes >= float64(config.CriticalAge/time.Minute) {
		findings = append(findings, safeFinding("replication_stale_critical", "Replication is critically stale", fmt.Sprintf("Oldest successful replication is %.1f minutes old", *result.Replication.LargestDeltaMinutes), StatusCritical))
	} else if *result.Replication.LargestDeltaMinutes >= float64(config.WarningAge/time.Minute) {
		findings = append(findings, safeFinding("replication_stale_warning", "Replication is stale", fmt.Sprintf("Oldest successful replication is %.1f minutes old", *result.Replication.LargestDeltaMinutes), StatusWarning))
	}
	return findings
}

func controllerSummary(result ControllerResult) string {
	parts := []string{
		"LDAP " + displayStatus(result.LDAP.Status),
		"SMB " + displayStatus(result.SMB.Status),
		"SYSVOL " + displayStatus(result.Shares["SYSVOL"].Status),
		"NETLOGON " + displayStatus(result.Shares["NETLOGON"].Status),
		fmt.Sprintf("Replication failures=%d, age=%s, partners=%d", result.Replication.Failures, formatAge(result.Replication.LargestDeltaMinutes), result.Replication.Partners),
	}
	return strings.Join(parts, " · ")
}

func optionalBool(known, value bool) *bool {
	if !known {
		return nil
	}
	return &value
}

func optionalInt(known bool, value int) *int {
	if !known {
		return nil
	}
	return &value
}

func controllersToAny(values []Controller) any {
	items := make([]any, 0, len(values))
	for _, value := range values {
		items = append(items, map[string]any{"hostname": value.Hostname, "ipAddress": value.IPAddress, "site": value.Site, "isGlobalCatalog": value.IsGlobalCatalog, "enabled": value.Enabled, "operatingSystem": value.OperatingSystem, "operatingSystemVersion": value.OperatingSystemVersion, "computerObjectDN": value.ComputerObjectDN})
	}
	return items
}
