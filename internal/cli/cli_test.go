package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"filebase/internal/errs"
)

type responseEnvelope struct {
	Status  string            `json:"status"`
	Results []json.RawMessage `json:"results"`
	Errors  []errs.Error      `json:"errors"`
}

func TestExecRunsUpdateThenQuery(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "items", "one.json"), `{"status":"draft","title":"草稿"}`)
	request := `{
		"version":1,
		"global":{"no_config":true},
		"commands":[
			{"cmd":"update","where":"status = 'draft'","ops":["set status = 'active'"]},
			{"cmd":"query","where":"status = 'active'","select":["_path","status","title","missing"]}
		]
	}`

	response := runExec(t, root, request)
	if response.Status != "ok" || len(response.Results) != 2 {
		t.Fatalf("exec response = %+v", response)
	}
	var updateResult struct {
		Matched  int    `json:"matched"`
		Modified int    `json:"modified"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(response.Results[0], &updateResult); err != nil {
		t.Fatal(err)
	}
	if updateResult.Status != "ok" || updateResult.Matched != 1 || updateResult.Modified != 1 {
		t.Fatalf("update result = %+v", updateResult)
	}
	var queryResult struct {
		Total   int              `json:"total"`
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(response.Results[1], &queryResult); err != nil {
		t.Fatal(err)
	}
	if queryResult.Total != 1 || len(queryResult.Records) != 1 {
		t.Fatalf("query result = %+v", queryResult)
	}
	record := queryResult.Records[0]
	if record["_path"] != "items/one.json" || record["status"] != "active" || record["title"] != "草稿" || record["missing"] != nil {
		t.Fatalf("projected record = %#v", record)
	}
}

func TestExecPrevalidationPreventsWritesAndAggregatesErrors(t *testing.T) {
	tests := []struct {
		name       string
		command    string
		config     string
		wantErrors []errs.Error
	}{
		{
			name:    "invalid expression and reserved field",
			command: `{"cmd":"update","include":["record.json"],"where":"status =","ops":["set _path = 'bad'"]}`,
			wantErrors: []errs.Error{
				{Code: "invalid_where", At: "commands[1].where"},
				{Code: "reserved_field", At: "commands[1].ops[0].path"},
			},
		},
		{
			name:       "invalid configuration",
			command:    `{"cmd":"query","config":"invalid-config.json"}`,
			config:     `{"all":true}`,
			wantErrors: []errs.Error{{Code: "invalid_config", At: "invalid-config.json"}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "record.json")
			const initial = `{"status":"draft"}`
			mtime := writeTestFileWithFixedMtime(t, path, initial)
			if test.config != "" {
				writeTestFile(t, filepath.Join(root, "invalid-config.json"), test.config)
			}
			request := fmt.Sprintf(`{
				"version":1,
				"commands":[
					{"cmd":"update","include":["record.json"],"where":"_path = 'record.json'","ops":["set status = 'active'"]},
					%s
				]
			}`, test.command)
			assertExecPrevalidationFailure(t, root, request, test.wantErrors...)
			assertTestFileUnchanged(t, path, initial, mtime)
		})
	}
}

func TestExecDSLPrevalidationRejectsNonStringAndPreventsEarlierWrites(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "record.json")
	const initial = `{"status":"draft"}`
	mtime := writeTestFileWithFixedMtime(t, path, initial)
	request := `{
		"version":1,
		"global":{"no_config":true},
		"commands":[
			{"cmd":"update","include":["record.json"],"where":"_path = 'record.json'","ops":["set status = 'active'"]},
			{"cmd":"update","include":["record.json"],"where":"_path = 'record.json'","ops":["set status = 'invalid'",false]}
		]
	}`
	assertExecPrevalidationFailure(t, root, request, errs.Error{
		Code: "invalid_arg",
		At:   "commands[1].ops[1]",
	})
	assertTestFileUnchanged(t, path, initial, mtime)

	assertExecPrevalidationFailure(t, root,
		`{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","include":["record.json"],"where":"_path = 'record.json'","ops":{}}]}`,
		errs.Error{Code: "invalid_arg", At: "commands[0].ops"},
	)
}

func TestExecAndConfigRejectRemovedRootParameter(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "record.json")
	const initial = `{"status":"draft"}`
	mtime := writeTestFileWithFixedMtime(t, path, initial)

	assertExecPrevalidationFailure(t, root, `{
		"version":1,
		"global":{"root":"items"},
		"commands":[{"cmd":"query"}]
	}`, errs.Error{Code: "forbidden_field", At: "global.root"})

	assertExecPrevalidationFailure(t, root, `{
		"version":1,
		"commands":[
			{"cmd":"update","all":true,"ops":["set status = 'active'"]},
			{"cmd":"query","root":"items"}
		]
	}`, errs.Error{Code: "forbidden_field", At: "commands[1].root"})
	assertTestFileUnchanged(t, path, initial, mtime)

	code, outputText := runCLI(t, root, "config", "show", "--root", "sub")
	if code != 1 {
		t.Fatalf("config show --root returned code %d, want 1: %s", code, outputText)
	}
	var response responseEnvelope
	if err := json.Unmarshal([]byte(outputText), &response); err != nil {
		t.Fatalf("decode config --root error %q: %v", outputText, err)
	}
	if response.Status != "failed" || len(response.Errors) != 1 || response.Errors[0].Code != errs.CodeInvalidArg {
		t.Fatalf("config --root response = %+v", response)
	}
}

