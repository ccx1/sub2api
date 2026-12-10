package poolguard

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPoolGuardObserverCoveredProtocolsAndExclusions(t *testing.T) {
	for _, tc := range []struct {
		name, protocol, body string
		stream               bool
		want                 Outcome
	}{
		{"responses complete", "responses", "data: {\"type\":\"response.completed\"}\n\n", true, Outcome{Known: true}},
		{"responses incomplete", "responses", "data: {\"type\":\"response.incomplete\"}\n\n", true, Outcome{Known: true, Failed: true}},
		{"responses context reject", "responses", "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"context_length_exceeded\"}}}\n\n", true, Outcome{}},
		{"chat complete", "chat", `{"choices":[{"finish_reason":"stop"}]}`, false, Outcome{Known: true}},
		{"gemini complete", "gemini", `{"candidates":[{"finishReason":"STOP"}]}`, false, Outcome{Known: true}},
		{"large success unknown", "messages", strings.Repeat("x", observationLimit+1), false, Outcome{Incomplete: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got Outcome
			body := ObserveBody(io.NopCloser(strings.NewReader(tc.body)), context.Background(), 200, tc.stream, tc.protocol, nil, func(o Outcome) { got = o })
			actual, err := io.ReadAll(body)
			require.NoError(t, err)
			require.Equal(t, tc.body, string(actual))
			require.NoError(t, body.Close())
			require.Equal(t, tc.want, got)
		})
	}
}

type failingPoolGuardBody struct{}

func (failingPoolGuardBody) Read([]byte) (int, error) { return 0, errors.New("upstream disconnected") }
func (failingPoolGuardBody) Close() error             { return nil }

func TestPoolGuardReadFailureAndCallerCancel(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		if canceled {
			cancel()
		}
		var got Outcome
		b := ObserveBody(failingPoolGuardBody{}, ctx, 200, true, "responses", nil, func(o Outcome) { got = o })
		_, err := io.ReadAll(b)
		require.Error(t, err)
		require.NoError(t, b.Close())
		require.Equal(t, !canceled, got.Known)
		cancel()
	}
}

func TestPoolGuardPolicyRejectsNullFields(t *testing.T) {
	for _, field := range []string{"enabled", "threshold_percent", "window_minutes", "min_samples"} {
		_, err := Parse(map[string]any{field: nil})
		require.Error(t, err)
	}
}
