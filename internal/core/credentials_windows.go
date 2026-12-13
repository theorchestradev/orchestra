//go:build windows

package core

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Keys live in the Windows Credential Manager, which encrypts them with the user's
// login (DPAPI). Nothing is ever written to the state file or another plaintext location.

var (
	advapi32      = windows.NewLazySystemDLL("advapi32.dll")
	procCredRead  = advapi32.NewProc("CredReadW")
	procCredWrite = advapi32.NewProc("CredWriteW")
	procCredDel   = advapi32.NewProc("CredDeleteW")
	procCredFree  = advapi32.NewProc("CredFree")
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
)

// credential mirrors CREDENTIALW.
type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

var errCredentialAccess = errors.New("Could not access the key in Windows Credential Manager. Try again.")

func credentialTarget(service, account string) (*uint16, error) {
	return windows.UTF16PtrFromString("Orchestra/" + service + "/" + account)
}

func readCredential(service, account string) (string, error) {
	target, err := credentialTarget(service, account)
	if err != nil {
		return "", err
	}
	var cred *credential
	r, _, err := procCredRead.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&cred)))
	if r == 0 {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return "", nil
		}
		return "", errCredentialAccess
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(cred)))
	return string(unsafe.Slice(cred.CredentialBlob, cred.CredentialBlobSize)), nil
}

func writeCredential(service, account, secret string) error {
	if secret == "" {
		return deleteCredential(service, account)
	}
	target, err := credentialTarget(service, account)
	if err != nil {
		return err
	}
	user, err := windows.UTF16PtrFromString(account)
	if err != nil {
		return err
	}
	blob := []byte(secret)
	cred := credential{
		Type:               credTypeGeneric,
		TargetName:         target,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     &blob[0],
		Persist:            credPersistLocalMachine,
		UserName:           user,
	}
	if r, _, _ := procCredWrite.Call(uintptr(unsafe.Pointer(&cred)), 0); r == 0 {
		return errCredentialAccess
	}
	return nil
}

func deleteCredential(service, account string) error {
	target, err := credentialTarget(service, account)
	if err != nil {
		return err
	}
	r, _, err := procCredDel.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0)
	if r == 0 && !errors.Is(err, windows.ERROR_NOT_FOUND) {
		return errCredentialAccess
	}
	return nil
}

func LinearKey(service string) (string, error) { return readCredential(service, "linear-api-key") }
func SaveLinearKey(service, key string) error {
	return writeCredential(service, "linear-api-key", key)
}
func RemoveLinearKey(service string) error { return deleteCredential(service, "linear-api-key") }
func jiraCredential(service string) (string, error) {
	return readCredential(service, "jira-connection")
}
func saveJiraCredential(service, value string) error {
	return writeCredential(service, "jira-connection", value)
}
func removeJiraCredential(service string) error { return deleteCredential(service, "jira-connection") }
func OpenRouterKey(service string) (string, error) {
	return readCredential(service, "management-key")
}
func SaveOpenRouterKey(service, key string) error {
	return writeCredential(service, "management-key", key)
}
func RemoveOpenRouterKey(service string) error { return deleteCredential(service, "management-key") }
