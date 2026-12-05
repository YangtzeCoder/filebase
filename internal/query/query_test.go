package query

import (
	"math"
	"reflect"
	"testing"

	"filebase/internal/codec"
	"filebase/internal/model"
)

func TestWherePrecedenceAndOperators(t *testing.T) {
	record := mustRecord(t, `{
		"status":"active",
		"priority":10,
		"enabled":true,
		"tags":["architecture","go"],
		"note":null,
		"metadata":{"name":"Ada Lovelace"}
	}`)
	tests := []struct {
		expression string
		want       bool
	}{
		{"status = 'active' AND priority >= 2 OR enabled = false", true},
		{"status = 'missing' OR priority = 10 AND enabled = true", true},
		{"(status = 'missing' OR priority = 10) AND NOT enabled = false", true},
		{"tags contains 'go'", true},
		{"metadata.name contains \"Ada\"", true},
		{"status in ['draft', 'active']", true},
		{"note exists", true},
		{"missing not exists", true},
		{"priority > '2'", false},
		{"enabled != 'true'", false},
		{"missing != null", false},
		{"tags contains 10", false},
	}
	for _, test := range tests {
		compiled, err := CompileWhere([]string{test.expression})
		if err != nil {
			t.Errorf("CompileWhere(%q): %v", test.expression, err)
			continue
		}
		if got := compiled.Match(record); got != test.want {
			t.Errorf("Match(%q) = %v, want %v", test.expression, got, test.want)
		}
	}
}

func TestWhereArrayConditionsAreANDedAndPathsAreEscaped(t *testing.T) {
	record := mustRecord(t, `{"a.b":"literal","status":"ready"}`)
	compiled, err := CompileWhere([]string{`a\.b = "literal"`, `status = 'ready'`})
	if err != nil {
		t.Fatal(err)
	}
	if !compiled.Match(record) {
		t.Fatal("where expression array was not ANDed or escaped path did not resolve")
	}
	compiled, err = CompileWhere([]string{`status = 'ready'`, `status = 'done'`})
	if err != nil {
		t.Fatal(err)
	}
	if compiled.Match(record) {
		t.Fatal("where expression array did not require all expressions")
	}
}

func TestWhereRejectsMalformedExpressions(t *testing.T) {
	for _, expression := range []string{
		"",
		"status =",
		"status in 'active'",
		"status = '\\q'",
		".name exists",
		"status = 01",
		"status = true trailing",
	} {
		if _, err := CompileWhere([]string{expression}); err == nil {
			t.Errorf("CompileWhere(%q) succeeded, want error", expression)
		}
	}
}

