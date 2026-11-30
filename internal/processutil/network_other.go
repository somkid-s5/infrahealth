//go:build !windows

package processutil

import (
	"context"
	"errors"
	"io"
)

func RunNetworkCommand(context.Context, NetworkCredentials, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
	return -1, errors.New("Domain Credential Profile mode requires Windows")
}
