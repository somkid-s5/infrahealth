package activedirectory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// These scripts are embedded constants. Runtime values are passed through an
// environment block, never interpolated into PowerShell source.
const (
	CapabilityScript = `$ErrorActionPreference = 'Stop'
$joined = $false
$domain = ''
$module = $false
$permission = $false
$mode = [string]$env:ADHC_AUTH_MODE
$requested = [string]$env:ADHC_DOMAIN
$server = [string]$env:ADHC_CONTROLLER
try {
  $computer = Get-CimInstance -ClassName Win32_ComputerSystem -ErrorAction Stop
  $joined = [bool]$computer.PartOfDomain
  $domain = [string]$computer.Domain
} catch {}
try { $module = [bool](Get-Module -ListAvailable -Name ActiveDirectory -ErrorAction SilentlyContinue) } catch {}
if ($mode -eq 'credential') { $domain = $requested }
if ($module -and ($joined -or $mode -eq 'credential')) {
  try {
    Import-Module ActiveDirectory -ErrorAction Stop
    if (-not [string]::IsNullOrWhiteSpace($server)) {
      $null = Get-ADDomain -Identity $requested -Server $server -ErrorAction Stop
    } else {
      $null = Get-ADDomain -ErrorAction Stop
    }
    $permission = $true
  } catch {}
}
$repadmin = [bool](Get-Command repadmin.exe -ErrorAction SilentlyContinue)
[ordered]@{
  authentication_mode = $mode
  domain_joined = $joined
  domain = $domain
  powershell_available = $true
  active_directory_module_available = $module
  repadmin_available = $repadmin
  permission_ready = $permission
} | ConvertTo-Json -Compress`

	DiscoveryScript = `$ErrorActionPreference = 'Stop'
Import-Module ActiveDirectory -ErrorAction Stop
$requested = [string]$env:ADHC_DOMAIN
$server = [string]$env:ADHC_CONTROLLER
if ([string]::IsNullOrWhiteSpace($server)) { $server = $requested }
if ([string]::IsNullOrWhiteSpace($server)) { $server = (Get-ADDomain -ErrorAction Stop).DNSRoot }
if ([string]::IsNullOrWhiteSpace($requested)) {
  $domain = Get-ADDomain -Server $server -ErrorAction Stop
} else {
  $domain = Get-ADDomain -Identity $requested -Server $server -ErrorAction Stop
}
$forest = Get-ADForest -Identity $domain.Forest -Server $server -ErrorAction Stop
$controllers = @(Get-ADDomainController -Filter * -Server $server -ErrorAction Stop |
  Where-Object { $_.Enabled -eq $true } |
  ForEach-Object {
    [ordered]@{
      HostName = [string]$_.HostName
      IPv4Address = [string]$_.IPv4Address
      Site = [string]$_.Site
      IsGlobalCatalog = [bool]$_.IsGlobalCatalog
      Enabled = [bool]$_.Enabled
      OperatingSystem = [string]$_.OperatingSystem
      OperatingSystemVersion = [string]$_.OperatingSystemVersion
      ComputerObjectDN = [string]$_.ComputerObjectDN
    }
  })
[ordered]@{
  Domain = [ordered]@{
    DNSRoot = [string]$domain.DNSRoot
    ForestName = [string]$forest.Name
    DomainMode = [string]$domain.DomainMode
    ForestMode = [string]$forest.ForestMode
    PDCEmulator = [string]$domain.PDCEmulator
    RIDMaster = [string]$domain.RIDMaster
    InfrastructureMaster = [string]$domain.InfrastructureMaster
    SchemaMaster = [string]$forest.SchemaMaster
    DomainNamingMaster = [string]$forest.DomainNamingMaster
    Sites = @($forest.Sites)
  }
  Controllers = $controllers
} | ConvertTo-Json -Depth 8 -Compress`
)

var nltestControllerPattern = regexp.MustCompile(`(?i)^\\\\([^\s\[]+)`)

type PowerShellCollector struct {
	Commands CommandRunner
	Config   Config
	Clock    Clock
}

