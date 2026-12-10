//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBEpusdtDataRootPreservesConfiguredVolume(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	require.Equal(t, dir, bepusdtDataRoot())
}
