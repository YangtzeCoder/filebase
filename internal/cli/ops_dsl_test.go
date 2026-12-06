package cli

import (
	"strings"
	"testing"

	"filebase/internal/codec"
	"filebase/internal/model"
)

func TestParseOpsDSLOperationsAndCompositeValues(t *testing.T) {
	tests := []struct {
		input string
		check func(*testing.T, model.Document)
	}{
		{
			input: `set 'review note' = {'owner': "O'Connor", "tags": ['a,b', "with overwrite", null, []], "huge": 9007199254740993}`,
			check: func(t *testing.T, document model.Document) {
				want, err := (codec.JSONCodec{}).Decode([]byte(`{"owner":"O'Connor","tags":["a,b","with overwrite",null,[]],"huge":9007199254740993}`), codec.DecodeOptions{Strict: true})
				if err != nil {
					t.Fatal(err)
				}
				got, exists, err := document.Data.GetPath("review note")
				if err != nil || !exists || !got.Equal(model.Object(want.Document.Data)) {
					t.Fatalf("parsed object = %v, exists=%t, err=%v", got, exists, err)
				}
				object, _ := got.ObjectValue()
				if gotKeys := object.Keys(); len(gotKeys) != 3 || gotKeys[0] != "owner" || gotKeys[1] != "tags" || gotKeys[2] != "huge" {
					t.Fatalf("object key order = %v", gotKeys)
				}
				number, exists := object.Get("huge")
				raw, isNumber := number.NumberValue()
				if !exists || !isNumber || raw != "9007199254740993" {
					t.Fatal("large number precision was not preserved")
				}
			},
		},
		{
			input: `set 'meta.example\\.com' = 'line 1\nline 2'`,
			check: func(t *testing.T, document model.Document) {
				got, exists, err := document.Data.GetPath(`meta.example\.com`)
				text, isString := got.StringValue()
				if err != nil || !exists || !isString || text != "line 1\nline 2" {
					t.Fatalf("escaped value = %q, exists=%t, err=%v", text, exists, err)
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			operation, _, err := parseOpsDSL(test.input)
			if err != nil {
				t.Fatal(err)
			}
			switch operation.Op {
			case "set":
				document := model.NewDocument(*model.NewOrderedObject(), nil)
				if err := document.Data.SetPath(operation.Path, operation.Value); err != nil {
					t.Fatal(err)
				}
				test.check(t, document)
			}
		})
	}
}

func TestParseOpsDSLReportsUnicodeColumnsAndRejectsInvalidSyntax(t *testing.T) {
	operation, column, err := parseOpsDSL("set café = 1 extra")
	if err == nil || operation.Op != "" || column != 14 {
		t.Fatalf("parse result = (%+v, column %d, %v), want an error at Unicode column 14", operation, column, err)
	}
	if _, column, err := parseOpsDSL(`set a = 'x\q'`); err == nil || column != 11 {
		t.Fatalf("invalid escape reported at column %d with err %v, want column 11", column, err)
	}

	for _, input := range []string{
		"set a = '\\q'",
		"set a = '\\uD800'",
		"set a = 'x\\q'",
		"set a = 01",
		"set a = [1,]",
		"set a = {'key': 1, \"key\": 2}",
		"set a = {'key': 1,}",
		"set'a' = 1",
		"set a = 1 with overwrite",
		"set a = 1with overwrite",
		"rename'a' to b",
		"rename a to'b'",
		"rename a to b with overwrite = true",
		"rename a to b with unknown",
		"rename a to b with overwrite, overwrite",
		"rename a to b with overwrite,",
		"unset a with overwrite",
		"set a = 1\nwith overwrite",
	} {
		t.Run(strings.ReplaceAll(input, "/", "_"), func(t *testing.T) {
			if _, column, err := parseOpsDSL(input); err == nil || column < 1 {
				t.Fatalf("parseOpsDSL(%q) = column %d, err %v; want a positioned error", input, column, err)
			}
		})
	}
}

func TestParseOpsDSLAllOperationForms(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: `set status = 'review'`, want: "set"},
		{input: `add reviewed = false`, want: "add"},
		{input: `unset draft_note`, want: "unset"},
		{input: `rename owner to maintainer`, want: "rename"},
		{input: `rename owner to maintainer with overwrite`, want: "rename"},
	}
	for _, test := range tests {
		operation, _, err := parseOpsDSL(test.input)
		if err != nil || operation.Op != test.want {
			t.Errorf("parseOpsDSL(%q) = %+v, %v; want operation %q", test.input, operation, err, test.want)
		}
	}
	operation, _, err := parseOpsDSL(`rename to to with with overwrite`)
	if err != nil || operation.From != "to" || operation.To != "with" || !operation.Overwrite {
		t.Fatalf("keyword paths parsed as %+v, err=%v", operation, err)
	}
}
