package servicechecks

// This file contains the production transports for the SERVICE-CHECKS host and
// inbound-file components. The public interfaces remain deliberately small:
// callers can only select fixed SSH operations or list/stat remote files.
// There is no arbitrary command or write-capable SFTP API in this package.

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const (
	defaultSSHPort        = "22"
	defaultSSHMaxOutput   = 256 * 1024
	defaultSFTPMaxFiles   = 65536
	maxSFTPPathLength     = 4096
	maxSFTPEntryNameBytes = 255
	maxSFTPPacketSize     = 1 * 1024 * 1024
)

var (
	errSSHCredentialUnavailable = errors.New("SSH credential material unavailable")
	errSSHFingerprintRequired   = errors.New("SSH host-key fingerprint pin is required")
	errSSHFingerprintMismatch   = errors.New("SSH host-key fingerprint did not match the configured pin")
	errSSHOutputLimit           = errors.New("SSH operation output exceeded the configured limit")
	errSFTPPathInvalid          = errors.New("SFTP path is invalid")
	errSFTPEntryLimit           = errors.New("SFTP directory entry limit exceeded")
	errSFTPNameLimit            = errors.New("SFTP directory entry name exceeds the supported limit")
)

// ReadOnlySSHFactory is the native SSH implementation of SSHFactory. Secrets
// are resolved for the lifetime of Open and are never copied into a report.
type ReadOnlySSHFactory struct {
	Credentials CredentialProvider
	MaxOutput   int
}

func NewReadOnlySSHFactory(credentials CredentialProvider) SSHFactory {
	return &ReadOnlySSHFactory{Credentials: credentials}
}

func (f *ReadOnlySSHFactory) Open(ctx context.Context, target HostTarget) (SSHReadClient, error) {
	if f == nil || f.Credentials == nil {
		return nil, errSSHCredentialUnavailable
	}
	if strings.TrimSpace(target.Address) == "" || strings.TrimSpace(target.PinnedSSHFingerprint) == "" {
		return nil, errors.New("SSH target requires an address and pinned host-key fingerprint")
	}
	credential, err := f.Credentials.Resolve(ctx, CredentialRef{ProfileID: target.CredentialProfileID})
	if err != nil {
		return nil, errSSHCredentialUnavailable
	}
	client, err := dialPinnedSSH(ctx, target.Address, target.PinnedSSHFingerprint, target.TrustOnFirstUse, credential)
	if err != nil {
		return nil, err
	}
	return &nativeSSHReadClient{client: client, maxOutput: boundedLimit(f.MaxOutput, defaultSSHMaxOutput)}, nil
}

// ReadOnlySFTPFactory is the native SFTP implementation of SFTPFactory. The
// returned client exposes only List and Stat and closes its SSH transport when
// the checker finishes with it.
type ReadOnlySFTPFactory struct {
	Credentials CredentialProvider
	MaxEntries  int
}

func NewReadOnlySFTPFactory(credentials CredentialProvider) SFTPFactory {
	return &ReadOnlySFTPFactory{Credentials: credentials}
}

func (f *ReadOnlySFTPFactory) Open(ctx context.Context, target InboundFileTarget) (SFTPReadOnlyClient, error) {
	if f == nil || f.Credentials == nil {
		return nil, &safeSFTPFailure{code: "sftp_credential_unavailable", summary: "The SFTP Credential Profile is unavailable"}
	}
	if strings.TrimSpace(target.Host) == "" || strings.TrimSpace(target.PinnedSSHFingerprint) == "" {
		return nil, &safeSFTPFailure{code: "sftp_host_key_pin_required", summary: "The SFTP Target requires a pinned SSH host-key fingerprint"}
	}
	credential, err := f.Credentials.Resolve(ctx, CredentialRef{ProfileID: target.CredentialProfileID})
	if err != nil {
		return nil, &safeSFTPFailure{code: "sftp_credential_unavailable", summary: "The SFTP Credential Profile could not be resolved"}
	}
	client, err := dialPinnedSSH(ctx, target.Host, target.PinnedSSHFingerprint, target.TrustOnFirstUse, credential)
	if err != nil {
		return nil, classifySFTPConnectionFailure(err)
	}
	return &nativeSFTPReadClient{sshClient: client, maxEntries: boundedLimit(f.MaxEntries, defaultSFTPMaxFiles)}, nil
}

