package servicechecks

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type ServiceChecksConfig struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Timeout time.Duration `json:"timeout"`

	Hosts      []HostTarget        `json:"hosts,omitempty"`
	Inbound    []InboundFileTarget `json:"inbound,omitempty"`
	HTTPHealth *HTTPHealthConfig   `json:"httpHealth,omitempty"`
}

type ServiceChecksResult = AggregateResult

type ServiceChecksChecker struct {
	HTTP  HTTPGetter
	SSH   SSHFactory
	SFTP  SFTPFactory
	Clock Clock
}

func ValidateServiceChecksConfig(config ServiceChecksConfig) []ValidationError {
	errorsFound := make([]ValidationError, 0)
	if strings.TrimSpace(config.ID) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "id", Code: "required", Message: "Service Checks checker id is required"})
	}
	if strings.TrimSpace(config.Name) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "name", Code: "required", Message: "Service Checks checker name is required"})
	}
	for index, target := range config.Hosts {
		for _, item := range ValidateHostTarget(target) {
			item.Field = fmt.Sprintf("hosts[%d].%s", index, item.Field)
			errorsFound = append(errorsFound, item)
		}
	}
	for index, target := range config.Inbound {
		for _, item := range ValidateInboundFileTarget(target) {
			item.Field = fmt.Sprintf("inbound[%d].%s", index, item.Field)
			errorsFound = append(errorsFound, item)
		}
	}
	if config.HTTPHealth != nil {
		errorsFound = append(errorsFound, ValidateHTTPHealthConfig(*config.HTTPHealth)...)
	}
	if config.HTTPHealth == nil && len(config.Hosts) == 0 && len(config.Inbound) == 0 {
		errorsFound = append(errorsFound, ValidationError{Field: "components", Code: "required", Message: "At least one Service Checks component is required"})
	}
	return errorsFound
}

func (c ServiceChecksChecker) Run(ctx context.Context, config ServiceChecksConfig) AggregateResult {
	started := nowUTC(c.Clock)
	result := AggregateResult{SchemaVersion: 1, CheckerVersion: "servicechecks-1", CheckerKey: "service-checks", StartedAt: started, CollectionMethod: "read-only aggregate", Components: make([]ComponentResult, 0)}
	if validation := ValidateServiceChecksConfig(config); len(validation) != 0 {
		result.Status = StatusUnknown
		result.Partial = true
		details := make([]string, 0, len(validation))
		for _, item := range validation {
			details = append(details, fmt.Sprintf("%s (%s): %s", item.Field, item.Code, item.Message))
		}
		result.Summary = "Service Checks configuration is incomplete: " + strings.Join(details, "; ")
		return finishAggregate(result, nowUTC(c.Clock))
	}
	operationContext, cancel := targetContext(ctx, config.Timeout)
	defer cancel()
	for _, target := range config.Hosts {
		result.Components = append(result.Components, (HostChecker{SSH: c.SSH, Clock: c.Clock}).Run(operationContext, target))
	}
	for _, target := range config.Inbound {
		result.Components = append(result.Components, (InboundChecker{SFTP: c.SFTP, Clock: c.Clock}).Run(operationContext, target))
	}
	if config.HTTPHealth != nil {
		result.Components = append(result.Components, RunHTTPHealth(operationContext, *config.HTTPHealth, c.HTTP, c.Clock))
	}
	statuses := make([]HealthStatus, 0, len(result.Components))
	partial := false
	counts := map[HealthStatus]int{}
	for index := range result.Components {
		result.Components[index] = result.Components[index].Safe()
		statuses = append(statuses, result.Components[index].Status)
		counts[result.Components[index].Status]++
		partial = partial || result.Components[index].Partial
	}
	if len(statuses) == 0 {
		result.Status = StatusUnknown
		result.Partial = true
		result.Summary = "No Service Checks components produced evidence"
	} else {
		result.Status = AggregateStatus(statuses...)
		result.Partial = partial || operationContext.Err() != nil
		result.Summary = fmt.Sprintf("%d component(s): %d OK, %d WARNING, %d CRITICAL, %d UNKNOWN", len(statuses), counts[StatusOK], counts[StatusWarning], counts[StatusCritical], counts[StatusUnknown])
		if operationContext.Err() != nil {
			result.Summary += " · aggregate deadline reached"
		}
	}
	return finishAggregate(result, nowUTC(c.Clock))
}

func RunServiceChecks(ctx context.Context, config ServiceChecksConfig, httpGetter HTTPGetter, sshFactory SSHFactory, sftpFactory SFTPFactory, clock Clock) AggregateResult {
	return (ServiceChecksChecker{HTTP: httpGetter, SSH: sshFactory, SFTP: sftpFactory, Clock: clock}).Run(ctx, config)
}

func finishAggregate(result AggregateResult, completed time.Time) AggregateResult {
	result.CompletedAt = completed
	if !completed.Before(result.StartedAt) {
		result.DurationMillis = completed.Sub(result.StartedAt).Milliseconds()
	}
	return result.Safe()
}
