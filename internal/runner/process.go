package runner

import (
	"errors"
	"io"
	"os/exec"
	"sync"

	"github.com/infrahealth/desktop/internal/security"
)

type Session interface {
	io.Reader
	io.Writer
	io.Closer
	Wait() error
	Kill() error
}

type Starter interface {
	Start(executable string, args []string) (Session, error)
}

type StarterFunc func(executable string, args []string) (Session, error)

func (f StarterFunc) Start(executable string, args []string) (Session, error) {
	return f(executable, args)
}

type ExecStarter struct{}

func (ExecStarter) Start(executable string, args []string) (Session, error) {
	if err := security.ValidateProcessArguments(args); err != nil {
		// Do not include argv in the returned error; it may contain the very
		// credential text the validation rejects.
		return nil, errors.New("worker process arguments are not allowed")
	}
	command := exec.Command(executable, args...)
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	// Worker stderr is deliberately discarded. Buffering it would create an
	// unbounded, potentially secret-bearing diagnostic channel outside the
	// versioned protocol.
	command.Stderr = io.Discard
	if err := command.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	return &execSession{cmd: command, stdin: stdin, stdout: stdout}, nil
}

type execSession struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	once   sync.Once
}

func (s *execSession) Read(p []byte) (int, error)  { return s.stdout.Read(p) }
func (s *execSession) Write(p []byte) (int, error) { return s.stdin.Write(p) }
func (s *execSession) Wait() error                 { return s.cmd.Wait() }
func (s *execSession) Kill() error                 { return s.cmd.Process.Kill() }
func (s *execSession) Close() error {
	var first error
	s.once.Do(func() {
		if err := s.stdin.Close(); err != nil {
			first = err
		}
		if err := s.stdout.Close(); first == nil {
			first = err
		}
	})
	return first
}