type nativeSSHReadClient struct {
	client    *ssh.Client
	maxOutput int
}

func (c *nativeSSHReadClient) Run(ctx context.Context, operation SSHOperation) (string, error) {
	if c == nil || c.client == nil {
		return "", errors.New("SSH client unavailable")
	}
	command, ok := FixedSSHCommand(operation)
	if !ok {
		return "", errors.New("SSH operation is not in the fixed read-only allowlist")
	}
	session, err := c.client.NewSession()
	if err != nil {
		return "", errors.New("SSH read-only session could not be created")
	}
	defer session.Close()
	output := &limitedBuffer{limit: c.maxOutput}
	session.Stdout = output
	session.Stderr = io.Discard
	if err := session.Start(command); err != nil {
		return "", errors.New("SSH read-only operation could not be started")
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case <-ctx.Done():
		_ = session.Close()
		return "", transportTimeout(ctx)
	case err := <-done:
		if output.exceeded {
			return "", errSSHOutputLimit
		}
		if err != nil {
			return "", errors.New("SSH read-only operation failed")
		}
		return output.String(), nil
	}
}

func (c *nativeSSHReadClient) Close() error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Close()
}

type nativeSFTPReadClient struct {
	client     *sftp.Client
	sshClient  *ssh.Client
	maxEntries int
	clientMu   sync.Mutex
	closed     bool
}

type sftpStatusFailure struct {
	code uint32
}

func (e *sftpStatusFailure) Error() string { return "SFTP server rejected the read-only request" }

type sftpStageFailure struct {
	stage string
	err   error
}

func (e *sftpStageFailure) Error() string { return "SFTP " + e.stage + " failed" }
func (e *sftpStageFailure) Unwrap() error { return e.err }

type safeSFTPFailure struct {
	code    string
	summary string
}

func (e *safeSFTPFailure) Error() string { return e.summary }

type sshStageFailure struct {
	stage string
	err   error
}

func (e *sshStageFailure) Error() string { return "SSH " + e.stage + " failed" }
func (e *sshStageFailure) Unwrap() error { return e.err }

func classifySFTPConnectionFailure(err error) *safeSFTPFailure {
	if errors.Is(err, errSSHCredentialUnavailable) {
		return &safeSFTPFailure{code: "sftp_credential_unavailable", summary: "The SFTP Credential Profile is unavailable or invalid"}
	}
	if errors.Is(err, errSSHFingerprintRequired) || strings.Contains(strings.ToLower(err.Error()), "persisted host-key fingerprint") {
		return &safeSFTPFailure{code: "sftp_host_key_pin_required", summary: "A pinned SSH host-key fingerprint is required for this SFTP Target"}
	}
	if errors.Is(err, errSSHFingerprintMismatch) {
		return &safeSFTPFailure{code: "sftp_host_key_mismatch", summary: "The SFTP server host key does not match the saved fingerprint"}
	}
	var stageErr *sshStageFailure
	if errors.As(err, &stageErr) {
		switch stageErr.stage {
		case "network":
			return &safeSFTPFailure{code: "sftp_network_unavailable", summary: "The SFTP server could not be reached over SSH"}
		case "handshake":
			if errors.Is(stageErr.err, errSSHFingerprintMismatch) {
				return &safeSFTPFailure{code: "sftp_host_key_mismatch", summary: "The SFTP server host key does not match the saved fingerprint"}
			}
			return &safeSFTPFailure{code: "sftp_ssh_handshake_failed", summary: "The SSH handshake or account authentication failed"}
		}
	}
	return &safeSFTPFailure{code: "sftp_connection_failed", summary: "The SFTP read-only connection could not be established"}
}

