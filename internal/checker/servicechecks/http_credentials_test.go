package servicechecks

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadOnlyHTTPClientKeepsCredentialsInRequestOnly(t *testing.T) {
	const marker = "credential-marker-never-output"
	tests := []struct {
		name       string
		credential Credential
		wantAuth   string
	}{
		{
			name:       "basic",
			credential: Credential{Username: "svc-reader", Password: marker},
			wantAuth:   "Basic " + base64.StdEncoding.EncodeToString([]byte("svc-reader:"+marker)),
		},
		{
			name:       "bearer",
			credential: Credential{Token: marker},
			wantAuth:   "Bearer " + marker,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var receivedAuthorization string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				receivedAuthorization = request.Header.Get("Authorization")
				if request.Method != http.MethodGet {
					t.Fatalf("method = %s, want GET", request.Method)
				}
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte("{\"status\":\"OK\"}"))
			}))
			defer server.Close()

			provider := CredentialProviderFunc(func(_ context.Context, reference CredentialRef) (Credential, error) {
				if reference.ProfileID != "provider-ref" {
					t.Fatalf("credential reference = %#v", reference)
				}
				return test.credential, nil
			})
			client, err := NewReadOnlyHTTPClientWithCredentials(server.URL, TransportPolicy{AllowInsecureHTTP: true}, provider)
			if err != nil {
				t.Fatal(err)
			}
			response, err := client.Get(context.Background(), HTTPRequest{URL: server.URL, CredentialRef: "provider-ref"})
			if err != nil {
				t.Fatal(err)
			}
			if receivedAuthorization != test.wantAuth {
				t.Fatalf("authorization = %q, want %q", receivedAuthorization, test.wantAuth)
			}
			encoded, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), marker) {
				t.Fatalf("HTTP response leaked credential marker: %s", encoded)
			}
		})
	}
}

func TestReadOnlyHTTPClientRejectsRedirectsOutsideConfiguredOriginOrPath(t *testing.T) {
	var externalRequests int
	external := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		externalRequests++
		writer.WriteHeader(http.StatusNoContent)
	}))
	defer external.Close()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/fixed":
			http.Redirect(writer, request, "/outside", http.StatusFound)
		case "/outside":
			t.Fatal("request crossed the configured path boundary")
		default:
			http.Redirect(writer, request, external.URL, http.StatusFound)
		}
	}))
	defer server.Close()

	client, err := NewReadOnlyHTTPClient(server.URL+"/fixed", TransportPolicy{AllowInsecureHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(context.Background(), HTTPRequest{}); err == nil || !strings.Contains(err.Error(), "origin/path") {
		t.Fatalf("same-origin path redirect error = %v", err)
	}

	client, err = NewReadOnlyHTTPClient(server.URL+"/allowed", TransportPolicy{AllowInsecureHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(context.Background(), HTTPRequest{URL: server.URL + "/allowed/external"}); err == nil || !strings.Contains(err.Error(), "origin/path") {
		t.Fatalf("cross-origin redirect error = %v", err)
	}
	if externalRequests != 0 {
		t.Fatalf("cross-origin redirect reached external server %d time(s)", externalRequests)
	}
}

func TestReadOnlyHTTPClientAllowsRedirectWithinConfiguredPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/fixed" {
			http.Redirect(writer, request, "/fixed/next", http.StatusTemporaryRedirect)
			return
		}
		if request.URL.Path != "/fixed/next" {
			t.Fatalf("redirect path = %q", request.URL.Path)
		}
		writer.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client, err := NewReadOnlyHTTPClient(server.URL+"/fixed", TransportPolicy{AllowInsecureHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Get(context.Background(), HTTPRequest{})
	if err != nil {
		t.Fatalf("same-origin redirect error = %v", err)
	}
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusNoContent)
	}
}
