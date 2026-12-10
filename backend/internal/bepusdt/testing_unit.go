//go:build unit

package bepusdt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	belog "github.com/v03413/bepusdt/app/log"
	"github.com/v03413/bepusdt/app/model"
	"io"
)

// InitializeForTest starts the real collection database without network workers.
// Tests use it to confirm amount allocation, configuration and order lifecycle.
func InitializeForTest(dir string) (func(), error) {
	key := sha256.Sum256([]byte(dir))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	SetSecretEncryptor(testSecretCipher{gcm})
	runtime.Lock()
	defer runtime.Unlock()
	runtime.stopped = false
	runtime.testing = true
	probeOnCreate.Store(false)
	invalidateNodeChecks()
	if err := initialize(dir, false); err != nil {
		return nil, err
	}
	return func() {
		runtime.Lock()
		defer runtime.Unlock()
		model.Close()
		belog.Close()
		_ = runtime.lock.Unlock()
		runtime.lock, runtime.cancel, runtime.ready, runtime.stopped = nil, nil, false, false
		runtime.testing = false
	}, nil
}

type testSecretCipher struct{ cipher.AEAD }

func (e testSecretCipher) Encrypt(value string) (string, error) {
	nonce := make([]byte, e.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(e.Seal(nonce, nonce, []byte(value), nil)), nil
}
func (e testSecretCipher) Decrypt(value string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(raw) < e.NonceSize() {
		return "", fmt.Errorf("invalid ciphertext")
	}
	plain, err := e.Open(nil, raw[:e.NonceSize()], raw[e.NonceSize():], nil)
	return string(plain), err
}
