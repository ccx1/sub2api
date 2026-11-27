package securityaudit

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestRecoveredPromptAsyncAvoidsDurablePlaintext(t *testing.T) {
	db := openPromptAuditIntegrationDB(t)
	cache := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	user, key := insertIdentity(t, db, "users"), insertIdentity(t, db, "api_keys")
	cfg := guardConfig(ActiveEndpoint{ID: "fixture", Enabled: true, TimeoutMS: 5000, InputLimit: 10000})
	cfg.BlockingEnabled, cfg.AllGroups, cfg.StorePassEvents = false, true, true
	repo := NewPostgreSQLRepository(db)
	svc := NewPromptService(&fakeConfigStore{cfg: cfg, active: true}, repo, NewRedisPayloadStore(client), nil, NewAtomicMetrics())
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	svc.background = ctx
	const canary = "private recovered paragraph 734829"
	entered, release := make(chan struct{}), make(chan struct{})
	svc.evaluator = NewGuardEvaluator(&privatePromptScanner{canary: canary, entered: entered, release: release}, repo, NewAtomicMetrics())
	body, err := json.Marshal(map[string]any{"input": canary})
	require.NoError(t, err)
	req := Request{RequestID: "private-async", UserID: user, APIKeyID: key, Protocol: "openai_responses", Model: "fixture", Body: body, NoBodyRetention: true}
	require.NoError(t, svc.Enqueue(ctx, req))
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("private scanner did not receive the complete recovered text")
	}
	require.Empty(t, cache.Keys())
	var pending int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM prompt_audit_jobs").Scan(&pending))
	require.Zero(t, pending, "private text must not enter the durable queue while scanning")
	close(release)
	done := make(chan struct{})
	go func() { svc.enqueueWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("private audit did not finish")
	}
	var stored string
	require.NoError(t, db.QueryRow(`SELECT to_jsonb(j)::text || to_jsonb(e)::text FROM prompt_audit_jobs j JOIN prompt_audit_events e ON e.job_id=j.id WHERE j.request_id=$1`, req.RequestID).Scan(&stored))
	require.NotContains(t, stored, canary)
	require.Contains(t, stored, "Recovered context withheld")
	require.Contains(t, stored, `"execution_mode": "async_audit"`)
	require.Empty(t, cache.Keys())
}
