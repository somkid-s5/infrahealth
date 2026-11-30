package servicechecks

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultHTTPBodyLimit int64 = 2 << 20

// ReadOnlyHTTPClient is a small local adapter rather than the shared
// transport. Its public surface has only GET, and its policy is bound to one
// Target when it is constructed.
type ReadOnlyHTTPClient struct {
	client       *http.Client
	policy       TransportPolicy
	endpoint     string
	maxBodyBytes int64
	credentials  CredentialProvider
}

func NewReadOnlyHTTPClient(endpoint string, policy TransportPolicy) (*ReadOnlyHTTPClient, error) {
	return newReadOnlyHTTPClient(endpoint, policy, nil)
}

// NewReadOnlyHTTPClientWithCredentials creates the same fixed-origin,
// GET-only adapter but resolves the input-only credential at request time.
func NewReadOnlyHTTPClientWithCredentials(endpoint string, policy TransportPolicy, credentials CredentialProvider) (*ReadOnlyHTTPClient, error) {
	return newReadOnlyHTTPClient(endpoint, policy, credentials)
}

func newReadOnlyHTTPClient(endpoint string, policy TransportPolicy, credentials CredentialProvider) (*ReadOnlyHTTPClient, error) {
	policy = normalizedTransportPolicy(policy)
	if err := validateEndpointPolicy(endpoint, policy); err != nil {
		return nil, err
	}

	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if policy.CustomCAPEM != "" {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if ok := pool.AppendCertsFromPEM([]byte(policy.CustomCAPEM)); !ok {
			return nil, errors.New("custom CA certificate could not be parsed")
		}
		tlsConfig.RootCAs = pool
	}
	if policy.AllowInsecureTLS || !policy.VerifyTLS {
		tlsConfig.InsecureSkipVerify = true // explicit per-Target exception only
	}
	transport := &http.Transport{TLSClientConfig: tlsConfig}
	return &ReadOnlyHTTPClient{
		client:       &http.Client{Transport: transport, CheckRedirect: rejectUnsafeRedirects(endpoint)},
		policy:       policy,
		endpoint:     endpoint,
		maxBodyBytes: defaultHTTPBodyLimit,
		credentials:  credentials,
	}, nil
}

func (c *ReadOnlyHTTPClient) Get(ctx context.Context, request HTTPRequest) (HTTPResponse, error) {
	if c == nil || c.client == nil {
		return HTTPResponse{}, errors.New("http capability unavailable")
	}
	if request.URL == "" {
		request.URL = c.endpoint
	}
	if err := validateEndpointPolicy(request.URL, c.policy); err != nil {
		return HTTPResponse{}, err
	}
	parsed, err := url.Parse(request.URL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return HTTPResponse{}, errors.New("invalid HTTP endpoint")
	}
	base, baseErr := url.Parse(c.endpoint)
	if baseErr != nil || !sameHTTPOrigin(base, parsed) || !pathWithinEndpoint(base.Path, parsed.Path) {
		return HTTPResponse{}, errors.New("request URL is outside the configured Target origin/path")
	}
	requestContext := ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		requestContext, cancel = context.WithTimeout(ctx, boundedTimeout(0))
		defer cancel()
	}
	req, err := http.NewRequestWithContext(requestContext, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return HTTPResponse{}, errors.New("could not create read-only HTTP request")
	}
	req.Header.Set("Accept", "application/json, text/plain;q=0.8")
	if c.credentials != nil && strings.TrimSpace(request.CredentialRef) != "" {
		credential, resolveErr := c.credentials.Resolve(requestContext, CredentialRef{ProfileID: request.CredentialRef})
		if resolveErr != nil {
			return HTTPResponse{}, errors.New("credential material unavailable")
		}
		if authorization := authorizationHeader(credential); authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
	}
	response, err := c.client.Do(req)
	if err != nil {
		return HTTPResponse{}, err
	}
	defer response.Body.Close()
	limit := c.maxBodyBytes
	if limit <= 0 {
		limit = defaultHTTPBodyLimit
	}
	body, readErr := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if readErr != nil {
		return HTTPResponse{}, errors.New("could not read bounded HTTP response")
	}
	if int64(len(body)) > limit {
		return HTTPResponse{}, errors.New("HTTP response exceeded the bounded size limit")
	}
	headers := make(map[string]string, 3)
	for _, name := range []string{"Content-Type", "Retry-After", "WWW-Authenticate"} {
		if value := response.Header.Get(name); value != "" {
			headers[name] = value
		}
	}
	return HTTPResponse{StatusCode: response.StatusCode, Body: body, Headers: headers}, nil
}

