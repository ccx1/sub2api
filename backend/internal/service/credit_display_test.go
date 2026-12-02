package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestCreditDisplayPresetsAndFallback(t *testing.T) {
	for _, tc := range []struct{ mode, zh, en string }{
		{"usd", "$10.00", "$10.00"},
		{"diamond", "💎10.00", "💎10.00"},
		{"points", "10.00 积分", "10.00 Points"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			got, err := NormalizeCreditDisplay(CreditDisplaySettings{Mode: tc.mode})
			require.NoError(t, err)
			require.Equal(t, "users", got.Scope)
			require.Equal(t, tc.zh, got.FormatNumber("10.00", "zh"))
			require.Equal(t, tc.en, got.FormatNumber("10.00", "en"))
		})
	}
	for _, raw := range []string{"", "broken", "null", `{}`, `{"mode":"unknown"}`, `{"mode":"custom"}`} {
		got := parseCreditDisplay(raw)
		require.Equal(t, "users", got.Scope)
		require.Equal(t, "$0.00000001", got.FormatNumber("0.00000001", "en"))
	}
	legacy := parseCreditDisplay(`{"mode":"diamond","name":"legacy"}`)
	require.Equal(t, "users", legacy.Scope)
	require.Equal(t, "💎", legacy.Symbol)

	for _, scope := range []string{"users", "all"} {
		for _, mode := range []string{"usd", "diamond", "points", "custom"} {
			settings := CreditDisplaySettings{Scope: scope, Mode: mode, Name: "自定义", Symbol: "✦", Position: "suffix"}
			got, err := NormalizeCreditDisplay(settings)
			require.NoError(t, err)
			require.Equal(t, scope, got.Scope)
		}
	}
}

func TestCreditDisplayPreservesSignsAndPrecision(t *testing.T) {
	for _, tc := range []struct{ mode, number, want string }{
		{"usd", "-1.25", "-$1.25"},
		{"usd", "+1.25", "+$1.25"},
		{"diamond", "-1.25", "-💎1.25"},
		{"diamond", "+0.00000001", "+💎0.00000001"},
		{"diamond", "-0.00000001", "-💎0.00000001"},
		{"usd", "-1.25000000", "-$1.25000000"},
		{"points", "-0.00000001", "-0.00000001 Points"},
		{"points", "+1.25000000", "+1.25000000 Points"},
	} {
		display, err := NormalizeCreditDisplay(CreditDisplaySettings{Mode: tc.mode})
		require.NoError(t, err)
		require.Equal(t, tc.want, display.FormatNumber(tc.number, "en"))
	}
	display := CreditDisplaySettings{Mode: "custom", Name: "星光", Symbol: "✦", Position: "prefix"}
	require.Equal(t, "-✦0.00000001", display.FormatNumber("-0.00000001", "zh"))
}

func TestCreditDisplayCustomValidation(t *testing.T) {
	valid := CreditDisplaySettings{Mode: "custom", Name: " 星光 ", Symbol: " <星&> ", Position: "suffix"}
	got, err := NormalizeCreditDisplay(valid)
	require.NoError(t, err)
	require.Equal(t, "星光", got.Name)
	require.Equal(t, "0.00000001 <星&>", got.FormatNumber("0.00000001", "zh"))
	for _, invalid := range []CreditDisplaySettings{
		{Mode: "other"},
		{Scope: "admins"},
		{Mode: "custom", Name: "", Symbol: "x", Position: "prefix"},
		{Mode: "custom", Name: "x", Symbol: "", Position: "prefix"},
		{Mode: "custom", Name: strings.Repeat("星", 33), Symbol: "x", Position: "prefix"},
		{Mode: "custom", Name: "x", Symbol: strings.Repeat("💎", 17), Position: "prefix"},
		{Mode: "custom", Name: "x\ny", Symbol: "x", Position: "prefix"},
		{Mode: "custom", Name: "\nx", Symbol: "x", Position: "prefix"},
		{Mode: "custom", Name: "x", Symbol: "x\tX", Position: "prefix"},
		{Mode: "custom", Name: "x", Symbol: "x", Position: "top"},
	} {
		_, err := NormalizeCreditDisplay(invalid)
		require.Error(t, err)
	}
}