func NewPowerShellCollector(commands CommandRunner, config Config) *PowerShellCollector {
	if commands == nil {
		commands = NewNativeCommandRunner()
	}
	if config.Timeout <= 0 {
		config = config.normalized()
	}
	return &PowerShellCollector{Commands: commands, Config: config, Clock: time.Now}
}

func (p *PowerShellCollector) executable() string {
	if strings.TrimSpace(p.Config.PowerShellExecutable) != "" {
		return p.Config.PowerShellExecutable
	}
	return "powershell.exe"
}

func (p *PowerShellCollector) run(ctx context.Context, script string, environment map[string]string) (ProcessResult, error) {
	config := p.Config.normalized()
	deadline, cancel := boundedContext(ctx, config.Timeout)
	defer cancel()
	return p.Commands.Run(deadline, CommandSpec{
		Executable:     p.executable(),
		Args:           []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script},
		Environment:    environment,
		MaxOutputBytes: config.MaxOutputBytes,
	})
}

func (p *PowerShellCollector) Capabilities(ctx context.Context) CapabilityDiagnostics {
	capabilities := CapabilityDiagnostics{}
	process, err := p.run(ctx, CapabilityScript, p.connectionEnvironment())
	if err != nil {
		capabilities.Diagnostics = append(capabilities.Diagnostics, safeDiagnostic("capability", "powershell_unavailable", "PowerShell capability diagnostics could not be collected", false))
		return capabilities
	}
	parsed, parseErr := ParseCapabilityJSON(process.Stdout)
	if parseErr != nil {
		capabilities.Diagnostics = append(capabilities.Diagnostics, safeDiagnostic("capability", "malformed_capability", "PowerShell capability diagnostics were malformed", false))
		return capabilities
	}
	if process.ExitCode != 0 {
		capabilities.Diagnostics = append(capabilities.Diagnostics, safeDiagnostic("capability", "capability_command_failed", processMessage(process), false))
	}
	return parsed
}

func (p *PowerShellCollector) connectionEnvironment() map[string]string {
	return map[string]string{"ADHC_DOMAIN": SafeText(p.Config.Domain, 253), "ADHC_CONTROLLER": SafeText(p.Config.Controller, 253), "ADHC_AUTH_MODE": p.Config.AuthenticationMode}
}

func (p *PowerShellCollector) Discover(ctx context.Context) DiscoveryResult {
	started := time.Now()
	config := p.Config.normalized()
	capabilities := p.Capabilities(ctx)
	result := DiscoveryResult{Capabilities: capabilities, Status: StatusUnknown}
	if capabilities.Domain != "" {
		result.Domain.DNSName = capabilities.Domain
	}

	if !capabilities.PowerShellAvailable || !capabilities.ActiveDirectoryAvailable {
		result.Diagnostics = append(result.Diagnostics, capabilities.Diagnostics...)
		result.Diagnostics = append(result.Diagnostics, safeDiagnostic("discovery", "rsat_unavailable", "ActiveDirectory PowerShell capability is unavailable; install RSAT or the ActiveDirectory module", false))
		result.Collection = collection(started, time.Now(), "PowerShell/RSAT discovery", true, "rsat_unavailable")
		return result
	}

	if config.AuthenticationMode == "credential" && !capabilities.PermissionReady {
		result.Diagnostics = append(result.Diagnostics, capabilities.Diagnostics...)
		result.Collection = collection(started, time.Now(), "PowerShell/RSAT discovery", true, "authentication_unavailable")
		return result
	}
	process, err := p.run(ctx, DiscoveryScript, p.connectionEnvironment())
	if err == nil && process.ExitCode == 0 {
		parsed, parseErr := ParseDiscoveryJSON(process.Stdout, config.MaxControllers)
		if parseErr == nil && len(parsed.Controllers) > 0 {
			parsed.Capabilities = capabilities
			parsed.Status = discoveryStatus(capabilities, parsed.Controllers)
			parsed.Partial = len(capabilities.Diagnostics) > 0
			parsed.Diagnostics = append(parsed.Diagnostics, capabilities.Diagnostics...)
			parsed.Collection = collection(started, time.Now(), "PowerShell/RSAT discovery", parsed.Partial, "")
			return parsed
		}
		result.Diagnostics = append(result.Diagnostics, safeDiagnostic("discovery", "malformed_discovery", "ActiveDirectory discovery returned malformed or empty controller evidence", true))
	} else {
		message := "ActiveDirectory discovery command failed"
		if err != nil {
			message = err.Error()
		} else {
			message = processMessage(process)
		}
		result.Diagnostics = append(result.Diagnostics, safeDiagnostic("discovery", "discovery_failed", message, true))
	}

	// nltest is a read-only fallback for controller names. A fallback result is
	// deliberately partial because it lacks authoritative AD metadata.
	domain := config.Domain
	if domain == "" {
		domain = capabilities.Domain
	}
	if validDomain(domain) {
		fallback, fallbackErr := p.runNLTest(ctx, domain)
		if fallbackErr == nil && len(fallback) > 0 {
			result.Domain.DNSName = domain
			result.Controllers = limitControllers(fallback, config.MaxControllers)
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, safeDiagnostic("discovery", "partial_discovery", "Controller names were discovered through nltest without full AD metadata", true))
			result.Collection = collection(started, time.Now(), "nltest controller discovery", true, "partial_discovery")
			return result
		}
	}
	result.Diagnostics = append(result.Diagnostics, capabilities.Diagnostics...)
	result.Collection = collection(started, time.Now(), "PowerShell/RSAT discovery", true, "discovery_unavailable")
	return result
}