func TestExecSingleFileUpdateViaIncludeAndWherePath(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".filebase", "config.json"), `{"exclude":["ignored/**"]}`)
	todoPath := filepath.Join(root, "notes", "todo.json")
	otherPath := filepath.Join(root, "notes", "other.json")
	skipPath := filepath.Join(root, "ignored", "skip.json")
	writeTestFile(t, todoPath, `{"status":"draft"}`)
	otherMtime := writeTestFileWithFixedMtime(t, otherPath, `{"status":"draft"}`)
	skipMtime := writeTestFileWithFixedMtime(t, skipPath, `{"status":"draft"}`)

	response := runExec(t, root, `{
		"version":1,
		"commands":[
			{"cmd":"update","include":["notes/todo.json"],"where":"_path = 'notes/todo.json'","ops":["set status = 'done'"]},
			{"cmd":"update","include":["ignored/skip.json"],"where":"_path = 'ignored/skip.json'","ops":["set status = 'done'"]}
		]
	}`)
	if response.Status != "ok" || len(response.Results) != 2 {
		t.Fatalf("single-file update response = %+v", response)
	}
	var first, second struct {
		Matched  int `json:"matched"`
		Modified int `json:"modified"`
	}
	if err := json.Unmarshal(response.Results[0], &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(response.Results[1], &second); err != nil {
		t.Fatal(err)
	}
	if first.Matched != 1 || first.Modified != 1 || second.Matched != 0 || second.Modified != 0 {
		t.Fatalf("single-file update results = (%+v, %+v)", first, second)
	}
	todoData, err := os.ReadFile(todoPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(todoData), `"status": "done"`) {
		t.Fatalf("todo.json contents = %s", todoData)
	}
	assertTestFileUnchanged(t, otherPath, `{"status":"draft"}`, otherMtime)
	assertTestFileUnchanged(t, skipPath, `{"status":"draft"}`, skipMtime)
}

func TestExecDSLOperationsApplyInOrder(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "record.json")
	writeTestFile(t, path, `{"status":"draft","obsolete":true,"to":"moved","with":null}`)
	request := `{
		"version":1,
		"global":{"no_config":true},
		"commands":[{"cmd":"update","include":["record.json"],"where":"_path = 'record.json'","ops":[
			"set status = 'review'",
			"add status = 'ignored'",
			"add with = 'ignored'",
			"unset obsolete",
			"set meta.items = ['a,b', \"with overwrite\", null, []]",
			"rename to to with with overwrite"
		]}]
	}`
	response := runExec(t, root, request)
	if response.Status != "ok" {
		t.Fatalf("DSL update response = %+v", response)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		Status string `json:"status"`
		With   string `json:"with"`
		Meta   struct {
			Items []any `json:"items"`
		} `json:"meta"`
		Obsolete any `json:"obsolete"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	if record.Status != "review" || record.With != "moved" || len(record.Meta.Items) != 4 ||
		record.Meta.Items[0] != "a,b" || record.Meta.Items[1] != "with overwrite" ||
		record.Meta.Items[2] != nil || record.Meta.Items[3] == nil || record.Obsolete != nil {
		t.Fatalf("updated record = %+v", record)
	}
}

func TestExecDSLReportsSyntaxColumnAndSupportsEmptyOps(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "record.json"), `{"status":"draft"}`)
	invalid := runExec(t, root, `{
		"version":1,
		"global":{"no_config":true},
		"commands":[{"cmd":"update","include":["record.json"],"where":"_path = 'record.json'","ops":["set café = 1 extra"]}]
	}`)
	if invalid.Status != "failed" || len(invalid.Errors) != 1 ||
		invalid.Errors[0].Code != "invalid_ops" || invalid.Errors[0].At != "commands[0].ops[0]" ||
		!strings.Contains(invalid.Errors[0].Msg, "column 14") {
		t.Fatalf("invalid DSL response = %+v", invalid)
	}

	empty := runExec(t, root, `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","include":["record.json"],"where":"_path = 'record.json'","ops":[]}]}`)
	if empty.Status != "ok" {
		t.Fatalf("empty operations response = %+v", empty)
	}
}

