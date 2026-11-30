package oracle

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

func ParseDatabaseIdentity(instanceRows, databaseRows, versionRows []Row) (DatabaseMeasurement, error) {
	if len(instanceRows) == 0 && len(databaseRows) == 0 && len(versionRows) == 0 {
		return DatabaseMeasurement{}, fmt.Errorf("database identity query returned no rows")
	}
	var measurement DatabaseMeasurement
	if len(instanceRows) > 0 {
		row := instanceRows[0]
		measurement.InstanceName = rowString(row, "INSTANCE_NAME")
		measurement.DatabaseState = rowString(row, "STATUS")
		measurement.DatabaseStatus = rowString(row, "DATABASE_STATUS")
		measurement.HostName = rowString(row, "HOST_NAME")
		measurement.Version = rowString(row, "VERSION")
	}
	if len(databaseRows) > 0 {
		row := databaseRows[0]
		measurement.DatabaseName = rowString(row, "NAME", "DB_NAME")
		measurement.OpenMode = rowString(row, "OPEN_MODE")
		measurement.DatabaseRole = rowString(row, "DATABASE_ROLE")
		measurement.CDB = rowBool(row, "CDB")
	}
	if measurement.Version == "" && len(versionRows) > 0 {
		measurement.Version = rowString(versionRows[0], "BANNER", "VERSION")
	}
	if measurement.DatabaseState == "" && measurement.OpenMode != "" {
		measurement.DatabaseState = measurement.OpenMode
	}
	return measurement, nil
}

func ParsePDBs(rows []Row) ([]PDBMeasurement, error) {
	measurements := make([]PDBMeasurement, 0, len(rows))
	var firstErr error
	for _, row := range rows {
		name := rowString(row, "NAME", "PDB_NAME")
		if name == "" {
			if firstErr == nil {
				firstErr = fmt.Errorf("PDB row has no name")
			}
			continue
		}
		measurements = append(measurements, PDBMeasurement{
			ContainerID: rowInt(row, "CON_ID", "CONTAINER_ID"),
			Name:        name,
			OpenMode:    rowString(row, "OPEN_MODE"),
			Restricted:  rowString(row, "RESTRICTED"),
			OpenTime:    rowTimeString(row, "OPEN_TIME"),
		})
	}
	if len(measurements) == 0 && firstErr == nil {
		firstErr = fmt.Errorf("PDB query returned no rows")
	}
	return measurements, firstErr
}

func ParseTablespaces(rows []Row) ([]TablespaceMeasurement, error) {
	measurements := make([]TablespaceMeasurement, 0, len(rows))
	var firstErr error
	for _, row := range rows {
		name := rowString(row, "TABLESPACE_NAME", "NAME")
		used, ok := rowFloat(row, "USED_PERCENT", "USED_PCT")
		if name == "" || !ok || used < 0 || used > 100 {
			if firstErr == nil {
				firstErr = fmt.Errorf("tablespace row is missing a valid name or used percentage")
			}
			continue
		}
		measurements = append(measurements, TablespaceMeasurement{
			Name:             name,
			UsedPercent:      used,
			Status:           rowString(row, "STATUS"),
			Contents:         rowString(row, "CONTENTS"),
			ExtentManagement: rowString(row, "EXTENT_MANAGEMENT"),
		})
	}
	if len(measurements) == 0 && firstErr == nil {
		firstErr = fmt.Errorf("tablespace query returned no rows")
	}
	return measurements, firstErr
}

func ParseFRA(rows []Row) (FRAMeasurement, error) {
	if len(rows) == 0 {
		return FRAMeasurement{}, fmt.Errorf("FRA query returned no rows")
	}
	row := rows[0]
	limit, limitOK := rowFloat(row, "SPACE_LIMIT", "SPACE_LIMIT_BYTES")
	used, usedOK := rowFloat(row, "SPACE_USED", "SPACE_USED_BYTES")
	if !limitOK || !usedOK || limit < 0 || used < 0 {
		return FRAMeasurement{}, fmt.Errorf("FRA row is missing valid space values")
	}
	percentage := 0.0
	if limit > 0 {
		percentage = used / limit * 100
	}
	if percentage > 100 {
		percentage = 100
	}
	return FRAMeasurement{
		Name:                  rowString(row, "NAME"),
		SpaceLimitBytes:       limit,
		SpaceUsedBytes:        used,
		SpaceReclaimableBytes: rowFloatOrZero(row, "SPACE_RECLAIMABLE", "SPACE_RECLAIMABLE_BYTES"),
		UsedPercent:           percentage,
		FileCount:             rowInt(row, "NUMBER_OF_FILES", "FILE_COUNT"),
	}, nil
}

