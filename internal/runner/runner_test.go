package runner

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
)

type fakeSession struct {
	reader io.Reader
	closed chan struct{}
	once   sync.Once
	killed bool
	mu     sync.Mutex
	writes bytes.Buffer
}

func newFakeSession(reader io.Reader) *fakeSession {
	return &fakeSession{reader: reader, closed: make(chan struct{})}
}
func (s *fakeSession) Read(p []byte) (int, error) {
	if s.reader != nil {
		return s.reader.Read(p)
	}
	<-s.closed
	return 0, io.EOF
}
func (s *fakeSession) Write(p []byte) (int, error) { return s.writes.Write(p) }
func (s *fakeSession) Close() error                { s.once.Do(func() { close(s.closed) }); return nil }
func (s *fakeSession) Kill() error {
	s.mu.Lock()
	s.killed = true
	s.mu.Unlock()
	_ = s.Close()
	return nil
}
func (s *fakeSession) Wait() error { return nil }

type fakeStarter struct {
	session *fakeSession
	args    []string
}

func (s *fakeStarter) Start(_ string, args []string) (Session, error) {
	s.args = append([]string(nil), args...)
	return s.session, nil
}

func testRequest() domain.WorkerRequest {
	return domain.WorkerRequest{ProtocolVersion: ProtocolVersion, RequestID: "request-1", Run: domain.RunRequest{RunID: "run-1", Target: domain.Target{ID: "target-1", Name: "test", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Enabled: true}}}
}

func streamMessages(t *testing.T, messages ...Message) *bytes.Buffer {
	t.Helper()
	var output bytes.Buffer
	for _, message := range messages {
		if err := WriteFrame(&output, message); err != nil {
			t.Fatal(err)
		}
	}
	return &output
}

func TestRunnerStreamsProgressAndReturnsResultWithoutSecretArguments(t *testing.T) {
	request := testRequest()
	result := domain.Result{RunID: request.Run.RunID, TargetID: request.Run.Target.ID, CheckerKey: request.Run.Target.CheckerKey, Status: domain.StatusOK, Summary: "done", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC()}
	starter := &fakeStarter{session: newFakeSession(streamMessages(t,
		Message{ProtocolVersion: ProtocolVersion, Type: MessageProgress, Progress: &domain.ProgressEvent{RunID: request.Run.RunID, TargetID: request.Run.Target.ID, Phase: "collecting", Percent: 50}},
		Message{ProtocolVersion: ProtocolVersion, Type: MessageResult, Result: &result},
	))}
	runner := &Runner{Executable: "infrahealth-test.exe", Starter: starter, Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }}
	var progress []domain.ProgressEvent
	got, err := runner.Run(context.Background(), request, func(event domain.ProgressEvent) { progress = append(progress, event) })
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.StatusOK || len(progress) != 1 || progress[0].Percent != 50 {
		t.Fatalf("result/progress = %#v/%#v", got, progress)
	}
	if len(starter.args) != 1 || starter.args[0] != "--worker" {
		t.Fatalf("worker args = %#v, secret-free worker invocation expected", starter.args)
	}
}

func TestRunnerTurnsTimeoutCrashAndMalformedOutputIntoUnknown(t *testing.T) {
	tests := []struct {
		name    string
		session *fakeSession
		ctx     func(*testing.T) context.Context
		kind    FailureKind
	}{
		{name: "timeout", session: newFakeSession(nil), ctx: func(t *testing.T) context.Context {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			t.Cleanup(cancel)
			return ctx
		}, kind: FailureTimeout},
		{name: "crash before result", session: newFakeSession(bytes.NewReader(nil)), ctx: func(*testing.T) context.Context { return context.Background() }, kind: FailureTruncated},
		{name: "malformed output", session: newFakeSession(bytes.NewReader(frameBytes(`{"protocolVersion":1,"type":"broken"}`))), ctx: func(*testing.T) context.Context { return context.Background() }, kind: FailureMalformed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			starter := &fakeStarter{session: tt.session}
			r := &Runner{Executable: "infrahealth-test.exe", Starter: starter}
			got, err := r.Run(tt.ctx(t), testRequest(), nil)
			if got.Status != domain.StatusUnknown || got.Summary == "" {
				t.Fatalf("unknown result = %#v", got)
			}
			var workerErr *WorkerError
			if !errors.As(err, &workerErr) || workerErr.Kind != tt.kind {
				t.Fatalf("error = %v, want kind %q", err, tt.kind)
			}
		})
	}
}

func TestRunnerRejectsResultForWrongTarget(t *testing.T) {
	result := domain.Result{RunID: "run-1", TargetID: "other-target", Status: domain.StatusOK, Summary: "wrong"}
	starter := &fakeStarter{session: newFakeSession(streamMessages(t, Message{ProtocolVersion: ProtocolVersion, Type: MessageResult, Result: &result}))}
	got, err := (&Runner{Executable: "test", Starter: starter}).Run(context.Background(), testRequest(), nil)
	if got.Status != domain.StatusUnknown || err == nil {
		t.Fatalf("got = %#v, err = %v", got, err)
	}
}

func TestFrameBytesUsesBigEndianLength(t *testing.T) {
	data := frameBytes(`{"protocolVersion":1,"type":"diagnostic","error":"x"}`)
	want := uint32(len(data) - 4)
	if got := binary.BigEndian.Uint32(data[:4]); got != want {
		t.Fatalf("length = %d, want %d", got, want)
	}
}