func TestExecDSLRenameOverwriteWithNullTarget(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "record.json")
	const initial = `{"source":"replacement","target":null}`
	mtime := writeTestFileWithFixedMtime(t, path, initial)

	conflict := runExec(t, root, `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","include":["record.json"],"where":"_path = 'record.json'","ops":["rename source to target"]}]}`)
	if conflict.Status != "failed" || len(conflict.Results) != 1 {
		t.Fatalf("rename conflict response = %+v", conflict)
	}
	var result struct {
		Errors []errs.Error `json:"errors"`
	}
	if err := json.Unmarshal(conflict.Results[0], &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Errors) != 1 || result.Errors[0].Code != "rename_conflict" {
		t.Fatalf("rename conflict errors = %+v", result.Errors)
	}
	assertTestFileUnchanged(t, path, initial, mtime)

	overwritten := runExec(t, root, `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","include":["record.json"],"where":"_path = 'record.json'","ops":["rename source to target with overwrite"]}]}`)
	if overwritten.Status != "ok" {
		t.Fatalf("rename overwrite response = %+v", overwritten)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"target": "replacement"`) || strings.Contains(string(data), `"source"`) {
		t.Fatalf("renamed file contents = %s", data)
	}
}

func TestExecPrevalidationReportsEachGlobalField(t *testing.T) {
	root := t.TempDir()
	response := runExec(t, root, `{
		"version":1,
		"global":{"where":"status = 'ready'","query":{"where":"status = 'ready'","limit":-1}},
		"commands":[{"cmd":"query"}]
	}`)
	if response.Status != "failed" {
		t.Fatalf("response status = %s", response.Status)
	}
	found := map[string]bool{}
	for _, responseError := range response.Errors {
		found[responseError.At] = true
	}
	for _, at := range []string{"global.where", "global.query.where", "global.query.limit"} {
		if !found[at] {
			t.Errorf("missing global validation error at %q: %+v", at, response.Errors)
		}
	}
}

func TestExecRejectsDirectoryUpdateWithoutFilter(t *testing.T) {
	for _, test := range []struct {
		name  string
		where string
	}{
		{name: "omitted where"},
		{name: "empty where array", where: `,"where":[]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "record.json")
			const initial = `{"status":"draft"}`
			mtime := writeTestFileWithFixedMtime(t, path, initial)
			request := fmt.Sprintf(`{
				"version":1,
				"commands":[{"cmd":"update","ops":["set status = 'active'"]%s}]
			}`, test.where)
			assertExecPrevalidationFailure(t, root, request, errs.Error{Code: "missing_filter", At: "commands[0]"})
			assertTestFileUnchanged(t, path, initial, mtime)
		})
	}
}

func TestExecDryRunAndNoOpSkipWrites(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "record.json")
	initial := []byte("{\r\n  \"status\": \"draft\"\r\n}\r\n")
	writeTestFile(t, path, string(initial))
	request := `{
		"version":1,
		"global":{"no_config":true},
		"commands":[
			{"cmd":"update","all":true,"dry_run":true,"ops":["set status = 'active'"]},
			{"cmd":"update","where":"status = 'draft'","dry_run":true,"ops":["set status = 'draft'"]},
			{"cmd":"update","where":"status = 'missing'","dry_run":true,"ops":["set status = 'active'"]}
		]
	}`
	response := runExec(t, root, request)
	if response.Status != "ok" || len(response.Results) != 3 {
		t.Fatalf("dry-run response = %+v", response)
	}
	for i, want := range []struct {
		matched   int
		modified  int
		unchanged int
	}{
		{matched: 1, modified: 1},
		{matched: 1, unchanged: 1},
		{matched: 0},
	} {
		var result struct {
			DryRun    bool            `json:"dry_run"`
			Matched   int             `json:"matched"`
			Modified  int             `json:"modified"`
			Unchanged int             `json:"unchanged"`
			Changes   json.RawMessage `json:"changes"`
		}
		if err := json.Unmarshal(response.Results[i], &result); err != nil {
			t.Fatal(err)
		}
		if !result.DryRun || result.Matched != want.matched || result.Modified != want.modified || result.Unchanged != want.unchanged {
			t.Errorf("dry-run result %d = %s, want counters %+v", i, response.Results[i], want)
		}
		if hasChanges := result.Changes != nil; hasChanges != (want.modified > 0) {
			t.Errorf("dry-run result %d has changes = %t: %s", i, hasChanges, response.Results[i])
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, initial) {
		t.Fatalf("dry-run wrote file: %q", got)
	}

	noOpRequest := `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","where":"status = 'draft'","ops":["set status = 'draft'"]}]}`
	response = runExec(t, root, noOpRequest)
	var noOp struct {
		Modified  int `json:"modified"`
		Unchanged int `json:"unchanged"`
	}
	if err := json.Unmarshal(response.Results[0], &noOp); err != nil {
		t.Fatal(err)
	}
	if noOp.Modified != 0 || noOp.Unchanged != 1 {
		t.Fatalf("no-op result = %+v", noOp)
	}
	got, err = os.ReadFile(path)
	if err != nil || !bytes.Equal(got, initial) {
		t.Fatalf("no-op changed file: %q, err=%v", got, err)
	}
}

