package activedirectory

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

type RepadminCollector struct {
	Commands CommandRunner
	Config   Config
	Clock    Clock
	Location *time.Location
}

func NewRepadminCollector(commands CommandRunner, config Config) *RepadminCollector {
	if commands == nil {
		commands = NewNativeCommandRunner()
	}
	return &RepadminCollector{Commands: commands, Config: config.normalized(), Clock: time.Now, Location: time.UTC}
}

func NewReplicationCollector(commands CommandRunner, config Config) *RepadminCollector {
	return NewRepadminCollector(commands, config)
}

func (r *RepadminCollector) executable() string {
	if strings.TrimSpace(r.Config.RepadminExecutable) != "" {
		return r.Config.RepadminExecutable
	}
	return "repadmin.exe"
}

func (r *RepadminCollector) Collect(ctx context.Context, hostname string) (ReplicationEvidence, error) {
	if !validHost(hostname) {
		return ReplicationEvidence{Diagnostic: "controller address is invalid"}, errors.New("invalid controller address")
	}
	config := r.Config.normalized()
	deadline, cancel := boundedContext(ctx, config.Timeout)
	defer cancel()
	process, err := r.Commands.Run(deadline, CommandSpec{
		Executable:     r.executable(),
		Args:           []string{"/showrepl", strings.TrimSuffix(strings.TrimSpace(hostname), "."), "/csv"},
		MaxOutputBytes: config.MaxOutputBytes,
	})
	if err != nil {
		return ReplicationEvidence{Diagnostic: commandDiagnostic(err)}, err
	}
	if process.Truncated {
		return ReplicationEvidence{Diagnostic: "replication output exceeded its bound"}, ErrOutputLimit
	}
	now := time.Now()
	if r.Clock != nil {
		now = r.Clock()
	}
	evidence, parseErr := ParseReplicationCSV(process.Stdout, now, r.Location)
	if parseErr != nil {
		return ReplicationEvidence{Diagnostic: "replication output was malformed"}, parseErr
	}
	if process.ExitCode != 0 {
		evidence.Partial = true
		evidence.Diagnostic = fmt.Sprintf("repadmin returned exit code %d", process.ExitCode)
	}
	return evidence, nil
}

func ParseReplicationOutput(raw string, now time.Time) ReplicationEvidence {
	evidence, err := ParseReplicationCSV(raw, now, time.UTC)
	if err != nil {
		return ReplicationEvidence{Diagnostic: SafeText(err.Error(), DefaultMaxEvidence)}
	}
	return evidence
}

func ParseRepadminOutput(raw string, now time.Time) ReplicationEvidence {
	return ParseReplicationOutput(raw, now)
}

