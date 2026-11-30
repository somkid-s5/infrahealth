package runner

import (
	"bytes"
	"context"
	"testing"

	"github.com/infrahealth/desktop/internal/domain"
)

func TestWorkerMainRunsDeterministicCheckerThroughVersionedFrames(t *testing.T) {
	request := domain.WorkerRequest{ProtocolVersion: ProtocolVersion, RequestID: "request-1", Run: domain.RunRequest{RunID: "run-1", Target: domain.Target{ID: "target-1", Name: "local", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Configuration: map[string]string{"deterministic_status": "WARNING"}}}}
	input := streamMessages(t, Message{ProtocolVersion: ProtocolVersion, Type: MessageRequest, RequestID: request.RequestID, Request: &request})
	var output bytes.Buffer
	if err := WorkerMain(context.Background(), input, &output); err != nil {
		t.Fatal(err)
	}
	var messages []Message
	for output.Len() > 0 {
		message, err := ReadFrame(&output)
		if err != nil {
			t.Fatal(err)
		}
		messages = append(messages, message)
	}
	if len(messages) != 4 || messages[0].Type != MessageProgress || messages[len(messages)-1].Type != MessageResult {
		t.Fatalf("worker messages = %#v", messages)
	}
	if messages[len(messages)-1].Result.Status != domain.StatusWarning {
		t.Fatalf("worker result = %#v", messages[len(messages)-1].Result)
	}
}

func TestWorkerMainConvertsCheckerPanicIntoDiagnostic(t *testing.T) {
	request := domain.WorkerRequest{ProtocolVersion: ProtocolVersion, RequestID: "request-crash", Run: domain.RunRequest{RunID: "run-crash", Target: domain.Target{ID: "target-crash", Name: "crash", CheckerKey: domain.CheckerDeterministic, Configuration: map[string]string{"deterministic_behavior": "crash"}}}}
	input := streamMessages(t, Message{ProtocolVersion: ProtocolVersion, Type: MessageRequest, RequestID: request.RequestID, Request: &request})
	var output bytes.Buffer
	if err := WorkerMain(context.Background(), input, &output); err == nil {
		t.Fatal("WorkerMain() returned nil after panic")
	}
	message, err := ReadFrame(&output)
	if err != nil || message.Type != MessageDiagnostic || message.Error != "worker crashed" {
		t.Fatalf("diagnostic = %#v, %v", message, err)
	}
}
