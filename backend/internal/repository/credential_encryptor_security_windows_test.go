//go:build windows && unit

package repository

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func credentialSymlinkPrivilegeUnavailable(err error) bool {
	return errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD)
}

func TestCredentialEncryptionRejectsWindowsKeyReadableByEveryone(t *testing.T) {
	e := testCredentialEncryptor(t)
	_, err := e.InitializeEncryption()
	require.NoError(t, err)
	before, err := os.ReadFile(e.keyPath)
	require.NoError(t, err)
	sd, err := windows.GetNamedSecurityInfo(e.keyPath, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	require.NoError(t, err)
	owner, _, err := sd.Owner()
	require.NoError(t, err)
	// Inspect the real descriptor independently of the application's check.
	require.Contains(t, sd.String(), "D:P(A;;FA;;;")
	require.NotContains(t, sd.String(), ";;;WD)")
	wide, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + owner.String() + ")(A;;FR;;;WD)")
	require.NoError(t, err)
	acl, _, err := wide.DACL()
	require.NoError(t, err)
	require.NoError(t, windows.SetNamedSecurityInfo(e.keyPath, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil))
	_, err = e.InitializeEncryption()
	require.Error(t, err)
	after, err := os.ReadFile(e.keyPath)
	require.NoError(t, err)
	require.Equal(t, before, after)
}
