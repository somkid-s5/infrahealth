package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/infrahealth/desktop/internal/app"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/runner"
)

func main() {
	worker := flag.Bool("worker", false, "run the internal versioned worker protocol")
	jsonMode := flag.Bool("json", false, "emit a headless diagnostic JSON document and exit")
	diagnostic := flag.Bool("diagnostic", false, "run the headless diagnostic mode and exit")
	ui := flag.Bool("ui", false, "start the Desktop UI (requires a Wails Windows build)")
	databasePath := flag.String("db", "", "SQLite path (defaults to the current user's local application data)")
	flag.Parse()

	if *worker {
		if err := runner.WorkerMain(context.Background(), os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "worker protocol failed")
			os.Exit(2)
		}
		return
	}

	if *ui && (*jsonMode || *diagnostic) {
		fmt.Fprintln(os.Stderr, "--ui cannot be combined with --json or --diagnostic")
		os.Exit(2)
	}

	// A Wails-tagged Windows binary is the production Desktop host. The
	// default binary remains a safe headless diagnostic so normal Go builds and
	// CI can inspect the local service without opening a native window.
	if *ui || (uiModeAvailable() && !*jsonMode && !*diagnostic) {
		if err := runDesktop(context.Background(), *databasePath, os.Args[0]); err != nil {
			showDesktopStartupError(err)
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if err := runDiagnostic(context.Background(), *databasePath, os.Args[0], *diagnostic); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errDiagnosticOutput) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

var errDiagnosticOutput = errors.New("diagnostic JSON output failed")

// Release builds set these with linker flags; development builds remain explicit.
var buildVersion = "dev"
var sourceDigest = "unknown"

func runDiagnostic(ctx context.Context, databasePath, executable string, diagnostic bool) error {
	path, err := resolveDatabasePath(databasePath)
	if err != nil {
		return err
	}
	service, store, err := app.NewLocalService(ctx, path, executable)
	if err != nil {
		return fmt.Errorf("could not open local Desktop Console state: %w", err)
	}
	defer store.Close()
	dashboard, err := service.GetDashboard(ctx)
	if err != nil {
		return fmt.Errorf("could not read local Desktop Console state: %w", err)
	}
	mode := "headless"
	if diagnostic {
		mode = "diagnostic"
	}
	state := map[string]any{"product": "InfraHealth Public Edition", "version": buildVersion, "sourceDigest": sourceDigest, "status": "Ready", "mode": mode, "dashboard": dashboard, "domain": domain.DashboardPlaceholder()}
	encoded, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("%w: %v", errDiagnosticOutput, err)
	}
	if _, err := fmt.Println(string(encoded)); err != nil {
		return fmt.Errorf("%w: %v", errDiagnosticOutput, err)
	}
	return nil
}

func resolveDatabasePath(databasePath string) (string, error) {
	if databasePath != "" {
		return databasePath, nil
	}
	path, err := app.DefaultDatabasePath()
	if err != nil {
		return "", fmt.Errorf("could not determine local application data path: %w", err)
	}
	return path, nil
}