func TestExecStrictFailureSkipsLaterCommands(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "a.json"), `[]`)
	writeTestFile(t, filepath.Join(root, "b.json"), `{"name":"ok"}`)
	request := `{
		"version":1,
		"global":{"no_config":true,"strict":true},
		"commands":[{"cmd":"query"},{"cmd":"query","include":["b.json"]}]
	}`
	response := runExec(t, root, request)
	if response.Status != "failed" || len(response.Results) != 2 {
		t.Fatalf("strict response = %+v", response)
	}
	var first struct {
		Status  string       `json:"status"`
		Total   int          `json:"total"`
		Records []any        `json:"records"`
		Errors  []errs.Error `json:"errors"`
	}
	if err := json.Unmarshal(response.Results[0], &first); err != nil {
		t.Fatal(err)
	}
	var second struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(response.Results[1], &second); err != nil {
		t.Fatal(err)
	}
	if first.Status != "failed" || first.Total != 0 || len(first.Records) != 0 || second.Status != "skipped" {
		t.Fatalf("strict command results = (%+v, %+v)", first, second)
	}
	var firstFields map[string]json.RawMessage
	if err := json.Unmarshal(response.Results[0], &firstFields); err != nil {
		t.Fatal(err)
	}
	if _, ok := firstFields["records"]; !ok {
		t.Fatalf("non-count strict failure omitted records: %s", response.Results[0])
	}
}

func TestExecBatchUpdateWithMalformedFile(t *testing.T) {
	for _, test := range []struct {
		name            string
		strict          bool
		wantMatched     int
		wantModified    int
		wantQueryStatus string
	}{
		{name: "strict stops before writing", strict: true, wantMatched: 1, wantQueryStatus: "skipped"},
		{name: "non-strict updates valid files", wantMatched: 2, wantModified: 2, wantQueryStatus: "ok"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			firstPath := filepath.Join(root, "a.json")
			badPath := filepath.Join(root, "m.json")
			lastPath := filepath.Join(root, "z.json")
			const initial = `{"status":"draft"}`
			const malformed = "{\n"
			firstMtime := writeTestFileWithFixedMtime(t, firstPath, initial)
			badMtime := writeTestFileWithFixedMtime(t, badPath, malformed)
			lastMtime := writeTestFileWithFixedMtime(t, lastPath, initial)

			request := fmt.Sprintf(`{
				"version":1,
				"commands":[
					{"cmd":"update","all":true,"strict":%t,"ops":["set status = 'active'"]},
					{"cmd":"query","include":["a.json","z.json"],"where":"status = 'active'","count":true}
				]
			}`, test.strict)
			response := runExec(t, root, request)
			if response.Status != "failed" || len(response.Results) != 2 {
				t.Fatalf("batch update response = %+v", response)
			}
			var update struct {
				Status   string       `json:"status"`
				Matched  int          `json:"matched"`
				Modified int          `json:"modified"`
				Failed   int          `json:"failed"`
				Errors   []errs.Error `json:"errors"`
			}
			if err := json.Unmarshal(response.Results[0], &update); err != nil {
				t.Fatal(err)
			}
			if update.Status != "failed" || update.Matched != test.wantMatched || update.Modified != test.wantModified || update.Failed != 1 {
				t.Fatalf("batch update result = %+v, want matched=%d modified=%d failed=1", update, test.wantMatched, test.wantModified)
			}
			if len(update.Errors) != 1 || update.Errors[0].At != "m.json" || update.Errors[0].Code != "parse_error" {
				t.Fatalf("batch update errors = %+v, want a parse error at m.json", update.Errors)
			}
			assertTestFileUnchanged(t, badPath, malformed, badMtime)
			if test.strict {
				assertTestFileUnchanged(t, firstPath, initial, firstMtime)
				assertTestFileUnchanged(t, lastPath, initial, lastMtime)
			}

			var query struct {
				Cmd    string `json:"cmd"`
				Status string `json:"status"`
				Total  int    `json:"total"`
			}
			if err := json.Unmarshal(response.Results[1], &query); err != nil {
				t.Fatal(err)
			}
			if query.Cmd != "query" || query.Status != test.wantQueryStatus || query.Total != test.wantModified {
				t.Fatalf("following query = %+v, want status=%s and %d updated records", query, test.wantQueryStatus, test.wantModified)
			}
		})
	}
}

