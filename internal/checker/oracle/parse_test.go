package oracle

import (
	"testing"
	"time"
)

func TestParsersNormalizeOracleRowsIntoOperationalMeasurements(t *testing.T) {
	database, err := ParseDatabaseIdentity(
		[]Row{{"INSTANCE_NAME": "orcl1", "STATUS": "OPEN", "DATABASE_STATUS": "NORMAL", "HOST_NAME": "db01", "VERSION": "19.18.0.0.0"}},
		[]Row{{"NAME": "ORCL", "OPEN_MODE": "READ WRITE", "DATABASE_ROLE": "PRIMARY", "CDB": "YES"}},
		[]Row{{"BANNER": "Oracle Database 19c Enterprise Edition Release 19.0.0.0.0"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if database.DatabaseName != "ORCL" || database.InstanceName != "orcl1" || !database.CDB || database.OpenMode != "READ WRITE" {
		t.Fatalf("unexpected database measurement: %+v", database)
	}
	if database.Version == "" {
		t.Fatal("Oracle version was not retained")
	}

	pdbs, err := ParsePDBs([]Row{
		{"CON_ID": int64(2), "NAME": "APP", "OPEN_MODE": "READ WRITE", "RESTRICTED": "NO", "OPEN_TIME": time.Date(2026, 9, 16, 1, 0, 0, 0, time.UTC)},
	})
	if err != nil || len(pdbs) != 1 || pdbs[0].Name != "APP" || pdbs[0].ContainerID != 2 {
		t.Fatalf("unexpected PDB measurement: %+v, error=%v", pdbs, err)
	}

	tablespaces, err := ParseTablespaces([]Row{
		{"TABLESPACE_NAME": "USERS", "USED_PERCENT": "89.2", "STATUS": "ONLINE", "CONTENTS": "PERMANENT"},
		{"TABLESPACE_NAME": "SYSTEM", "USED_PERCENT": float64(41.1), "STATUS": "ONLINE"},
	})
	if err != nil || len(tablespaces) != 2 || tablespaces[0].UsedPercent != 89.2 {
		t.Fatalf("unexpected tablespace measurement: %+v, error=%v", tablespaces, err)
	}

	fra, err := ParseFRA([]Row{{"NAME": "+RECO", "SPACE_LIMIT": int64(1000), "SPACE_USED": int64(885), "SPACE_RECLAIMABLE": int64(10), "NUMBER_OF_FILES": int64(4)}})
	if err != nil || fra.UsedPercent != 88.5 || fra.FileCount != 4 {
		t.Fatalf("unexpected FRA measurement: %+v, error=%v", fra, err)
	}

	accounts, err := ParseAccountsAt([]Row{{"USERNAME": "APP_OWNER", "ACCOUNT_STATUS": "OPEN", "EXPIRY_DATE": "2026-09-25", "PROFILE": "APP_PROFILE"}}, time.Date(2026, 9, 16, 8, 0, 0, 0, time.UTC))
	if err != nil || len(accounts) != 1 || accounts[0].DaysUntilExpiry == nil || *accounts[0].DaysUntilExpiry != 9 {
		t.Fatalf("unexpected account measurement: %+v, error=%v", accounts, err)
	}
	if accounts[0].LockDate != "" {
		t.Fatalf("unexpected lock date for account without lock date: %+v", accounts[0])
	}
}

func TestParseDFOutputIncludesConfiguredCapacityAndRetainsPartialRows(t *testing.T) {
	result := ParseFilesystemUsage(`Filesystem 1024-blocks Used Available Capacity Mounted on
/dev/mapper/u01 1048576 838860 209716 80% /u01
/dev/mapper/u02 2097152 1048576 1048576 50% /u02`, []FilesystemConfig{{Path: "/u01", CapacityGB: 1}, {Path: "/u02", CapacityGB: 2}})
	if len(result.Measurements) != 2 || len(result.Errors) != 0 {
		t.Fatalf("unexpected filesystem parse result: %+v", result)
	}
	if result.Measurements[0].ConfiguredCapacityGB != 1 || result.Measurements[0].UsedPercent != 80 {
		t.Fatalf("configured capacity or usage was lost: %+v", result.Measurements[0])
	}

	partial := ParseFilesystemUsage(`Filesystem 1024-blocks Used Available Capacity Mounted on
/dev/mapper/u01 1048576 838860 209716 80% /u01`, []FilesystemConfig{{Path: "/u01", CapacityGB: 1}, {Path: "/u02", CapacityGB: 2}})
	if len(partial.Measurements) != 1 || len(partial.Errors) != 1 {
		t.Fatalf("expected a partial filesystem result, got %+v", partial)
	}
}

func TestParseAllFilesystemUsageCollectsPersistentMountsAndSkipsVirtualFilesystems(t *testing.T) {
	result := ParseAllFilesystemUsage(`Filesystem 1024-blocks Used Available Capacity Mounted on
/dev/mapper/root 1048576 524288 524288 50% /
/dev/mapper/u01 2097152 1887436 209716 90% /u01
tmpfs 1024 128 896 13% /run
devtmpfs 2048 0 2048 0% /dev
/dev/loop0 4096 2048 2048 50% /snap/example
overlay 8192 1024 7168 13% /var/lib/containers`)
	if len(result.Errors) != 0 || len(result.Measurements) != 2 {
		t.Fatalf("unexpected physical filesystem parse result: %+v", result)
	}
	if result.Measurements[0].MountedOn != "/" || result.Measurements[0].UsedPercent != 50 || result.Measurements[0].TotalBytes != 1073741824 {
		t.Fatalf("root filesystem was not parsed correctly: %+v", result.Measurements[0])
	}
	if result.Measurements[1].Path != "/u01" || result.Measurements[1].UsedPercent != 90 || result.Measurements[1].CapacityGB != 2 {
		t.Fatalf("data filesystem was not parsed correctly: %+v", result.Measurements[1])
	}
}

func TestParseAllFilesystemUsageReportsWhenNoPhysicalMountWasFound(t *testing.T) {
	result := ParseAllFilesystemUsage(`Filesystem 1024-blocks Used Available Capacity Mounted on
tmpfs 1024 128 896 13% /run
devtmpfs 2048 0 2048 0% /dev`)
	if len(result.Measurements) != 0 || len(result.Errors) != 1 {
		t.Fatalf("missing physical filesystem should be explicit: %+v", result)
	}
}
