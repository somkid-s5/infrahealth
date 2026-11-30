package servicechecks

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type HostThresholds struct {
	CPUWarningPercent          float64 `json:"cpuWarningPercent"`
	CPUCriticalPercent         float64 `json:"cpuCriticalPercent"`
	MemoryAvailableWarningPct  float64 `json:"memoryAvailableWarningPct"`
	MemoryAvailableCriticalPct float64 `json:"memoryAvailableCriticalPct"`
	FilesystemWarningPercent   float64 `json:"filesystemWarningPercent"`
	FilesystemCriticalPercent  float64 `json:"filesystemCriticalPercent"`
}

func DefaultHostThresholds() HostThresholds {
	return HostThresholds{
		CPUWarningPercent:          80,
		CPUCriticalPercent:         90,
		MemoryAvailableWarningPct:  35,
		MemoryAvailableCriticalPct: 20,
		FilesystemWarningPercent:   80,
		FilesystemCriticalPercent:  95,
	}
}

func (t HostThresholds) withDefaults() HostThresholds {
	defaults := DefaultHostThresholds()
	if t.CPUWarningPercent <= 0 {
		t.CPUWarningPercent = defaults.CPUWarningPercent
	}
	if t.CPUCriticalPercent <= 0 {
		t.CPUCriticalPercent = defaults.CPUCriticalPercent
	}
	if t.MemoryAvailableWarningPct <= 0 {
		t.MemoryAvailableWarningPct = defaults.MemoryAvailableWarningPct
	}
	if t.MemoryAvailableCriticalPct <= 0 {
		t.MemoryAvailableCriticalPct = defaults.MemoryAvailableCriticalPct
	}
	if t.FilesystemWarningPercent <= 0 {
		t.FilesystemWarningPercent = defaults.FilesystemWarningPercent
	}
	if t.FilesystemCriticalPercent <= 0 {
		t.FilesystemCriticalPercent = defaults.FilesystemCriticalPercent
	}
	return t
}

type FilesystemTarget struct {
	Path            string  `json:"path"`
	WarningPercent  float64 `json:"warningPercent,omitempty"`
	CriticalPercent float64 `json:"criticalPercent,omitempty"`
}

type HostTarget struct {
	ID                   string             `json:"id"`
	Name                 string             `json:"name"`
	Address              string             `json:"address"`
	CredentialProfileID  string             `json:"credentialProfileId"`
	PinnedSSHFingerprint string             `json:"pinnedSshFingerprint,omitempty"`
	TrustOnFirstUse      bool               `json:"trustOnFirstUse"`
	Timeout              time.Duration      `json:"timeout"`
	Transport            TransportPolicy    `json:"transport"`
	Filesystems          []FilesystemTarget `json:"filesystems"`
	Thresholds           HostThresholds     `json:"thresholds"`
}

type HostChecker struct {
	SSH   SSHFactory
	Clock Clock
}

type hostOperations struct {
	cpu         SSHOperation
	memory      SSHOperation
	pageSize    SSHOperation
	filesystems SSHOperation
	pools       SSHOperation
	devices     SSHOperation
}

func (operations hostOperations) operations() []SSHOperation {
	result := []SSHOperation{operations.cpu, operations.memory}
	if operations.pageSize != "" {
		result = append(result, operations.pageSize)
	}
	return append(result, operations.filesystems, operations.pools, operations.devices)
}

func hostCommandPlan(osName string) (hostOperations, bool) {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "linux":
		return hostOperations{cpu: SSHHostCPU, memory: SSHHostMemory, filesystems: SSHFilesystems, pools: SSHZFSPools, devices: SSHZFSDevices}, true
	case "sunos":
		return hostOperations{cpu: SSHHostCPU, memory: SSHHostMemorySunOS, pageSize: SSHHostMemoryPageSize, filesystems: SSHFilesystemsSunOS, pools: SSHZFSPoolsSunOS, devices: SSHZFSDevicesSunOS}, true
	case "aix":
		return hostOperations{cpu: SSHHostCPU, memory: SSHHostMemoryAIX, filesystems: SSHFilesystemsSunOS, pools: SSHZFSPoolsSunOS, devices: SSHZFSDevicesSunOS}, true
	default:
		return hostOperations{}, false
	}
}

