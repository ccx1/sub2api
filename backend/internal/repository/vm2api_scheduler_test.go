package repository

import (
	"testing"
	"github.com/stretchr/testify/require"
)

func TestVM2APISchedulerProjectionRetainsExecutionPolicy(t *testing.T) {
	extra:=map[string]any{"execution_mode":"vm2api","vm2api_connection_id":"conn","vm2api_state":"ready","vm2api_vm_id":"slot","unrelated_secret":"not projected"}
	projection:=filterSchedulerExtra(extra)
	for _,key:=range []string{"execution_mode","vm2api_connection_id","vm2api_state","vm2api_vm_id"} {require.Equal(t,extra[key],projection[key])}
	require.NotContains(t,projection,"unrelated_secret")
}
