package lottery

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestPostgresFragmentUpgradePreservesOldAssetsResultsAndExchange(t *testing.T) {
	s, db := postgresServiceMigrations(t, false)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id,fragments,used_chances,exchanged_balance) VALUES(2,37,1,1);
	INSERT INTO lottery_operations(id,kind,actor_id,key_hash,request_hash,result) VALUES('old','draw',2,'old','old','{"legacy":"unchanged"}');
	INSERT INTO lottery_draws(batch_id,ordinal,user_id,masked_account,prize,won,status,config_version) VALUES('old',0,2,'a***@e***.com','{"id":"old-frag","name":"历史碎片","type":"fragment","fragment_count":2}',true,'fulfilled',1);
	INSERT INTO lottery_wallet_entries(user_id,source,delta) VALUES(2,'old-source',2);
	INSERT INTO lottery_exchanges(operation_id,user_id,masked_account,fragments,balance,rule_version,status) VALUES('old',2,'a***@e***.com',20,1,1,'fulfilled')`)
	require.NoError(t, err)
	ddl, err := migrations.FS.ReadFile("319_lottery_fragment_types.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(ddl))
		require.NoError(t, err)
	}
	state, err := s.Current(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, int64(37), state.Account.Fragments)
	require.Len(t, state.Account.FragmentWallets, 1)
	require.Equal(t, int64(37), state.Account.FragmentWallets[0].Balance)
	page, err := s.Records(ctx, 2, ListFilter{})
	require.NoError(t, err)
	require.Equal(t, DefaultFragmentID, page.Items[0].Prize.FragmentID)
	require.Equal(t, "历史碎片", page.Items[0].Prize.Name)
	exchanges, err := s.Exchanges(ctx, 2, ListFilter{})
	require.NoError(t, err)
	require.Equal(t, LegacyFragmentRuleID, exchanges.Items[0].RuleID)
	require.Equal(t, DefaultFragmentID, exchanges.Items[0].SourceFragmentID)
	require.Equal(t, PrizeBalance, exchanges.Items[0].RewardType)
	var result, fragmentID, fragmentName string
	var delta int64
	var balance float64
	require.NoError(t, db.QueryRow(`SELECT result::text FROM lottery_operations WHERE id='old'`).Scan(&result))
	require.JSONEq(t, `{"legacy":"unchanged"}`, result)
	require.NoError(t, db.QueryRow(`SELECT fragment_id,fragment_name,delta FROM lottery_wallet_entries WHERE source='old-source'`).Scan(&fragmentID, &fragmentName, &delta))
	require.Equal(t, DefaultFragmentID, fragmentID)
	require.Equal(t, DefaultFragmentName, fragmentName)
	require.Equal(t, int64(2), delta)
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, -10.0, balance)
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	var oldClient Config
	require.NoError(t, json.Unmarshal(raw, &oldClient))
	oldClient.FragmentRule.Enabled = true
	saved, err := s.SaveConfig(ctx, 1, oldClient)
	require.NoError(t, err)
	require.True(t, saved.FragmentRules[0].Enabled)
	r, err := s.Exchange(ctx, 2, "old-api", saved.FragmentRule.Version)
	require.NoError(t, err)
	require.Equal(t, 1.0, r.Balance)
	state, err = s.Current(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, int64(17), state.Account.Fragments)
	require.Equal(t, 2.0, state.Account.ExchangedBalance)
}

func TestPostgresFragmentRuleVersionSurvivesRemovalAndNamesAreSnapshots(t *testing.T) {
	s, db, cfg := setupTypedFragments(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id) VALUES(2);INSERT INTO lottery_fragment_wallets(user_id,fragment_id,balance) VALUES(2,'A',200)`)
	require.NoError(t, err)
	first, err := s.ExchangeByRule(ctx, 2, "before-rename", "a-b", cfg.FragmentRules[0].Version)
	require.NoError(t, err)
	cfg.FragmentTypes[0].Name = "新青铜名称"
	cfg.FragmentTypes[1].Name = "新白银名称"
	cfg, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	page, err := s.Exchanges(ctx, 2, ListFilter{})
	require.NoError(t, err)
	require.Equal(t, "青铜碎片", page.Items[0].SourceFragmentName)
	require.Equal(t, "白银碎片", page.Items[0].TargetFragmentName)
	removed := cfg.FragmentRules[0]
	cfg.FragmentRules = cfg.FragmentRules[1:]
	cfg, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	cfg.FragmentRules = append(cfg.FragmentRules, removed)
	cfg, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	var version int64
	for _, r := range cfg.FragmentRules {
		if r.ID == "a-b" {
			version = r.Version
		}
	}
	require.Greater(t, version, first.RuleVersion)
	_, err = s.ExchangeByRule(ctx, 2, "old-rule-version", "a-b", first.RuleVersion)
	require.ErrorContains(t, err, "规则已变更")
	replayed, err := s.ExchangeByRule(ctx, 2, "before-rename", "a-b", first.RuleVersion)
	require.NoError(t, err)
	require.True(t, replayed.Replayed)
	require.Equal(t, "青铜碎片", replayed.SourceFragmentName)
	latest, err := s.ExchangeByRule(ctx, 2, "after-rename", "a-b", version)
	require.NoError(t, err)
	require.Equal(t, "新青铜名称", latest.SourceFragmentName)
	require.Equal(t, "新白银名称", latest.TargetFragmentName)
}
