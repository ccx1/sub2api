package service

import "github.com/Wei-Shaw/sub2api/internal/config"

func ProvideVM2APIService(repo VM2APIRepository, encryptor SecretEncryptor, cfg *config.Config) *VM2APIService {
	s := NewVM2APIService(repo, encryptor)
	// 与插件和对象存储一致，必须有持久密钥才能保存跨重启的托管凭证。
	s.encryptionConfigured = cfg != nil && cfg.Totp.EncryptionKeyConfigured
	s.Start()
	return s
}
