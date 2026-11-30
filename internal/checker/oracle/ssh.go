package oracle

import "context"

// FixedSSHCommand is intentionally an enum. There is no shell command field
// in the Oracle target or checker interfaces.
type FixedSSHCommand string

const FixedFilesystemUsage FixedSSHCommand = "filesystem-usage"
const FixedFilesystemUsageAll FixedSSHCommand = "filesystem-usage-all"

func (command FixedSSHCommand) valid() bool {
	return command == FixedFilesystemUsage || command == FixedFilesystemUsageAll
}

// FixedSSHSession is the adapter seam for a pure-Go SSH implementation. A
// production adapter maps the enum to a fixed argv command and passes the path
// as an argument, never as interpolated shell text.
type FixedSSHSession interface {
	RunFixed(context.Context, FixedSSHCommand, string) (string, error)
	Close() error
}

type FixedSSHConnector interface {
	ConnectFixed(context.Context, SSHConfig, SSHCredential) (FixedSSHSession, error)
}

type FixedSSHAdapter struct {
	Connector FixedSSHConnector
}

func (a FixedSSHAdapter) Connect(ctx context.Context, config SSHConfig, credential SSHCredential) (SSHSession, error) {
	if a.Connector == nil {
		return nil, ProbeError{Kind: ErrorUnavailable}
	}
	session, err := a.Connector.ConnectFixed(ctx, config, credential)
	if err != nil {
		return nil, err
	}
	return fixedSSHSessionAdapter{session: session}, nil
}

type fixedSSHSessionAdapter struct {
	session FixedSSHSession
}

func (s fixedSSHSessionAdapter) ReadFilesystem(ctx context.Context, path string) (string, error) {
	if s.session == nil {
		return "", ProbeError{Kind: ErrorUnavailable}
	}
	if !FixedFilesystemUsage.valid() {
		return "", ProbeError{Kind: ErrorUnavailable}
	}
	return s.session.RunFixed(ctx, FixedFilesystemUsage, path)
}

func (s fixedSSHSessionAdapter) ReadAllFilesystems(ctx context.Context) (string, error) {
	if s.session == nil {
		return "", ProbeError{Kind: ErrorUnavailable}
	}
	if !FixedFilesystemUsageAll.valid() {
		return "", ProbeError{Kind: ErrorUnavailable}
	}
	return s.session.RunFixed(ctx, FixedFilesystemUsageAll, "")
}

func (s fixedSSHSessionAdapter) Close() error { return s.session.Close() }