func ValidateHostTarget(target HostTarget) []ValidationError {
	errorsFound := make([]ValidationError, 0, 7)
	if strings.TrimSpace(target.ID) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "id", Code: "required", Message: "Host Target id is required"})
	}
	if strings.TrimSpace(target.Name) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "name", Code: "required", Message: "Host Target name is required"})
	}
	if strings.TrimSpace(target.Address) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "address", Code: "required", Message: "Host address is required"})
	}
	if strings.TrimSpace(target.CredentialProfileID) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "credentialProfileId", Code: "required", Message: "Credential Profile reference is required"})
	}
	if target.Timeout < 0 {
		errorsFound = append(errorsFound, ValidationError{Field: "timeout", Code: "invalid", Message: "Timeout cannot be negative"})
	}
	if len(target.Filesystems) == 0 {
		errorsFound = append(errorsFound, ValidationError{Field: "filesystems", Code: "required", Message: "At least one filesystem path is required"})
	}
	seen := map[string]bool{}
	for index, filesystem := range target.Filesystems {
		path := strings.TrimSpace(filesystem.Path)
		if path == "" || !strings.HasPrefix(path, "/") {
			errorsFound = append(errorsFound, ValidationError{Field: fmt.Sprintf("filesystems[%d].path", index), Code: "invalid", Message: "Filesystem path must be an absolute path"})
		}
		if seen[path] {
			errorsFound = append(errorsFound, ValidationError{Field: fmt.Sprintf("filesystems[%d].path", index), Code: "duplicate", Message: "Filesystem paths must be unique"})
		}
		seen[path] = true
	}
	thresholds := target.Thresholds.withDefaults()
	if thresholds.CPUWarningPercent >= thresholds.CPUCriticalPercent {
		errorsFound = append(errorsFound, ValidationError{Field: "thresholds.cpu", Code: "invalid", Message: "CPU warning threshold must be below critical threshold"})
	}
	if thresholds.MemoryAvailableWarningPct <= thresholds.MemoryAvailableCriticalPct {
		errorsFound = append(errorsFound, ValidationError{Field: "thresholds.memory", Code: "invalid", Message: "Available memory warning threshold must be above critical threshold"})
	}
	if thresholds.FilesystemWarningPercent >= thresholds.FilesystemCriticalPercent {
		errorsFound = append(errorsFound, ValidationError{Field: "thresholds.filesystem", Code: "invalid", Message: "Filesystem warning threshold must be below critical threshold"})
	}
	return errorsFound
}

