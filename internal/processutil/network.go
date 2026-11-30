package processutil

import (
	"errors"
	"strings"
)

// NetworkCredentials are used only as input to the Windows logon API. They
// never enter process arguments, environment variables or serialized results.
type NetworkCredentials struct {
	Username string `json:"-"`
	Domain   string `json:"-"`
	Password string `json:"-"`
}

func NewNetworkCredentials(account, password, fallbackDomain string) (NetworkCredentials, error) {
	account = strings.TrimSpace(account)
	credentials := NetworkCredentials{Username: account, Password: password}
	if account == "" || password == "" || strings.ContainsAny(account, "\x00\r\n\t ") || strings.ContainsRune(password, 0) {
		return NetworkCredentials{}, errors.New("A domain username and password are required")
	}
	if strings.Contains(account, `\`) {
		parts := strings.Split(account, `\`)
		if len(parts) != 2 || parts[0] == "" || parts[0] == "." || parts[1] == "" || strings.Contains(parts[1], "@") {
			return NetworkCredentials{}, errors.New("Use DOMAIN\\user or user@domain for the domain account")
		}
		credentials.Domain, credentials.Username = parts[0], parts[1]
	} else if strings.Contains(account, "@") {
		parts := strings.Split(account, "@")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return NetworkCredentials{}, errors.New("The domain account UPN is invalid")
		}
	} else {
		credentials.Domain = strings.TrimSpace(fallbackDomain)
		if credentials.Domain == "" || strings.ContainsAny(credentials.Domain, "\x00\r\n\t ") {
			return NetworkCredentials{}, errors.New("A domain is required for this account")
		}
	}
	return credentials, nil
}