func TestExecCountFailureOmitsRecords(t *testing.T) {
	tests := []struct {
		name       string
		skipAsRoot bool
		setup      func(*testing.T, string)
	}{
		{
			name: "strict parse failure",
			setup: func(t *testing.T, root string) {
				writeTestFile(t, filepath.Join(root, "bad.json"), "{\n")
			},
		},
		{
			name:       "directory scan failure",
			skipAsRoot: true,
			setup: func(t *testing.T, root string) {
				unreadableDir := filepath.Join(root, "unreadable")
				if err := os.Mkdir(unreadableDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(unreadableDir, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					_ = os.Chmod(unreadableDir, 0o700)
				})
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.skipAsRoot && os.Geteuid() == 0 {
				t.Skip("root can traverse directories without read permissions")
			}
			root := t.TempDir()
			test.setup(t, root)
			response := runExec(t, root, `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"query","strict":true,"count":true}]}`)
			if response.Status != "failed" || len(response.Results) != 1 {
				t.Fatalf("count failure response = %+v", response)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(response.Results[0], &fields); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"cmd", "status", "total", "errors"} {
				if _, ok := fields[key]; !ok {
					t.Errorf("count failure omitted %q: %s", key, response.Results[0])
				}
			}
			if _, ok := fields["records"]; ok {
				t.Errorf("count failure included records: %s", response.Results[0])
			}
			if len(fields) != 4 {
				t.Errorf("count failure fields = %v, want only cmd, status, total, errors", fields)
			}
		})
	}
}

func TestExecUpdateScanFailureReportsDryRun(t *testing.T) {
	tests := []struct {
		name        string
		dryRun      bool
		wantDryRun  bool
		wantPresent bool
	}{
		{name: "dry run", dryRun: true, wantDryRun: true, wantPresent: true},
		{name: "not dry run"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root can traverse directories without read permissions")
			}
			root := t.TempDir()
			unreadableDir := filepath.Join(root, "unreadable")
			if err := os.Mkdir(unreadableDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(unreadableDir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = os.Chmod(unreadableDir, 0o700)
			})

			dryRun := "false"
			if test.dryRun {
				dryRun = "true"
			}
			request := `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","all":true,"dry_run":` + dryRun + `,"ops":["set k = 2"]}]}`
			response := runExec(t, root, request)
			if response.Status != "failed" || len(response.Results) != 1 {
				t.Fatalf("scan failure response = %+v", response)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(response.Results[0], &fields); err != nil {
				t.Fatal(err)
			}
			var errors []errs.Error
			if err := json.Unmarshal(fields["errors"], &errors); err != nil {
				t.Fatal(err)
			}
			if len(errors) == 0 || errors[0].Code != "io_error" {
				t.Fatalf("scan errors = %+v, want io_error", errors)
			}
			rawDryRun, present := fields["dry_run"]
			if present != test.wantPresent {
				t.Fatalf("dry_run field presence = %t, want %t: %s", present, test.wantPresent, response.Results[0])
			}
			if present {
				var got bool
				if err := json.Unmarshal(rawDryRun, &got); err != nil {
					t.Fatal(err)
				}
				if got != test.wantDryRun {
					t.Errorf("dry_run = %t, want %t", got, test.wantDryRun)
				}
			}
		})
	}
}

func TestExecNonStrictQueryReturnsValidRecordsAndErrors(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "good.json"), `{"name":"valid"}`)
	writeTestFile(t, filepath.Join(root, "bad.yaml"), "name: [broken\n")
	response := runExec(t, root, `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"query"}]}`)
	if response.Status != "failed" {
		t.Fatalf("response status = %s", response.Status)
	}
	var result struct {
		Status  string           `json:"status"`
		Total   int              `json:"total"`
		Records []map[string]any `json:"records"`
		Errors  []errs.Error     `json:"errors"`
	}
	if err := json.Unmarshal(response.Results[0], &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "failed" || result.Total != 1 || len(result.Records) != 1 || len(result.Errors) != 1 || result.Errors[0].At != "bad.yaml" {
		t.Fatalf("partial query result = %+v", result)
	}
}

func TestExecRuntimeFailureProcessOutput(t *testing.T) {
	name := "filebase"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	build := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-o", binary, "../../cmd/filebase")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build filebase: %v\n%s", err, out)
	}

	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "bad.json"), "{\n")
	request := `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"query"}]}`
	command := exec.CommandContext(t.Context(), binary, "-C", root, "exec", request)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 1 {
		t.Fatalf("expected exit code 1, got %v (stdout %q, stderr %q)", err, stdout.String(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected empty stderr, got %q", stderr.String())
	}
	outputText := stdout.String()
	if strings.Count(outputText, "\n") != 1 || !strings.HasSuffix(outputText, "\n") {
		t.Fatalf("expected one newline-terminated JSON line, got %q", outputText)
	}
	var response responseEnvelope
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		t.Fatalf("decode runtime failure response %q: %v", outputText, err)
	}
	if response.Status != "failed" || len(response.Results) != 1 || len(response.Errors) != 0 {
		t.Fatalf("runtime failure response = %+v", response)
	}
}

