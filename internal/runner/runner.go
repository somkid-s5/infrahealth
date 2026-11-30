package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/redact"
)

type FailureKind string

const (
	FailureCancelled    FailureKind = "cancelled"
	FailureTimeout      FailureKind = "timeout"
	FailureCrash        FailureKind = "crash"
	FailureMalformed    FailureKind = "malformed-output"
	FailureTruncated    FailureKind = "truncated-output"
	FailureIncompatible FailureKind = "incompatible-protocol"
	FailureStart        FailureKind = "start"
	FailureUnexpected   FailureKind = "unexpected-output"
)

type WorkerError struct {
	Kind FailureKind
	Err  error
}

func (e *WorkerError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		return string(e.Kind)
	}
	return string(e.Kind) + ": " + redact.RedactString(e.Err.Error())
}

func (e *WorkerError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

type Client interface {
	Run(context.Context, domain.WorkerRequest, func(domain.ProgressEvent)) (domain.Result, error)
}

type Runner struct {
	Executable string
	Starter    Starter
	Now        func() time.Time
}

func New(executable string) *Runner {
	if strings.TrimSpace(executable) == "" {
		executable, _ = os.Executable()
	}
	return &Runner{Executable: executable, Starter: ExecStarter{}, Now: func() time.Time { return time.Now().UTC() }}
}

func (r *Runner) Run(ctx context.Context, request domain.WorkerRequest, onProgress func(domain.ProgressEvent)) (domain.Result, error) {
	if r.Now == nil {
		r.Now = func() time.Time { return time.Now().UTC() }
	}
	started := r.Now()
	if request.ProtocolVersion == 0 {
		request.ProtocolVersion = ProtocolVersion
	}
	if request.RequestID == "" {
		request.RequestID = domain.NewID("request")
	}
	if request.Run.RunID == "" {
		request.Run.RunID = domain.NewID("run")
	}
	if request.Run.Target.ID == "" {
		return domain.UnknownResult(request.Run.RunID, request.Run.Target, "Worker request did not contain a Target", started), &WorkerError{Kind: FailureStart, Err: errors.New("Target ID is required")}
	}
	if r.Starter == nil {
		r.Starter = ExecStarter{}
	}
	session, err := r.Starter.Start(r.Executable, []string{"--worker"})
	if err != nil {
		return domain.UnknownResult(request.Run.RunID, request.Run.Target, "Worker could not be started", started), &WorkerError{Kind: FailureStart, Err: err}
	}
	defer session.Close()

	if err := WriteFrame(session, Message{ProtocolVersion: ProtocolVersion, Type: MessageRequest, RequestID: request.RequestID, Request: &request, At: started}); err != nil {
		_ = session.Kill()
		return domain.UnknownResult(request.Run.RunID, request.Run.Target, "Worker request could not be sent", started), &WorkerError{Kind: FailureStart, Err: err}
	}

	type readResult struct {
		message Message
		err     error
	}
	messages := make(chan readResult, 1)
	go func() {
		for {
			message, readErr := ReadFrame(session)
			messages <- readResult{message: message, err: readErr}
			if readErr != nil || message.Type == MessageResult || message.Type == MessageDiagnostic {
				return
			}
		}
	}()

	terminate := func() {
		_ = session.Kill()
		_ = session.Close()
		wait := make(chan struct{})
		go func() { _ = session.Wait(); close(wait) }()
		select {
		case <-wait:
		case <-time.After(250 * time.Millisecond):
		}
	}
	unknown := func(reason string, kind FailureKind, cause error) (domain.Result, error) {
		terminate()
		return domain.UnknownResult(request.Run.RunID, request.Run.Target, reason, started), &WorkerError{Kind: kind, Err: cause}
	}

	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return unknown("Worker timed out", FailureTimeout, ctx.Err())
			}
			return unknown("Cancelled by operator", FailureCancelled, ctx.Err())
		case received := <-messages:
			if received.err != nil {
				if errors.Is(received.err, ErrProtocolVersion) {
					return unknown("Worker protocol version is incompatible", FailureIncompatible, received.err)
				}
				if errors.Is(received.err, ErrMalformedFrame) || errors.Is(received.err, ErrFrameTooLarge) {
					return unknown("Worker output was malformed", FailureMalformed, received.err)
				}
				if errors.Is(received.err, ErrTruncatedFrame) || errors.Is(received.err, io.EOF) {
					return unknown("Worker output was truncated", FailureTruncated, received.err)
				}
				return unknown("Worker exited before producing a result", FailureCrash, received.err)
			}
			message := received.message
			switch message.Type {
			case MessageProgress:
				if onProgress != nil {
					event := *message.Progress
					if event.ProtocolVersion == 0 {
						event.ProtocolVersion = ProtocolVersion
					}
					onProgress(event)
				}
			case MessageDiagnostic:
				return unknown("Worker reported a diagnostic failure", FailureUnexpected, errors.New(message.Error))
			case MessageResult:
				result := message.Result.Safe()
				if result.RunID == "" {
					result.RunID = request.Run.RunID
				}
				if result.TargetID != request.Run.Target.ID || result.RunID != request.Run.RunID {
					return unknown("Worker result identity did not match the request", FailureMalformed, errors.New("result identity mismatch"))
				}
				if result.CompletedAt.IsZero() {
					result.CompletedAt = r.Now()
				}
				// Reap a successful worker as well. A result is not permission to
				// leave the child process running beyond the request lifecycle.
				_ = session.Close()
				wait := make(chan error, 1)
				go func() { wait <- session.Wait() }()
				select {
				case <-wait:
				case <-time.After(250 * time.Millisecond):
					_ = session.Kill()
					<-wait
				}
				return result, nil
			default:
				return unknown("Worker sent an unexpected message", FailureUnexpected, fmt.Errorf("message type %q", message.Type))
			}
		}
	}
}
