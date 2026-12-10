//go:build !windows

package repository

import (
	"errors"
	"os"
)

func createPrivateCredentialKey(dir string) (*os.File, error) {
	return os.CreateTemp(dir, ".credential-key-*")
}

func checkPrivateCredentialKey(_ *os.File, info os.FileInfo) error {
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("credential key must be private")
	}
	return nil
}

func publishPrivateCredentialKey(temp, target string) error {
	if err := os.Link(temp, target); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}

func syncCredentialKeyDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