func ParseAccounts(rows []Row) ([]AccountMeasurement, error) {
	return ParseAccountsAt(rows, time.Now().UTC())
}

func ParseAccountsAt(rows []Row, now time.Time) ([]AccountMeasurement, error) {
	measurements := make([]AccountMeasurement, 0, len(rows))
	var firstErr error
	validRows := 0
	for _, row := range rows {
		username := rowString(row, "USERNAME", "USER_NAME")
		status := rowString(row, "ACCOUNT_STATUS", "STATUS")
		if username == "" || status == "" {
			if firstErr == nil {
				firstErr = fmt.Errorf("account row is missing username or status")
			}
			continue
		}
		validRows++
		if isOracleSystemAccount(username) {
			continue
		}
		account := AccountMeasurement{Username: username, Status: status, Profile: rowString(row, "PROFILE")}
		if expiry, ok := rowTime(row, "EXPIRY_DATE", "PASSWORD_EXPIRY_DATE"); ok {
			expiry = expiry.UTC()
			account.expiryAt = &expiry
			account.ExpiryDate = expiry.Format("2006-01-02")
			days := int(expiry.Truncate(24*time.Hour).Sub(now.UTC().Truncate(24*time.Hour)) / (24 * time.Hour))
			account.DaysUntilExpiry = &days
		}
		if lockDate, ok := rowTime(row, "LOCK_DATE"); ok {
			lockDate = lockDate.UTC()
			account.lockAt = &lockDate
			account.LockDate = lockDate.Format(time.RFC3339)
			days := int(now.UTC().Truncate(24*time.Hour).Sub(lockDate.Truncate(24*time.Hour)) / (24 * time.Hour))
			account.DaysSinceLock = &days
		}
		measurements = append(measurements, account)
	}
	if len(measurements) == 0 && firstErr == nil && len(rows) > 0 && validRows == 0 {
		firstErr = fmt.Errorf("account query returned no rows")
	}
	return measurements, firstErr
}

func isOracleSystemAccount(username string) bool {
	for _, systemUsername := range oracleSystemAccountNames {
		if strings.EqualFold(username, systemUsername) {
			return true
		}
	}
	return false
}

type FilesystemParseResult struct {
	Measurements []FilesystemMeasurement
	Errors       []error
}

func ParseFilesystemUsage(output string, configured []FilesystemConfig) FilesystemParseResult {
	result := FilesystemParseResult{}
	rows := make(map[string]FilesystemMeasurement)
	for lineNumber, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		lowerLine := strings.ToLower(line)
		if line == "" || strings.Contains(lowerLine, "filesystem") && strings.Contains(lowerLine, "mounted") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			result.Errors = append(result.Errors, fmt.Errorf("filesystem output line %d is incomplete", lineNumber+1))
			continue
		}
		capacity, err := parsePercent(fields[len(fields)-2])
		if err != nil {
			result.Errors = append(result.Errors, fmt.Errorf("filesystem output line %d has invalid capacity", lineNumber+1))
			continue
		}
		totalBlocks, totalOK := parseInteger(fields[1])
		usedBlocks, usedOK := parseInteger(fields[2])
		availableBlocks, availableOK := parseInteger(fields[3])
		if !totalOK || !usedOK || !availableOK {
			result.Errors = append(result.Errors, fmt.Errorf("filesystem output line %d has invalid block counts", lineNumber+1))
			continue
		}
		measurement := FilesystemMeasurement{
			Filesystem:     fields[0],
			MountedOn:      fields[len(fields)-1],
			TotalBytes:     totalBlocks * 1024,
			UsedBytes:      usedBlocks * 1024,
			AvailableBytes: availableBlocks * 1024,
			UsedPercent:    capacity,
		}
		rows[measurement.MountedOn] = measurement
	}
	for _, config := range configured {
		measurement, ok := rows[config.Path]
		if !ok {
			result.Errors = append(result.Errors, fmt.Errorf("filesystem %q was not present in read-only output", config.Path))
			continue
		}
		measurement.Path = config.Path
		measurement.ConfiguredCapacityGB = config.CapacityGB
		measurement.CapacityGB = float64(measurement.TotalBytes) / (1024 * 1024 * 1024)
		result.Measurements = append(result.Measurements, measurement)
	}
	return result
}

