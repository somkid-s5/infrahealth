package activedirectory

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/processutil"
)

// NativeCommandRunner is the only production adapter that starts a native
// process. It uses CommandContext, combines no caller-provided shell text,
// and bounds stdout/stderr independently.
type NativeCommandRunner struct {
	Lookup             func(string) (string, error)
	NetworkCredentials *processutil.NetworkCredentials
}

func NewNativeCommandRunner() *NativeCommandRunner {
	return &NativeCommandRunner{Lookup: nativeExecutable}
}

func (r *NativeCommandRunner) Run(ctx context.Context, spec CommandSpec) (ProcessResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(spec.Executable) == "" || strings.ContainsAny(spec.Executable, "\r\n\t ") {
		return ProcessResult{}, errors.New("native executable is invalid")
	}
	if r == nil {
		r = NewNativeCommandRunner()
	}
	lookup := r.Lookup
	if lookup == nil {
		lookup = nativeExecutable
	}
	executable, err := lookup(spec.Executable)
	if err != nil {
		return ProcessResult{}, errors.New("required native capability is unavailable")
	}

	maxBytes := spec.MaxOutputBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxOutputBytes
	}
	if maxBytes > 4*1024*1024 {
		maxBytes = 4 * 1024 * 1024
	}
	stdout := &limitedBuffer{limit: maxBytes}
	stderr := &limitedBuffer{limit: maxBytes}
	environment := spec.Environment
	if strings.EqualFold(filepath.Base(executable), "powershell.exe") {
		environment = make(map[string]string, len(spec.Environment)+1)
		for key, value := range spec.Environment {
			environment[key] = value
		}
		if directory := os.Getenv("WINDIR"); directory != "" {
			paths := []string{filepath.Join(directory, "System32", "WindowsPowerShell", "v1.0", "Modules")}
			if programFiles := os.Getenv("ProgramFiles"); programFiles != "" {
				paths = append(paths, filepath.Join(programFiles, "WindowsPowerShell", "Modules"))
			}
			environment["PSModulePath"] = strings.Join(paths, string(os.PathListSeparator))
		}
	}
	if r.NetworkCredentials != nil {
		args := append([]string(nil), spec.Args...)
		var input io.Reader
		// CreateProcessWithLogonW accepts at most 1024 command-line characters.
		// Send the fixed PowerShell script on stdin, keeping data out of argv.
		if len(args) >= 2 && strings.EqualFold(args[len(args)-2], "-Command") {
			// Stdin otherwise executes statements independently and can continue
			// after a terminating error. Keep each fixed script atomic.
			input = strings.NewReader("try {\n & {\n" + args[len(args)-1] + "\n }\n} catch { [Console]::Error.WriteLine($_.Exception.Message); exit 1 }\n\n")
			args[len(args)-1] = "-"
		}
		exitCode, runErr := processutil.RunNetworkCommand(ctx, *r.NetworkCredentials, executable, args, mergedEnvironment(environment), input, stdout, stderr)
		result := ProcessResult{ExitCode: exitCode, Stdout: stdout.String(), Stderr: stderr.String(), Truncated: stdout.truncated || stderr.truncated}
		if result.Truncated {
			return result, ErrOutputLimit
		}
		return result, runErr
	}
	command := exec.CommandContext(ctx, executable, spec.Args...)
	processutil.HideConsole(command)
	command.Stdout = stdout
	command.Stderr = stderr
	command.Env = mergedEnvironment(environment)
	started := time.Now()
	err = command.Run()
	_ = started // retained here to make the operation's deadline visibly local.
	exitCode := -1
	if command.ProcessState != nil {
		exitCode = command.ProcessState.ExitCode()
	}
	result := ProcessResult{
		ExitCode:  exitCode,
		Stdout:    stdout.String(),
		Stderr:    stderr.String(),
		Truncated: stdout.truncated || stderr.truncated,
	}
	if result.Truncated {
		return result, ErrOutputLimit
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return result, ctxErr
	}
	return result, err
}

type limitedBuffer struct {
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) String() string { return b.buffer.String() }

func (b *limitedBuffer) Write(value []byte) (int, error) {
	remaining := b.limit - b.buffer.Len()
	if remaining <= 0 {
		b.truncated = true
		return 0, ErrOutputLimit
	}
	if len(value) > remaining {
		_, _ = b.buffer.Write(value[:remaining])
		b.truncated = true
		return remaining, ErrOutputLimit
	}
	return b.buffer.Write(value)
}

func mergedEnvironment(values map[string]string) []string {
	environment := os.Environ()
	if len(values) == 0 {
		return environment
	}
	indices := make(map[string]int, len(environment))
	for index, entry := range environment {
		name, _, ok := strings.Cut(entry, "=")
		if ok {
			indices[strings.ToUpper(name)] = index
		}
	}
	for name, value := range values {
		if strings.ContainsAny(name, "=\r\n") {
			continue
		}
		entry := name + "=" + value
		if index, ok := indices[strings.ToUpper(name)]; ok {
			environment[index] = entry
		} else {
			indices[strings.ToUpper(name)] = len(environment)
			environment = append(environment, entry)
		}
	}
	return environment
}

func boundedContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if timeout > 5*time.Minute {
		timeout = 5 * time.Minute
	}
	return context.WithTimeout(parent, timeout)
}

func processMessage(process ProcessResult) string {
	message := strings.TrimSpace(process.Stderr)
	if message == "" {
		message = strings.TrimSpace(process.Stdout)
	}
	if message == "" {
		message = "native command returned no evidence"
	}
	return SafeText(message, DefaultMaxEvidence)
}

func ignoreEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
