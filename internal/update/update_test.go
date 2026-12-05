package update

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"filebase/internal/codec"
	"filebase/internal/model"
)

func TestApplyOrderedOperationsAndChangeDetails(t *testing.T) {
	document := mustDocument(t, `{"status":"draft","obsolete":true,"author_name":"Ada","meta":{"existing":1}}`)
	operations := []Operation{
		{Op: "set", Path: "status", Value: model.String("active"), HasValue: true},
		{Op: "add", Path: "status", Value: model.String("ignored"), HasValue: true},
		{Op: "unset", Path: "obsolete"},
		{Op: "rename", From: "author_name", To: "meta.name"},
		{Op: "set", Path: "meta.flag", Value: model.Bool(true), HasValue: true},
	}

	updated, changes, modified, err := Apply(document, operations)
	if err != nil {
		t.Fatal(err)
	}
	if !modified || len(changes) != 4 {
		t.Fatalf("Apply() modified=%v, changes=%d; want true and 4", modified, len(changes))
	}
	if got, want := updated.Data.Keys(), []string{"status", "meta"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("top-level key order = %v, want %v", got, want)
	}
	if _, exists, _ := updated.Data.GetPath("author_name"); exists {
		t.Fatal("rename left the source field in place")
	}
	if got, exists, _ := updated.Data.GetPath("meta.name"); !exists || !got.Equal(model.String("Ada")) {
		t.Fatalf("moved value = (%v, %v), want Ada", got, exists)
	}
	if string(changes[0].Old) != `"draft"` || string(changes[0].New) != `"active"` {
		t.Fatalf("set change = %+v", changes[0])
	}
	if string(changes[1].Old) != "true" || changes[2].From != "author_name" {
		t.Fatalf("unset/rename changes = %+v", changes[1:3])
	}
	if len(document.Data.Keys()) != 4 {
		t.Fatal("Apply mutated the original document")
	}
}

func TestApplyRenameOverwritePreservesSourcePosition(t *testing.T) {
	document := mustDocument(t, `{"old":1,"destination":2,"last":3}`)
	updated, changes, modified, err := Apply(document, []Operation{
		{Op: "rename", From: "old", To: "destination", Overwrite: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !modified || len(changes) != 1 {
		t.Fatalf("Apply() modified=%v, changes=%d", modified, len(changes))
	}
	if got, want := updated.Data.Keys(), []string{"destination", "last"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("renamed key order = %v, want %v", got, want)
	}
	if string(changes[0].Old) != "2" {
		t.Fatalf("overwrite change old value = %s, want overwritten destination value 2", changes[0].Old)
	}
}

func TestApplyRejectsConflictsAndReservedMetadata(t *testing.T) {
	document := mustDocument(t, `{"scalar":"text","name":"item"}`)
	_, _, _, err := Apply(document, []Operation{
		{Op: "set", Path: "scalar.child", Value: model.String("x"), HasValue: true},
	})
	if err == nil {
		t.Fatal("set through scalar path succeeded")
	}
	for _, operation := range []Operation{
		{Op: "set", Path: "_path", Value: model.String("x"), HasValue: true},
		{Op: "unset", Path: "_format"},
		{Op: "rename", From: "name", To: "_name"},
		{Op: "rename", From: "a", To: "a.child"},
		{Op: "rename", From: "a.child", To: "a", Overwrite: true},
		{Op: "add", Path: "name"},
		{Op: "unknown", Path: "name"},
	} {
		if err := ValidateOps([]Operation{operation}); err == nil {
			t.Errorf("ValidateOps(%+v) succeeded, want error", operation)
		}
	}
}

func TestApplyFinalNoOpDoesNotReportChanges(t *testing.T) {
	document := mustDocument(t, `{"value":1}`)
	_, changes, modified, err := Apply(document, []Operation{
		{Op: "set", Path: "value", Value: mustNumber(t, "2"), HasValue: true},
		{Op: "set", Path: "value", Value: mustNumber(t, "1"), HasValue: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if modified || len(changes) != 0 {
		t.Fatalf("reverted update reported modified=%v changes=%v", modified, changes)
	}
}

func TestProcessFileDryRunAndNoOpDoNotWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "item.json")
	initial := []byte("{\r\n  \"value\": 1\r\n}\r\n")
	if err := os.WriteFile(path, initial, 0o600); err != nil {
		t.Fatal(err)
	}
	fixedTime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(path, fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}

	dryRun, err := ProcessFile(path, codec.JSONCodec{}, FileOptions{
		DryRun: true,
		Ops:    []Operation{{Op: "set", Path: "value", Value: mustNumber(t, "2"), HasValue: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !dryRun.Modified || len(dryRun.Changes) != 1 {
		t.Fatalf("dry-run result = %+v", dryRun)
	}
	assertFileUnchanged(t, path, initial, fixedTime)

	noOp, err := ProcessFile(path, codec.JSONCodec{}, FileOptions{
		Ops: []Operation{{Op: "set", Path: "value", Value: mustNumber(t, "1.0"), HasValue: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !noOp.Unchanged || noOp.Modified {
		t.Fatalf("no-op result = %+v", noOp)
	}
	assertFileUnchanged(t, path, initial, fixedTime)
}

func TestProcessFilePreservesMarkdownBodyBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.md")
	body := []byte("# body\r\n\r\n---\r\nend")
	initial := append([]byte("---\ntitle: old\n---\n"), body...)
	if err := os.WriteFile(path, initial, 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := ProcessFile(path, codec.MarkdownCodec{}, FileOptions{
		Ops: []Operation{{Op: "set", Path: "title", Value: model.String("new"), HasValue: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Modified {
		t.Fatal("Markdown file was not modified")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(got, body) {
		t.Fatalf("Markdown body changed: got %q, want suffix %q", got, body)
	}
	if !bytes.HasPrefix(got, []byte("---\n")) || bytes.Contains(got[:bytes.Index(got, body)], []byte("\r\n")) {
		t.Fatalf("Markdown front matter was not normalized to LF: %q", got)
	}
}

func TestProcessFileTOMLNullFailureLeavesOriginalUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "item.toml")
	initial := []byte("name = \"before\"\n")
	if err := os.WriteFile(path, initial, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := ProcessFile(path, codec.TOMLCodec{}, FileOptions{
		Ops: []Operation{{Op: "set", Path: "nested.value", Value: model.Null(), HasValue: true}},
	}); err == nil {
		t.Fatal("TOML accepted a null update")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, initial) {
		t.Fatalf("failed TOML update changed file to %q", got)
	}
}

func TestProcessFileSkipsIgnoredMarkdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain.md")
	if err := os.WriteFile(path, []byte("# body\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := ProcessFile(path, codec.MarkdownCodec{}, FileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Ignored || result.Modified || result.Unchanged {
		t.Fatalf("ignored Markdown result = %+v", result)
	}
}

func assertFileUnchanged(t *testing.T, path string, want []byte, wantTime time.Time) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("file changed unexpectedly: got %q, want %q", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(wantTime) {
		t.Fatalf("mtime changed to %s, want %s", info.ModTime(), wantTime)
	}
}

func mustDocument(t *testing.T, input string) model.Document {
	t.Helper()
	result, err := (codec.JSONCodec{}).Decode([]byte(input), codec.DecodeOptions{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	return result.Document
}

func mustNumber(t *testing.T, input string) model.Value {
	t.Helper()
	number, err := model.Number(input)
	if err != nil {
		t.Fatal(err)
	}
	return number
}
