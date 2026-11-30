package app

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/report"
)

func (s *Service) recordActivity(event report.ActivityEvent) {
	if s.reports == nil {
		return
	}
	if event.At.IsZero() {
		event.At = s.now()
	}
	_ = s.reports.RecordActivity(context.Background(), event)
}

func (s *Service) selectTargets(ctx context.Context, plan RunPlan) ([]domain.Target, error) {
	all, err := s.store.ListTargets(ctx)
	if err != nil {
		return nil, err
	}
	requested := make(map[string]struct{}, len(plan.TargetIDs))
	for _, id := range plan.TargetIDs {
		requested[id] = struct{}{}
	}
	selected := make([]domain.Target, 0)
	for _, target := range all {
		if !target.Enabled || domain.RetiredWebLogic(target) || !target.CheckerKey.Valid() {
			continue
		}
		if len(requested) > 0 {
			if _, ok := requested[target.ID]; !ok {
				continue
			}
		}
		if plan.Scope == domain.ScopeChecker && plan.CheckerKey != "" && target.CheckerKey != plan.CheckerKey {
			continue
		}
		if plan.Scope == domain.ScopeTarget && len(requested) == 0 {
			continue
		}
		selected = append(selected, target)
	}
	return selected, nil
}

func (s *Service) reserveTargets(runID string, targets []domain.Target) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, target := range targets {
		if runID, ok := s.active[target.ID]; ok {
			return fmt.Errorf("Target %s is already active in Morning Run %s", target.Name, runID)
		}
	}
	for _, target := range targets {
		s.active[target.ID] = runID
	}
	return nil
}

func (s *Service) releaseTargets(targets []domain.Target) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, target := range targets {
		delete(s.active, target.ID)
	}
}

func targetIDs(targets []domain.Target) []string {
	ids := make([]string, len(targets))
	for i, target := range targets {
		ids[i] = target.ID
	}
	return ids
}

func cloneStringMap(input map[string]string) map[string]string {
	if input == nil {
		return map[string]string{}
	}
	output := make(map[string]string, len(input))
	for key, value := range input {
		output[key] = value
	}
	return output
}

func mustJSONValue(data []byte) any {
	var value any
	if json.Unmarshal(data, &value) != nil {
		return nil
	}
	return value
}
