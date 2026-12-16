package lottery

import (
	"database/sql/driver"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func grandFlag(t *testing.T, value any) bool {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &fields))
	require.Contains(t, fields, "is_grand_prize")
	var flag bool
	require.NoError(t, json.Unmarshal(fields["is_grand_prize"], &flag))
	return flag
}

func markedGrand(t *testing.T, p Prize) Prize {
	t.Helper()
	require.NoError(t, json.Unmarshal([]byte(`{"is_grand_prize":true}`), &p))
	return p
}

func TestGrandPrizeLegacyAndSnapshots(t *testing.T) {
	var legacy PrizeSnapshot
	require.NoError(t, json.Unmarshal([]byte(`{"id":"old","type":"balance"}`), &legacy))
	require.False(t, grandFlag(t, legacy))
	var oldPrize Prize
	require.NoError(t, json.Unmarshal([]byte(`{"id":"ordinary","type":"balance"}`), &oldPrize))
	require.False(t, grandFlag(t, oldPrize))
	award := markedGrand(t, Prize{ID: "big", Type: PrizeBalance})
	require.True(t, grandFlag(t, snapshot(award)))
	require.True(t, grandFlag(t, rewardPrize(snapshot(award))))
	miss := markedGrand(t, Prize{Type: PrizeNone})
	require.False(t, grandFlag(t, cleanPrize(miss)))
	require.False(t, grandFlag(t, snapshot(miss)))
	var oldMiss PrizeSnapshot
	require.NoError(t, json.Unmarshal([]byte(`{"type":"none","is_grand_prize":true}`), &oldMiss))
	require.False(t, grandFlag(t, rewardPrize(oldMiss)))
}

type capturedGrandJSON struct {
	raw   string
	valid func([]byte) bool
}

func (m *capturedGrandJSON) Match(value driver.Value) bool {
	s, ok := value.(string)
	if !ok || !m.valid([]byte(s)) {
		return false
	}
	m.raw = s
	return true
}

func grandConfigFlags(raw []byte) bool {
	var cfg struct {
		Prizes []struct {
			ID   string
			Flag *bool `json:"is_grand_prize"`
		}
	}
	if json.Unmarshal(raw, &cfg) != nil || len(cfg.Prizes) != 2 {
		return false
	}
	a, b := cfg.Prizes[0], cfg.Prizes[1]
	return a.ID == "big" && a.Flag != nil && *a.Flag && b.ID == "ordinary" && b.Flag != nil && !*b.Flag
}

