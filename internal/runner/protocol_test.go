package runner

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"

	"github.com/infrahealth/desktop/internal/domain"
)

func TestFrameProtocolRejectsMalformedAndUnboundedInput(t *testing.T) {
	valid := Message{ProtocolVersion: ProtocolVersion, Type: MessageDiagnostic, Error: "safe diagnostic"}
	var encoded bytes.Buffer
	if err := WriteFrame(&encoded, valid); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadFrame(&encoded); err != nil || got.Type != MessageDiagnostic {
		t.Fatalf("round trip = %#v, %v", got, err)
	}

	tests := []struct {
		name  string
		input []byte
		want  error
	}{
		{name: "oversized", input: func() []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, MaxFrameBytes+1); return b }(), want: ErrFrameTooLarge},
		{name: "truncated header", input: []byte{0, 0}, want: ErrTruncatedFrame},
		{name: "truncated payload", input: []byte{0, 0, 0, 4, '{'}, want: ErrTruncatedFrame},
		{name: "malformed json", input: []byte{0, 0, 0, 1, '{'}, want: ErrMalformedFrame},
		{name: "incompatible version", input: frameBytes(`{"protocolVersion":99,"type":"diagnostic","error":"nope"}`), want: ErrProtocolVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ReadFrame(bytes.NewReader(tt.input))
			if !errors.Is(err, tt.want) {
				t.Fatalf("ReadFrame() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func frameBytes(payload string) []byte {
	b := []byte(payload)
	header := make([]byte, 4)
	binary.BigEndian.PutUint32(header, uint32(len(b)))
	return append(header, b...)
}

var _ = io.EOF

func TestWriteFrameRequiresVersionedPayload(t *testing.T) {
	if err := WriteFrame(&bytes.Buffer{}, Message{Type: MessageDiagnostic, Error: "safe"}); err != nil {
		t.Fatal("zero protocol version should default to the current version:", err)
	}
	if err := WriteFrame(&bytes.Buffer{}, Message{ProtocolVersion: ProtocolVersion, Type: MessageResult, Result: &domain.Result{}}); err != nil {
		t.Fatal(err)
	}
}

func TestWriteFrameRejectsSecretBearingWorkerRequest(t *testing.T) {
	request := domain.WorkerRequest{ProtocolVersion: ProtocolVersion, RequestID: "secret", Run: domain.RunRequest{Target: domain.Target{ID: "target", CheckerKey: domain.CheckerDeterministic, Configuration: map[string]string{"password": "never"}}}}
	err := WriteFrame(&bytes.Buffer{}, Message{ProtocolVersion: ProtocolVersion, Type: MessageRequest, Request: &request})
	if !errors.Is(err, ErrSecretInMessage) {
		t.Fatalf("WriteFrame() error = %v, want ErrSecretInMessage", err)
	}
}
