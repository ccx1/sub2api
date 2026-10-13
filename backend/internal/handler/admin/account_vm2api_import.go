package admin

import "maps"

func importedExecutionExtra(item DataAccount, batch DataImportRequest) map[string]any {
	out:=maps.Clone(item.Extra);if out==nil {out=map[string]any{}}
	for key,pair:=range map[string][2]*string{
		"execution_mode":{item.ExecutionMode,batch.ExecutionMode},
		"vm2api_connection_id":{item.VM2APIConnectionID,batch.VM2APIConnectionID},
	} {
		if pair[0]!=nil {out[key]=*pair[0]} else if _,exists:=out[key];!exists && pair[1]!=nil {out[key]=*pair[1]}
	}
	return out
}