func ParseReplicationCSV(raw string, now time.Time, location *time.Location) (ReplicationEvidence, error) {
	if location == nil {
		location = time.UTC
	}
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "\ufeff")
	if raw == "" || len(raw) > 4*1024*1024 {
		return ReplicationEvidence{}, ErrMalformedOutput
	}
	if now.IsZero() {
		now = time.Now()
	}
	rows, headers, err := readReplicationRows(raw)
	if err != nil || len(rows) == 0 || len(headers) == 0 {
		return ReplicationEvidence{}, ErrMalformedOutput
	}
	indices := make(map[string]int, len(headers))
	for index, header := range headers {
		indices[normalizeColumn(header)] = index
	}
	required := []string{"sourcedsa", "destinationdsa", "namingcontext", "numberoffailures", "lastsuccesstime"}
	for _, column := range required {
		if _, ok := findColumn(indices, column); !ok {
			return ReplicationEvidence{}, ErrMalformedOutput
		}
	}
	evidence := ReplicationEvidence{Available: true, Details: make([]ReplicationPartner, 0, len(rows))}
	var oldest *time.Time
	for _, row := range rows {
		get := func(names ...string) string {
			for _, name := range names {
				if index, ok := findColumn(indices, normalizeColumn(name)); ok && index < len(row) {
					return strings.TrimSpace(row[index])
				}
			}
			return ""
		}
		failureText := get("Number of Failures", "Failure Count")
		failureCount, parseErr := parseFailureCount(failureText)
		if parseErr != nil {
			return ReplicationEvidence{}, ErrMalformedOutput
		}
		lastSuccess := get("Last Success Time", "Last Successful Sync Time")
		lastFailure := get("Last Failure Time")
		partner := ReplicationPartner{
			SourceDSA:         SafeText(get("Source DSA"), DefaultMaxEvidence),
			SourceSite:        SafeText(get("Source DSA Site"), DefaultMaxEvidence),
			DestinationDSA:    SafeText(get("Destination DSA"), DefaultMaxEvidence),
			DestinationSite:   SafeText(get("Destination DSA Site"), DefaultMaxEvidence),
			NamingContext:     SafeText(get("Naming Context"), DefaultMaxEvidence),
			FailureCount:      failureCount,
			LastFailureTime:   SafeText(lastFailure, DefaultMaxEvidence),
			LastSuccessTime:   SafeText(lastSuccess, DefaultMaxEvidence),
			LastFailureStatus: SafeText(get("Last Failure Status"), DefaultMaxEvidence),
		}
		if failureCount > 0 {
			evidence.Failures += failureCount
		}
		if lastSuccess != "" && lastSuccess != "0" && !strings.EqualFold(lastSuccess, "never") {
			parsed, parseErr := parseReplicationTime(lastSuccess, location)
			if parseErr != nil {
				return ReplicationEvidence{}, ErrMalformedOutput
			}
			age := now.Sub(parsed).Minutes()
			if age < 0 {
				age = 0
			}
			partner.AgeMinutes = &age
			copyOfParsed := parsed
			if oldest == nil || copyOfParsed.Before(*oldest) {
				oldest = &copyOfParsed
			}
		}
		evidence.Details = append(evidence.Details, partner)
	}
	if len(evidence.Details) == 0 {
		return ReplicationEvidence{}, ErrMalformedOutput
	}
	evidence.Partners = len(evidence.Details)
	if oldest != nil {
		age := now.Sub(*oldest).Minutes()
		if age < 0 {
			age = 0
		}
		evidence.LargestDeltaMinutes = &age
		evidence.OldestSuccess = oldest
	}
	return evidence, nil
}

func readReplicationRows(raw string) ([][]string, []string, error) {
	var marked [][]string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(line), "showrepl_columns") || strings.HasPrefix(strings.ToLower(line), "showrepl_info") {
			reader := csv.NewReader(strings.NewReader(line))
			reader.FieldsPerRecord = -1
			fields, err := reader.Read()
			if err != nil {
				return nil, nil, err
			}
			if len(fields) > 1 {
				marked = append(marked, fields[1:])
			}
		}
	}
	if len(marked) >= 2 {
		return marked[1:], marked[0], nil
	}
	reader := csv.NewReader(strings.NewReader(raw))
	reader.FieldsPerRecord = -1
	var records [][]string
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		if len(record) > 0 {
			record[0] = strings.TrimPrefix(record[0], "\ufeff")
		}
		records = append(records, record)
	}
	if len(records) < 2 {
		return nil, nil, ErrMalformedOutput
	}
	return records[1:], records[0], nil
}

func normalizeColumn(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	for _, runeValue := range value {
		if runeValue >= 'a' && runeValue <= 'z' || runeValue >= '0' && runeValue <= '9' {
			builder.WriteRune(runeValue)
		}
	}
	return builder.String()
}

func findColumn(indices map[string]int, wanted string) (int, bool) {
	if index, ok := indices[wanted]; ok {
		return index, true
	}
	for key, index := range indices {
		if strings.Contains(key, wanted) || strings.Contains(wanted, key) {
			return index, true
		}
	}
	return 0, false
}

func parseFailureCount(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return 0, ErrMalformedOutput
	}
	return parsed, nil
}

func parseReplicationTime(value string, location *time.Location) (time.Time, error) {
	value = strings.TrimSpace(value)
	formats := []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05 -0700",
		"1/2/2006 3:04:05 PM",
		"01/02/2006 15:04:05",
	}
	for _, format := range formats {
		if parsed, err := time.Parse(format, value); err == nil {
			return parsed, nil
		}
		if parsed, err := time.ParseInLocation(format, value, location); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, ErrMalformedOutput
}

func commandDiagnostic(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "replication command exceeded its bounded deadline"
	}
	if errors.Is(err, ErrOutputLimit) {
		return "replication output exceeded its bound"
	}
	return "replication evidence is unavailable"
}

func sortReplicationDetails(details []ReplicationPartner) {
	sort.SliceStable(details, func(i, j int) bool {
		left := strings.ToLower(details[i].SourceDSA + "\x00" + details[i].NamingContext)
		right := strings.ToLower(details[j].SourceDSA + "\x00" + details[j].NamingContext)
		return left < right
	})
}
