package hardware

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var threeparHealthRow = regexp.MustCompile(`^\s*([[:alpha:]][[:alnum:]_-]*)\s+(.+?)\s+(\d+)\s*$`)
var threeparHealthTotal = regexp.MustCompile(`^\s*(\d+)\s+total\s+(\d+)\s*$`)

// Parse the checkhealth summary conservatively: its counts describe issues,
// not individual healthy parts, and do not identify the alert severity.
func parseThreePARCheckhealth(output string) ([]Finding, error) {
	if len(output) > DefaultMaxResponseSize {
		return nil, ErrResponseLimit
	}
	inTable, sawTotal := false, false
	findings := []Finding{}
	quantity := 0
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(line), "component ") && strings.Contains(strings.ToLower(line), "summary") && strings.Contains(strings.ToLower(line), "qty") {
			inTable = true
			continue
		}
		if !inTable || line == "" || strings.Trim(line, "- ") == "" {
			continue
		}
		if m := threeparHealthTotal.FindStringSubmatch(line); m != nil {
			rows, _ := strconv.Atoi(m[1])
			total, _ := strconv.Atoi(m[2])
			if rows != len(findings) || total != quantity {
				return nil, ErrMalformed
			}
			sawTotal = true
			break
		}
		m := threeparHealthRow.FindStringSubmatch(line)
		if m == nil {
			return nil, ErrMalformed
		}
		count, err := strconv.Atoi(m[3])
		if err != nil || count <= 0 {
			return nil, ErrMalformed
		}
		quantity += count
		findings = append(findings, Finding{Code: fmt.Sprintf("threepar-checkhealth-%s-%d", strings.ToLower(m[1]), len(findings)+1), Severity: StatusWarning, Summary: m[1] + ": " + strings.TrimSpace(m[2]), Detail: fmt.Sprintf("Reported count: %d", count), Source: "ssh:checkhealth"})
	}
	if !inTable || !sawTotal {
		return nil, ErrMalformed
	}
	return findings, nil
}
