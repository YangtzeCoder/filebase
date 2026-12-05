package codec

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"filebase/internal/model"
)

// 测试 JSON 对象保序解析、中文输出与非对象忽略规则。
func TestJSONCodecRoundTripAndTopLevelHandling(t *testing.T) {
	input := []byte("{\"second\":\"中文<&>\u2028\u2029\",\"first\":{\"enabled\":true,\"count\":2}}\n")
	decoded, err := (JSONCodec{}).Decode(input, DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Ignored {
		t.Fatal("JSON object was ignored")
	}
	if got, want := decoded.Document.Data.Keys(), []string{"second", "first"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("field order = %v, want %v", got, want)
	}
	encoded, err := (JSONCodec{}).Encode(decoded.Document)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoded, []byte("中文<&>")) {
		t.Fatalf("JSON output escaped Chinese or HTML characters: %s", encoded)
	}
	if !bytes.Contains(encoded, []byte(`\u2028\u2029`)) ||
		bytes.Contains(encoded, []byte("\u2028")) ||
		bytes.Contains(encoded, []byte("\u2029")) {
		t.Fatalf("JSON output did not safely escape line separators: %s", encoded)
	}
	if !bytes.Contains(encoded, []byte("\n  \"first\"")) {
		t.Fatalf("JSON output is not indented with two spaces:\n%s", encoded)
	}
	redecoded, err := (JSONCodec{}).Decode(encoded, DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !decoded.Document.Data.Equal(&redecoded.Document.Data) {
		t.Fatal("JSON round trip changed the logical object")
	}

	ignored, err := (JSONCodec{}).Decode([]byte(`[1,2]`), DecodeOptions{})
	if err != nil || !ignored.Ignored {
		t.Fatalf("non-object JSON = (%+v, %v), want ignored", ignored, err)
	}
	if _, err := (JSONCodec{}).Decode([]byte(`[1,2]`), DecodeOptions{Strict: true}); err == nil {
		t.Fatal("strict JSON accepted a top-level array")
	}
	if _, err := (JSONCodec{}).Decode([]byte(`{} {}`), DecodeOptions{}); err == nil {
		t.Fatal("JSON accepted multiple top-level values")
	}
}

func TestJSONCodecAcceptsBOMAndRejectsInvalidUTF8(t *testing.T) {
	for _, input := range [][]byte{
		[]byte(`{"name":"record"}`),
		append([]byte{0xef, 0xbb, 0xbf}, []byte(`{"name":"record"}`)...),
	} {
		if _, err := (JSONCodec{}).Decode(input, DecodeOptions{}); err != nil {
			t.Errorf("Decode(%q) returned error: %v", input, err)
		}
	}

	input := []byte{'{', '"', 'n', '"', ':', '"', 0xff, '"', '}'}
	for _, strict := range []bool{false, true} {
		if _, err := (JSONCodec{}).Decode(input, DecodeOptions{Strict: strict}); err == nil {
			t.Errorf("Decode(invalid UTF-8, strict=%t) succeeded", strict)
		}
	}
}

func TestJSONCodecRoundTripsLiteralUnicodeEscapeText(t *testing.T) {
	input := []byte(`{"separator":"\\u2028","paragraph":"\\u2029"}`)
	decoded, err := (JSONCodec{}).Decode(input, DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	decoded.Document.Data.Set("marker", model.Bool(true))

	encoded, err := (JSONCodec{}).Encode(decoded.Document)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoded, []byte(`\\u2028`)) || !bytes.Contains(encoded, []byte(`\\u2029`)) {
		t.Fatalf("JSON output changed literal Unicode escape text: %s", encoded)
	}

	redecoded, err := (JSONCodec{}).Decode(encoded, DecodeOptions{})
	if err != nil {
		t.Fatalf("decode encoded JSON %q: %v", encoded, err)
	}
	if !decoded.Document.Data.Equal(&redecoded.Document.Data) {
		t.Fatalf("JSON round trip changed literal escape text:\n%s", encoded)
	}
}

// 测试 YAML 1.2 标量语义、保序输出与严格忽略规则。
func TestYAMLCodecSchemaAndRoundTrip(t *testing.T) {
	input := []byte("yes: yes\nno: no\non: on\noff: off\ndate: 2026-12-04\nactive: true\ncount: 2\n")
	decoded, err := (YAMLCodec{}).Decode(input, DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"yes", "no", "on", "off", "date"} {
		value, ok, err := decoded.Document.Data.GetPath(key)
		if err != nil || !ok || value.Kind() != model.StringKind {
			t.Errorf("%s should remain a string; got kind %v, err %v", key, value.Kind(), err)
		}
	}
	if value, ok, _ := decoded.Document.Data.GetPath("active"); !ok || value.Kind() != model.BoolKind {
		t.Fatal("true should decode as a boolean")
	}
	if got, want := decoded.Document.Data.Keys(), []string{"yes", "no", "on", "off", "date", "active", "count"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("field order = %v, want %v", got, want)
	}

	encoded, err := (YAMLCodec{}).Encode(decoded.Document)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(encoded), `"yes": "yes"`+"\n") {
		t.Fatalf("YAML output did not preserve order or string type:\n%s", encoded)
	}
	redecoded, err := (YAMLCodec{}).Decode(encoded, DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !decoded.Document.Data.Equal(&redecoded.Document.Data) {
		t.Fatal("YAML round trip changed the logical object")
	}
	if _, err := (YAMLCodec{}).Decode([]byte("count: 077\n"), DecodeOptions{}); err == nil {
		t.Fatal("YAML accepted legacy octal")
	}
	if result, err := (YAMLCodec{}).Decode([]byte("- one\n- two\n"), DecodeOptions{}); err != nil || !result.Ignored {
		t.Fatalf("top-level YAML sequence = (%+v, %v), want ignored", result, err)
	}
	if _, err := (YAMLCodec{}).Decode([]byte("- one\n"), DecodeOptions{Strict: true}); err == nil {
		t.Fatal("strict YAML accepted a top-level sequence")
	}
	if _, err := (YAMLCodec{}).Decode([]byte("name: one\n---\nname: two\n"), DecodeOptions{Strict: true}); err == nil {
		t.Fatal("strict YAML accepted multiple documents")
	}
}

func TestYAMLCodecRejectsDuplicateAndCollidingKeys(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "duplicate", input: "a: 1\na: 2\n"},
		{name: "scalar key collision", input: "1: number\n\"1\": string\n"},
		{name: "nested duplicate", input: "outer:\n  a: 1\n  a: 2\n"},
		{name: "nested scalar key collision", input: "outer:\n  1: number\n  \"1\": string\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, strict := range []bool{false, true} {
				result, err := (YAMLCodec{}).Decode([]byte(test.input), DecodeOptions{Strict: strict})
				if err == nil {
					t.Errorf("Decode(strict=%t) = (%+v, nil), want duplicate-key error", strict, result)
				}
			}
		})
	}
}