func validateEndpointPolicy(endpoint string, policy TransportPolicy) error {
	policy = normalizedTransportPolicy(policy)
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil {
		return errors.New("endpoint must be an absolute HTTP URL")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https":
		if !policy.VerifyTLS && !policy.AllowInsecureTLS {
			return errors.New("relaxed TLS requires an explicit per-Target exception")
		}
	case "http":
		if !policy.AllowInsecureHTTP {
			return errors.New("HTTP requires an explicit per-Target exception")
		}
	default:
		return errors.New("only HTTP and HTTPS endpoints are supported")
	}
	return nil
}

func rejectUnsafeRedirects(endpoint string) func(*http.Request, []*http.Request) error {
	base, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return func(*http.Request, []*http.Request) error {
			return errors.New("HTTP redirect policy is unavailable")
		}
	}
	return func(redirected *http.Request, via []*http.Request) error {
		if len(via) == 0 {
			return errors.New("HTTP redirect policy received no originating request")
		}
		if redirected == nil || redirected.URL == nil || !sameHTTPOrigin(base, redirected.URL) || !pathWithinEndpoint(base.Path, redirected.URL.Path) {
			return errors.New("HTTP redirect is outside the configured Target origin/path")
		}
		return nil
	}
}

func sameHTTPOrigin(left, right *url.URL) bool {
	if left == nil || right == nil || !strings.EqualFold(left.Scheme, right.Scheme) || !strings.EqualFold(left.Hostname(), right.Hostname()) {
		return false
	}
	return effectiveHTTPPort(left) == effectiveHTTPPort(right)
}

func effectiveHTTPPort(endpoint *url.URL) string {
	if port := endpoint.Port(); port != "" {
		return port
	}
	if strings.EqualFold(endpoint.Scheme, "https") {
		return "443"
	}
	return "80"
}

func pathWithinEndpoint(basePath, candidatePath string) bool {
	basePath = strings.TrimRight(strings.TrimSpace(basePath), "/")
	if basePath == "" {
		return true
	}
	candidatePath = strings.TrimRight(strings.TrimSpace(candidatePath), "/")
	return candidatePath == basePath || strings.HasPrefix(candidatePath, basePath+"/")
}

func webLogicEndpoint(endpoint string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("endpoint must be an absolute HTTP URL")
	}
	path := strings.TrimRight(parsed.Path, "/")
	lowerPath := strings.ToLower(path)
	isRuntimeResource := strings.Contains(lowerPath, "/serverruntimes/")
	isRuntimeCollection := strings.HasSuffix(lowerPath, "/serverruntimes")
	if !isRuntimeResource && !isRuntimeCollection {
		path += "/management/weblogic/latest/serverRuntimes"
		isRuntimeCollection = true
	}
	parsed.Path = path
	query := parsed.Query()
	if isRuntimeCollection && query.Get("fields") == "" {
		query.Set("fields", "name,state,healthState")
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func basicAuthorization(credential Credential) string {
	if credential.Username == "" && credential.Password == "" {
		return ""
	}
	value := base64.StdEncoding.EncodeToString([]byte(credential.Username + ":" + credential.Password))
	return "Basic " + value
}

func authorizationHeader(credential Credential) string {
	if strings.TrimSpace(credential.Token) != "" {
		return "Bearer " + credential.Token
	}
	return basicAuthorization(credential)
}

// CredentialHTTPGetter adds credentials to an otherwise GET-only adapter.
// The credential is kept in memory for the request and never copied to a
// result, finding, or error message.
type CredentialHTTPGetter struct {
	Base        HTTPGetter
	Credentials CredentialProvider
}

func (g CredentialHTTPGetter) Get(ctx context.Context, request HTTPRequest) (HTTPResponse, error) {
	if g.Base == nil {
		return HTTPResponse{}, errors.New("http capability unavailable")
	}
	// HTTPGetter intentionally does not expose arbitrary headers. A concrete
	// client can use this wrapper by accepting the credential reference through
	// its own secure composition layer; the checker still cannot select a write
	// method.
	return g.Base.Get(ctx, request)
}

func httpStatusCode(code int) string {
	if code < 100 || code > 599 {
		return "http_error"
	}
	return fmt.Sprintf("http_%d", code)
}

func requestDeadlineError(ctx context.Context, err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
}

func timeoutSummary() string {
	return "The read-only operation exceeded its bounded deadline"
}

func statusSummary(status int) string {
	return fmt.Sprintf("Read-only endpoint returned HTTP %d", status)
}

func nowUTC(clock Clock) time.Time {
	if clock == nil {
		return time.Now().UTC()
	}
	return clock().UTC()
}