func (p *PowerShellCollector) runNLTest(ctx context.Context, domain string) ([]Controller, error) {
	config := p.Config.normalized()
	deadline, cancel := boundedContext(ctx, config.Timeout)
	defer cancel()
	process, err := p.Commands.Run(deadline, CommandSpec{
		Executable:     "nltest.exe",
		Args:           []string{"/dclist:" + domain},
		MaxOutputBytes: config.MaxOutputBytes,
	})
	if err != nil || process.ExitCode != 0 {
		return nil, errors.New("nltest controller discovery unavailable")
	}
	return ParseNLTestControllers(process.Stdout, domain), nil
}

func Discover(ctx context.Context, config Config, commands CommandRunner) DiscoveryResult {
	return NewPowerShellCollector(commands, config).Discover(ctx)
}

func TestCapabilities(ctx context.Context, config Config, commands CommandRunner) CapabilityDiagnostics {
	return NewPowerShellCollector(commands, config).Capabilities(ctx)
}

func ParseCapabilityJSON(raw string) (CapabilityDiagnostics, error) {
	value, err := decodeObject(raw)
	if err != nil {
		return CapabilityDiagnostics{}, err
	}
	result := CapabilityDiagnostics{
		AuthenticationMode:       asString(value, "authentication_mode", "authenticationMode"),
		DomainJoined:             asBool(value, "domain_joined", "domainJoined", "PartOfDomain"),
		Domain:                   SafeText(asString(value, "domain", "Domain"), 253),
		PowerShellAvailable:      asBool(value, "powershell_available", "powerShellAvailable"),
		ActiveDirectoryAvailable: asBool(value, "active_directory_module_available", "activeDirectoryModuleAvailable", "ad_module"),
		RepadminAvailable:        asBool(value, "repadmin_available", "repadminAvailable"),
		PermissionReady:          asBool(value, "permission_ready", "permissionReady"),
	}
	if !result.PowerShellAvailable && hasKey(value, "powershell_available", "powerShellAvailable") {
		result.Diagnostics = append(result.Diagnostics, safeDiagnostic("capability", "powershell_unavailable", "PowerShell is unavailable", false))
	}
	if !result.DomainJoined && result.AuthenticationMode != "credential" {
		result.Diagnostics = append(result.Diagnostics, safeDiagnostic("capability", "not_domain_joined", "The workstation is not joined to an Active Directory domain", false))
	}
	if !result.ActiveDirectoryAvailable {
		result.Diagnostics = append(result.Diagnostics, safeDiagnostic("capability", "rsat_unavailable", "The ActiveDirectory PowerShell module is unavailable", false))
	}
	if !result.PermissionReady {
		message := "The current Windows identity is not ready to read Active Directory evidence"
		if result.AuthenticationMode == "credential" {
			message = "The domain Credential Profile could not read the configured Domain Controller; check the account, password, permissions, DNS and AD Web Services connectivity"
		}
		result.Diagnostics = append(result.Diagnostics, safeDiagnostic("capability", "permission_denied", message, true))
	}
	return result, nil
}

