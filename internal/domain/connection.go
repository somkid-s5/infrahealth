package domain

import (
	"context"
	"time"
)

type ConnectionResult struct {
	Status           HealthStatus `json:"status"`
	Summary          string       `json:"summary"`
	CapabilityCode   string       `json:"capabilityCode,omitempty"`
	CollectionMethod string       `json:"collectionMethod,omitempty"`
	CheckedAt        time.Time    `json:"checkedAt"`
}

type CheckerMetadata struct {
	Key         CheckerKey `json:"key"`
	DisplayName string     `json:"displayName"`
	Version     string     `json:"version"`
}

type Checker interface {
	Metadata() CheckerMetadata
	Validate(Target) []ValidationError
	TestConnection(context.Context, Target) ConnectionResult
	Run(context.Context, RunRequest, func(ProgressEvent)) Result
}