func TestGrandPrizeConfigWritesHistoryAndReadsSavedValue(t *testing.T) {
	svc, mock, _ := testService(t)
	old := testConfig(Prize{ID: "none", Name: "Miss", Type: PrizeNone, Enabled: true, Probability: 100})
	old.Enabled = false
	input := old
	input.Prizes = []Prize{
		markedGrand(t, Prize{ID: "big", Name: "Big", Type: PrizeBalance, Amount: 1, Probability: 10, Enabled: true}),
		{ID: "ordinary", Name: "Ordinary", Type: PrizeBalance, Amount: 1, Probability: 90, Enabled: true},
	}
	current, history := &capturedGrandJSON{valid: grandConfigFlags}, &capturedGrandJSON{valid: grandConfigFlags}
	mock.ExpectBegin()
	expectUser(mock, 1, false)
	expectConfig(mock, old, true)
	expectFragmentConfigSave(mock)
	for _, p := range input.Prizes {
		mock.ExpectExec("INSERT INTO lottery_prize_inventory").WithArgs(p.ID, nil).WillReturnResult(sqlmock.NewResult(0, 1))
	}
	mock.ExpectExec("UPDATE lottery_config SET version").WithArgs(int64(2), current, int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO lottery_config_history").WithArgs(int64(2), history, int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	_, err := svc.SaveConfig(t.Context(), 1, input)
	require.NoError(t, err)
	require.JSONEq(t, current.raw, history.raw)
	mock.ExpectQuery("SELECT version,config FROM lottery_config").WillReturnRows(sqlmock.NewRows([]string{"version", "config"}).AddRow(int64(2), current.raw))
	read, err := svc.Config(t.Context())
	require.NoError(t, err)
	require.True(t, grandFlag(t, read.Prizes[0]))
	require.False(t, grandFlag(t, read.Prizes[1]))
}

func TestGrandPrizeSnapshotPersistsAndReplays(t *testing.T) {
	svc, mock, _ := testService(t)
	winner := markedGrand(t, Prize{ID: "big", Name: "Grand", Type: PrizeCustom, Probability: 100, Enabled: true})
	stored := &capturedGrandJSON{valid: func(raw []byte) bool {
		var p struct {
			ID   string
			Flag *bool `json:"is_grand_prize"`
		}
		return json.Unmarshal(raw, &p) == nil && p.ID == "big" && p.Flag != nil && *p.Flag
	}}
	mock.ExpectExec("UPDATE lottery_prize_inventory").WithArgs("big").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("INSERT INTO lottery_draws").WithArgs("batch", 0, 2, sqlmock.AnyArg(), stored, true, "pending", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "drawn_at"}).AddRow(8, testTime))
	record, err := svc.insertDraw(t.Context(), 2, "tester@example.com", testConfig(winner), "batch", 0, nil)
	require.NoError(t, err)
	var snapshotFromDB PrizeSnapshot
	require.NoError(t, json.Unmarshal([]byte(stored.raw), &snapshotFromDB))
	record.Prize = snapshotFromDB
	expectRecord(mock, record, false)
	read, err := svc.drawRecord(t.Context(), 8, false)
	require.NoError(t, err)
	require.True(t, grandFlag(t, read.Prize))
	mock.ExpectQuery("SELECT COUNT").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery("SELECT .+ FROM lottery_draws WHERE TRUE AND user_id=.+ ORDER BY id DESC LIMIT").
		WithArgs(int64(2), 1, 1).WillReturnRows(drawRows(record))
	page, err := svc.Records(t.Context(), 2, ListFilter{Page: 2, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, int64(2), page.Total)
	require.True(t, grandFlag(t, page.Items[0].Prize))
	mock.ExpectBegin()
	expectClaim(mock, "draw", 2, "replay", struct {
		Count int `json:"count"`
	}{1}, DrawBatch{ID: "batch", Count: 1, Results: []DrawRecord{record}})
	mock.ExpectCommit()
	expectRecord(mock, record, false)
	ignoreCurrentRefresh(mock, 2)
	replay, err := svc.Draw(t.Context(), 2, "replay", 1)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.True(t, grandFlag(t, replay.Results[0].Prize))
}

func TestGrandPrizeKeepsSelectionAndStockRules(t *testing.T) {
	svc, mock, _ := testService(t)
	prizes := []Prize{
		markedGrand(t, Prize{ID: "display", Enabled: true, DisplayOnly: true, Probability: 100}),
		markedGrand(t, Prize{ID: "hidden", Enabled: true, HideFromPool: true, Probability: 10, Type: PrizeCustom}),
		{ID: "ordinary", Enabled: true, Probability: 90},
	}
	for _, tc := range []struct {
		roll int
		want string
	}{{0, "hidden"}, {999, "hidden"}, {1000, "ordinary"}, {9999, "ordinary"}} {
		got, err := selectPrize(prizes, tc.roll)
		require.NoError(t, err)
		require.Equal(t, tc.want, got.ID)
	}
	mock.ExpectExec("UPDATE lottery_prize_inventory").WithArgs("hidden").WillReturnResult(sqlmock.NewResult(0, 0))
	miss, err := svc.reserve(t.Context(), prizes[1])
	require.NoError(t, err)
	require.Equal(t, PrizeNone, miss.Type)
	require.False(t, grandFlag(t, snapshot(miss)))
	mock.ExpectQuery("SELECT prize_id,stock,awarded FROM lottery_prize_inventory").
		WillReturnRows(sqlmock.NewRows([]string{"prize_id", "stock", "awarded"}))
	visible, err := svc.publicConfig(t.Context(), Config{Prizes: prizes})
	require.NoError(t, err)
	require.Len(t, visible.Prizes, 2)
	require.Equal(t, "display", visible.Prizes[0].ID)
	require.True(t, grandFlag(t, visible.Prizes[0]))
	require.Equal(t, "ordinary", visible.Prizes[1].ID)
	require.False(t, grandFlag(t, visible.Prizes[1]))

	rule := GuaranteeConfig{Mode: GuaranteeMiss, PrizeIDs: []string{"ordinary"}}
	progress := guaranteeProgress{Count: 1}
	progress.advance(rule, DrawRecord{Prize: snapshot(prizes[1]), Won: true})
	require.EqualValues(t, 2, progress.Count)
	progress.advance(rule, DrawRecord{Prize: snapshot(prizes[2]), Won: true})
	require.Zero(t, progress.Count)
}
