//go:build unit

package handler

import "testing"

func TestRanxiStreamQuotaHandlerSamePOST(t *testing.T) {
	runRanxiWSHandlerCases(t, []ranxiHandshakeCase{
		{name: "direct_quota", quota: true, silentQuota: true, switches: 1, wantB: true},
		{name: "handshake_state", quota: true, silentQuota: true, handshakeState: true, switches: 1, wantB: true},
		{name: "buffered_control", quota: true, silentQuota: true, bufferedQuota: true, switches: 1, wantB: true},
		{name: "known_usage", quota: true, silentQuota: true, partial: true, switches: 1, wantB: true},
		{name: "known_usage_no_id", quota: true, silentQuota: true, partial: true, noID: true, switches: 1, wantB: true},
		{name: "budget_zero", quota: true, silentQuota: true},
		{name: "resource", quota: true, silentQuota: true, switches: 1, extra: `,"conversation":"conv_A"`},
		{name: "hosted_tool", quota: true, silentQuota: true, switches: 1, extra: `,"tools":[{"type":"file_search","vector_store_ids":["vs_A"]}]`},
		{name: "contradictory_status", quota: true, silentQuota: true, switches: 1, refusal: `{"type":"error","status_code":500,"error":{"type":"usage_limit_reached"}}`},
		{name: "function_declaration", quota: true, silentQuota: true, switches: 1, wantB: true, extra: `,"tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}]`},
	})
}
