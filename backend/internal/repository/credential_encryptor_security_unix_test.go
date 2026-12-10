//go:build !windows && unit

package repository

func credentialSymlinkPrivilegeUnavailable(error) bool { return false }