func ParseDiscoveryJSON(raw string, maxControllers int) (DiscoveryResult, error) {
	root, err := decodeObject(raw)
	if err != nil {
		return DiscoveryResult{}, err
	}
	if maxControllers <= 0 {
		maxControllers = DefaultMaxControllers
	}
	domainValue := objectValue(root, "domain", "Domain")
	if domainValue == nil {
		domainValue = root
	}
	domainObject, ok := domainValue.(map[string]any)
	if !ok {
		domainObject = root
	}
	domain := DomainIdentity{
		DNSName:              SafeText(asString(domainObject, "dns_name", "dnsName", "DNSRoot", "Domain"), 253),
		ForestName:           SafeText(asString(domainObject, "forest_name", "forestName", "ForestName"), DefaultMaxEvidence),
		DomainMode:           SafeText(asString(domainObject, "domain_mode", "domainMode", "DomainMode"), DefaultMaxEvidence),
		ForestMode:           SafeText(asString(domainObject, "forest_mode", "forestMode", "ForestMode"), DefaultMaxEvidence),
		PDCEmulator:          SafeText(asString(domainObject, "pdc_emulator", "pdcEmulator", "PDCEmulator"), DefaultMaxEvidence),
		RIDMaster:            SafeText(asString(domainObject, "rid_master", "ridMaster", "RIDMaster"), DefaultMaxEvidence),
		InfrastructureMaster: SafeText(asString(domainObject, "infrastructure_master", "infrastructureMaster", "InfrastructureMaster"), DefaultMaxEvidence),
		SchemaMaster:         SafeText(asString(domainObject, "schema_master", "schemaMaster", "SchemaMaster"), DefaultMaxEvidence),
		DomainNamingMaster:   SafeText(asString(domainObject, "domain_naming_master", "domainNamingMaster", "DomainNamingMaster"), DefaultMaxEvidence),
		Sites:                safeStringSlice(objectValue(domainObject, "sites", "Sites"), DefaultMaxEvidence),
	}
	if domain.DNSName == "" {
		domain.DNSName = SafeText(asString(root, "domain_name", "domainName"), 253)
	}
	controllerValue := objectValue(root, "controllers", "Controllers", "domainControllers")
	controllers := parseControllers(controllerValue, maxControllers)
	if len(controllers) == 0 {
		return DiscoveryResult{}, ErrMalformedOutput
	}
	return DiscoveryResult{Domain: domain, Controllers: controllers, Status: StatusOK}, nil
}

func ParseNLTestControllers(raw, domain string) []Controller {
	seen := map[string]struct{}{}
	controllers := make([]Controller, 0)
	for _, line := range strings.Split(raw, "\n") {
		match := nltestControllerPattern.FindStringSubmatch(strings.TrimSpace(line))
		if len(match) != 2 || !validHost(match[1]) {
			continue
		}
		host := strings.TrimSuffix(match[1], ".")
		key := strings.ToLower(host)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		controllers = append(controllers, Controller{Hostname: host, Enabled: true})
	}
	sort.SliceStable(controllers, func(i, j int) bool {
		return strings.ToLower(controllers[i].Hostname) < strings.ToLower(controllers[j].Hostname)
	})
	return controllers
}