func TestCreditDisplaySettingsRoundTripAndPublicInjection(t *testing.T) {
	ctx := context.Background()
	repo := newNotificationEmailMemorySettingRepo()
	svc := NewSettingService(repo, &config.Config{})
	settings, err := svc.GetAllSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, "usd", settings.CreditDisplay.Mode)
	settings.CreditDisplay = CreditDisplaySettings{Mode: "diamond", Scope: "all"}
	updates := 0
	svc.SetOnUpdateCallback(func() { updates++ })
	require.NoError(t, svc.UpdateSettings(ctx, settings))
	require.Equal(t, 1, updates)
	stored, err := svc.GetAllSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, "💎", stored.CreditDisplay.Symbol)
	require.Equal(t, "all", stored.CreditDisplay.Scope)
	public, err := svc.GetPublicSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, stored.CreditDisplay, public.CreditDisplay)
	raw, err := svc.GetPublicSettingsForInjection(ctx)
	require.NoError(t, err)
	require.Equal(t, stored.CreditDisplay, raw.(*PublicSettingsInjectionPayload).CreditDisplay)

	settings.CreditDisplay = CreditDisplaySettings{Mode: "unknown"}
	require.Error(t, svc.UpdateSettings(ctx, settings))
	require.Equal(t, "diamond", svc.GetCreditDisplay(ctx).Mode)
	settings.CreditDisplay = CreditDisplaySettings{}
	require.NoError(t, svc.UpdateSettingsOmitting(ctx, settings, OmittedSettingKeys{SettingKeyCreditDisplay: {}}))
	require.Equal(t, "diamond", svc.GetCreditDisplay(ctx).Mode)
	encoded, err := repo.GetValue(ctx, SettingKeyCreditDisplay)
	require.NoError(t, err)
	var value CreditDisplaySettings
	require.NoError(t, json.Unmarshal([]byte(encoded), &value))
	require.Equal(t, stored.CreditDisplay, value)
}

func TestCreditDisplayEmailUsesConfiguredUnitAndEscapesHTML(t *testing.T) {
	ctx := context.Background()
	repo := newNotificationEmailMemorySettingRepo()
	svc := NewNotificationEmailService(repo, nil)
	for _, tc := range []struct{ cfg, locale, want string }{
		{`{"mode":"diamond"}`, "zh", "💎0.00000001"},
		{`{"mode":"points"}`, "en", "0.00000001 Points"},
		{`{"mode":"custom","name":"星光","symbol":"<星&>","position":"suffix"}`, "zh", "0.00000001 &lt;星&amp;&gt;"},
	} {
		require.NoError(t, repo.Set(ctx, SettingKeyCreditDisplay, tc.cfg))
		preview, err := svc.PreviewTemplate(ctx, NotificationEmailPreviewInput{
			Event: NotificationEmailEventBalanceRechargeSuccess, Locale: tc.locale,
			Variables: map[string]string{"recharge_amount": "0.00000001", "current_balance": "3.14"},
		})
		require.NoError(t, err)
		require.Contains(t, preview.HTML, tc.want)
		require.NotContains(t, preview.HTML, "<星&>")
		variables := svc.runtimeVariables(ctx, NotificationEmailEventBalanceRechargeSuccess, tc.locale,
			NotificationEmailSendInput{Variables: map[string]string{"recharge_amount": "0.00000001"}})
		require.Equal(t, "0.00000001", variables["recharge_amount"], "旧变量保持原数值和精度")
		require.Contains(t, variables["recharge_amount_display"], "0.00000001")
	}
}

func TestCreditDisplayCustomEmailAndUpstreamNotificationsRemainCompatible(t *testing.T) {
	ctx := context.Background()
	repo := newNotificationEmailMemorySettingRepo()
	require.NoError(t, repo.Set(ctx, SettingKeyCreditDisplay, `{"mode":"diamond"}`))
	svc := NewNotificationEmailService(repo, nil)
	_, err := svc.UpdateTemplate(ctx, NotificationEmailEventBalanceRechargeSuccess, "en", "Legacy", `<p>${{recharge_amount}}</p>`)
	require.NoError(t, err)
	preview, err := svc.PreviewTemplate(ctx, NotificationEmailPreviewInput{
		Event: NotificationEmailEventBalanceRechargeSuccess, Locale: "en",
		Variables: map[string]string{"recharge_amount": "10.00"},
	})
	require.NoError(t, err)
	require.Equal(t, "<p>$10.00</p>", preview.HTML)
	variables := map[string]string{"quota_used": "3.14", "quota_threshold": "$10.00"}
	svc.populateCreditDisplayVariables(ctx, NotificationEmailEventAccountQuotaAlert, "en", variables)
	require.Equal(t, "$10.00", variables["quota_threshold"])
	require.NotContains(t, variables, "quota_used_display")

	legacy := &BalanceNotifyService{settingRepo: repo}
	body := legacy.buildBalanceLowEmailBody("Alice", 3.14, 10, "Site", "")
	require.Contains(t, body, "💎3.14")
	require.NotContains(t, body, "%!")
	require.NoError(t, repo.Set(ctx, SettingKeyCreditDisplay, `{"mode":"custom","name":"星光","symbol":"<星&>","position":"prefix"}`))
	body = legacy.buildBalanceLowEmailBody("Alice", 3.14, 10, "Site", "")
	require.Contains(t, body, "&lt;星&amp;&gt;3.14")
	require.NotContains(t, body, "<星&>")
}
