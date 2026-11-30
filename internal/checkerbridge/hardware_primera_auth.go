package checkerbridge

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/infrahealth/desktop/internal/checker/hardware"
)

// rejectHardwareRedirect keeps every reviewed hardware request at the exact
// origin and endpoint selected by the adapter. A redirect is returned to the
// checker as an ordinary non-2xx response instead of becoming a new request.
func rejectHardwareRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

type primeraHTTPSession struct {
	port *redfishHTTPPort
}

func (p *redfishHTTPPort) primeraSession() hardware.PrimeraSessionPort {
	return &primeraHTTPSession{port: p}
}

// CreatePrimeraSession is the one reviewed non-GET hardware operation. It is
// intentionally typed as PrimeraSessionPort so callers cannot turn the HTTP
// client into a generic write-capable transport.
func (s *primeraHTTPSession) CreatePrimeraSession(ctx context.Context, request hardware.PrimeraAuthRequest) (hardware.PrimeraSession, error) {
	if s == nil || s.port == nil || s.port.client == nil || s.port.origin == nil {
		return hardware.PrimeraSession{}, hardware.ErrAuthentication
	}
	if request.Endpoint != hardware.PrimeraCredentialsAuthEndpoint {
		return hardware.PrimeraSession{}, hardware.ErrUnsupported
	}
	username := strings.TrimSpace(request.Username)
	password := request.Password
	if username == "" {
		username = strings.TrimSpace(s.port.username)
	}
	if password == "" {
		password = s.port.password
	}
	if username == "" || password == "" {
		return hardware.PrimeraSession{}, hardware.ErrAuthentication
	}

	body, err := json.Marshal(map[string]string{"user": username, "password": password})
	if err != nil {
		return hardware.PrimeraSession{}, hardware.ErrAuthentication
	}
	var lastErr error
	for _, origin := range primeraCandidateOrigins(s.port.origin) {
		token, err := s.createAt(ctx, origin, body)
		if err != nil {
			if err == hardware.ErrAuthentication {
				return hardware.PrimeraSession{}, err
			}
			lastErr = err
			continue
		}
		selected := *origin
		s.port.origin = &selected
		// The session key is retained only in this in-memory port and is sent via
		// the vendor-specific header on subsequent reviewed GETs.
		s.port.sessionKey = token
		s.port.authorization = ""
		return hardware.PrimeraSession{Authenticated: true}, nil
	}
	if lastErr == nil {
		lastErr = hardware.ErrAuthentication
	}
	return hardware.PrimeraSession{}, lastErr
}

func primeraCandidateOrigins(origin *url.URL) []*url.URL {
	if origin == nil {
		return nil
	}
	primary := *origin
	candidates := []*url.URL{&primary}
	if !strings.EqualFold(origin.Scheme, "https") || origin.Port() == "8080" {
		return candidates
	}
	fallback := *origin
	fallback.Host = net.JoinHostPort(origin.Hostname(), "8080")
	candidates = append(candidates, &fallback)
	return candidates
}

func (s *primeraHTTPSession) createAt(ctx context.Context, origin *url.URL, body []byte) (string, error) {
	endpoint := *origin
	endpoint.Path = hardware.PrimeraCredentialsAuthEndpoint.ReviewedPath()
	endpoint.RawPath = ""
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), strings.NewReader(string(body)))
	if err != nil {
		return "", hardware.ErrAuthentication
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	response, err := s.port.client.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return "", hardware.ErrAuthentication
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", &hardware.ResponseError{StatusCode: response.StatusCode}
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, int64(s.port.maxBodyBytes)+1))
	if err != nil || len(responseBody) > s.port.maxBodyBytes {
		return "", hardware.ErrResponseLimit
	}
	var document map[string]any
	if err := json.Unmarshal(responseBody, &document); err != nil {
		return "", hardware.ErrMalformed
	}
	token := firstPrimeraToken(document)
	if token == "" {
		token = strings.TrimSpace(response.Header.Get("X-HP3PAR-WSAPI-SessionKey"))
	}
	if token == "" {
		return "", hardware.ErrAuthentication
	}
	return token, nil
}

func firstPrimeraToken(document map[string]any) string {
	for _, key := range []string{"key", "token", "sessionKey", "session_key"} {
		if value, ok := document[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

var _ hardware.PrimeraSessionPort = (*primeraHTTPSession)(nil)