// 测试 Front Matter 边界及正文的字节级保留。
func TestMarkdownCodecPreservesBodyBytes(t *testing.T) {
	body := []byte("# 标题\r\n\r\n```text\r\n---\r\n```\r\n末尾")
	input := append([]byte("---\ntitle: 示例\n---\n"), body...)
	decoded, err := (MarkdownCodec{}).Decode(input, DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded.Document.Body, body) {
		t.Fatalf("decoded body = %q, want %q", decoded.Document.Body, body)
	}
	encoded, err := (MarkdownCodec{}).Encode(decoded.Document)
	if err != nil {
		t.Fatal(err)
	}
	redecoded, err := (MarkdownCodec{}).Decode(encoded, DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(redecoded.Document.Body, body) {
		t.Fatalf("round-trip body = %q, want %q", redecoded.Document.Body, body)
	}

	empty, err := (MarkdownCodec{}).Decode([]byte("---\n---\nbody"), DecodeOptions{})
	if err != nil || empty.Ignored || empty.Document.Data.Len() != 0 {
		t.Fatalf("empty Front Matter = (%+v, %v), want empty object", empty, err)
	}
	plain, err := (MarkdownCodec{}).Decode([]byte("# body only\n"), DecodeOptions{Strict: true})
	if err != nil || !plain.Ignored {
		t.Fatalf("plain Markdown = (%+v, %v), want ignored", plain, err)
	}
	if _, err := (MarkdownCodec{}).Decode([]byte("---\ntitle: incomplete\n"), DecodeOptions{}); err == nil {
		t.Fatal("Markdown accepted unterminated Front Matter")
	}
}

func TestMarkdownCodecRejectsDuplicateFrontMatterKeys(t *testing.T) {
	inputs := []struct {
		name string
		yaml string
	}{
		{name: "duplicate", yaml: "a: 1\na: 2\n"},
		{name: "scalar key collision", yaml: "1: number\n\"1\": string\n"},
		{name: "nested duplicate", yaml: "outer:\n  a: 1\n  a: 2\n"},
	}

	for _, input := range inputs {
		t.Run(input.name, func(t *testing.T) {
			document := []byte("---\n" + input.yaml + "---\nbody")
			for _, strict := range []bool{false, true} {
				result, err := (MarkdownCodec{}).Decode(document, DecodeOptions{Strict: strict})
				if err == nil {
					t.Errorf("Decode(strict=%t) = (%+v, nil), want duplicate-key error", strict, result)
				}
			}
		})
	}
}

// 测试 TOML 键顺序、日期映射和 null 写入拦截。
func TestTOMLCodecRoundTripAndNullRejection(t *testing.T) {
	input := []byte("name = \"示例\"\ndate = 2026-12-04\nstamp = 2026-12-04T10:20:30Z\n\n[[items]]\nz = 3\na = 1\n\n[[items]]\na = 4\nz = 2\n\n[meta]\nsecond = 2\nfirst = 1\n")
	decoded, err := (TOMLCodec{}).Decode(input, DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := decoded.Document.Data.Keys(), []string{"name", "date", "stamp", "items", "meta"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("TOML field order = %v, want %v", got, want)
	}
	if got, ok, err := decoded.Document.Data.GetPath("date"); err != nil || !ok || !got.Equal(model.String("2026-12-04")) {
		t.Fatalf("TOML date = (%v, %v, %v), want ISO date string", got, ok, err)
	}
	if got, ok, err := decoded.Document.Data.GetPath("stamp"); err != nil || !ok || !got.Equal(model.String("2026-12-04T10:20:30Z")) {
		t.Fatalf("TOML timestamp = (%v, %v, %v), want ISO datetime string", got, ok, err)
	}
	meta, ok, err := decoded.Document.Data.GetPath("meta")
	if err != nil || !ok {
		t.Fatalf("TOML meta = (%v, %v, %v)", meta, ok, err)
	}
	metaObject, ok := meta.ObjectValue()
	if !ok {
		t.Fatal("TOML meta is not an object")
	}
	if !reflect.DeepEqual(metaObject.Keys(), []string{"second", "first"}) {
		t.Fatalf("nested TOML key order = %v, want [second first]", metaObject.Keys())
	}
	itemsValue, ok := decoded.Document.Data.Get("items")
	if !ok {
		t.Fatal("TOML array of tables is missing")
	}
	items, ok := itemsValue.ArrayValues()
	if !ok || len(items) != 2 {
		t.Fatalf("TOML array of tables = %#v", itemsValue)
	}
	firstItem, firstOK := items[0].ObjectValue()
	secondItem, secondOK := items[1].ObjectValue()
	if !firstOK {
		t.Fatal("first TOML array item is not an object")
	}
	if !reflect.DeepEqual(firstItem.Keys(), []string{"z", "a"}) {
		t.Fatalf("first TOML table order = %v", firstItem.Keys())
	}
	if !secondOK {
		t.Fatal("second TOML array item is not an object")
	}
	if !reflect.DeepEqual(secondItem.Keys(), []string{"a", "z"}) {
		t.Fatalf("second TOML table order = %v", secondItem.Keys())
	}
	encoded, err := (TOMLCodec{}).Encode(decoded.Document)
	if err != nil {
		t.Fatal(err)
	}
	redecoded, err := (TOMLCodec{}).Decode(encoded, DecodeOptions{})
	if err != nil {
		t.Fatalf("decode encoded TOML %q: %v", encoded, err)
	}
	if !decoded.Document.Data.Equal(&redecoded.Document.Data) {
		t.Fatalf("TOML round trip changed the logical object:\n%s", encoded)
	}
	redecodedItemsValue, _ := redecoded.Document.Data.Get("items")
	redecodedItems, _ := redecodedItemsValue.ArrayValues()
	if len(redecodedItems) != 2 {
		t.Fatalf("round-tripped TOML array has %d items", len(redecodedItems))
	}
	secondRoundTripItem, ok := redecodedItems[1].ObjectValue()
	if !ok {
		t.Fatal("round-tripped second TOML array item is not an object")
	}
	if !reflect.DeepEqual(secondRoundTripItem.Keys(), []string{"a", "z"}) {
		t.Fatalf("encoded TOML changed second array item order: %s", encoded)
	}

	withNull := model.NewOrderedObject()
	withNull.Set("nested", model.Array(model.Null()))
	if _, err := (TOMLCodec{}).Encode(model.NewDocument(*withNull, nil)); err == nil {
		t.Fatal("TOML accepted null nested in an array")
	}
	if _, err := (TOMLCodec{}).Encode(model.Document{Body: []byte("body")}); err == nil {
		t.Fatal("TOML accepted an unsupported document body")
	}
}

func TestTOMLCodecNumberRange(t *testing.T) {
	for _, number := range []string{
		"9223372036854775808",
		"-9223372036854775809",
		"1e309",
	} {
		t.Run("reject_"+number, func(t *testing.T) {
			value, err := model.Number(number)
			if err != nil {
				t.Fatal(err)
			}
			object := model.NewOrderedObject()
			object.Set("value", value)
			if _, err := (TOMLCodec{}).Encode(model.NewDocument(*object, nil)); err == nil {
				t.Fatalf("TOML accepted out-of-range number %s", number)
			}
		})
	}

	object := model.NewOrderedObject()
	for key, number := range map[string]string{
		"max_int":   "9223372036854775807",
		"min_int":   "-9223372036854775808",
		"float":     "1.25",
		"max_float": "1e308",
	} {
		value, err := model.Number(number)
		if err != nil {
			t.Fatal(err)
		}
		object.Set(key, value)
	}
	document := model.NewDocument(*object, nil)
	encoded, err := (TOMLCodec{}).Encode(document)
	if err != nil {
		t.Fatalf("encode in-range numbers: %v", err)
	}
	decoded, err := (TOMLCodec{}).Decode(encoded, DecodeOptions{})
	if err != nil {
		t.Fatalf("decode in-range numbers: %v", err)
	}
	if !document.Data.Equal(&decoded.Document.Data) {
		t.Fatalf("TOML round trip changed in-range numbers:\n%s", encoded)
	}
}

// 测试格式编解码器拒绝不属于该格式的数据。
func TestCodecsRejectUnsupportedDocumentBody(t *testing.T) {
	document := model.Document{Body: []byte("body")}
	for name, codec := range map[string]Codec{
		"JSON": JSONCodec{},
		"YAML": YAMLCodec{},
		"TOML": TOMLCodec{},
	} {
		if _, err := codec.Encode(document); err == nil {
			t.Errorf("%s codec accepted a document body", name)
		}
	}
}
