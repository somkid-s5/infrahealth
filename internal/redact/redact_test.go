package redact

import (
	"strings"
	"testing"
)

func TestRedactStringKeepsPatternCoverage(t *testing.T) {
	for _, input := range []string{
		"inventory without credentials",
		"AUTHORIZATION: bearer marker",
		"Set-CooKie: marker=value",
		"https://account:marker@example.test/?token=marker",
	} {
		want := authorizationPattern.ReplaceAllString(input, `${1}`+Replacement)
		want = cookiePattern.ReplaceAllString(want, `${1}`+Replacement)
		want = querySecretPattern.ReplaceAllString(want, `${1}`+Replacement)
		want = urlPasswordPattern.ReplaceAllString(want, `${1}`+Replacement+"@")
		if got := RedactString(input); got != want {
			t.Fatalf("redacted text differs for an inventory or transport pattern")
		}
	}
}

func TestRedactJSONRemovesNestedSecretFields(t *testing.T) {
	input := []byte(`{"target":"db-1","credentialProfileID":"profile-1","password":"do-not-store","nested":{"token":"also-secret"}}`)
	got, err := RedactJSON(input)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	for _, marker := range []string{"do-not-store", "also-secret"} {
		if strings.Contains(text, marker) {
			t.Fatalf("redacted JSON contains secret marker %q: %s", marker, text)
		}
	}
	if !strings.Contains(text, Replacement) || !strings.Contains(text, "credentialProfileID") {
		t.Fatalf("redaction lost expected safe/reference fields: %s", text)
	}
}

func TestRedactStringCoversTransportSecrets(t *testing.T) {
	input := "Authorization: Bearer abc123 Cookie: session=xyz https://host/path?token=qwerty"
	got := RedactString(input)
	if strings.Contains(got, "abc123") || strings.Contains(got, "xyz") || strings.Contains(got, "qwerty") {
		t.Fatalf("transport secret leaked: %s", got)
	}
}

func TestValidateSafeJSONRejectsSecretField(t *testing.T) {
	if err := ValidateSafeJSON([]byte(`{"api_key":"secret"}`)); err == nil {
		t.Fatal("ValidateSafeJSON accepted a secret-bearing field")
	}
	if err := ValidateSafeJSON([]byte(`{"credentialProfileID":"profile-1"}`)); err != nil {
		t.Fatalf("safe credential reference rejected: %v", err)
	}
}