// ParseAllFilesystemUsage parses the fixed `df -P -k` output used by the
// legacy Oracle checker. It excludes virtual filesystems that do not represent
// persistent host capacity, while retaining every physical mount for summary
// and drill-down views.
func ParseAllFilesystemUsage(output string) FilesystemParseResult {
	result := FilesystemParseResult{}
	for lineNumber, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		lowerLine := strings.ToLower(line)
		if line == "" || strings.Contains(lowerLine, "filesystem") && strings.Contains(lowerLine, "mounted") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		filesystem := strings.ToLower(fields[0])
		if strings.Contains(filesystem, "tmpfs") || strings.Contains(filesystem, "devtmpfs") || strings.Contains(filesystem, "loop") || strings.Contains(filesystem, "overlay") {
			continue
		}
		usedPercent, err := parsePercent(fields[len(fields)-2])
		if err != nil {
			result.Errors = append(result.Errors, fmt.Errorf("filesystem output line %d has invalid capacity", lineNumber+1))
			continue
		}
		totalBlocks, totalOK := parseInteger(fields[1])
		usedBlocks, usedOK := parseInteger(fields[2])
		availableBlocks, availableOK := parseInteger(fields[3])
		if !totalOK || !usedOK || !availableOK {
			result.Errors = append(result.Errors, fmt.Errorf("filesystem output line %d has invalid block counts", lineNumber+1))
			continue
		}
		measurement := FilesystemMeasurement{
			Path:           fields[len(fields)-1],
			Filesystem:     fields[0],
			MountedOn:      fields[len(fields)-1],
			TotalBytes:     totalBlocks * 1024,
			UsedBytes:      usedBlocks * 1024,
			AvailableBytes: availableBlocks * 1024,
			UsedPercent:    usedPercent,
		}
		measurement.CapacityGB = float64(measurement.TotalBytes) / (1024 * 1024 * 1024)
		result.Measurements = append(result.Measurements, measurement)
	}
	if len(result.Measurements) == 0 && len(result.Errors) == 0 {
		result.Errors = append(result.Errors, fmt.Errorf("no physical filesystem usage was found"))
	}
	return result
}

func rowValue(row Row, names ...string) (any, bool) {
	for _, name := range names {
		if value, ok := row[name]; ok {
			return value, true
		}
		for key, value := range row {
			if strings.EqualFold(strings.TrimSpace(key), name) {
				return value, true
			}
		}
	}
	return nil, false
}

func rowString(row Row, names ...string) string {
	value, ok := rowValue(row, names...)
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case []byte:
		return sanitizeText(string(typed))
	case time.Time:
		return typed.UTC().Format(time.RFC3339)
	default:
		return sanitizeText(strings.TrimSpace(fmt.Sprint(value)))
	}
}

func rowTimeString(row Row, names ...string) string {
	if value, ok := rowTime(row, names...); ok {
		return value.UTC().Format(time.RFC3339)
	}
	return rowString(row, names...)
}

func rowTime(row Row, names ...string) (time.Time, bool) {
	value, ok := rowValue(row, names...)
	if !ok || value == nil {
		return time.Time{}, false
	}
	if typed, ok := value.(time.Time); ok {
		return typed, true
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	for _, layout := range []string{time.RFC3339, "2006-01-02", "02-Jan-2006", "02-Jan-06", "2006-01-02 15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, text, time.UTC); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func rowFloat(row Row, names ...string) (float64, bool) {
	value, ok := rowValue(row, names...)
	if !ok || value == nil {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		return typed, !math.IsNaN(typed) && !math.IsInf(typed, 0)
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int8:
		return float64(typed), true
	case int16:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint8:
		return float64(typed), true
	case uint16:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case []byte:
		return parseNumber(string(typed))
	default:
		return parseNumber(fmt.Sprint(value))
	}
}

func rowFloatOrZero(row Row, names ...string) float64 {
	value, _ := rowFloat(row, names...)
	return value
}

func rowInt(row Row, names ...string) int {
	value, ok := rowFloat(row, names...)
	if !ok {
		return 0
	}
	return int(value)
}

func rowBool(row Row, names ...string) bool {
	value := strings.ToUpper(rowString(row, names...))
	return value == "YES" || value == "TRUE" || value == "Y" || value == "1" || value == "OPEN"
}

func parseNumber(value string) (float64, bool) {
	value = strings.TrimSpace(strings.TrimSuffix(value, "%"))
	value = strings.ReplaceAll(value, ",", "")
	parsed, err := strconv.ParseFloat(value, 64)
	return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
}

func parseInteger(value string) (int64, bool) {
	value = strings.ReplaceAll(strings.TrimSpace(value), ",", "")
	parsed, err := strconv.ParseInt(value, 10, 64)
	return parsed, err == nil && parsed >= 0
}

func parsePercent(value string) (float64, error) {
	parsed, ok := parseNumber(value)
	if !ok || parsed < 0 || parsed > 100 {
		return 0, fmt.Errorf("invalid percentage")
	}
	return parsed, nil
}