func (c HostChecker) Run(ctx context.Context, target HostTarget) ComponentResult {
	started := nowUTC(c.Clock)
	result := newComponentResult("host-capacity-zfs", target.ID, target.Name, target.Address, started)
	if validation := ValidateHostTarget(target); len(validation) != 0 {
		result.Partial = true
		result.ErrorCode = "invalid_configuration"
		result.Findings = []Finding{{Code: result.ErrorCode, Title: "Host configuration is incomplete", Detail: "The host Target configuration is invalid", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "Host evidence is unavailable", nowUTC(c.Clock))
	}
	if c.SSH == nil {
		result.Partial = true
		result.ErrorCode = "capability_unavailable"
		result.Findings = []Finding{{Code: result.ErrorCode, Title: "SSH capability unavailable", Detail: "The fixed read-only SSH adapter is not configured", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "Host evidence is unavailable", nowUTC(c.Clock))
	}
	operationContext, cancel := targetContext(ctx, target.Timeout)
	defer cancel()
	client, err := c.SSH.Open(operationContext, target)
	if err != nil || client == nil {
		result.Partial = true
		result.ErrorCode = "ssh_connection_failed"
		result.Findings = []Finding{{Code: result.ErrorCode, Title: "Host SSH evidence unavailable", Detail: "The fixed read-only SSH connection could not be established", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "Host evidence is unavailable", nowUTC(c.Clock))
	}
	defer closeReadOnlyClient(client)

	osOutput, osErr := client.Run(operationContext, SSHDetectOS)
	if osErr != nil {
		result.Partial = true
		result.ErrorCode = "os_detection_failed"
		result.Findings = []Finding{{Code: result.ErrorCode, Title: "Host operating system unavailable", Detail: "The fixed read-only OS detection command could not be completed", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "Host evidence is unavailable", nowUTC(c.Clock))
	}
	osName := strings.TrimSpace(strings.Split(strings.TrimSpace(osOutput), "\n")[0])
	plan, supported := hostCommandPlan(osName)
	if !supported {
		result.Partial = true
		result.ErrorCode = "unsupported_os"
		result.Findings = []Finding{{Code: result.ErrorCode, Title: "Host operating system is unsupported", Detail: "Host collection only supports Linux, SunOS, and AIX", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "Host evidence is unavailable", nowUTC(c.Clock))
	}
	result.Measurements["os"] = osName
	result.Evidence = append(result.Evidence, Evidence{Label: "Operating system", Value: osName})
	operations := plan.operations()
	outputs := make(map[SSHOperation]string, len(operations))
	failed := make([]SSHOperation, 0)
	for _, operation := range operations {
		output, operationErr := client.Run(operationContext, operation)
		if operationErr != nil {
			failed = append(failed, operation)
			continue
		}
		outputs[operation] = output
	}
	if len(failed) != 0 {
		result.Partial = true
		result.ErrorCode = "partial_ssh_collection"
		failedNames := make([]string, 0, len(failed))
		for _, operation := range failed {
			failedNames = append(failedNames, string(operation))
		}
		result.Findings = append(result.Findings, Finding{Code: result.ErrorCode, Title: "Some host metrics are unavailable", Detail: "Failed fixed operations: " + strings.Join(failedNames, ", "), Severity: StatusUnknown})
	}
	if deadlineErr := operationContext.Err(); deadlineErr != nil {
		result.Partial = true
		result.ErrorCode = "timeout"
	}

	statuses := make([]HealthStatus, 0, 5)
	thresholds := target.Thresholds.withDefaults()
	if cpuText, ok := outputs[plan.cpu]; ok {
		cpu, parseErr := parseCPU(cpuText)
		if parseErr != nil {
			statuses = append(statuses, StatusUnknown)
			result.Partial = true
			result.ErrorCode = "malformed_cpu"
			result.Findings = append(result.Findings, Finding{Code: result.ErrorCode, Title: "CPU evidence could not be parsed", Detail: "The " + osName + " CPU sample did not match a supported format", Severity: StatusUnknown})
		} else {
			result.Measurements["cpu_used_pct"] = cpu
			result.Evidence = append(result.Evidence, Evidence{Label: "CPU used", Value: fmt.Sprintf("%.1f%%", cpu)})
			status := thresholdHigh(cpu, thresholds.CPUWarningPercent, thresholds.CPUCriticalPercent)
			statuses = append(statuses, status)
			if status != StatusOK {
				result.Findings = append(result.Findings, Finding{Code: "cpu_threshold", Title: "CPU capacity threshold exceeded", Detail: fmt.Sprintf("CPU used is %.1f%%", cpu), Severity: status})
			}
		}
	} else {
		statuses = append(statuses, StatusUnknown)
	}

	if memoryText, ok := outputs[plan.memory]; ok {
		memory, parseErr := parseHostMemory(osName, memoryText, outputs[plan.pageSize])
		if parseErr != nil {
			statuses = append(statuses, StatusUnknown)
			result.Partial = true
			result.ErrorCode = "malformed_memory"
			result.Findings = append(result.Findings, Finding{Code: result.ErrorCode, Title: "Memory evidence could not be parsed", Detail: "The " + osName + " memory output did not contain valid total and available values", Severity: StatusUnknown})
		} else {
			result.Measurements["memory_total_bytes"] = memory.TotalBytes
			result.Measurements["memory_available_bytes"] = memory.AvailableBytes
			result.Measurements["memory_available_pct"] = memory.AvailablePercent
			result.Evidence = append(result.Evidence, Evidence{Label: "Memory available", Value: fmt.Sprintf("%.1f%%", memory.AvailablePercent)})
			status := thresholdLow(memory.AvailablePercent, thresholds.MemoryAvailableWarningPct, thresholds.MemoryAvailableCriticalPct)
			statuses = append(statuses, status)
			if status != StatusOK {
				result.Findings = append(result.Findings, Finding{Code: "memory_threshold", Title: "Available memory threshold exceeded", Detail: fmt.Sprintf("Available memory is %.1f%%", memory.AvailablePercent), Severity: status})
			}
		}
	} else {
		statuses = append(statuses, StatusUnknown)
	}

	if filesystemText, ok := outputs[plan.filesystems]; ok {
		filesystems, parseErr := parseFilesystems(filesystemText)
		if parseErr != nil {
			statuses = append(statuses, StatusUnknown)
			result.Partial = true
			result.ErrorCode = "malformed_filesystems"
			result.Findings = append(result.Findings, Finding{Code: result.ErrorCode, Title: "Filesystem evidence could not be parsed", Detail: "The host filesystem command returned no supported rows", Severity: StatusUnknown})
		} else {
			filesystemStatus := StatusOK
			for _, configured := range target.Filesystems {
				filesystem, found := filesystems[strings.TrimSpace(configured.Path)]
				if !found {
					filesystemStatus = AggregateStatus(filesystemStatus, StatusWarning)
					result.Partial = true
					result.Findings = append(result.Findings, Finding{Code: "filesystem_missing", Title: "Configured filesystem was not reported", Detail: configured.Path, Severity: StatusWarning})
					continue
				}
				warning, critical := configured.WarningPercent, configured.CriticalPercent
				if warning <= 0 {
					warning = thresholds.FilesystemWarningPercent
				}
				if critical <= 0 {
					critical = thresholds.FilesystemCriticalPercent
				}
				result.Measurements["filesystem."+configured.Path+".used_pct"] = filesystem.UsedPercent
				result.Measurements["filesystem."+configured.Path+".capacity_bytes"] = filesystem.CapacityBytes
				filesystemStatus = AggregateStatus(filesystemStatus, thresholdHigh(filesystem.UsedPercent, warning, critical))
				if filesystem.UsedPercent >= warning {
					severity := thresholdHigh(filesystem.UsedPercent, warning, critical)
					result.Findings = append(result.Findings, Finding{Code: "filesystem_threshold", Title: "Filesystem capacity threshold exceeded", Detail: fmt.Sprintf("%s is %.1f%% used", configured.Path, filesystem.UsedPercent), Severity: severity})
				}
			}
			statuses = append(statuses, filesystemStatus)
		}
	} else {
		statuses = append(statuses, StatusUnknown)
	}

	zfsStatus := StatusOK
	if poolText, ok := outputs[plan.pools]; ok {
		pools, parseErr := parseZFSPools(poolText)
		if parseErr != nil {
			zfsStatus = StatusUnknown
			result.Partial = true
			result.ErrorCode = "malformed_zfs_pools"
			result.Findings = append(result.Findings, Finding{Code: result.ErrorCode, Title: "ZFS pool evidence could not be parsed", Detail: "The ZFS status output did not contain recognizable pool states", Severity: StatusUnknown})
		} else if len(pools) == 0 {
			zfsStatus = StatusWarning
			result.Findings = append(result.Findings, Finding{Code: "zfs_empty", Title: "ZFS pool listing is empty", Detail: "No ZFS pool was reported by the fixed read-only operation", Severity: StatusWarning})
		} else {
			for _, pool := range pools {
				result.Measurements["zfs.pool."+pool.Name] = pool.State
				zfsStatus = AggregateStatus(zfsStatus, zfsHealthStatus(pool.State))
			}
		}
	} else {
		zfsStatus = StatusUnknown
	}
	if deviceText, ok := outputs[plan.devices]; ok {
		devices, parseErr := parseZFSDevices(deviceText)
		if parseErr != nil {
			zfsStatus = AggregateStatus(zfsStatus, StatusUnknown)
			result.Partial = true
			result.ErrorCode = "malformed_zfs_devices"
			result.Findings = append(result.Findings, Finding{Code: result.ErrorCode, Title: "ZFS device evidence could not be parsed", Detail: "The ZFS status output did not contain recognizable device states", Severity: StatusUnknown})
		} else if len(devices) == 0 && zfsStatus == StatusOK {
			zfsStatus = StatusWarning
			result.Findings = append(result.Findings, Finding{Code: "zfs_devices_empty", Title: "ZFS member listing is empty", Detail: "No ZFS member device was reported", Severity: StatusWarning})
		} else {
			for _, device := range devices {
				result.Measurements["zfs.device."+device.Name] = device.State
				zfsStatus = AggregateStatus(zfsStatus, zfsHealthStatus(device.State))
			}
		}
	} else {
		zfsStatus = AggregateStatus(zfsStatus, StatusUnknown)
	}
	statuses = append(statuses, zfsStatus)

	status := AggregateStatus(statuses...)
	if len(failed) == len(operations) {
		status = StatusUnknown
		result.Partial = true
	}
	if status == StatusOK {
		result.Summary = fmt.Sprintf("CPU %.1f%% · memory available %.1f%% · ZFS OK", numberMeasurement(result.Measurements, "cpu_used_pct"), numberMeasurement(result.Measurements, "memory_available_pct"))
	} else {
		result.Summary = fmt.Sprintf("CPU %s · memory available %s · ZFS %s", measurementText(result.Measurements, "cpu_used_pct"), measurementText(result.Measurements, "memory_available_pct"), statusText(zfsStatus))
	}
	return finishComponentResult(result, status, result.Summary, nowUTC(c.Clock))
}

func AssessHost(ctx context.Context, target HostTarget, factory SSHFactory) ComponentResult {
	return (HostChecker{SSH: factory}).Run(ctx, target)
}

func AssessHosts(ctx context.Context, targets []HostTarget, factory SSHFactory) []ComponentResult {
	results := make([]ComponentResult, 0, len(targets))
	for _, target := range targets {
		results = append(results, AssessHost(ctx, target, factory))
	}
	return results
}

type MemoryMeasurement struct {
	TotalBytes       int64
	AvailableBytes   int64
	AvailablePercent float64
}

type FilesystemMeasurement struct {
	Path          string
	CapacityBytes int64
	UsedPercent   float64
}

type ZFSHealth struct {
	Name  string
	State string
}

var percentPattern = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*%`)
var idleCPUPattern = regexp.MustCompile(`(?i)^([0-9]+(?:\.[0-9]+)?)%?(?:id|idle)$`)

func parseCPU(output string) (float64, error) {
	output = strings.TrimSpace(output)
	if output == "" {
		return 0, errors.New("empty CPU output")
	}
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		for index, field := range fields {
			if strings.EqualFold(strings.Trim(field, ":,"), "id") || strings.EqualFold(strings.Trim(field, ":,"), "idle") {
				if index == 0 {
					continue
				}
				idle := strings.TrimRight(fields[index-1], ",")
				idle = strings.TrimSuffix(idle, "%")
				value, err := parsePercent(idle)
				if err == nil {
					return 100 - value, nil
				}
			}
			if matches := idleCPUPattern.FindStringSubmatch(strings.Trim(field, ",")); len(matches) == 2 {
				value, err := parsePercent(matches[1])
				if err == nil {
					return 100 - value, nil
				}
			}
		}
	}
	// vmstat is available on Linux, SunOS, and AIX. Use its named idle column
	// and the latest sample; the first sample is often an average since boot.
	idleIndex := -1
	latestIdle := ""
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		for index, field := range fields {
			if strings.EqualFold(strings.Trim(field, ":,"), "id") || strings.EqualFold(strings.Trim(field, ":,"), "idle") {
				idleIndex = index
				break
			}
		}
		if idleIndex < 0 || len(fields) <= idleIndex {
			continue
		}
		candidate := strings.TrimSuffix(strings.Trim(fields[idleIndex], ","), "%")
		if value, err := strconv.ParseFloat(candidate, 64); err == nil && value >= 0 && value <= 100 {
			latestIdle = candidate
		}
	}
	if latestIdle != "" {
		idle, err := parsePercent(latestIdle)
		if err == nil {
			return 100 - idle, nil
		}
	}
	if strings.Contains(strings.ToLower(output), "cpu") && strings.Contains(strings.ToLower(output), "used") {
		if matches := percentPattern.FindStringSubmatch(output); len(matches) == 2 {
			return parsePercent(matches[1])
		}
	}
	return 0, errors.New("CPU output did not contain a percentage")
}

func ParseCPU(output string) (float64, error) { return parseCPU(output) }

func parseHostMemory(osName, output, pageSizeOutput string) (MemoryMeasurement, error) {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "linux":
		return parseMemory(output)
	case "sunos":
		return parseSunOSMemory(output, pageSizeOutput)
	case "aix":
		return parseAIXMemory(output)
	default:
		return MemoryMeasurement{}, errors.New("host operating system is unsupported")
	}
}

func parsePercent(value string) (float64, error) {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || parsed < 0 || parsed > 100 {
		return 0, errors.New("percentage is outside the supported range")
	}
	return parsed, nil
}

func parseMemory(output string) (MemoryMeasurement, error) {
	lines := strings.Split(output, "\n")
	values := map[string]int64{}
	var explicitPercent float64
	var hasExplicitPercent bool
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if matches := regexp.MustCompile(`(?i)(?:available|avail)[^0-9]*([0-9]+(?:\.[0-9]+)?)\s*%`).FindStringSubmatch(line); len(matches) == 2 {
			if parsed, err := parsePercent(matches[1]); err == nil {
				explicitPercent, hasExplicitPercent = parsed, true
			}
		}
		fields := strings.Fields(strings.ReplaceAll(line, ":", " "))
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(strings.ToLower(fields[0]), ":")
		value, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		multiplier := int64(1)
		if len(fields) >= 3 {
			switch strings.ToLower(fields[2]) {
			case "kb", "kib":
				multiplier = 1024
			case "mb", "mib":
				multiplier = 1024 * 1024
			case "gb", "gib":
				multiplier = 1024 * 1024 * 1024
			}
		}
		values[key] = value * multiplier
	}
	total, totalOK := values["memtotal"]
	available, availableOK := values["memavailable"]
	if !availableOK {
		available, availableOK = values["available"]
	}
	if !availableOK {
		free := values["memfree"]
		buffers := values["buffers"]
		cached := values["cached"]
		if free > 0 || buffers > 0 || cached > 0 {
			available, availableOK = free+buffers+cached, true
		}
	}
	if !totalOK || total <= 0 || !availableOK || available < 0 || available > total {
		return MemoryMeasurement{}, errors.New("memory output did not contain valid total and available values")
	}
	percent := float64(available) * 100 / float64(total)
	if hasExplicitPercent {
		percent = explicitPercent
	}
	return MemoryMeasurement{TotalBytes: total, AvailableBytes: available, AvailablePercent: percent}, nil
}

func ParseMemory(output string) (MemoryMeasurement, error) { return parseMemory(output) }

func parseSunOSMemory(output, pageSizeOutput string) (MemoryMeasurement, error) {
	values := map[string]int64{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		value, err := strconv.ParseInt(fields[len(fields)-1], 10, 64)
		if err == nil && value >= 0 {
			values[key] = value
		}
	}
	physmem, hasTotal := values["unix:0:system_pages:physmem"]
	freemem, hasAvailable := values["unix:0:system_pages:freemem"]
	pageFields := strings.Fields(pageSizeOutput)
	if !hasTotal || !hasAvailable || len(pageFields) == 0 {
		return MemoryMeasurement{}, errors.New("SunOS kstat output did not contain physical and free pages")
	}
	pageSize, err := strconv.ParseInt(strings.TrimSpace(pageFields[0]), 10, 64)
	if err != nil || pageSize <= 0 || pageSize > 1<<20 {
		return MemoryMeasurement{}, errors.New("SunOS page size is invalid")
	}
	maxInt64 := int64(^uint64(0) >> 1)
	if physmem <= 0 || freemem > physmem || physmem > maxInt64/pageSize {
		return MemoryMeasurement{}, errors.New("SunOS memory page counts are invalid")
	}
	total := physmem * pageSize
	available := freemem * pageSize
	return MemoryMeasurement{TotalBytes: total, AvailableBytes: available, AvailablePercent: float64(available) * 100 / float64(total)}, nil
}

func ParseSunOSMemory(output, pageSizeOutput string) (MemoryMeasurement, error) {
	return parseSunOSMemory(output, pageSizeOutput)
}

func parseAIXMemory(output string) (MemoryMeasurement, error) {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || !strings.EqualFold(fields[0], "memory") {
			continue
		}
		totalKB, totalErr := strconv.ParseInt(fields[1], 10, 64)
		availableKB, availableErr := strconv.ParseInt(fields[3], 10, 64)
		maxInt64 := int64(^uint64(0) >> 1)
		if totalErr != nil || availableErr != nil || totalKB <= 0 || availableKB < 0 || availableKB > totalKB || totalKB > maxInt64/1024 {
			return MemoryMeasurement{}, errors.New("AIX svmon output did not contain valid memory values")
		}
		total, available := totalKB*1024, availableKB*1024
		return MemoryMeasurement{TotalBytes: total, AvailableBytes: available, AvailablePercent: float64(available) * 100 / float64(total)}, nil
	}
	return MemoryMeasurement{}, errors.New("AIX svmon output did not contain a memory row")
}

func ParseAIXMemory(output string) (MemoryMeasurement, error) { return parseAIXMemory(output) }

func parseFilesystems(output string) (map[string]FilesystemMeasurement, error) {
	measurements := make(map[string]FilesystemMeasurement)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "filesystem") {
			continue
		}
		fields := strings.Fields(line)
		percentIndex := -1
		for index, field := range fields {
			if strings.HasSuffix(field, "%") {
				percentIndex = index
				break
			}
		}
		if percentIndex < 1 || percentIndex+1 >= len(fields) {
			continue
		}
		used, err := parsePercent(strings.TrimSuffix(fields[percentIndex], "%"))
		if err != nil {
			continue
		}
		capacityField := "0"
		if percentIndex >= 3 {
			capacityField = fields[percentIndex-3]
		}
		capacity, err := strconv.ParseInt(capacityField, 10, 64)
		if err != nil {
			capacity = 0
		}
		mount := strings.Join(fields[percentIndex+1:], " ")
		measurements[mount] = FilesystemMeasurement{Path: mount, CapacityBytes: capacity * 1024, UsedPercent: used}
	}
	if len(measurements) == 0 {
		return nil, errors.New("filesystem output did not contain a parseable row")
	}
	return measurements, nil
}

func ParseFilesystems(output string) (map[string]FilesystemMeasurement, error) {
	return parseFilesystems(output)
}

func parseZFSPools(output string) ([]ZFSHealth, error) {
	result := make([]ZFSHealth, 0)
	poolName := ""
	poolState := ""
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "pool:") {
			if poolName != "" && poolState != "" {
				result = append(result, ZFSHealth{Name: poolName, State: poolState})
			}
			poolName = strings.TrimSpace(trimmed[len("pool:"):])
			poolState = ""
			continue
		}
		if strings.HasPrefix(lower, "state:") {
			poolState = normalizeZFSState(strings.TrimSpace(trimmed[len("state:"):]))
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.EqualFold(fields[0], "name") || strings.EqualFold(fields[0], "pool") {
			continue
		}
		state := normalizeZFSState(fields[len(fields)-1])
		if state == "" || poolName != "" {
			continue
		}
		result = append(result, ZFSHealth{Name: fields[0], State: state})
	}
	if poolName != "" && poolState != "" {
		result = append(result, ZFSHealth{Name: poolName, State: poolState})
	}
	return result, nil
}

func ParseZFSPools(output string) ([]ZFSHealth, error) { return parseZFSPools(output) }

func parseZFSDevices(output string) ([]ZFSHealth, error) {
	result := make([]ZFSHealth, 0)
	poolName := ""
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasSuffix(trimmed, ":") || strings.HasPrefix(trimmed, "pool:") || strings.HasPrefix(strings.ToLower(trimmed), "state:") || strings.HasPrefix(strings.ToLower(trimmed), "errors:") {
			if strings.HasPrefix(trimmed, "pool:") {
				poolName = strings.TrimSpace(strings.TrimPrefix(trimmed, "pool:"))
			}
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			continue
		}
		stateIndex := -1
		for index := len(fields) - 1; index >= 1; index-- {
			if normalizeZFSState(fields[index]) != "" {
				stateIndex = index
				break
			}
		}
		if stateIndex < 1 {
			continue
		}
		name := fields[0]
		if name == poolName || strings.HasPrefix(strings.ToLower(name), "mirror-") || strings.HasPrefix(strings.ToLower(name), "raidz") || strings.HasPrefix(strings.ToLower(name), "spare-") {
			continue
		}
		result = append(result, ZFSHealth{Name: name, State: normalizeZFSState(fields[stateIndex])})
	}
	return result, nil
}

func ParseZFSDevices(output string) ([]ZFSHealth, error) { return parseZFSDevices(output) }

func normalizeZFSState(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	switch value {
	case "ONLINE", "DEGRADED", "OFFLINE", "FAULTED", "UNAVAIL", "REMOVED":
		return value
	default:
		return ""
	}
}

func thresholdHigh(value, warning, critical float64) HealthStatus {
	if value >= critical {
		return StatusCritical
	}
	if value >= warning {
		return StatusWarning
	}
	return StatusOK
}

func thresholdLow(value, warning, critical float64) HealthStatus {
	if value <= critical {
		return StatusCritical
	}
	if value <= warning {
		return StatusWarning
	}
	return StatusOK
}

func zfsHealthStatus(state string) HealthStatus {
	switch normalizeZFSState(state) {
	case "ONLINE":
		return StatusOK
	case "DEGRADED":
		return StatusWarning
	case "OFFLINE", "FAULTED", "UNAVAIL", "REMOVED":
		return StatusCritical
	default:
		return StatusUnknown
	}
}

func numberMeasurement(measurements map[string]any, key string) float64 {
	value, ok := measurements[key]
	if !ok {
		return 0
	}
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	default:
		return 0
	}
}

func measurementText(measurements map[string]any, key string) string {
	if _, ok := measurements[key]; !ok {
		return "unknown"
	}
	return fmt.Sprintf("%.1f%%", numberMeasurement(measurements, key))
}

func statusText(status HealthStatus) string {
	if !status.Valid() {
		return string(StatusUnknown)
	}
	return string(status)
}

func sortedFilesystemPaths(measurements map[string]FilesystemMeasurement) []string {
	paths := make([]string, 0, len(measurements))
	for path := range measurements {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}