func validDomain(value string) bool {
	value = strings.TrimSuffix(strings.TrimSpace(value), ".")
	if value == "" || len(value) > 253 || strings.Contains(value, "..") {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || len(label) > 63 || !regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`).MatchString(label) {
			return false
		}
	}
	return true
}

func discoveryStatus(capabilities CapabilityDiagnostics, controllers []Controller) Status {
	if len(controllers) == 0 {
		return StatusUnknown
	}
	if !capabilities.ReadyForDiscovery() || !capabilities.RepadminAvailable {
		return StatusUnknown
	}
	return StatusOK
}

func collection(started, completed time.Time, method string, partial bool, capability string) CollectionMetadata {
	return CollectionMetadata{Method: method, StartedAt: started, CompletedAt: completed, DurationMS: completed.Sub(started).Milliseconds(), Partial: partial, Capability: capability}
}

func limitControllers(controllers []Controller, limit int) []Controller {
	if limit <= 0 || len(controllers) <= limit {
		return controllers
	}
	return controllers[:limit]
}

func parseControllers(value any, limit int) []Controller {
	items := make([]any, 0)
	switch typed := value.(type) {
	case []any:
		items = typed
	case map[string]any:
		items = append(items, typed)
	default:
		return nil
	}
	seen := map[string]struct{}{}
	controllers := make([]Controller, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		host := SafeText(asString(object, "hostname", "hostName", "HostName", "name"), 253)
		if !validHost(host) {
			continue
		}
		host = strings.TrimSuffix(host, ".")
		if !asBoolDefault(object, true, "enabled", "Enabled") {
			continue
		}
		key := strings.ToLower(host)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		controllers = append(controllers, Controller{
			Hostname:               host,
			IPAddress:              SafeText(asString(object, "ip_address", "ipAddress", "IPv4Address"), 64),
			Site:                   SafeText(asString(object, "site", "Site"), DefaultMaxEvidence),
			IsGlobalCatalog:        asBool(object, "is_global_catalog", "isGlobalCatalog", "IsGlobalCatalog"),
			Enabled:                asBoolDefault(object, true, "enabled", "Enabled"),
			OperatingSystem:        SafeText(asString(object, "operating_system", "operatingSystem", "OperatingSystem"), DefaultMaxEvidence),
			OperatingSystemVersion: SafeText(asString(object, "operating_system_version", "operatingSystemVersion", "OperatingSystemVersion"), DefaultMaxEvidence),
			ComputerObjectDN:       SafeText(asString(object, "computer_object_dn", "computerObjectDN", "ComputerObjectDN"), DefaultMaxEvidence),
		})
	}
	sort.SliceStable(controllers, func(i, j int) bool {
		return strings.ToLower(controllers[i].Hostname) < strings.ToLower(controllers[j].Hostname)
	})
	return limitControllers(controllers, limit)
}

func decodeObject(raw string) (map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(strings.TrimSpace(raw)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, ErrMalformedOutput
	}
	return object, nil
}

func objectValue(object map[string]any, keys ...string) any {
	for key, value := range object {
		for _, wanted := range keys {
			if strings.EqualFold(strings.ReplaceAll(strings.ReplaceAll(key, "_", ""), "-", ""), strings.ReplaceAll(strings.ReplaceAll(wanted, "_", ""), "-", "")) {
				return value
			}
		}
	}
	return nil
}

func hasKey(object map[string]any, keys ...string) bool { return objectValue(object, keys...) != nil }

func asString(object map[string]any, keys ...string) string {
	value := objectValue(object, keys...)
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return fmt.Sprintf("%v", typed)
	default:
		return ""
	}
}

func asBool(object map[string]any, keys ...string) bool {
	value := objectValue(object, keys...)
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true") || typed == "1"
	case json.Number:
		return typed.String() == "1"
	default:
		return false
	}
}

func asBoolDefault(object map[string]any, fallback bool, keys ...string) bool {
	if !hasKey(object, keys...) {
		return fallback
	}
	return asBool(object, keys...)
}

func safeStringSlice(value any, limit int) []string {
	values, ok := value.([]any)
	if !ok {
		if valueString, isString := value.(string); isString && strings.TrimSpace(valueString) != "" {
			return []string{SafeText(valueString, limit)}
		}
		return nil
	}
	result := make([]string, 0, len(values))
	for _, item := range values {
		if itemString, ok := item.(string); ok {
			result = append(result, SafeText(itemString, limit))
		}
	}
	return result
}