func TestConfigCommandsAndNoWriteOnInvalidSet(t *testing.T) {
	root := t.TempDir()
	code, outputText := runCLI(t, root, "config", "show")
	var show struct {
		Status string         `json:"status"`
		Path   string         `json:"path"`
		Exists bool           `json:"exists"`
		Config map[string]any `json:"config"`
	}
	if code != 0 || json.Unmarshal([]byte(outputText), &show) != nil || show.Status != "ok" || show.Exists || len(show.Config) != 0 {
		t.Fatalf("config show = code %d, output %s", code, outputText)
	}
	if _, err := os.Stat(filepath.Join(root, ".filebase")); !os.IsNotExist(err) {
		t.Fatalf("config show created config directory: %v", err)
	}

	code, outputText = runCLI(t, root, "config", "set", "--verbose", "format=json", `include=["data/**/*.json"]`, `query.sort=["-name"]`)
	if code != 0 {
		t.Fatalf("config set failed: %s", outputText)
	}
	var setResult struct {
		Status  string `json:"status"`
		Changed bool   `json:"changed"`
		Changes []any  `json:"changes"`
	}
	if err := json.Unmarshal([]byte(outputText), &setResult); err != nil || setResult.Status != "ok" || !setResult.Changed || len(setResult.Changes) != 3 {
		t.Fatalf("config set output = %s, err=%v", outputText, err)
	}
	configPath := filepath.Join(root, ".filebase", "config.json")
	before, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}

	code, outputText = runCLI(t, root, "config", "set", "where=status")
	if code == 0 || !strings.Contains(outputText, "where") {
		t.Fatalf("invalid config set = code %d, output %s", code, outputText)
	}
	after, err := os.ReadFile(configPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("invalid config set modified config: err=%v", err)
	}

	code, outputText = runCLI(t, root, "config", "get", "query.sort")
	if code != 0 || !strings.Contains(outputText, `"value":["-name"]`) {
		t.Fatalf("config get = code %d, output %s", code, outputText)
	}
	code, outputText = runCLI(t, root, "config", "unset", "--dry-run", "query.sort")
	if code != 0 || !strings.Contains(outputText, `"dry_run":true`) || !strings.Contains(outputText, `"changed":true`) {
		t.Fatalf("config unset dry-run = code %d, output %s", code, outputText)
	}
	after, err = os.ReadFile(configPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("config unset dry-run wrote config: err=%v", err)
	}
}

func TestUnknownConfigActionReturnsStructuredError(t *testing.T) {
	code, outputText := runCLI(t, t.TempDir(), "config", "bogus")
	if code != 1 {
		t.Fatalf("unknown config action returned code %d, want 1: %s", code, outputText)
	}
	if strings.Contains(strings.TrimSpace(outputText), "\n") {
		t.Fatalf("unknown config action output is not a single line: %q", outputText)
	}
	var response responseEnvelope
	if err := json.Unmarshal([]byte(outputText), &response); err != nil {
		t.Fatalf("decode unknown config action response %q: %v", outputText, err)
	}
	if response.Status != "failed" || len(response.Errors) != 1 || response.Errors[0].Code != errs.CodeInvalidArg {
		t.Fatalf("unknown config action response = %+v", response)
	}
}

func TestCompletionCommandIsRejectedAsUnknown(t *testing.T) {
	code, outputText := runCLI(t, t.TempDir(), "completion", "zsh")
	if code != 1 {
		t.Fatalf("completion command returned code %d, want 1: %s", code, outputText)
	}
	if strings.Contains(strings.TrimSpace(outputText), "\n") {
		t.Fatalf("completion command output is not a single line: %q", outputText)
	}
	var response responseEnvelope
	if err := json.Unmarshal([]byte(outputText), &response); err != nil {
		t.Fatalf("decode completion command response %q: %v", outputText, err)
	}
	if response.Status != "failed" || len(response.Errors) != 1 {
		t.Fatalf("completion command response = %+v", response)
	}
}

func TestHelpShowsRequestedUsage(t *testing.T) {
	cases := []struct {
		args  []string
		usage string
	}{
		{args: []string{"--help"}, usage: "filebase [flags]"},
		{args: []string{"config", "--help"}, usage: "filebase config [flags]"},
		{args: []string{"help", "config", "show"}, usage: "filebase config show [flags]"},
	}
	for _, test := range cases {
		t.Run(strings.Join(test.args, "_"), func(t *testing.T) {
			code, outputText := runCLI(t, t.TempDir(), test.args...)
			if code != 0 || !strings.Contains(outputText, "Usage:\n  "+test.usage+"\n") || strings.HasPrefix(strings.TrimSpace(outputText), "{") {
				t.Fatalf("help for %v = code %d, output %q, want usage %q", test.args, code, outputText, test.usage)
			}
		})
	}
}