func classifySFTPListFailure(err error) *safeSFTPFailure {
	if errors.Is(err, errSFTPEntryLimit) {
		return &safeSFTPFailure{
			code:    "sftp_entry_limit",
			summary: "The inbound folder has more than " + strconv.Itoa(defaultSFTPMaxFiles) + " entries, exceeding the safe inspection limit",
		}
	}
	if errors.Is(err, errSFTPNameLimit) {
		return &safeSFTPFailure{code: "sftp_filename_limit", summary: "The SFTP server returned a filename longer than the supported safe limit"}
	}
	var statusErr *sftpStatusFailure
	if errors.As(err, &statusErr) {
		switch statusErr.code {
		case 2:
			return &safeSFTPFailure{code: "sftp_directory_missing", summary: "The configured inbound folder was not found on the SFTP server"}
		case 3:
			return &safeSFTPFailure{code: "sftp_permission_denied", summary: "The SFTP account cannot list the configured inbound folder"}
		case 4:
			return &safeSFTPFailure{code: "sftp_directory_access_failed", summary: "The SFTP server rejected access to the configured inbound folder"}
		case 8:
			return &safeSFTPFailure{code: "sftp_operation_unsupported", summary: "The SFTP server does not support the required read-only operation"}
		}
	}
	var stageErr *sftpStageFailure
	if errors.As(err, &stageErr) {
		switch stageErr.stage {
		case "channel":
			return &safeSFTPFailure{code: "sftp_channel_unavailable", summary: "An SFTP read-only channel could not be created"}
		case "subsystem":
			return &safeSFTPFailure{code: "sftp_subsystem_unavailable", summary: "The target does not provide the SFTP subsystem"}
		case "negotiation":
			return &safeSFTPFailure{code: "sftp_protocol_failed", summary: "The SFTP server could not negotiate the required protocol"}
		case "directory":
			return &safeSFTPFailure{code: "sftp_directory_access_failed", summary: "The SFTP server rejected access to the configured inbound folder"}
		case "listing":
			return &safeSFTPFailure{code: "sftp_listing_failed", summary: "The SFTP server returned an unreadable directory listing"}
		}
	}
	return &safeSFTPFailure{code: "sftp_list_failed", summary: "The read-only SFTP listing failed"}
}

func (c *nativeSFTPReadClient) List(ctx context.Context, folder string) ([]RemoteFile, error) {
	if c == nil || c.sshClient == nil {
		return nil, errors.New("SFTP client unavailable")
	}
	if err := validateRemotePath(folder); err != nil {
		return nil, err
	}
	result := make(chan sftpListResult, 1)
	go func() {
		entries, err := listSFTPDirectory(ctx, c.sshClient, folder, c.maxEntries)
		if err != nil {
			result <- sftpListResult{err: classifySFTPListFailure(err)}
			return
		}
		result <- sftpListResult{files: entries}
	}()
	select {
	case <-ctx.Done():
		_ = c.Close()
		return nil, transportTimeout(ctx)
	case response := <-result:
		return response.files, response.err
	}
}

func (c *nativeSFTPReadClient) Stat(ctx context.Context, remotePath string) (RemoteFile, error) {
	if err := validateRemotePath(remotePath); err != nil {
		return RemoteFile{}, err
	}
	fileClient, err := c.ensureSFTPClient(ctx)
	if err != nil {
		return RemoteFile{}, err
	}
	result := make(chan sftpStatResult, 1)
	go func() {
		info, err := fileClient.Stat(remotePath)
		if err != nil {
			result <- sftpStatResult{err: errors.New("SFTP file metadata could not be read")}
			return
		}
		result <- sftpStatResult{file: remoteFileFromInfo(remotePath, info)}
	}()
	select {
	case <-ctx.Done():
		_ = c.Close()
		return RemoteFile{}, transportTimeout(ctx)
	case response := <-result:
		return response.file, response.err
	}
}

func (c *nativeSFTPReadClient) ensureSFTPClient(ctx context.Context) (*sftp.Client, error) {
	if c == nil {
		return nil, errors.New("SFTP client unavailable")
	}
	c.clientMu.Lock()
	defer c.clientMu.Unlock()
	if c.closed || c.sshClient == nil {
		return nil, errors.New("SFTP client unavailable")
	}
	if c.client != nil {
		return c.client, nil
	}
	client, err := newSFTPClient(ctx, c.sshClient)
	if err != nil {
		return nil, err
	}
	c.client = client
	return client, nil
}

func (c *nativeSFTPReadClient) Close() error {
	if c == nil {
		return nil
	}
	c.clientMu.Lock()
	if c.closed {
		c.clientMu.Unlock()
		return nil
	}
	c.closed = true
	fileClient := c.client
	sshClient := c.sshClient
	c.clientMu.Unlock()
	var first error
	if fileClient != nil {
		first = fileClient.Close()
	}
	if sshClient != nil {
		if err := sshClient.Close(); first == nil {
			first = err
		}
	}
	return first
}

