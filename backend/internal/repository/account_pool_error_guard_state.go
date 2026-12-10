package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/poolguard"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

func preservePoolGuardState(ctx context.Context, client *dbent.Client, account *service.Account, extra, current map[string]any, unchanged bool) (map[string]any, error) {
	delete(extra, poolguard.StateKey)
	if state, ok := current[poolguard.StateKey]; ok {
		if extra == nil {
			extra = make(map[string]any)
		}
		extra[poolguard.StateKey] = state
		rows, err := client.QueryContext(ctx, "SELECT status,error_message FROM accounts WHERE id=$1", account.ID)
		if err != nil {
			return nil, err
		}
		var status string
		var message sql.NullString
		if rows.Next() {
			err = rows.Scan(&status, &message)
		}
		if err == nil {
			err = rows.Err()
		}
		_ = rows.Close()
		if err != nil {
			return nil, err
		}
		if account.Status != service.StatusDisabled && status == service.StatusError && strings.HasPrefix(message.String, "Pool error-rate threshold reached:") {
			account.Status, account.ErrorMessage = status, message.String
		}
	}
	if !unchanged && (account.Credentials[poolguard.CredentialKey] != nil || current[poolguard.StateKey] != nil) {
		if extra == nil {
			extra = make(map[string]any)
		}
		extra[poolguard.StateKey] = map[string]any{"generation": uuid.NewString(), "reset_at": time.Now().UTC()}
	}
	return extra, nil
}

func poolGuardResetSQL(expression, changed string) string {
	return "CASE WHEN (" + changed + ") AND (credentials ? 'pool_error_guard' OR extra ? 'pool_error_guard_state') THEN jsonb_set(COALESCE((" + expression + "),'{}'::jsonb),'{pool_error_guard_state}',jsonb_build_object('generation',md5(random()::text || clock_timestamp()::text || id::text),'reset_at',NOW())) ELSE (" + expression + ") END"
}
