// Package runner implements the internal worker boundary. The protocol is
// intentionally private to the signed executable: it is versioned and bounded
// for resilience, not an extension API.
package runner

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/redact"
)

const (
	ProtocolVersion = domain.WorkerProtocol
	MaxFrameBytes   = 1 << 20
)

type MessageType string

const (
	MessageRequest    MessageType = "request"
	MessageProgress   MessageType = "progress"
	MessageResult     MessageType = "result"
	MessageDiagnostic MessageType = "diagnostic"
)

var (
	ErrFrameTooLarge     = errors.New("worker frame exceeds size limit")
	ErrMalformedFrame    = errors.New("worker frame is malformed")
	ErrProtocolVersion   = errors.New("worker protocol version is incompatible")
	ErrUnexpectedMessage = errors.New("worker sent an unexpected message")
	ErrTruncatedFrame    = errors.New("worker frame is truncated")
	ErrSecretInMessage   = errors.New("worker message contains secret-bearing fields")
)

type Message struct {
	ProtocolVersion int                   `json:"protocolVersion"`
	Type            MessageType           `json:"type"`
	RequestID       string                `json:"requestID,omitempty"`
	Request         *domain.WorkerRequest `json:"request,omitempty"`
	Progress        *domain.ProgressEvent `json:"progress,omitempty"`
	Result          *domain.Result        `json:"result,omitempty"`
	Error           string                `json:"error,omitempty"`
	At              time.Time             `json:"at,omitempty"`
}

func (m Message) Validate() error {
	if m.ProtocolVersion != ProtocolVersion {
		return fmt.Errorf("%w: got %d, want %d", ErrProtocolVersion, m.ProtocolVersion, ProtocolVersion)
	}
	switch m.Type {
	case MessageRequest:
		if m.Request == nil {
			return fmt.Errorf("%w: request payload is missing", ErrMalformedFrame)
		}
	case MessageProgress:
		if m.Progress == nil {
			return fmt.Errorf("%w: progress payload is missing", ErrMalformedFrame)
		}
	case MessageResult:
		if m.Result == nil {
			return fmt.Errorf("%w: result payload is missing", ErrMalformedFrame)
		}
	case MessageDiagnostic:
		if m.Error == "" {
			return fmt.Errorf("%w: diagnostic text is missing", ErrMalformedFrame)
		}
	default:
		return fmt.Errorf("%w: type %q", ErrMalformedFrame, m.Type)
	}
	return nil
}

func WriteFrame(w io.Writer, message Message) error {
	if message.ProtocolVersion == 0 {
		message.ProtocolVersion = ProtocolVersion
	}
	if err := message.Validate(); err != nil {
		return err
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("marshal worker frame: %w", err)
	}
	// Redact common transport text even in diagnostics produced by a future
	// checker. Secrets are never allowed to cross the process boundary.
	var sensitive bool
	payload, sensitive, err = redact.ValidateAndRedactJSON(payload)
	if err != nil {
		return fmt.Errorf("redact worker frame: %w", err)
	}
	if sensitive {
		return ErrSecretInMessage
	}
	if len(payload) == 0 || len(payload) > MaxFrameBytes {
		return ErrFrameTooLarge
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(payload)))
	if _, err := w.Write(header[:]); err != nil {
		return fmt.Errorf("write worker frame length: %w", err)
	}
	if _, err := w.Write(payload); err != nil {
		return fmt.Errorf("write worker frame payload: %w", err)
	}
	return nil
}

func ReadFrame(r io.Reader) (Message, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		if errors.Is(err, io.EOF) {
			return Message{}, io.EOF
		}
		return Message{}, fmt.Errorf("%w: length: %v", ErrTruncatedFrame, err)
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || size > MaxFrameBytes {
		return Message{}, ErrFrameTooLarge
	}
	payload := make([]byte, int(size))
	if _, err := io.ReadFull(r, payload); err != nil {
		return Message{}, fmt.Errorf("%w: payload: %v", ErrTruncatedFrame, err)
	}
	var message Message
	if err := json.Unmarshal(payload, &message); err != nil {
		return Message{}, fmt.Errorf("%w: %v", ErrMalformedFrame, err)
	}
	if err := message.Validate(); err != nil {
		return Message{}, err
	}
	return message, nil
}
