package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"filebase/internal/codec"
	"filebase/internal/model"
)

func TestReadOptionalAndRequiredConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".filebase", "config.json")
	object, exists, err := Read(path, false)
	if err != nil || exists || object.Len() != 0 {
		t.Fatalf("optional missing config = (%v, %v, %v), want empty and absent", object, exists, err)
	}
	if _, _, err := Read(path, true); err == nil {
		t.Fatal("required missing config succeeded")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"where":"hidden condition"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, exists, err = Read(path, false)
	if err == nil || !exists {
		t.Fatalf("invalid config read = (exists %v, err %v), want validation error", exists, err)
	}
	if !strings.Contains(err.Error(), "where is not allowed") {
		t.Fatalf("invalid config error = %v, want unknown key detail", err)
	}
}

func TestValidateConfigAllowlistAndTypes(t *testing.T) {
	valid := mustObject(t, `{
		"format":"md",
		"include":["**/*.md"],
		"exclude":[],
		"max_depth":2,
		"strict":true,
		"verbose":false,
		"query":{"select":["_path","title"],"sort":["-title"],"limit":0}
	}`)
	if err := Validate(*valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	for _, input := range []string{
		`{"where":"status = 'ready'"}`,
		`{"all":true}`,
		`{"ops":[]}`,
		`{"format":"xml"}`,
		`{"include":["**/*.json",2]}`,
		`{"max_depth":0}`,
		`{"query":{"limit":-1}}`,
		`{"query":{"sort":"-title"}}`,
		`{"query":{"offset":1}}`,
	} {
		object := mustObject(t, input)
		if err := Validate(*object); err == nil {
			t.Errorf("Validate(%s) succeeded, want error", input)
		}
	}
}

func TestValidateGlobalProtectsForbiddenFields(t *testing.T) {
	valid := mustObject(t, `{
		"root":"items",
		"include":["data/**/*.json"],
		"query":{"select":["_path"],"limit":0}
	}`)
	if err := ValidateGlobal(*valid); err != nil {
		t.Fatalf("valid global params rejected: %v", err)
	}
	for _, input := range []string{
		`{"where":"status = 'ready'"}`,
		`{"all":true}`,
		`{"ops":[]}`,
		`{"query":{"where":"status = 'ready'"}}`,
		`{"select":["name"]}`,
		`{"dry_run":"yes"}`,
	} {
		object := mustObject(t, input)
		if err := ValidateGlobal(*object); err == nil {
			t.Errorf("ValidateGlobal(%s) succeeded, want error", input)
		}
	}
}

func TestValidateRejectsInvalidSemanticValues(t *testing.T) {
	tests := []struct {
		name  string
		input string
		field string
	}{
		{"include glob", `{"include":["["]}`, "include"},
		{"empty exclude glob", `{"exclude":[""]}`, "exclude"},
		{"sort path", `{"query":{"sort":["-"]}}`, "query.sort[0]"},
		{"select path", `{"query":{"select":["a..b"]}}`, "query.select[0]"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			object := mustObject(t, test.input)
			if err := Validate(*object); err == nil || !strings.Contains(err.Error(), test.field) {
				t.Fatalf("Validate() error = %v, want error naming %s", err, test.field)
			}

			globalField := "global." + test.field
			global := mustObject(t, test.input)
			if err := ValidateGlobal(*global); err == nil || !strings.Contains(err.Error(), globalField) {
				t.Fatalf("ValidateGlobal() error = %v, want error naming %s", err, globalField)
			}
		})
	}
}

func TestSetAndWriteRejectInvalidSemanticValuesBeforeWriting(t *testing.T) {
	object := mustObject(t, `{}`)
	if _, err := Set(*object, "include", model.Array(model.String("["))); err == nil {
		t.Fatal("Set accepted an invalid include glob")
	}

	path := filepath.Join(t.TempDir(), ".filebase", "config.json")
	invalid := mustObject(t, `{"query":{"select":["a..b"]}}`)
	if err := Write(path, *invalid); err == nil {
		t.Fatal("Write accepted an invalid query path")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("invalid config was written: stat error = %v", err)
	}
}

func TestReadReportsInvalidSemanticConfigPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".filebase", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"include":["["]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Read(path, true); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "include") {
		t.Fatalf("Read() error = %v, want config path and invalid include detail", err)
	}
}