type sftpListResult struct {
	files []RemoteFile
	err   error
}

type sftpStatResult struct {
	file RemoteFile
	err  error
}

func closeReadOnlyClient(value any) {
	if closer, ok := value.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
}

func dialPinnedSSH(ctx context.Context, address, fingerprint string, trustOnFirstUse bool, credential Credential) (*ssh.Client, error) {
	if strings.TrimSpace(fingerprint) == "" {
		return nil, errSSHFingerprintRequired
	}
	if trustOnFirstUse {
		// TOFU is intentionally not accepted without a persisted pin. This
		// transport has no writable trust store and must fail closed.
		return nil, errors.New("SSH trust-on-first-use requires a persisted host-key fingerprint")
	}
	config, err := newPinnedSSHClientConfig(fingerprint, credential)
	if err != nil {
		return nil, err
	}
	endpoint, err := sshEndpoint(address)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{}
	connection, err := dialer.DialContext(ctx, "tcp", endpoint)
	if err != nil {
		return nil, &sshStageFailure{stage: "network", err: err}
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	sshConnection, channels, requests, err := ssh.NewClientConn(connection, endpoint, config)
	if err != nil {
		_ = connection.Close()
		return nil, &sshStageFailure{stage: "handshake", err: err}
	}
	_ = connection.SetDeadline(time.Time{})
	return ssh.NewClient(sshConnection, channels, requests), nil
}

func newSFTPClient(ctx context.Context, client *ssh.Client) (*sftp.Client, error) {
	result := make(chan sftpClientResult, 1)
	go func() {
		fileClient, err := sftp.NewClient(client)
		result <- sftpClientResult{client: fileClient, err: err}
	}()
	select {
	case <-ctx.Done():
		_ = client.Close()
		return nil, transportTimeout(ctx)
	case response := <-result:
		if response.err != nil || response.client == nil {
			return nil, errors.New("SFTP subsystem could not be opened")
		}
		return response.client, nil
	}
}

type sftpClientResult struct {
	client *sftp.Client
	err    error
}

func newPinnedSSHClientConfig(fingerprint string, credential Credential) (*ssh.ClientConfig, error) {
	if strings.TrimSpace(credential.Username) == "" {
		return nil, errSSHCredentialUnavailable
	}
	authMethods := make([]ssh.AuthMethod, 0, 2)
	if strings.TrimSpace(credential.PrivateKey) != "" {
		signer, err := ssh.ParsePrivateKey([]byte(credential.PrivateKey))
		if err != nil {
			return nil, errors.New("SSH private-key credential is invalid")
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	if credential.Password != "" {
		authMethods = append(authMethods, ssh.Password(credential.Password))
	}
	if len(authMethods) == 0 {
		return nil, errSSHCredentialUnavailable
	}
	pinned := strings.TrimSpace(fingerprint)
	return &ssh.ClientConfig{
		User:            credential.Username,
		Auth:            authMethods,
		HostKeyCallback: pinnedHostKeyCallback(pinned),
		Timeout:         boundedTimeout(0),
	}, nil
}

func pinnedHostKeyCallback(expected string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		actual := ssh.FingerprintSHA256(key)
		if subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) != 1 {
			return errSSHFingerprintMismatch
		}
		return nil
	}
}

func sshEndpoint(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" || strings.ContainsAny(address, "\r\n") {
		return "", errors.New("SSH address is invalid")
	}
	if host, port, err := net.SplitHostPort(address); err == nil {
		if host == "" || port == "" {
			return "", errors.New("SSH address is invalid")
		}
		portNumber, portErr := strconv.Atoi(port)
		if portErr != nil || portNumber < 1 || portNumber > 65535 {
			return "", errors.New("SSH address is invalid")
		}
		return net.JoinHostPort(host, port), nil
	}
	if strings.Contains(address, ":") && !strings.HasPrefix(address, "[") {
		// An unbracketed IPv6 literal without a port is valid input.
		if net.ParseIP(address) == nil {
			return "", errors.New("SSH address is invalid")
		}
		return net.JoinHostPort(address, defaultSSHPort), nil
	}
	return net.JoinHostPort(strings.Trim(address, "[]"), defaultSSHPort), nil
}

