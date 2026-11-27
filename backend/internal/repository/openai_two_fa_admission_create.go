package repository

import (
	"context"
	"encoding/json"
	"fmt"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 与账号、分组及 outbox 共用创建事务，不能留下没有检测计划的停调账号。
func createInitialTwoFAAdmission(ctx context.Context, client *dbent.Client, account *service.Account) error {
	p := account.InitialAdmissionPlan
	if p == nil {
		return nil
	}
	rows, err := client.QueryContext(ctx, `INSERT INTO scheduled_test_plans
	(account_id,model_id,cron_expression,enabled,max_results,auto_recover,next_run_at,pelican_config,created_at,updated_at)
	VALUES($1,$2,$3,true,$4,false,$5,$6,NOW(),NOW()) RETURNING id`, account.ID, p.ModelID, p.CronExpression, p.MaxResults, p.NextRunAt, marshalPelicanConfig(p.PelicanConfig))
	if err != nil {
		return err
	}
	if !rows.Next() {
		_ = rows.Close()
		return fmt.Errorf("initial 2FA admission plan missing")
	}
	err = rows.Scan(&p.ID)
	_ = rows.Close()
	if err != nil {
		return err
	}
	state := service.OpenAITwoFAAdmissionState{Policy: *p.PelicanConfig.Quality.Admission, Phase: "pending", PlanID: p.ID, AccountVersion: account.UpdatedAt, GroupIDs: account.GroupIDs}
	account.Extra[service.OpenAITwoFAAdmissionExtraKey] = state
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = client.ExecContext(ctx, `UPDATE accounts SET extra=jsonb_set(extra,'{openai_two_fa_admission}',$2::jsonb) WHERE id=$1`, account.ID, string(raw))
	return err
}

func holdTwoFAAdmission(extra map[string]any) {
	raw, err := json.Marshal(extra[service.OpenAITwoFAAdmissionExtraKey])
	if err != nil {
		return
	}
	var state map[string]any
	if json.Unmarshal(raw, &state) == nil && state != nil && state["phase"] != "isolated" {
		state["phase"] = "manual_override"
		extra[service.OpenAITwoFAAdmissionExtraKey] = state
	}
}
