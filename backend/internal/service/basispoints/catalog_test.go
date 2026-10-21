package basispoints

import (
	"strings"
	"testing"
)

func TestCatalogKeepsNamespacedToolContractsInProse(t *testing.T) {
	source := testSource()
	source["tools"] = []any{object{"type": "namespace", "name": "functions", "tools": []any{
		object{"type": "function", "name": "shell", "description": "Inspect repository files.", "parameters": object{
			"type": "object", "required": []any{"cmd"}, "additionalProperties": false,
			"properties": object{"cmd": object{"type": "string", "description": "Command text."}, "mode": object{"type": "string", "enum": []any{"read", "check"}}},
		}},
		object{"type": "custom", "name": "patch", "format": object{"type": "grammar", "definition": "start: PATCH"}},
	}}}
	wire, _ := mustPrepare(t, source, "test", nil)
	items := mustTestValue[[]any](t, wire["input"])
	message := mustTestValue[object](t, items[1])
	content := mustTestValue[[]any](t, message["content"])
	protocol := text(mustTestValue[object](t, content[0])["text"])
	for _, want := range []string{`Client tool "functions.shell"`, `"cmd":string`, `"mode"?:string`, "Command text.", `"enum":["read","check"]`, "Without ... extra keys are forbidden", "start: PATCH", "exact raw text", "codex2api.custom/functions.patch"} {
		if !strings.Contains(protocol, want) {
			t.Fatalf("catalog lost contract detail %q", want)
		}
	}
	if strings.Contains(protocol, `"properties"`) || strings.Contains(protocol, `"type":"function"`) {
		t.Fatal("tool schema was sent as a native-style JSON catalog")
	}
}

// BPS models sometimes fall back to Excel-native tools; the protocol must name them as disabled.
func TestProtocolRestrictsNativeToolsToTransport(t *testing.T) {
	source := testSource()
	source["tools"] = []any{object{"type": "function", "name": "shell", "parameters": object{"type": "object"}}}
	wire, _ := mustPrepare(t, source, "test", nil)
	items := mustTestValue[[]any](t, wire["input"])
	message := mustTestValue[object](t, items[1])
	protocol := text(mustTestValue[object](t, mustTestValue[[]any](t, message["content"])[0])["text"])
	for _, want := range []string{"run_officejs is the only native tool you may call", "read_ranges", "search_workbook", "never any other native tool"} {
		if !strings.Contains(protocol, want) {
			t.Fatalf("protocol lost native tool restriction %q", want)
		}
	}
}

func TestCatalogPreservesComplexSchemaConstraints(t *testing.T) {
	schema := object{"type": "array", "items": object{"type": "object", "properties": object{"entry": object{"$ref": "#/$defs/entry"}}}, "minItems": 1, "$defs": object{"entry": object{"type": "string", "pattern": "^allowed$"}}}
	got := describeSchema(schema, 0)
	for _, want := range []string{`"items":`, `"properties":{"entry":`, `"$ref":"#/$defs/entry"`, `"minItems":1`, `"pattern":"^allowed$"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("schema constraint lost: %s", want)
		}
	}
}
