package processutil

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNetworkAccountFormsAndSerialization(t *testing.T) {
	for _, test := range []struct{ account, domain, user string }{
		{`EXAMPLE\reader`, "EXAMPLE", "reader"}, {"reader@example.test", "", "reader@example.test"}, {"reader", "example.test", "reader"},
	} {
		credentials, err := NewNetworkCredentials(test.account, "password-marker", "example.test")
		if err != nil || credentials.Domain != test.domain || credentials.Username != test.user {
			t.Fatalf("account form %q failed", test.account)
		}
		data, _ := json.Marshal(credentials)
		if strings.Contains(string(data), "password-marker") || string(data) != "{}" {
			t.Fatal("network credentials must not be serializable")
		}
	}
	for _, account := range []string{"", `EXAMPLE\`, `.\reader`, `a\b\c`, "reader\nexample", "@example.test"} {
		if _, err := NewNetworkCredentials(account, "password-marker", "example.test"); err == nil {
			t.Errorf("invalid account accepted: %q", account)
		}
	}
}
