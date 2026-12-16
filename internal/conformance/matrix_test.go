package conformance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Hedronite/simplex/matrix"
)

func TestMatrixSchemaMatchesVocabulary(t *testing.T) {
	raw, ok := loadSchemaJSON(t, "matrix").(map[string]any)
	if !ok {
		t.Fatal("matrix schema is not an object")
	}
	props, ok := raw["properties"].(map[string]any)
	if !ok {
		t.Fatal("matrix schema has no properties object")
	}
	api, ok := props["apiVersion"].(map[string]any)
	if !ok {
		t.Fatal("matrix schema has no apiVersion object")
	}
	if api["const"] != matrix.APIVersion {
		t.Fatalf("apiVersion const = %v, want %q", api["const"], matrix.APIVersion)
	}
	got := enumAt(t, "matrix", "/properties/findings/items/properties/kind")
	want := append([]string(nil), matrix.FindingKinds...)
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("finding kind enum = %v, want %v", got, want)
	}
	for _, pointer := range []string{
		"/properties/hosts/items/properties/status",
		"/properties/hosts/items/properties/fabrics/items/properties/status",
	} {
		statuses := enumAt(t, "matrix", pointer)
		if strings.Join(statuses, ",") != "up,down,unknown" {
			t.Fatalf("%s enum = %v", pointer, statuses)
		}
	}
}

func TestReduceOutputValidatesAgainstMatrixSchema(t *testing.T) {
	rows := []matrix.Row{
		{Vantage: "alpha", Host: "edge", Fabric: "mesh", Result: matrix.ResultUp},
		{Vantage: "bravo", Host: "edge", Fabric: "mesh", Result: matrix.ResultDown},
		{Vantage: "charlie", Host: "edge", Fabric: "lan", Result: matrix.ResultUp},
		{Vantage: "alpha", Host: "hub", Result: matrix.ResultUnknown},
		{Vantage: "bravo", Host: "hub", Result: matrix.ResultUnknown},
	}
	raw, err := json.Marshal(matrix.Reduce(rows, matrix.Policy{}))
	if err != nil {
		t.Fatalf("marshal mesh: %v", err)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("mesh is not JSON: %v", err)
	}
	if err := compileSchema(t, "matrix").Validate(doc); err != nil {
		t.Fatalf("Reduce output rejected by the matrix schema: %v\n%s", err, raw)
	}
}

// Every boundary golden under testdata/matrix must validate against the
// matrix schema, including fabrics named after probe check kinds.
func TestMatrixGoldenDocumentsValidate(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "matrix")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read matrix goldens: %v", err)
	}
	sch := compileSchema(t, "matrix")
	seen := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		seen++
		t.Run(entry.Name(), func(t *testing.T) {
			path := filepath.Join(root, entry.Name(), "expected.json")
			doc := readJSONFile(t, path)
			if err := sch.Validate(doc); err != nil {
				t.Fatalf("%s rejected by the matrix schema: %v", path, err)
			}
		})
	}
	if seen == 0 {
		t.Fatal("testdata/matrix holds no golden cases")
	}
}

func assertClosedObjects(t *testing.T, path string, node any) {
	t.Helper()
	m, ok := node.(map[string]any)
	if !ok {
		return
	}
	typ, isType := m["type"].(string)
	if isType && typ == "object" {
		ap, present := m["additionalProperties"]
		closed, isBool := ap.(bool)
		if !present || !isBool || closed {
			t.Errorf("%s: object schema is not closed", path)
		}
	}
	if props, ok := m["properties"].(map[string]any); ok {
		for name, child := range props {
			assertClosedObjects(t, path+"/properties/"+name, child)
		}
	}
	if items, ok := m["items"]; ok {
		assertClosedObjects(t, path+"/items", items)
	}
}

func TestMatrixSchemaClosedAtEveryLevel(t *testing.T) {
	assertClosedObjects(t, "matrix", loadSchemaJSON(t, "matrix"))
}

func TestMatrixNegativeDocuments(t *testing.T) {
	base := `{
  "apiVersion": "simplex.matrix/v0",
  "quorum": 2,
  "vantages": ["alpha", "bravo"],
  "hosts": [{
    "host": "spoke",
    "status": "up",
    "up": 2,
    "down": 0,
    "unknown": 0,
    "fabrics": [{
      "fabric": "mesh",
      "status": "up",
      "up": 2,
      "down": 0,
      "unknown": 0
    }]
  }],
  "findings": [{"kind": "partition", "host": "spoke"}]
}`
	cases := []struct {
		name string
		doc  string
	}{
		{"top_level_unknown_key", strings.Replace(base, `"apiVersion"`, `"extra": true, "apiVersion"`, 1)},
		{"host_unknown_key", strings.Replace(base, `"host": "spoke",`, `"host": "spoke", "extra": true,`, 1)},
		{"fabric_unknown_key", strings.Replace(base, `"fabric": "mesh",`, `"fabric": "mesh", "extra": true,`, 1)},
		{"finding_unknown_kind", strings.Replace(base, `"kind": "partition"`, `"kind": "other"`, 1)},
		{"finding_unknown_key", strings.Replace(base, `"kind": "partition"`, `"kind": "partition", "extra": true`, 1)},
		{"missing_quorum", strings.Replace(base, `  "quorum": 2,
`, "", 1)},
		{"zero_quorum", strings.Replace(base, `"quorum": 2`, `"quorum": 0`, 1)},
		{"wrong_api_version", strings.Replace(base, `simplex.matrix/v0`, `simplex.matrix/v1`, 1)},
		{"bad_status", strings.Replace(base, `"status": "up",`, `"status": "green",`, 1)},
	}
	sch := compileSchema(t, "matrix")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := jsonschema.UnmarshalJSON(strings.NewReader(tc.doc))
			if err != nil {
				t.Fatalf("case document is not JSON: %v", err)
			}
			if err := sch.Validate(doc); err == nil {
				t.Fatal("invalid matrix document accepted by the schema")
			}
		})
	}
}
