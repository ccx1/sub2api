package bepusdt

import (
	"fmt"
	"strings"
	"sync"

	"github.com/v03413/bepusdt/app/model"
)

type SecretEncryptor interface {
	Encrypt(string) (string, error)
	Decrypt(string) (string, error)
}

var secretStore struct {
	sync.RWMutex
	encryptor SecretEncryptor
}

func SetSecretEncryptor(encryptor SecretEncryptor) {
	secretStore.Lock()
	secretStore.encryptor = encryptor
	secretStore.Unlock()
	if encryptor != nil {
		model.SetConfigDecryptor(encryptor.Decrypt)
	} else {
		model.SetConfigDecryptor(nil)
	}
}

func protectSetting(key, value string) (string, error) {
	if !isSecretSetting(key) || value == "" {
		return value, nil
	}
	secretStore.RLock()
	encryptor := secretStore.encryptor
	secretStore.RUnlock()
	if encryptor == nil {
		return "", fmt.Errorf("collection encryption is not configured; set a persistent TOTP_ENCRYPTION_KEY")
	}
	cipher, err := encryptor.Encrypt(value)
	if err != nil {
		return "", fmt.Errorf("encrypt collection secret: %w", err)
	}
	return "bep-secret-v1:" + cipher, nil
}

func requireEncryption() error {
	secretStore.RLock()
	defer secretStore.RUnlock()
	if secretStore.encryptor == nil {
		return fmt.Errorf("collection encryption is not configured; set a persistent TOTP_ENCRYPTION_KEY")
	}
	return nil
}

func isSecretSetting(key string) bool {
	return key == string(model.RpcEndpointTronGridApiKey) || key == string(model.RateSyncCoingeckoApiKey) || key == string(model.ApiAuthToken)
}

func PublicSettings() (map[string]string, map[string]bool, error) {
	values, err := Settings()
	if err != nil {
		return nil, nil, err
	}
	configured := make(map[string]bool)
	for key, value := range values {
		if isSecretSetting(key) {
			configured[key] = strings.TrimSpace(value) != ""
			delete(values, key)
		}
	}
	return values, configured, nil
}
