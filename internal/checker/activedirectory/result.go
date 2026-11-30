package activedirectory

import (
	"sort"
	"strconv"
	"time"
)

// BuildRunResult composes the normalized discovery and per-controller results
// without reaching into persistence or UI state. The application report
// service owns JSON/HTML export for the completed Run Snapshot.
func BuildRunResult(discovery DiscoveryResult, results []ControllerResult, started, completed time.Time) RunResult {
	if started.IsZero() {
		started = discovery.Collection.StartedAt
	}
	if completed.IsZero() {
		completed = discovery.Collection.CompletedAt
	}
	if completed.IsZero() {
		completed = time.Now()
	}
	if started.IsZero() {
		started = completed
	}
	statuses := make([]Status, 0, len(results)+1)
	for index := range results {
		results[index] = sanitizeResult(results[index])
		statuses = append(statuses, results[index].Status)
	}
	if discovery.Status != "" {
		statuses = append(statuses, discovery.Status)
	}
	status := AggregateStatus(statuses...)
	partial := discovery.Partial
	for _, result := range results {
		partial = partial || result.Partial
	}
	return RunResult{
		SchemaVersion:  ResultSchemaVersion,
		CheckerVersion: CheckerVersion,
		Domain:         discovery.Domain,
		Capabilities:   discovery.Capabilities,
		Controllers:    results,
		Status:         status,
		Summary:        runSummary(status, len(results), partial),
		StartedAt:      started,
		CompletedAt:    completed,
		Duration:       completed.Sub(started),
		Partial:        partial,
		Collection:     CollectionMetadata{Method: "PowerShell/RSAT + TCP/share probes + repadmin /showrepl", StartedAt: started, CompletedAt: completed, DurationMS: completed.Sub(started).Milliseconds(), Partial: partial},
	}
}

func sanitizeResult(result ControllerResult) ControllerResult {
	result.SchemaVersion = ResultSchemaVersion
	result.CheckerVersion = CheckerVersion
	result.Status = NormalizeStatus(string(result.Status))
	result.Summary = SafeText(result.Summary, DefaultMaxEvidence)
	result.Controller.Hostname = SafeText(result.Controller.Hostname, 253)
	result.Controller.IPAddress = SafeText(result.Controller.IPAddress, 64)
	result.Controller.Site = SafeText(result.Controller.Site, DefaultMaxEvidence)
	result.Controller.OperatingSystem = SafeText(result.Controller.OperatingSystem, DefaultMaxEvidence)
	result.Controller.OperatingSystemVersion = SafeText(result.Controller.OperatingSystemVersion, DefaultMaxEvidence)
	result.Controller.ComputerObjectDN = SafeText(result.Controller.ComputerObjectDN, DefaultMaxEvidence)
	result.CollectionMethod = SafeText(result.CollectionMethod, DefaultMaxEvidence)
	for index := range result.Findings {
		result.Findings[index] = safeFinding(result.Findings[index].Code, result.Findings[index].Title, result.Findings[index].Detail, result.Findings[index].Severity)
	}
	result.Replication.Diagnostic = SafeText(result.Replication.Diagnostic, DefaultMaxEvidence)
	for index := range result.Replication.Details {
		partner := &result.Replication.Details[index]
		partner.SourceDSA = SafeText(partner.SourceDSA, DefaultMaxEvidence)
		partner.SourceSite = SafeText(partner.SourceSite, DefaultMaxEvidence)
		partner.DestinationDSA = SafeText(partner.DestinationDSA, DefaultMaxEvidence)
		partner.DestinationSite = SafeText(partner.DestinationSite, DefaultMaxEvidence)
		partner.NamingContext = SafeText(partner.NamingContext, DefaultMaxEvidence)
		partner.LastFailureTime = SafeText(partner.LastFailureTime, DefaultMaxEvidence)
		partner.LastSuccessTime = SafeText(partner.LastSuccessTime, DefaultMaxEvidence)
		partner.LastFailureStatus = SafeText(partner.LastFailureStatus, DefaultMaxEvidence)
	}
	return result
}

func runSummary(status Status, controllers int, partial bool) string {
	state := string(status)
	if partial {
		return state + " across " + strconv.Itoa(controllers) + " controller(s); evidence is partial"
	}
	return state + " across " + strconv.Itoa(controllers) + " controller(s)"
}

func sortedMapKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