func TestResolvePathSupportsDefaultFileAndExplicitPaths(t *testing.T) {
	workdir := t.TempDir()
	dataFile := filepath.Join(workdir, "item.json")
	if err := os.WriteFile(dataFile, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		root     string
		explicit string
		want     string
	}{
		{"default working directory", "", "", filepath.Join(workdir, ".filebase", "config.json")},
		{"root directory", "items", "", filepath.Join(workdir, "items", ".filebase", "config.json")},
		{"windows-style relative root", `items\nested`, "", filepath.Join(workdir, "items", "nested", ".filebase", "config.json")},
		{"single file root", dataFile, "", filepath.Join(workdir, ".filebase", "config.json")},
		{"explicit relative path", "items", ".settings/config.json", filepath.Join(workdir, ".settings", "config.json")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ResolvePath(workdir, test.root, test.explicit)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("ResolvePath() = %q, want %q", got, test.want)
			}
		})
	}

	if got, want := DisplayPath(filepath.Join(workdir, ".filebase", "config.json"), workdir), ".filebase/config.json"; got != want {
		t.Fatalf("DisplayPath() = %q, want %q", got, want)
	}
}

func TestSetUnsetAndAtomicWrite(t *testing.T) {
	object := mustObject(t, `{"format":"json"}`)
	updated, err := Set(*object, "query.sort", model.Array(model.String("-name")))
	if err != nil {
		t.Fatal(err)
	}
	if object.Len() != 1 {
		t.Fatal("Set mutated the original config")
	}
	path := filepath.Join(t.TempDir(), ".filebase", "config.json")
	if err := Write(path, *updated); err != nil {
		t.Fatal(err)
	}
	read, exists, err := Read(path, true)
	if err != nil || !exists || !read.Equal(updated) {
		t.Fatalf("Read after Write = (%v, %v, %v)", read, exists, err)
	}

	unset, changed, err := Unset(*read, "query.sort")
	if err != nil || !changed {
		t.Fatalf("Unset() = (%v, %v), want changed", changed, err)
	}
	if _, exists := unset.Get("query"); exists {
		t.Fatal("Unset did not remove the now-empty query object")
	}
	if _, err := Set(*read, "where", model.String("hidden")); err == nil {
		t.Fatal("Set accepted a non-allowlisted config key")
	}
}

func TestUnsetMissingQueryKeyPreservesEmptyQuery(t *testing.T) {
	object := mustObject(t, `{"query":{}}`)

	updated, changed, err := Unset(*object, "query.sort")
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("Unset() reported a change for a missing query key")
	}
	if !updated.Equal(object) {
		t.Fatalf("Unset() = %v, want unchanged config %v", updated, object)
	}
}

func TestMergeHonorsSourcePrecedenceAndWholeListOverride(t *testing.T) {
	configValues := *mustObject(t, `{
		"format":"json",
		"include":["config/**/*.json"],
		"query":{"select":["id"],"sort":["id"],"limit":8}
	}`)
	globalValues := *mustObject(t, `{
		"include":["global/**/*.json"],
		"query":{"select":["_path"],"limit":4}
	}`)
	commandValues := *mustObject(t, `{
		"cmd":"query",
		"include":["command/**/*.json"],
		"select":["title"]
	}`)

	merged := Merge(configValues, globalValues, commandValues, "query")
	if value, _ := merged.Get("format"); !value.Equal(model.String("json")) {
		t.Fatalf("config format was lost: %v", value)
	}
	for key, want := range map[string][]string{
		"include": {"command/**/*.json"},
		"select":  {"title"},
		"sort":    {"id"},
	} {
		value, ok := merged.Get(key)
		if !ok {
			t.Fatalf("merged %s is missing", key)
		}
		values, ok := value.ArrayValues()
		if !ok {
			t.Fatalf("merged %s is not an array", key)
		}
		got := make([]string, len(values))
		for i, item := range values {
			got[i], _ = item.StringValue()
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("merged %s = %v, want %v", key, got, want)
		}
	}
	if value, _ := merged.Get("limit"); !value.Equal(mustNumber(t, "4")) {
		t.Fatalf("global.query.limit did not override config: %v", value)
	}
	if _, exists := merged.Get("query"); exists {
		t.Fatal("merged effective settings retained nested query container")
	}
}

func mustObject(t *testing.T, input string) *model.OrderedObject {
	t.Helper()
	result, err := (codec.JSONCodec{}).Decode([]byte(input), codec.DecodeOptions{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	return &result.Document.Data
}

func mustNumber(t *testing.T, input string) model.Value {
	t.Helper()
	number, err := model.Number(input)
	if err != nil {
		t.Fatal(err)
	}
	return number
}