func validateRemotePath(remotePath string) error {
	remotePath = strings.TrimSpace(remotePath)
	clean := path.Clean(remotePath)
	if clean == "." || !strings.HasPrefix(clean, "/") || len(remotePath) > maxSFTPPathLength || strings.ContainsRune(remotePath, '\x00') {
		return errSFTPPathInvalid
	}
	for _, component := range strings.Split(remotePath, "/") {
		if component == ".." {
			return errSFTPPathInvalid
		}
	}
	return nil
}

func remoteFileFromInfo(remotePath string, info interface {
	Name() string
	Size() int64
	ModTime() time.Time
}) RemoteFile {
	return RemoteFile{Name: info.Name(), Path: remotePath, Size: info.Size(), ModTime: info.ModTime()}
}

func boundedLimit(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	if value > 16*1024*1024 {
		return 16 * 1024 * 1024
	}
	return value
}

func transportTimeout(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("read-only transport deadline exceeded")
	}
	return errors.New("read-only transport canceled")
}

type sftpEntryReader func() (RemoteFile, error)

// collectSFTPEntries retains at most maxEntries. It deliberately reads one
// additional entry to distinguish an exactly-full directory from an
// overflowing directory, but never appends that overflow entry.
func collectSFTPEntries(ctx context.Context, maxEntries int, next sftpEntryReader) ([]RemoteFile, error) {
	if maxEntries <= 0 {
		return nil, errSFTPEntryLimit
	}
	entries := make([]RemoteFile, 0, maxEntries)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry, err := next()
		if errors.Is(err, io.EOF) {
			return entries, nil
		}
		if err != nil {
			return nil, err
		}
		if len(entries) >= maxEntries {
			return nil, errSFTPEntryLimit
		}
		entries = append(entries, entry)
	}
}

// The bundled sftp version exposes ReadDirContext on Client but not the
// incremental File.Readdir API. This small SFTP v3 reader keeps response
// packets bounded and parses directory entries one at a time, so a remote
// directory cannot force an unbounded slice allocation before the entry cap
// is enforced. Stat continues to use the package client above.
type boundedSFTPDirectory struct {
	session     *ssh.Session
	stdin       io.WriteCloser
	stdout      io.Reader
	folder      string
	handleValue string

	mu             sync.Mutex
	nextID         uint32
	pending        []byte
	pendingEntries uint32
	closeOnce      sync.Once
	closeErr       error
	stopCancel     chan struct{}
}

func listSFTPDirectory(ctx context.Context, client *ssh.Client, folder string, maxEntries int) ([]RemoteFile, error) {
	directory, err := openBoundedSFTPDirectory(ctx, client, folder)
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	entries, err := collectSFTPEntries(ctx, maxEntries, directory.next)
	if err != nil && !errors.Is(err, errSFTPEntryLimit) {
		return nil, &sftpStageFailure{stage: "listing", err: err}
	}
	return entries, err
}

