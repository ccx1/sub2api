package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/setting"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var uidRateLocks [35]sync.Mutex

func uidRateSettingKey(currency string) string { return "UID_PAYMENT_RATE_" + currency }
func chainRateSettingKey(crypto, currency string) string {
	return "CHAIN_PAYMENT_RATE_" + crypto + "_" + currency
}

func rateSettingKey(crypto, currency string) string {
	if crypto == "" {
		return uidRateSettingKey(currency)
	}
	return chainRateSettingKey(crypto, currency)
}

func decodeUIDRate(raw, crypto, currency string) (uidRateRecord, error) {
	if raw == "" {
		record := defaultUIDRateRecord(currency)
		record.Policy.Crypto = crypto
		return record, nil
	}
	var record uidRateRecord
	if json.Unmarshal([]byte(raw), &record) != nil || record.Policy.Currency != currency || record.Policy.Crypto != crypto {
		return record, infraerrors.ServiceUnavailable("UID_RATE_STORAGE_INVALID", "UID exchange rate configuration is invalid")
	}
	policy, err := normalizeUIDRatePolicy(record.Policy)
	if err != nil {
		return record, infraerrors.ServiceUnavailable("UID_RATE_STORAGE_INVALID", "UID exchange rate configuration is invalid")
	}
	record.Policy = policy
	return record, nil
}

func readRateEnt(ctx context.Context, client *dbent.Client, crypto, currency string) (uidRateRecord, bool, error) {
	row, err := client.Setting.Query().Where(setting.KeyEQ(rateSettingKey(crypto, currency))).Only(ctx)
	if dbent.IsNotFound(err) {
		record := defaultUIDRateRecord(currency)
		record.Policy.Crypto = crypto
		return record, false, nil
	}
	if err != nil {
		return uidRateRecord{}, false, err
	}
	record, err := decodeUIDRate(row.Value, crypto, currency)
	return record, row.Value != "", err
}

func (s *PaymentConfigService) readRate(ctx context.Context, crypto, currency string) (uidRateRecord, bool, error) {
	if err := ctx.Err(); err != nil {
		return uidRateRecord{}, false, err
	}
	if s == nil {
		return uidRateRecord{}, false, infraerrors.ServiceUnavailable("UID_RATE_UNAVAILABLE", "payment configuration is unavailable")
	}
	if s.entClient != nil {
		return readRateEnt(ctx, s.entClient, crypto, currency)
	}
	if s.settingRepo == nil {
		return uidRateRecord{}, false, infraerrors.ServiceUnavailable("UID_RATE_UNAVAILABLE", "payment configuration is unavailable")
	}
	raw, err := s.settingRepo.GetValue(ctx, rateSettingKey(crypto, currency))
	if errors.Is(err, ErrSettingNotFound) {
		record := defaultUIDRateRecord(currency)
		record.Policy.Crypto = crypto
		return record, false, nil
	}
	if err != nil {
		return uidRateRecord{}, false, err
	}
	record, err := decodeUIDRate(raw, crypto, currency)
	return record, raw != "", err
}

func (s *PaymentConfigService) readUIDRate(ctx context.Context, currency string) (uidRateRecord, error) {
	record, _, err := s.readRate(ctx, "", currency)
	return record, err
}

// 保存和同步发布只在短事务内持锁，外部HTTP请求不占用数据库锁。
func (s *PaymentConfigService) changeUIDRate(ctx context.Context, currency string, change func(uidRateRecord) (uidRateRecord, error)) error {
	return s.changeRate(ctx, "", currency, change)
}

func (s *PaymentConfigService) changeRate(ctx context.Context, crypto, currency string, change func(uidRateRecord) (uidRateRecord, error)) error {
	if s == nil || (s.entClient == nil && s.settingRepo == nil) {
		return infraerrors.ServiceUnavailable("UID_RATE_UNAVAILABLE", "payment configuration is unavailable")
	}
	if s.entClient != nil {
		return s.changeRateInTx(ctx, crypto, currency, change)
	}
	index := rateLockIndex(crypto, currency)
	uidRateLocks[index].Lock()
	defer uidRateLocks[index].Unlock()
	current, _, err := s.readRate(ctx, crypto, currency)
	if err != nil {
		return err
	}
	next, err := change(current)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return s.settingRepo.Set(ctx, rateSettingKey(crypto, currency), string(raw))
}

func rateLockIndex(crypto, currency string) int {
	currencyIndex, cryptoIndex := 0, 0
	for i, allowed := range uidRateCurrencies {
		if allowed == currency {
			currencyIndex = i
			break
		}
	}
	for i, allowed := range chainRateCryptos {
		if allowed == crypto {
			cryptoIndex = i + 1
			break
		}
	}
	return cryptoIndex*len(uidRateCurrencies) + currencyIndex
}

func (s *PaymentConfigService) changeRateInTx(ctx context.Context, crypto, currency string, change func(uidRateRecord) (uidRateRecord, error)) error {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	key := rateSettingKey(crypto, currency)
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('payment-rate:' || $1,0))`, key); err != nil {
		return err
	}
	current, _, err := readRateEnt(ctx, tx.Client(), crypto, currency)
	if err != nil {
		return err
	}
	next, err := change(current)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = tx.Setting.Create().SetKey(key).SetValue(string(raw)).SetUpdatedAt(time.Now()).
		OnConflictColumns(setting.FieldKey).UpdateNewValues().Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}
