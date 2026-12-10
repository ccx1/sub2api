package repository

import (
	"context"
	"encoding/json"
	"maps"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// 资料、私有代理与重授权凭证同成同败；不覆盖并行变化的共享开关和保护状态。
func (r *sharedPoolRepository) UpdateSharedAccount(ctx context.Context, ownerID, id int64, in service.SharedPoolAccountUpdate) error {
	dailyCooldown, err := sharedDailyCooldownJSON(in.DailyCooldown)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockSharedAccount(ctx, tx, ownerID, id); err != nil {
		return err
	}
	if in.UpstreamCostGuard != nil {
		var revision time.Time
		if err = tx.QueryRowContext(ctx, "SELECT updated_at FROM accounts WHERE id=$1", id).Scan(&revision); err != nil {
			return err
		}
		if in.UpstreamCostGuardRevision == nil || !revision.Equal(*in.UpstreamCostGuardRevision) {
			return infraerrors.Conflict("COST_GUARD_STALE", "account changed; reload before saving the cost guard")
		}
	}
	if in.Credentials != nil {
		if err = ValidateExclusiveIdentityUpdate(ctx, tx, id, in.Credentials); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE shared_pool_accounts SET credential_fingerprint=$2,updated_at=NOW() WHERE account_id=$1`, id, in.Fingerprint)
		if isSharedPoolUniqueConflict(err) {
			return serviceSharedConflict()
		}
		if err != nil {
			return err
		}
	}
	var credentials any
	if in.ProxyChanged {
		state, err := readExclusiveAccountState(ctx, tx, id)
		if err != nil {
			return err
		}
		if state != nil && state.Active && !state.WithProxy && in.ProxyID == nil {
			vmExecution, err := sharedVM2APIUpdateExecution(ctx, tx, id, in.ExecutionExtra)
			if err != nil {
				return err
			}
			if !vmExecution {
				return exclusiveError("EXCLUSIVE_PROXY_NOT_PURCHASED", "独享权益不含平台代理，请保留自有代理")
			}
			in.ExecutionExtra = maps.Clone(in.ExecutionExtra)
			if in.ExecutionExtra == nil {
				in.ExecutionExtra = map[string]any{}
			}
			in.ExecutionExtra[service.ProxyModeExtraKey] = "direct"
		}
	}
	if in.Credentials != nil {
		raw, e := json.Marshal(in.Credentials)
		if e != nil {
			return e
		}
		credentials = string(raw)
	}
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET name=$2,concurrency=$3,
		credentials=CASE WHEN $4::jsonb IS NULL THEN credentials ELSE
			(CASE WHEN $4::jsonb ? 'account_scheduling_threshold' THEN $4::jsonb
			ELSE CASE WHEN credentials ? 'account_scheduling_threshold'
				THEN jsonb_build_object('account_scheduling_threshold',credentials->'account_scheduling_threshold')
				ELSE '{}'::jsonb END || $4::jsonb END)||jsonb_build_object('_token_version',
			GREATEST(COALESCE((credentials->>'_token_version')::bigint,0)+1,(EXTRACT(EPOCH FROM clock_timestamp())*1000)::bigint)) END,
		proxy_id=CASE WHEN $5 THEN $6::bigint ELSE proxy_id END,
		extra=CASE WHEN NOT $5 THEN COALESCE(extra,'{}'::jsonb)
			WHEN $6::bigint IS NULL THEN COALESCE(extra,'{}'::jsonb)||'{"proxy_mode":"random","random_proxy_empty_pool_policy":"reject"}'::jsonb
			ELSE COALESCE(extra,'{}'::jsonb)-'proxy_mode'-'random_proxy_empty_pool_policy' END,
		updated_at=NOW() WHERE id=$1`, id, in.Name, in.Concurrency, credentials, in.ProxyChanged, in.ProxyID)
	if err != nil {
		return err
	}
	// 代理资料更新可能写入本地随机策略，执行方式最后合入以保留 VM 的 direct 内部传输。
	if in.ExecutionExtra != nil {
		raw, e := json.Marshal(in.ExecutionExtra)
		if e != nil {
			return e
		}
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||$2::jsonb,updated_at=NOW() WHERE id=$1`, id, string(raw)); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=jsonb_set(extra,'{anti_degrade,max_concurrency}',to_jsonb($2::integer),true)
		WHERE id=$1 AND (extra->'anti_degradation'='true'::jsonb OR extra#>'{anti_degrade,enabled}'='true'::jsonb)
		AND jsonb_typeof(extra->'anti_degrade')='object'`, id, in.Concurrency)
	if err != nil {
		return err
	}
	if dailyCooldown != nil {
		_, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::jsonb)
			WHERE id=$1`, id, service.DailyCooldownExtraKey, string(dailyCooldown))
		if err != nil {
			return err
		}
	}
	if in.ExcelBPSChanged {
		bpsExtra := in.ExcelBPSExtra
		if bpsExtra == nil {
			bpsExtra = map[string]any{}
		}
		raw, e := json.Marshal(bpsExtra)
		if e != nil {
			return e
		}
		// 整族替换，避免关闭或改范围后残留旧模型列表与子选项。
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=(COALESCE(extra,'{}'::jsonb)-$2::text[])||$3::jsonb WHERE id=$1`,
			id, pq.Array(service.ExcelBPSExtraKeys()), string(raw)); err != nil {
			return err
		}
	}
	if in.Credentials != nil {
		// 原凭证的隐私/额度快照不能用于新授权。错误状态由明确的连接测试恢复。
		_, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=extra-'privacy_mode'-'codex_usage_updated_at'-'codex_5h_used_percent'-'codex_7d_used_percent' WHERE id=$1`, id)
		if err != nil {
			return err
		}
	}
	if in.PrismBrowserChanged {
		raw, e := json.Marshal(in.PrismBrowserExtra)
		if e != nil {
			return e
		}
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=(COALESCE(extra,'{}'::jsonb)-$2::text[])||$3::jsonb WHERE id=$1`,
			id, pq.Array(service.PrismBrowserExtraKeys()), string(raw)); err != nil {
			return err
		}
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, nil); err != nil {
		return err
	}
	if in.OpenAIRequestTimezone != nil {
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::text) WHERE id=$1`, id, "openai_request_timezone", *in.OpenAIRequestTimezone); err != nil {
			return err
		}
	}
	if in.OpenAIRPMLimit != nil {
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::int) WHERE id=$1`, id, "base_rpm", *in.OpenAIRPMLimit); err != nil {
			return err
		}
	}
	if in.OpenAIImageSizeTiers != nil {
		raw, e := json.Marshal(*in.OpenAIImageSizeTiers)
		if e != nil {
			return e
		}
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::jsonb) WHERE id=$1`, id, service.AccountExtraOpenAIImageSizeTiers, string(raw)); err != nil {
			return err
		}
	}
	if in.ImageInputModels != nil {
		raw, e := json.Marshal(*in.ImageInputModels)
		if e != nil {
			return e
		}
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::jsonb) WHERE id=$1`, id, service.ImageInputModelsExtraKey, string(raw)); err != nil {
			return err
		}
	}
	if in.UpstreamCostGuard != nil {
		if err := service.ValidateUpstreamCostGuardConfig(*in.UpstreamCostGuard); err != nil {
			return err
		}
		raw, e := json.Marshal(*in.UpstreamCostGuard)
		if e != nil {
			return e
		}
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=(CASE WHEN $4 THEN COALESCE(extra,'{}'::jsonb) ELSE COALESCE(extra,'{}'::jsonb)-'upstream_cost_guard_state' END)||jsonb_build_object($2::text,$3::jsonb) WHERE id=$1`, id, service.UpstreamCostGuardExtraKey, string(raw), in.UpstreamCostGuard.Enabled); err != nil {
			return err
		}
	}
	if in.WebSearchEmulation != nil {
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::text) WHERE id=$1`, id, "web_search_emulation", *in.WebSearchEmulation); err != nil {
			return err
		}
	}
	if len(in.AccountSchedulingThreshold) > 0 {
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET credentials=COALESCE(credentials,'{}'::jsonb)||jsonb_build_object($2::text,$3::jsonb) WHERE id=$1`, id,
			"account_scheduling_threshold", string(in.AccountSchedulingThreshold)); err != nil {
			return err
		}
	}
	if in.OpenAIChatSessionID != nil {
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::boolean) WHERE id=$1`, id,
			service.OpenAIChatSessionIDExtraKey, *in.OpenAIChatSessionID); err != nil {
			return err
		}
	}
	if in.CodexRequestCompression != nil {
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::boolean) WHERE id=$1`, id,
			"codex_request_compression", *in.CodexRequestCompression); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.accounts.syncSchedulerAccountSnapshot(ctx, id)
	return nil
}

func sharedDailyCooldownJSON(cooldown *service.SharedPoolDailyCooldown) ([]byte, error) {
	if cooldown == nil {
		return nil, nil
	}
	value := cooldown.ExtraValue()
	if err := service.ValidateDailyCooldownExtra(map[string]any{service.DailyCooldownExtraKey: value}); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
