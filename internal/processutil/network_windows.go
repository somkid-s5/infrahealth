//go:build windows

package processutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var createProcessWithLogon = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateProcessWithLogonW")

// RunNetworkCommand starts a separate logon session for each native command.
// LOGON_NETCREDENTIALS_ONLY retains local access while using the selected
// account for outbound AD/SMB/RPC calls. It does not validate the password;
// the checker must make a successful authenticated AD request before Ready.
func RunNetworkCommand(ctx context.Context, credentials NetworkCredentials, executable string, args, environment []string, input io.Reader, stdout, stderr io.Writer) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	if !filepath.IsAbs(executable) {
		return -1, errors.New("Network command requires an absolute executable path")
	}
	username, err := windows.UTF16FromString(credentials.Username)
	if err != nil || credentials.Username == "" {
		return -1, errors.New("Domain account is invalid")
	}
	password, err := windows.UTF16FromString(credentials.Password)
	if err != nil || credentials.Password == "" {
		return -1, errors.New("Domain password is invalid")
	}
	defer clear(password)
	var domain *uint16
	var domainBuffer []uint16
	if credentials.Domain != "" {
		domainBuffer, err = windows.UTF16FromString(credentials.Domain)
		if err != nil {
			return -1, errors.New("Domain account is invalid")
		}
		domain = &domainBuffer[0]
	}
	application, err := windows.UTF16FromString(executable)
	if err != nil {
		return -1, errors.New("Network executable path is invalid")
	}
	commandLine := syscall.EscapeArg(executable)
	for _, arg := range args {
		commandLine += " " + syscall.EscapeArg(arg)
	}
	commandBuffer, err := windows.UTF16FromString(commandLine)
	if err != nil || len(commandBuffer) > 1024 {
		return -1, errors.New("Network command line is invalid or too long")
	}
	envCopy := append([]string(nil), environment...)
	for _, entry := range envCopy {
		if strings.ContainsRune(entry, 0) {
			return -1, errors.New("Network command environment is invalid")
		}
	}
	sort.Slice(envCopy, func(i, j int) bool { return strings.ToUpper(envCopy[i]) < strings.ToUpper(envCopy[j]) })
	envBlock := utf16.Encode([]rune(strings.Join(envCopy, "\x00") + "\x00\x00"))

	stdinRead, stdinWrite, err := os.Pipe()
	if err != nil {
		return -1, errors.New("Network command input pipe could not be created")
	}
	defer stdinRead.Close()
	defer stdinWrite.Close()
	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		return -1, errors.New("Network command output pipe could not be created")
	}
	defer stdoutRead.Close()
	defer stdoutWrite.Close()
	stderrRead, stderrWrite, err := os.Pipe()
	if err != nil {
		return -1, errors.New("Network command error pipe could not be created")
	}
	defer stderrRead.Close()
	defer stderrWrite.Close()

	var inherited []windows.Handle
	defer func() {
		for _, handle := range inherited {
			windows.CloseHandle(handle)
		}
	}()
	duplicate := func(file *os.File) (windows.Handle, error) {
		var handle windows.Handle
		err := windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(file.Fd()), windows.CurrentProcess(), &handle, 0, true, windows.DUPLICATE_SAME_ACCESS)
		if err == nil {
			inherited = append(inherited, handle)
		}
		return handle, err
	}
	var startup windows.StartupInfo
	startup.Cb = uint32(unsafe.Sizeof(startup))
	startup.Flags = windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW
	startup.ShowWindow = windows.SW_HIDE
	startup.StdInput, err = duplicate(stdinRead)
	if err != nil {
		return -1, errors.New("Network command input handle could not be created")
	}
	startup.StdOutput, err = duplicate(stdoutWrite)
	if err != nil {
		return -1, errors.New("Network command output handle could not be created")
	}
	startup.StdErr, err = duplicate(stderrWrite)
	if err != nil {
		return -1, errors.New("Network command error handle could not be created")
	}

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return -1, errors.New("Network command cancellation job could not be created")
	}
	defer windows.CloseHandle(job)
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return -1, errors.New("Network command cancellation job could not be configured")
	}

	var process windows.ProcessInformation
	success, _, nativeErr := createProcessWithLogon.Call(uintptr(unsafe.Pointer(&username[0])), uintptr(unsafe.Pointer(domain)), uintptr(unsafe.Pointer(&password[0])), 2, uintptr(unsafe.Pointer(&application[0])), uintptr(unsafe.Pointer(&commandBuffer[0])), windows.CREATE_UNICODE_ENVIRONMENT|windows.CREATE_NO_WINDOW|windows.CREATE_SUSPENDED, uintptr(unsafe.Pointer(&envBlock[0])), 0, uintptr(unsafe.Pointer(&startup)), uintptr(unsafe.Pointer(&process)))
	runtime.KeepAlive(domainBuffer)
	runtime.KeepAlive(username)
	runtime.KeepAlive(password)
	runtime.KeepAlive(application)
	runtime.KeepAlive(commandBuffer)
	runtime.KeepAlive(envBlock)
	if success == 0 {
		if code, ok := nativeErr.(syscall.Errno); ok {
			return -1, fmt.Errorf("Windows network logon could not start (code %d)", code)
		}
		return -1, errors.New("Windows network logon could not start")
	}
	defer windows.CloseHandle(process.Process)
	defer windows.CloseHandle(process.Thread)
	// Kill-on-close also covers the short interval before/after the wait loop.
	if err = windows.AssignProcessToJobObject(job, process.Process); err != nil {
		windows.TerminateProcess(process.Process, 1)
		return -1, errors.New("Network command could not be isolated for cancellation")
	}
	for _, handle := range inherited {
		windows.CloseHandle(handle)
	}
	inherited = nil
	stdinRead.Close()
	stdoutWrite.Close()
	stderrWrite.Close()
	if _, err = windows.ResumeThread(process.Thread); err != nil {
		return -1, errors.New("Network command could not resume")
	}

	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		defer stdinWrite.Close()
		if input != nil {
			_, _ = io.Copy(stdinWrite, input)
		}
	}()
	outputDone := make(chan error, 2)
	copyOutput := func(destination io.Writer, source *os.File) {
		if destination == nil {
			destination = io.Discard
		}
		_, copyErr := io.Copy(destination, source)
		if copyErr != nil {
			windows.TerminateJobObject(job, 1)
		}
		outputDone <- copyErr
	}
	go copyOutput(stdout, stdoutRead)
	go copyOutput(stderr, stderrRead)
	var waitErr error
	for {
		status, err := windows.WaitForSingleObject(process.Process, 50)
		if err != nil {
			waitErr = errors.New("Network command wait failed")
			break
		}
		if status == windows.WAIT_OBJECT_0 {
			break
		}
		if ctx.Err() != nil {
			waitErr = ctx.Err()
			break
		}
	}
	// Reap descendants and close their inherited pipes before joining readers.
	windows.TerminateJobObject(job, 1)
	windows.WaitForSingleObject(process.Process, windows.INFINITE)
	stdinWrite.Close()
	<-inputDone
	firstCopyErr, secondCopyErr := <-outputDone, <-outputDone
	var exitCode uint32
	if err = windows.GetExitCodeProcess(process.Process, &exitCode); err != nil && waitErr == nil {
		waitErr = errors.New("Network command exit status unavailable")
	}
	if ctx.Err() != nil {
		return int(exitCode), ctx.Err()
	}
	if waitErr != nil {
		return int(exitCode), waitErr
	}
	if firstCopyErr != nil || secondCopyErr != nil {
		return int(exitCode), errors.New("Network command output could not be collected")
	}
	if exitCode != 0 {
		return int(exitCode), fmt.Errorf("Network command exited with status %d", exitCode)
	}
	return 0, nil
}
