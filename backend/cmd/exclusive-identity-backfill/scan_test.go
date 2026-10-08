package main

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func identityFixture(id int64, upstream string) accountRecord {
	credentials := fmt.Sprintf(`{"chatgpt_account_id":%q,"chatgpt_user_id":"fixture-user","access_token":"fixture-token"}`, upstream)
	return accountRecord{id: id, platform: service.PlatformOpenAI, kind: service.AccountTypeOAuth,
		status: service.StatusActive, schedulable: true, credentials: credentials,
		hostedID: sql.NullInt64{Int64: id, Valid: true}, owner: sql.NullInt64{Int64: 1, Valid: true},
		parsed: service.ExclusiveUpstreamIdentity(service.PlatformOpenAI, map[string]any{
			"chatgpt_account_id": upstream, "chatgpt_user_id": "fixture-user"})}
}

func scanRows(accounts []accountRecord) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"id", "platform", "type", "status", "schedulable", "credentials",
		"hosted_id", "owner_id", "enabled", "disabled", "exclusive", "identity", "source", "released"})
	for _, a := range accounts {
		var hosted, owner any
		if a.hostedID.Valid {
			hosted = a.hostedID.Int64
		}
		if a.owner.Valid {
			owner = a.owner.Int64
		}
		rows.AddRow(a.id, a.platform, a.kind, a.status, a.schedulable, a.credentials, hosted, owner,
			a.enabled, a.disabled, a.exclusive, a.identity, a.source, a.released)
	}
	return rows
}

func TestClassifyAccountsScansBothHostedAndPlatformIdentities(t *testing.T) {
	accounts := []accountRecord{identityFixture(1, "duplicate"), identityFixture(2, "duplicate"),
		identityFixture(3, "admin"), identityFixture(4, "existing"), identityFixture(5, "missing"),
		identityFixture(6, "unique"), identityFixture(7, "released"), identityFixture(8, "platform")}
	accounts[1].hostedID, accounts[1].owner = sql.NullInt64{}, sql.NullInt64{}
	accounts[2].identity, accounts[2].source = accounts[2].parsed, "admin"
	accounts[3].identity, accounts[3].source = accounts[3].parsed, "automatic"
	accounts[4].parsed = ""
	accounts[6].released = true
	accounts[7].hostedID = sql.NullInt64{}
	results := classifyAccounts(accounts)
	for i, expected := range []string{"duplicate", "duplicate", "existing_admin", "existing", "identity_missing", "eligible", "released", "not_hosted"} {
		require.Equal(t, expected, results[i].Status)
	}
	require.Equal(t, []int64{2}, results[0].DuplicateAccountIDs)
	require.Equal(t, []int64{1}, results[1].DuplicateAccountIDs)
}

func TestClassifyAccountsProtectsAdminIdentityEvenWhenCredentialsDiffer(t *testing.T) {
	a, b := identityFixture(1, "first"), identityFixture(2, "second")
	b.source, b.identity = "admin", a.parsed
	results := classifyAccounts([]accountRecord{a, b})
	require.Equal(t, "duplicate", results[0].Status)
	require.Equal(t, "duplicate", results[1].Status)
	b.identity, b.parsed = "", ""
	require.Equal(t, "existing_admin", classifyAccount(b), "手填来源即使字段残缺也不覆盖")
}
