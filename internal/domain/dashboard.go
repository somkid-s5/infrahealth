package domain

// DashboardPlaceholder is intentionally empty. It gives the headless entry
// point and future Wails binding a stable production-empty payload.
func DashboardPlaceholder() map[string]any {
	return map[string]any{
		"configured":      false,
		"targetCount":     0,
		"credentialCount": 0,
		"activeRun":       false,
	}
}