func TestBareCommandsAndUnknownHelpTopicsReturnStructuredError(t *testing.T) {
	cases := []struct {
		name           string
		args           []string
		wantHelpPrompt bool
	}{
		{name: "bare_root", args: []string{}, wantHelpPrompt: true},
		{name: "bare_config", args: []string{"config"}, wantHelpPrompt: true},
		{name: "help_bogus", args: []string{"help", "bogus"}},
		{name: "help_config_bogus", args: []string{"help", "config", "bogus"}},
		{name: "help_exec_bogus", args: []string{"help", "exec", "bogus"}},
		{name: "help_config_show_extra", args: []string{"help", "config", "show", "extra"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, outputText := runCLI(t, t.TempDir(), tc.args...)
			if code != 1 {
				t.Fatalf("%s returned code %d, want 1: %s", tc.name, code, outputText)
			}
			if strings.Contains(strings.TrimSpace(outputText), "\n") {
				t.Fatalf("%s output is not a single line: %q", tc.name, outputText)
			}
			var response responseEnvelope
			if err := json.Unmarshal([]byte(outputText), &response); err != nil {
				t.Fatalf("decode %s response %q: %v", tc.name, outputText, err)
			}
			if response.Status != "failed" || len(response.Errors) != 1 {
				t.Fatalf("%s response = %+v", tc.name, response)
			}
			errItem := response.Errors[0]
			if errItem.Code != errs.CodeInvalidArg || errItem.At != "args" {
				t.Fatalf("%s error = %+v, want code=%q at=%q", tc.name, errItem, errs.CodeInvalidArg, "args")
			}
			if tc.wantHelpPrompt && !strings.Contains(errItem.Msg, "--help") {
				t.Fatalf("%s error msg %q does not mention --help", tc.name, errItem.Msg)
			}
		})
	}
}

func TestExecReadsRequestFromStdin(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "record.json"), `{"name":"from stdin"}`)
	request := `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"query"}]}`
	code, outputText := runCLIWithInput(t, root, request, "exec", "-")
	if code != 0 {
		t.Fatalf("exec from stdin returned code %d: %s", code, outputText)
	}
	var response responseEnvelope
	if err := json.Unmarshal([]byte(outputText), &response); err != nil {
		t.Fatalf("decode stdin response %q: %v", outputText, err)
	}
	if response.Status != "ok" || len(response.Results) != 1 {
		t.Fatalf("stdin response = %+v", response)
	}
}

func TestExecQuerySupportsAllStructuredFormats(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "a.json"), `{"name":"JSON"}`)
	writeTestFile(t, filepath.Join(root, "b.md"), "---\nname: Markdown\n---\n# body\n")
	writeTestFile(t, filepath.Join(root, "c.yaml"), "name: YAML\n")
	writeTestFile(t, filepath.Join(root, "d.toml"), "name = \"TOML\"\n")
	response := runExec(t, root, `{
		"version":1,
		"global":{"no_config":true},
		"commands":[{"cmd":"query","select":["_path","_format","name"],"sort":["_path"]}]
	}`)
	if response.Status != "ok" || len(response.Results) != 1 {
		t.Fatalf("query response = %+v", response)
	}
	var result struct {
		Total   int              `json:"total"`
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(response.Results[0], &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 4 || len(result.Records) != 4 {
		t.Fatalf("cross-format query result = %+v", result)
	}
	want := []struct{ path, format, name string }{
		{"a.json", "json", "JSON"},
		{"b.md", "md-frontmatter", "Markdown"},
		{"c.yaml", "yaml", "YAML"},
		{"d.toml", "toml", "TOML"},
	}
	for index, record := range result.Records {
		if record["_path"] != want[index].path || record["_format"] != want[index].format || record["name"] != want[index].name {
			t.Errorf("record %d = %#v, want %+v", index, record, want[index])
		}
	}
}

func TestExecUpdateErrorCodesUseTypedErrors(t *testing.T) {
	tests := []struct {
		name      string
		file      string
		data      string
		operation string
		wantCode  string
	}{
		{
			name:      "nullable path conflict",
			file:      "record.json",
			data:      `{"nullable":0}`,
			operation: `set nullable.member = 1`,
			wantCode:  "path_conflict",
		},
		{
			name:      "target path conflict",
			file:      "record.json",
			data:      `{"target_dir":0}`,
			operation: `set target_dir.member = 1`,
			wantCode:  "path_conflict",
		},
		{
			name:      "null value in TOML field named target",
			file:      "target.toml",
			data:      "nullable_target = 0\n",
			operation: `set nullable_target = null`,
			wantCode:  "unsupported_null",
		},
		{
			name:      "rename conflict with null and target in key",
			file:      "record.json",
			data:      `{"source":1,"null_target":2}`,
			operation: `rename source to null_target`,
			wantCode:  "rename_conflict",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, test.file), test.data)
			request := fmt.Sprintf(
				`{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","include":[%q],"where":"_path = '%s'","ops":[%q]}]}`,
				test.file, test.file, test.operation,
			)
			response := runExec(t, root, request)
			if response.Status != "failed" || len(response.Results) != 1 {
				t.Fatalf("update response = %+v", response)
			}
			var result struct {
				Errors []errs.Error `json:"errors"`
			}
			if err := json.Unmarshal(response.Results[0], &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Errors) != 1 || string(result.Errors[0].Code) != test.wantCode {
				t.Fatalf("update errors = %+v, want code %q", result.Errors, test.wantCode)
			}
		})
	}
}

