package checkerbridge

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

func safeValue(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "[unavailable]"
	}
	return string(encoded)
}

func splitConfigurationList(value string) []string {
	items := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == '\r' })
	result := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	return result
}

func configurationValue(configuration map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(configuration[key]); value != "" {
			return value
		}
	}
	return ""
}

func durationFromSeconds(value string) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func integerConfiguration(configuration map[string]string, key string) int {
	value, err := strconv.Atoi(strings.TrimSpace(configuration[key]))
	if err != nil || value <= 0 {
		return 0
	}
	return value
}

func floatConfiguration(configuration map[string]string, key string) float64 {
	value, err := strconv.ParseFloat(strings.TrimSpace(configuration[key]), 64)
	if err != nil || value <= 0 {
		return 0
	}
	return value
}