func TestExecuteSortPaginationAndProjection(t *testing.T) {
	records := []*model.OrderedObject{
		mustRecord(t, `{"_path":"c.json","_format":"json","_dir":"c","_name":"c.json","score":10,"name":"C","profile":{"city":"London"}}`),
		mustRecord(t, `{"_path":"a.json","_format":"json","_dir":"a","_name":"a.json","score":2,"name":"A","profile":{"city":"Paris"}}`),
		mustRecord(t, `{"_path":"b.json","_format":"json","_dir":"b","_name":"b.json","score":2,"name":"B"}`),
	}
	limit := 2
	result, err := Execute(records, Options{
		Sort:      []string{"+score"},
		Select:    []string{"_path", "profile.city", "missing"},
		HasSelect: true,
		Limit:     &limit,
		Offset:    1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 3 || result.Returned != 2 {
		t.Fatalf("counts = (%d, %d), want (3, 2)", result.Total, result.Returned)
	}
	gotPaths := make([]string, len(result.Records))
	for index, record := range result.Records {
		value, _ := record.Get("_path")
		gotPaths[index], _ = value.StringValue()
		if missing, ok := record.Get("missing"); !ok || missing.Kind() != model.NullKind {
			t.Errorf("missing projected field = (%v, %v), want null", missing, ok)
		}
	}
	if want := []string{"b.json", "c.json"}; !reflect.DeepEqual(gotPaths, want) {
		t.Fatalf("page paths = %v, want %v", gotPaths, want)
	}

	count, err := Execute(records, Options{Where: []string{"score >= 2"}, Count: true})
	if err != nil {
		t.Fatal(err)
	}
	if count.Total != 3 || count.Records != nil {
		t.Fatalf("count result = %+v, want total 3 and no records", count)
	}
}

func TestExecutePaginationWithMaxIntLimit(t *testing.T) {
	records := []*model.OrderedObject{
		mustRecord(t, `{"_path":"a.json"}`),
		mustRecord(t, `{"_path":"b.json"}`),
	}
	limit := math.MaxInt
	for _, test := range []struct {
		name       string
		offset     int
		wantPaths  []string
		wantReturn int
	}{
		{name: "nonzero offset", offset: 1, wantPaths: []string{"b.json"}, wantReturn: 1},
		{name: "offset at end", offset: 2, wantPaths: []string{}, wantReturn: 0},
		{name: "offset beyond end", offset: 3, wantPaths: []string{}, wantReturn: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := Execute(records, Options{Offset: test.offset, Limit: &limit})
			if err != nil {
				t.Fatal(err)
			}
			if result.Total != len(records) || result.Returned != test.wantReturn {
				t.Fatalf("counts = (%d, %d), want (%d, %d)", result.Total, result.Returned, len(records), test.wantReturn)
			}
			if got := recordPaths(result.Records); !reflect.DeepEqual(got, test.wantPaths) {
				t.Fatalf("page paths = %v, want %v", got, test.wantPaths)
			}
		})
	}
}

func TestSortKeepsNullLastAndUsesStablePathFallback(t *testing.T) {
	records := []*model.OrderedObject{
		mustRecord(t, `{"_path":"z.json","value":2}`),
		mustRecord(t, `{"_path":"b.json","value":null}`),
		mustRecord(t, `{"_path":"c.json"}`),
		mustRecord(t, `{"_path":"a.json","value":2}`),
	}
	if err := Sort(records, []string{"-value"}); err != nil {
		t.Fatal(err)
	}
	got := recordPaths(records)
	if want := []string{"a.json", "z.json", "b.json", "c.json"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("sorted paths = %v, want %v", got, want)
	}
}

func TestSortUsesFixedCrossTypeOrder(t *testing.T) {
	records := []*model.OrderedObject{
		mustRecord(t, `{"_path":"string","value":"1"}`),
		mustRecord(t, `{"_path":"object","value":{"a":1}}`),
		mustRecord(t, `{"_path":"number","value":1}`),
		mustRecord(t, `{"_path":"array","value":[]}`),
		mustRecord(t, `{"_path":"bool","value":true}`),
	}
	if err := Sort(records, []string{"value"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"bool", "number", "string", "array", "object"}; !reflect.DeepEqual(recordPaths(records), want) {
		t.Fatalf("cross-type order = %v, want %v", recordPaths(records), want)
	}
}

func TestExecuteDefaultProjectionOmitsExtendedMetadata(t *testing.T) {
	record := mustRecord(t, `{"_path":"item.json","_format":"json","_dir":".","_name":"item.json","title":"item"}`)
	result, err := Execute([]*model.OrderedObject{record}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	projected := result.Records[0]
	if _, exists := projected.Get("_dir"); exists {
		t.Fatal("default projection included _dir")
	}
	if _, exists := projected.Get("_name"); exists {
		t.Fatal("default projection included _name")
	}
	if _, exists := projected.Get("_path"); !exists {
		t.Fatal("default projection omitted _path")
	}
}

func TestExecuteValidatesPaginationAndProjectionInputs(t *testing.T) {
	negative := -1
	for _, options := range []Options{
		{Offset: -1},
		{Limit: &negative},
		{HasSelect: true, Select: []string{"a..b"}},
		{Sort: []string{"-"}},
	} {
		if _, err := Execute(nil, options); err == nil {
			t.Errorf("Execute(%+v) succeeded, want validation error", options)
		}
	}
}

func TestSortOrdersNumbersNumerically(t *testing.T) {
	records := []*model.OrderedObject{
		mustRecord(t, `{"_path":"ten","value":10}`),
		mustRecord(t, `{"_path":"two","value":2}`),
		mustRecord(t, `{"_path":"decimal","value":2.5}`),
	}
	if err := Sort(records, []string{"value"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"two", "decimal", "ten"}; !reflect.DeepEqual(recordPaths(records), want) {
		t.Fatalf("numeric order = %v, want %v", recordPaths(records), want)
	}
}

func mustRecord(t *testing.T, input string) *model.OrderedObject {
	t.Helper()
	result, err := (codec.JSONCodec{}).Decode([]byte(input), codec.DecodeOptions{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	return &result.Document.Data
}

func recordPaths(records []*model.OrderedObject) []string {
	paths := make([]string, len(records))
	for index, record := range records {
		paths[index] = stringAt(record, "_path")
	}
	return paths
}
