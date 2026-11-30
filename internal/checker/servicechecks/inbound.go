package servicechecks

import (
	"context"
	"errors"
	"path"
	"strings"
	"time"
)

type InboundFileTarget struct {
	ID                   string        `json:"id"`
	Label                string        `json:"label"`
	Host                 string        `json:"host"`
	Folder               string        `json:"folder"`
	FilenamePattern      string        `json:"filenamePattern,omitempty"`
	MaxAgeMinutes        int           `json:"maxAgeMinutes,omitempty"`
	CredentialProfileID  string        `json:"credentialProfileId"`
	PinnedSSHFingerprint string        `json:"pinnedSshFingerprint,omitempty"`
	TrustOnFirstUse      bool          `json:"trustOnFirstUse"`
	Timeout              time.Duration `json:"timeout"`
}

type InboundChecker struct {
	SFTP  SFTPFactory
	Clock Clock
}

func ValidateInboundFileTarget(target InboundFileTarget) []ValidationError {
	errorsFound := make([]ValidationError, 0, 7)
	if strings.TrimSpace(target.ID) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "id", Code: "required", Message: "Inbound Target id is required"})
	}
	if strings.TrimSpace(target.Label) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "label", Code: "required", Message: "Inbound label is required"})
	}
	if strings.TrimSpace(target.Host) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "host", Code: "required", Message: "SFTP host is required"})
	}
	if strings.TrimSpace(target.Folder) == "" || !strings.HasPrefix(strings.TrimSpace(target.Folder), "/") {
		errorsFound = append(errorsFound, ValidationError{Field: "folder", Code: "invalid", Message: "Inbound folder must be an absolute remote path"})
	}
	if strings.TrimSpace(target.CredentialProfileID) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "credentialProfileId", Code: "required", Message: "Credential Profile reference is required"})
	}
	if _, err := path.Match(target.FilenamePattern, ""); err != nil || strings.Contains(target.FilenamePattern, "/") {
		errorsFound = append(errorsFound, ValidationError{Field: "filenamePattern", Code: "invalid", Message: "Enter a filename glob without directory separators"})
	}
	if target.MaxAgeMinutes < 0 || target.MaxAgeMinutes > 525600 {
		errorsFound = append(errorsFound, ValidationError{Field: "maxAgeMinutes", Code: "invalid", Message: "Maximum file age must be between 1 and 525600 minutes, or blank for 24 hours"})
	}
	if target.Timeout < 0 {
		errorsFound = append(errorsFound, ValidationError{Field: "timeout", Code: "invalid", Message: "Timeout cannot be negative"})
	}
	return errorsFound
}

func (c InboundChecker) Run(ctx context.Context, target InboundFileTarget) ComponentResult {
	started := nowUTC(c.Clock)
	result := newComponentResult("inbound-file", target.ID, target.Label, target.Host+":"+target.Folder, started)
	runNow := nowUTC(c.Clock)
	if validation := ValidateInboundFileTarget(target); len(validation) != 0 {
		result.Partial = true
		result.ErrorCode = "invalid_configuration"
		result.Findings = []Finding{{Code: result.ErrorCode, Title: "Inbound configuration is incomplete", Detail: "The inbound file Target configuration is invalid", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "Inbound file evidence is unavailable", runNow)
	}
	if c.SFTP == nil {
		result.Partial = true
		result.ErrorCode = "capability_unavailable"
		result.Findings = []Finding{{Code: result.ErrorCode, Title: "SFTP capability unavailable", Detail: "The read-only SFTP adapter is not configured", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "Inbound file evidence is unavailable", runNow)
	}
	operationContext, cancel := targetContext(ctx, target.Timeout)
	defer cancel()
	client, err := c.SFTP.Open(operationContext, target)
	if err != nil || client == nil {
		result.Partial = true
		result.ErrorCode = "sftp_connection_failed"
		summary := "The read-only SFTP connection could not be established"
		var safeFailure *safeSFTPFailure
		if errors.As(err, &safeFailure) {
			result.ErrorCode, summary = safeFailure.code, safeFailure.summary
		}
		if requestDeadlineError(operationContext, err) {
			result.ErrorCode, summary = "timeout", timeoutSummary()
		}
		result.Findings = []Finding{{Code: result.ErrorCode, Title: "SFTP evidence unavailable", Detail: summary, Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, summary, nowUTC(c.Clock))
	}
	defer closeReadOnlyClient(client)
	entries, listErr := client.List(operationContext, target.Folder)
	if listErr != nil {
		code, summary := displaySafeFailure("sftp_list_failed", listErr)
		var safeFailure *safeSFTPFailure
		if errors.As(listErr, &safeFailure) {
			code, summary = safeFailure.code, safeFailure.summary
		}
		if requestDeadlineError(operationContext, listErr) {
			code, summary = "timeout", timeoutSummary()
		}
		result.Partial = true
		result.ErrorCode = code
		result.Findings = []Finding{{Code: code, Title: "Inbound listing unavailable", Detail: summary, Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, summary, nowUTC(c.Clock))
	}
	if operationContext.Err() != nil {
		result.Partial, result.ErrorCode = true, "timeout"
		return finishComponentResult(result, StatusUnknown, timeoutSummary(), nowUTC(c.Clock))
	}
	return assessFileFreshness(result, entries, target, runNow, nowUTC(c.Clock))
}

func assessFileFreshness(result ComponentResult, entries []RemoteFile, target InboundFileTarget, now, finished time.Time) ComponentResult {
	pattern := target.FilenamePattern
	if pattern == "" {
		pattern = "*"
	}
	maxAge := time.Duration(target.MaxAgeMinutes) * time.Minute
	if maxAge == 0 {
		maxAge = 24 * time.Hour
	}
	var latest RemoteFile
	for _, entry := range entries {
		name := path.Base(entry.Name)
		matches, _ := path.Match(pattern, name)
		if matches && entry.Size > 0 && !entry.ModTime.After(now) && entry.ModTime.After(latest.ModTime) {
			latest = entry
		}
	}
	result.Measurements["max_age_minutes"] = int(maxAge / time.Minute)
	if !latest.ModTime.IsZero() {
		result.Measurements["latest_age_minutes"] = int(now.Sub(latest.ModTime) / time.Minute)
		result.Measurements["size_bytes"] = latest.Size
	}
	if latest.ModTime.IsZero() || now.Sub(latest.ModTime) > maxAge {
		const summary = "No matching non-empty file arrived within the configured time window"
		result.ErrorCode = "matching_file_stale_or_missing"
		result.Findings = append(result.Findings, Finding{Code: result.ErrorCode, Title: "File delivery requires attention", Detail: summary, Severity: StatusWarning})
		return finishComponentResult(result, StatusWarning, summary, finished)
	}
	return finishComponentResult(result, StatusOK, "A matching non-empty file arrived within the configured time window", finished)
}