func TestExecAppliesProjectConfigAndCanDisableIt(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".filebase", "config.json"), `{"format":"json","query":{"select":["name"]}}`)
	writeTestFile(t, filepath.Join(root, "a.json"), `{"name":"JSON"}`)
	writeTestFile(t, filepath.Join(root, "b.yaml"), "name: YAML\n")

	response := runExec(t, root, `{"version":1,"commands":[{"cmd":"query"}]}`)
	if response.Status != "ok" {
		t.Fatalf("configured query response = %+v", response)
	}
	var configured struct {
		Total   int              `json:"total"`
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(response.Results[0], &configured); err != nil {
		t.Fatal(err)
	}
	if configured.Total != 1 || len(configured.Records) != 1 || configured.Records[0]["name"] != "JSON" || len(configured.Records[0]) != 1 {
		t.Fatalf("configured query result = %+v", configured)
	}

	response = runExec(t, root, `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"query"}]}`)
	var unconfigured struct {
		Total int `json:"total"`
	}
	if err := json.Unmarshal(response.Results[0], &unconfigured); err != nil {
		t.Fatal(err)
	}
	if response.Status != "ok" || unconfigured.Total != 2 {
		t.Fatalf("no_config query response = %+v", response)
	}
}

func TestWorkdirAndVersionOutput(t *testing.T) {
	code, outputText := runCLI(t, t.TempDir(), "--version")
	if code != 0 || !strings.Contains(outputText, `"status":"ok"`) || !strings.Contains(outputText, fmt.Sprintf(`"version":%q`, version)) {
		t.Fatalf("version output = code %d, %s", code, outputText)
	}
	code, outputText = runCLI(t, "", "-C", filepath.Join(t.TempDir(), "missing"), "config", "show")
	if code == 0 || !strings.Contains(outputText, "invalid_workdir") {
		t.Fatalf("invalid workdir output = code %d, %s", code, outputText)
	}
}

func assertExecPrevalidationFailure(t *testing.T, root, request string, wantErrors ...errs.Error) {
	t.Helper()
	code, outputText := runCLI(t, root, "exec", request)
	var response struct {
		Status  string          `json:"status"`
		Results json.RawMessage `json:"results"`
		Errors  []errs.Error    `json:"errors"`
	}
	if err := json.Unmarshal([]byte(outputText), &response); err != nil {
		t.Fatalf("decode prevalidation response %q: %v", outputText, err)
	}
	if code != 1 || response.Status != "failed" || response.Results != nil || len(response.Errors) != len(wantErrors) {
		t.Fatalf("prevalidation returned code %d and output %s, want failure without results and %d errors", code, outputText, len(wantErrors))
	}
	for _, want := range wantErrors {
		if !slices.ContainsFunc(response.Errors, func(got errs.Error) bool {
			return got.Code == want.Code && got.At == want.At
		}) {
			t.Errorf("missing error %q at %q in %s", want.Code, want.At, outputText)
		}
	}
}

func runExec(t *testing.T, root, request string) responseEnvelope {
	t.Helper()
	code, outputText := runCLI(t, root, "exec", request)
	var response responseEnvelope
	if err := json.Unmarshal([]byte(outputText), &response); err != nil {
		t.Fatalf("decode exec response %q: %v", outputText, err)
	}
	wantCode := 0
	if response.Status == "failed" {
		wantCode = 1
	}
	if code != wantCode {
		t.Fatalf("exec returned code %d, want %d: %s", code, wantCode, outputText)
	}
	return response
}

func runCLI(t *testing.T, workdir string, args ...string) (int, string) {
	return runCLIWithInput(t, workdir, "", args...)
}

func runCLIWithInput(t *testing.T, workdir, input string, args ...string) (int, string) {
	t.Helper()
	if workdir != "" {
		args = append([]string{"-C", workdir}, args...)
	}
	var stdout bytes.Buffer
	code, err := Execute(args, strings.NewReader(input), &stdout)
	if err != nil {
		t.Fatalf("Execute(%v): %v", args, err)
	}
	return code, stdout.String()
}

func writeTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeTestFileWithFixedMtime(t *testing.T, path, contents string) time.Time {
	t.Helper()
	writeTestFile(t, path, contents)
	fixedTime := time.Date(2020, time.January, 2, 3, 4, 6, 0, time.UTC)
	if err := os.Chtimes(path, fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

func assertTestFileUnchanged(t *testing.T, path, want string, wantMtime time.Time) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s contents = %q, want original bytes %q", path, got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(wantMtime) {
		t.Errorf("%s modification time = %v, want %v", path, info.ModTime(), wantMtime)
	}
}
