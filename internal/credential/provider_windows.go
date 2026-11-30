//go:build windows

package credential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
	errorNotFound           = syscall.Errno(1168)
)

var (
	advapi32   = syscall.NewLazyDLL("Advapi32.dll")
	credWrite  = advapi32.NewProc("CredWriteW")
	credRead   = advapi32.NewProc("CredReadW")
	credDelete = advapi32.NewProc("CredDeleteW")
	credFree   = advapi32.NewProc("CredFree")
)

// nativeCredential mirrors the Windows CREDENTIAL structure on 32- and
// 64-bit Windows. The generic blob is encrypted and scoped by Windows to the
// current user's credential vault.
type nativeCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type windowsProvider struct{}

func NewDefaultProvider() Provider { return windowsProvider{} }

func (windowsProvider) Put(_ context.Context, reference string, material Material) error {
	if reference == "" {
		return errors.New("credential reference is required")
	}
	payload, err := json.Marshal(material)
	if err != nil {
		return fmt.Errorf("marshal credential material: %w", err)
	}
	target, err := syscall.UTF16PtrFromString("InfraHealthPublic/" + reference)
	if err != nil {
		return err
	}
	username, err := syscall.UTF16PtrFromString(material.Username)
	if err != nil {
		return err
	}
	credential := nativeCredential{
		Type:               credTypeGeneric,
		TargetName:         target,
		CredentialBlobSize: uint32(len(payload)),
		CredentialBlob:     (*byte)(unsafe.Pointer(&payload[0])),
		Persist:            credPersistLocalMachine,
		UserName:           username,
	}
	ret, _, callErr := credWrite.Call(uintptr(unsafe.Pointer(&credential)), 0)
	if ret == 0 {
		return fmt.Errorf("write Windows Credential Manager entry: %w", callErr)
	}
	return nil
}

func (windowsProvider) Get(_ context.Context, reference string) (Material, error) {
	target, err := syscall.UTF16PtrFromString("InfraHealthPublic/" + reference)
	if err != nil {
		return Material{}, err
	}
	var raw *nativeCredential
	ret, _, callErr := credRead.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&raw)))
	if ret == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == errorNotFound {
			return Material{}, ErrNotFound
		}
		return Material{}, fmt.Errorf("read Windows Credential Manager entry: %w", callErr)
	}
	defer credFree.Call(uintptr(unsafe.Pointer(raw)))
	if raw == nil || raw.CredentialBlob == nil || raw.CredentialBlobSize == 0 {
		return Material{}, ErrNotFound
	}
	data := unsafe.Slice(raw.CredentialBlob, raw.CredentialBlobSize)
	var material Material
	if err := json.Unmarshal(data, &material); err != nil {
		return Material{}, fmt.Errorf("decode Windows credential: %w", err)
	}
	return material, nil
}

func (windowsProvider) Delete(_ context.Context, reference string) error {
	target, err := syscall.UTF16PtrFromString("InfraHealthPublic/" + reference)
	if err != nil {
		return err
	}
	ret, _, callErr := credDelete.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0)
	if ret == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == errorNotFound {
			return ErrNotFound
		}
		return fmt.Errorf("delete Windows Credential Manager entry: %w", callErr)
	}
	return nil
}
