package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
			{"cmd":"update","where":"status = 'draft'","ops":[{"op":"set","path":"status","value":"active"}]},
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
	root := t.TempDir()
	path := filepath.Join(root, "record.json")
	initial := []byte(`{"status":"draft"}`)
	if err := os.WriteFile(path, initial, 0o600); err != nil {
		t.Fatal(err)
	}
	request := `{
		"version":1,
		"global":{"where":"hidden"},
		"commands":[
			{"cmd":"update","ops":[{"op":"set","path":"_path","value":"bad"}]},
			{"cmd":"query","where":"status ="}
		]
	}`
	response := runExec(t, root, request)
	if response.Status != "failed" || len(response.Errors) < 3 || len(response.Results) != 0 {
		t.Fatalf("prevalidation response = %+v", response)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, initial) {
		t.Fatalf("prevalidation modified file: %q", got)
	}
	foundPreciseReservedLocation := false
	for _, responseError := range response.Errors {
		if responseError.Code == "reserved_field" && responseError.At == "commands[0].ops[0].path" {
			foundPreciseReservedLocation = true
		}
	}
	if !foundPreciseReservedLocation {
		t.Fatalf("missing precise reserved-field error: %+v", response.Errors)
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

func TestExecDryRunAndNoOpSkipWrites(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "record.json")
	initial := []byte("{\r\n  \"status\": \"draft\"\r\n}\r\n")
	writeTestFile(t, path, string(initial))
	request := `{
		"version":1,
		"global":{"no_config":true},
		"commands":[{"cmd":"update","all":true,"dry_run":true,"ops":[{"op":"set","path":"status","value":"active"}]}]
	}`
	response := runExec(t, root, request)
	if response.Status != "ok" {
		t.Fatalf("dry-run response = %+v", response)
	}
	var result struct {
		DryRun   bool `json:"dry_run"`
		Matched  int  `json:"matched"`
		Modified int  `json:"modified"`
	}
	if err := json.Unmarshal(response.Results[0], &result); err != nil {
		t.Fatal(err)
	}
	if !result.DryRun || result.Matched != 1 || result.Modified != 1 {
		t.Fatalf("dry-run result = %+v", result)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, initial) {
		t.Fatalf("dry-run wrote file: %q", got)
	}

	noOpRequest := `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","where":"status = 'draft'","ops":[{"op":"set","path":"status","value":"draft"}]}]}`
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
		"commands":[{"cmd":"query"},{"cmd":"query","root":"b.json"}]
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
			request := `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","all":true,"dry_run":` + dryRun + `,"ops":[{"op":"set","path":"k","value":2}]}]}`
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

func TestExecRuntimeFailureReturnsExitCodeOne(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "bad.json"), "{\n")

	code, outputText := runCLI(t, root, "exec", `{"version":1,"global":{"no_config":true},"commands":[{"cmd":"query"}]}`)
	if code != 1 {
		t.Fatalf("runtime failure returned code %d, want 1: %s", code, outputText)
	}
	var response responseEnvelope
	if err := json.Unmarshal([]byte(outputText), &response); err != nil {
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

func TestHelpRemainsAvailableWithoutCompletionCommand(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"config", "--help"}, {"config"}} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			code, outputText := runCLI(t, t.TempDir(), args...)
			if code != 0 || !strings.Contains(outputText, "Usage:") || strings.HasPrefix(strings.TrimSpace(outputText), "{") {
				t.Fatalf("help for %v = code %d, output %q", args, code, outputText)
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
			operation: `{"op":"set","path":"nullable.member","value":1}`,
			wantCode:  "path_conflict",
		},
		{
			name:      "scalar path conflict",
			file:      "record.json",
			data:      `{"scalar":0}`,
			operation: `{"op":"set","path":"scalar.member","value":1}`,
			wantCode:  "path_conflict",
		},
		{
			name:      "target path conflict",
			file:      "record.json",
			data:      `{"target_dir":0}`,
			operation: `{"op":"set","path":"target_dir.member","value":1}`,
			wantCode:  "path_conflict",
		},
		{
			name:      "null value in TOML field named target",
			file:      "target.toml",
			data:      "nullable_target = 0\n",
			operation: `{"op":"set","path":"nullable_target","value":null}`,
			wantCode:  "unsupported_null",
		},
		{
			name:      "rename conflict with null and target in key",
			file:      "record.json",
			data:      `{"source":1,"null_target":2}`,
			operation: `{"op":"rename","from":"source","to":"null_target"}`,
			wantCode:  "rename_conflict",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, test.file), test.data)
			request := fmt.Sprintf(
				`{"version":1,"global":{"no_config":true},"commands":[{"cmd":"update","root":%q,"ops":[%s]}]}`,
				test.file, test.operation,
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
	if code != 0 || !strings.Contains(outputText, `"status":"ok"`) || !strings.Contains(outputText, `"version":"0.1.0"`) {
		t.Fatalf("version output = code %d, %s", code, outputText)
	}
	code, outputText = runCLI(t, "", "-C", filepath.Join(t.TempDir(), "missing"), "config", "show")
	if code == 0 || !strings.Contains(outputText, "invalid_workdir") {
		t.Fatalf("invalid workdir output = code %d, %s", code, outputText)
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