func openBoundedSFTPDirectory(ctx context.Context, client *ssh.Client, folder string) (*boundedSFTPDirectory, error) {
	if client == nil {
		return nil, errors.New("SFTP SSH client unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	session, err := client.NewSession()
	if err != nil {
		return nil, &sftpStageFailure{stage: "channel", err: err}
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		return nil, &sftpStageFailure{stage: "channel", err: err}
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		_ = session.Close()
		return nil, &sftpStageFailure{stage: "channel", err: err}
	}
	session.Stderr = io.Discard
	if err := session.RequestSubsystem("sftp"); err != nil {
		_ = session.Close()
		return nil, &sftpStageFailure{stage: "subsystem", err: err}
	}
	directory := &boundedSFTPDirectory{
		session:    session,
		stdin:      stdin,
		stdout:     stdout,
		folder:     folder,
		nextID:     1,
		stopCancel: make(chan struct{}),
	}
	go directory.closeOnContext(ctx)
	if err := directory.initialize(); err != nil {
		directory.Close()
		return nil, &sftpStageFailure{stage: "negotiation", err: err}
	}
	if err := directory.open(folder); err != nil {
		directory.Close()
		return nil, &sftpStageFailure{stage: "directory", err: err}
	}
	return directory, nil
}

func (d *boundedSFTPDirectory) closeOnContext(ctx context.Context) {
	select {
	case <-ctx.Done():
		d.Close()
	case <-d.stopCancel:
	}
}

func (d *boundedSFTPDirectory) initialize() error {
	if err := writeSFTPPacket(d.stdin, []byte{1, 0, 0, 0, 3}); err != nil {
		return err
	}
	typ, body, err := readSFTPPacket(d.stdout)
	if err != nil {
		return err
	}
	if typ != 2 || len(body) < 4 {
		return errors.New("SFTP version negotiation failed")
	}
	return nil
}

func (d *boundedSFTPDirectory) open(folder string) error {
	id := d.nextRequestID()
	payload := appendSFTPString(appendSFTPUint32([]byte{11}, id), folder)
	if err := writeSFTPPacket(d.stdin, payload); err != nil {
		return err
	}
	typ, body, err := readSFTPPacket(d.stdout)
	if err != nil {
		return err
	}
	if typ == 101 {
		return sftpStatusError(body, id)
	}
	if typ != 102 {
		return errors.New("SFTP directory could not be opened")
	}
	responseID, body, err := takeSFTPUint32(body)
	if err != nil || responseID != id {
		return errors.New("SFTP directory response was invalid")
	}
	directoryHandle, _, err := takeSFTPString(body)
	if err == nil {
		d.handleValue = directoryHandle
	}
	return err
}

func (d *boundedSFTPDirectory) next() (RemoteFile, error) {
	for {
		if d.pendingEntries == 0 {
			if err := d.readDirectoryPacket(); err != nil {
				return RemoteFile{}, err
			}
		}
		filename, rest, err := takeSFTPString(d.pending)
		if err != nil {
			return RemoteFile{}, errors.New("SFTP directory entry was invalid")
		}
		_, rest, err = takeSFTPString(rest)
		if err != nil {
			return RemoteFile{}, errors.New("SFTP directory entry was invalid")
		}
		size, modTime, rest, err := takeSFTPAttributes(rest)
		if err != nil {
			return RemoteFile{}, errors.New("SFTP directory entry metadata was invalid")
		}
		d.pending = rest
		d.pendingEntries--
		if filename == "." || filename == ".." {
			continue
		}
		if len(filename) > maxSFTPEntryNameBytes {
			return RemoteFile{}, errSFTPNameLimit
		}
		return RemoteFile{
			Name:    filename,
			Path:    path.Join(d.folder, filename),
			Size:    size,
			ModTime: modTime,
		}, nil
	}
}

func (d *boundedSFTPDirectory) readDirectoryPacket() error {
	id := d.nextRequestID()
	payload := appendSFTPString(appendSFTPUint32([]byte{12}, id), d.handle())
	if err := writeSFTPPacket(d.stdin, payload); err != nil {
		return err
	}
	typ, body, err := readSFTPPacket(d.stdout)
	if err != nil {
		return err
	}
	if typ == 101 {
		return sftpStatusError(body, id)
	}
	if typ != 104 {
		return errors.New("SFTP directory response was invalid")
	}
	responseID, body, err := takeSFTPUint32(body)
	if err != nil || responseID != id {
		return errors.New("SFTP directory response was invalid")
	}
	count, body, err := takeSFTPUint32(body)
	if err != nil {
		return errors.New("SFTP directory response was invalid")
	}
	d.pending = body
	d.pendingEntries = count
	if count == 0 {
		return errors.New("SFTP directory response was empty")
	}
	return nil
}

func (d *boundedSFTPDirectory) handle() string {
	return d.handleValue
}

func (d *boundedSFTPDirectory) nextRequestID() uint32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	id := d.nextID
	d.nextID++
	return id
}

func (d *boundedSFTPDirectory) Close() error {
	d.closeOnce.Do(func() {
		close(d.stopCancel)
		d.closeErr = d.session.Close()
	})
	return d.closeErr
}

func writeSFTPPacket(writer io.Writer, payload []byte) error {
	if len(payload) == 0 || len(payload) > maxSFTPPacketSize {
		return errors.New("SFTP packet is too large")
	}
	packet := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(packet[:4], uint32(len(payload)))
	copy(packet[4:], payload)
	_, err := writer.Write(packet)
	return err
}

func readSFTPPacket(reader io.Reader) (byte, []byte, error) {
	var lengthBytes [4]byte
	if _, err := io.ReadFull(reader, lengthBytes[:]); err != nil {
		return 0, nil, err
	}
	length := binary.BigEndian.Uint32(lengthBytes[:])
	if length == 0 || length > maxSFTPPacketSize {
		return 0, nil, errors.New("SFTP packet is too large")
	}
	packet := make([]byte, length)
	if _, err := io.ReadFull(reader, packet); err != nil {
		return 0, nil, err
	}
	return packet[0], packet[1:], nil
}

func appendSFTPUint32(dst []byte, value uint32) []byte {
	var encoded [4]byte
	binary.BigEndian.PutUint32(encoded[:], value)
	return append(dst, encoded[:]...)
}

func appendSFTPUint64(dst []byte, value uint64) []byte {
	var encoded [8]byte
	binary.BigEndian.PutUint64(encoded[:], value)
	return append(dst, encoded[:]...)
}

func appendSFTPString(dst []byte, value string) []byte {
	dst = appendSFTPUint32(dst, uint32(len(value)))
	return append(dst, value...)
}

func takeSFTPUint32(data []byte) (uint32, []byte, error) {
	if len(data) < 4 {
		return 0, nil, errors.New("SFTP packet field is truncated")
	}
	return binary.BigEndian.Uint32(data[:4]), data[4:], nil
}

func takeSFTPString(data []byte) (string, []byte, error) {
	length, data, err := takeSFTPUint32(data)
	if err != nil || uint64(length) > uint64(len(data)) {
		return "", nil, errors.New("SFTP packet string is truncated")
	}
	return string(data[:length]), data[length:], nil
}

func takeSFTPAttributes(data []byte) (int64, time.Time, []byte, error) {
	flags, data, err := takeSFTPUint32(data)
	if err != nil {
		return 0, time.Time{}, nil, err
	}
	var size int64
	if flags&0x1 != 0 {
		value, rest, err := takeSFTPUint64(data)
		if err != nil {
			return 0, time.Time{}, nil, err
		}
		size, data = int64(value), rest
	}
	if flags&0x2 != 0 {
		if len(data) < 8 {
			return 0, time.Time{}, nil, errors.New("SFTP uid/gid attributes are truncated")
		}
		data = data[8:]
	}
	if flags&0x4 != 0 {
		if len(data) < 4 {
			return 0, time.Time{}, nil, errors.New("SFTP permission attributes are truncated")
		}
		data = data[4:]
	}
	var modTime time.Time
	if flags&0x8 != 0 {
		atime, rest, err := takeSFTPUint32(data)
		if err != nil {
			return 0, time.Time{}, nil, err
		}
		mtime, rest, err := takeSFTPUint32(rest)
		if err != nil {
			return 0, time.Time{}, nil, err
		}
		_ = atime
		modTime, data = time.Unix(int64(mtime), 0), rest
	}
	if flags&0x80000000 != 0 {
		count, rest, err := takeSFTPUint32(data)
		if err != nil {
			return 0, time.Time{}, nil, err
		}
		data = rest
		for i := uint32(0); i < count; i++ {
			_, data, err = takeSFTPString(data)
			if err != nil {
				return 0, time.Time{}, nil, err
			}
			_, data, err = takeSFTPString(data)
			if err != nil {
				return 0, time.Time{}, nil, err
			}
		}
	}
	return size, modTime, data, nil
}

func takeSFTPUint64(data []byte) (uint64, []byte, error) {
	if len(data) < 8 {
		return 0, nil, errors.New("SFTP packet field is truncated")
	}
	return binary.BigEndian.Uint64(data[:8]), data[8:], nil
}

func sftpStatusError(data []byte, expectedID uint32) error {
	id, data, err := takeSFTPUint32(data)
	if err != nil || id != expectedID {
		return errors.New("SFTP status response was invalid")
	}
	code, _, err := takeSFTPUint32(data)
	if err != nil {
		return errors.New("SFTP status response was invalid")
	}
	if code == 1 {
		return io.EOF
	}
	return &sftpStatusFailure{code: code}
}

type limitedBuffer struct {
	bytes.Buffer
	limit    int
	exceeded bool
}

func (b *limitedBuffer) Write(value []byte) (int, error) {
	remaining := b.limit - b.Len()
	if remaining <= 0 {
		b.exceeded = true
		return len(value), nil
	}
	if len(value) > remaining {
		_, _ = b.Buffer.Write(value[:remaining])
		b.exceeded = true
		return len(value), nil
	}
	return b.Buffer.Write(value)
}
