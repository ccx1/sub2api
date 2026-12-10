package service

import (
	"log/slog"
	"os"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/bepusdt"
	"github.com/Wei-Shaw/sub2api/internal/config"
)

func configureBEpusdtRuntime(cfg *config.Config, encryptor SecretEncryptor) {
	bepusdt.SetDataDir(bepusdtDataRoot())
	if cfg == nil || !cfg.Totp.EncryptionKeyConfigured {
		bepusdt.SetSecretEncryptor(nil)
		return
	}
	bepusdt.SetSecretEncryptor(encryptor)
	if err := bepusdt.Resume(); err != nil {
		slog.Warn("built_in_collection_resume_failed", "error", err)
	}
}

// Keep collection state beside setup config and the mounted Docker data volume.
func bepusdtDataRoot() string {
	if dir := strings.TrimSpace(os.Getenv("DATA_DIR")); dir != "" {
		return dir
	}
	if info, err := os.Stat("/app/data"); err == nil && info.IsDir() {
		if probe, err := os.CreateTemp("/app/data", ".bepusdt-write-*"); err == nil {
			_ = probe.Close()
			_ = os.Remove(probe.Name())
			return "/app/data"
		}
	}
	return "."
}
