package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const scanSQL = `SELECT a.id,a.platform,a.type,a.status,a.schedulable,a.credentials::text,
 s.account_id,s.owner_user_id,COALESCE(s.enabled,FALSE),COALESCE(s.admin_disabled,FALSE),
 COALESCE(s.exclusive_mode,FALSE),COALESCE(s.upstream_identity,''),
 COALESCE(s.upstream_identity_source,''),COALESCE(s.identity_released,FALSE)
 FROM accounts a LEFT JOIN shared_pool_accounts s ON s.account_id=a.id
 WHERE a.deleted_at IS NULL ORDER BY a.id`

type accountRecord struct {
	id                                        int64
	platform, kind, status, credentials       string
	schedulable, enabled, disabled, exclusive bool
	hostedID, owner                           sql.NullInt64
	identity, source                          string
	released                                  bool
	parsed                                    string
}

type accountResult struct {
	AccountID           int64   `json:"account_id"`
	Status              string  `json:"status"`
	DuplicateAccountIDs []int64 `json:"duplicate_account_ids,omitempty"`
}

type backfillReport struct {
	Mode     string          `json:"mode"`
	Scanned  int             `json:"scanned"`
	Accounts []accountResult `json:"accounts"`
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func scanAccounts(ctx context.Context, db queryer) ([]accountRecord, error) {
	rows, err := db.QueryContext(ctx, scanSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := []accountRecord{}
	for rows.Next() {
		var a accountRecord
		if err := rows.Scan(&a.id, &a.platform, &a.kind, &a.status, &a.schedulable, &a.credentials,
			&a.hostedID, &a.owner, &a.enabled, &a.disabled, &a.exclusive, &a.identity, &a.source, &a.released); err != nil {
			return nil, err
		}
		var credentials map[string]any
		if json.Unmarshal([]byte(a.credentials), &credentials) == nil {
			a.parsed = service.ExclusiveUpstreamIdentity(a.platform, credentials, a.kind)
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

func classifyAccounts(accounts []accountRecord) []accountResult {
	identities := map[string]map[int64]bool{}
	for _, a := range accounts {
		for _, identity := range []string{a.parsed, a.identity} {
			if identity == "" {
				continue
			}
			if identities[identity] == nil {
				identities[identity] = map[int64]bool{}
			}
			identities[identity][a.id] = true
		}
	}
	results := make([]accountResult, 0, len(accounts))
	for _, a := range accounts {
		result := accountResult{AccountID: a.id, Status: classifyAccount(a)}
		duplicates := map[int64]bool{}
		for _, identity := range []string{a.parsed, a.identity} {
			for id := range identities[identity] {
				if id != a.id {
					duplicates[id] = true
				}
			}
		}
		for id := range duplicates {
			result.DuplicateAccountIDs = append(result.DuplicateAccountIDs, id)
		}
		if len(duplicates) > 0 {
			result.Status = "duplicate"
			sort.Slice(result.DuplicateAccountIDs, func(i, j int) bool { return result.DuplicateAccountIDs[i] < result.DuplicateAccountIDs[j] })
		}
		results = append(results, result)
	}
	return results
}

func classifyAccount(a accountRecord) string {
	switch {
	case !a.hostedID.Valid || !a.owner.Valid || a.owner.Int64 <= 0:
		return "not_hosted"
	case a.source == "admin":
		return "existing_admin"
	case a.identity != "":
		return "existing"
	case a.released:
		return "released"
	case a.parsed == "":
		return "identity_missing"
	default:
		return "eligible"
	}
}
