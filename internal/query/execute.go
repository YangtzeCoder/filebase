package query

import (
	"fmt"
	"math/big"
	"sort"
	"strings"

	"filebase/internal/model"
)

// Options controls filtering, projection, ordering, and pagination.
type Options struct {
	Where     []string
	Select    []string
	HasSelect bool
	Sort      []string
	Limit     *int
	Offset    int
	Count     bool
}

// Result contains the pre-pagination match count and projected page.
type Result struct {
	Total    int
	Returned int
	Records  []*model.OrderedObject
}

type sortField struct {
	path       string
	descending bool
}

// Execute filters, sorts, paginates, and projects the supplied records.
func Execute(records []*model.OrderedObject, options Options) (Result, error) {
	if options.Offset < 0 {
		return Result{}, fmt.Errorf("offset must be a nonnegative integer")
	}
	if options.Limit != nil && *options.Limit < 0 {
		return Result{}, fmt.Errorf("limit must be a nonnegative integer")
	}
	where, err := CompileWhere(options.Where)
	if err != nil {
		return Result{}, err
	}
	sortFields, err := parseSort(options.Sort)
	if err != nil {
		return Result{}, err
	}
	if options.HasSelect {
		if err := validateSelect(options.Select); err != nil {
			return Result{}, err
		}
	}

	matched := make([]*model.OrderedObject, 0, len(records))
	for _, record := range records {
		if where.Match(record) {
			matched = append(matched, record)
		}
	}
	total := len(matched)
	if options.Count {
		return Result{Total: total}, nil
	}

	sortRecords(matched, sortFields)
	start := min(options.Offset, len(matched))
	remaining := len(matched) - start
	if options.Limit != nil && *options.Limit < remaining {
		remaining = *options.Limit
	}
	end := start + remaining
	projected := make([]*model.OrderedObject, 0, end-start)
	for _, record := range matched[start:end] {
		result, err := project(record, options.Select, options.HasSelect)
		if err != nil {
			return Result{}, err
		}
		projected = append(projected, result)
	}
	return Result{Total: total, Returned: len(projected), Records: projected}, nil
}

// Sort orders records by the requested fields with _path as a stable fallback.
func Sort(records []*model.OrderedObject, fields []string) error {
	sortFields, err := parseSort(fields)
	if err != nil {
		return err
	}
	sortRecords(records, sortFields)
	return nil
}

func validateSelect(fields []string) error {
	for index, field := range fields {
		if _, err := model.ParsePath(field); err != nil {
			return fmt.Errorf("select[%d] has invalid field path %q: %w", index, field, err)
		}
	}
	return nil
}

func project(object *model.OrderedObject, fields []string, selected bool) (*model.OrderedObject, error) {
	if !selected {
		result := object.Clone()
		result.Delete("_dir")
		result.Delete("_name")
		return result, nil
	}
	result := model.NewOrderedObject()
	for _, field := range fields {
		value, exists, err := object.GetPath(field)
		if err != nil || !exists {
			value = model.Null()
		}
		result.Set(field, value.Clone())
	}
	return result, nil
}

func parseSort(fields []string) ([]sortField, error) {
	parsed := make([]sortField, 0, len(fields))
	for index, field := range fields {
		if field == "" {
			return nil, fmt.Errorf("sort[%d] must not be empty", index)
		}
		item := sortField{path: field}
		if strings.HasPrefix(field, "-") || strings.HasPrefix(field, "+") {
			item.descending = field[0] == '-'
			item.path = field[1:]
		}
		if _, err := model.ParsePath(item.path); err != nil {
			return nil, fmt.Errorf("sort[%d] has invalid field path %q: %w", index, item.path, err)
		}
		parsed = append(parsed, item)
	}
	return parsed, nil
}

func sortRecords(records []*model.OrderedObject, fields []sortField) {
	sort.SliceStable(records, func(i, j int) bool {
		left, right := records[i], records[j]
		for _, field := range fields {
			leftValue, leftExists, leftErr := left.GetPath(field.path)
			rightValue, rightExists, rightErr := right.GetPath(field.path)
			leftMissing := leftErr != nil || !leftExists || leftValue.Kind() == model.NullKind
			rightMissing := rightErr != nil || !rightExists || rightValue.Kind() == model.NullKind
			if leftMissing || rightMissing {
				if leftMissing != rightMissing {
					return !leftMissing
				}
				continue
			}
			comparison := compareValues(leftValue, rightValue)
			if field.descending {
				comparison = -comparison
			}
			if comparison != 0 {
				return comparison < 0
			}
		}
		leftPath := stringAt(left, "_path")
		rightPath := stringAt(right, "_path")
		return leftPath < rightPath
	})
}

func stringAt(object *model.OrderedObject, field string) string {
	value, exists, err := object.GetPath(field)
	if err != nil || !exists {
		return ""
	}
	text, ok := value.StringValue()
	if !ok {
		return ""
	}
	return text
}

func compareValues(left, right model.Value) int {
	leftRank := sortTypeRank(left.Kind())
	rightRank := sortTypeRank(right.Kind())
	if leftRank != rightRank {
		return compareInts(leftRank, rightRank)
	}
	switch left.Kind() {
	case model.NullKind:
		return 0
	case model.BoolKind:
		leftValue, _ := left.BoolValue()
		rightValue, _ := right.BoolValue()
		if leftValue == rightValue {
			return 0
		}
		if !leftValue {
			return -1
		}
		return 1
	case model.NumberKind:
		leftValue, _ := left.NumberValue()
		rightValue, _ := right.NumberValue()
		leftRat, leftOK := new(big.Rat).SetString(leftValue)
		rightRat, rightOK := new(big.Rat).SetString(rightValue)
		if leftOK && rightOK {
			return leftRat.Cmp(rightRat)
		}
		return strings.Compare(leftValue, rightValue)
	case model.StringKind:
		leftValue, _ := left.StringValue()
		rightValue, _ := right.StringValue()
		return strings.Compare(leftValue, rightValue)
	case model.ArrayKind:
		leftValues, _ := left.ArrayValues()
		rightValues, _ := right.ArrayValues()
		for index := 0; index < min(len(leftValues), len(rightValues)); index++ {
			if comparison := compareValues(leftValues[index], rightValues[index]); comparison != 0 {
				return comparison
			}
		}
		return compareInts(len(leftValues), len(rightValues))
	case model.ObjectKind:
		leftObject, _ := left.ObjectValue()
		rightObject, _ := right.ObjectValue()
		leftKeys, rightKeys := leftObject.Keys(), rightObject.Keys()
		sort.Strings(leftKeys)
		sort.Strings(rightKeys)
		for index := 0; index < min(len(leftKeys), len(rightKeys)); index++ {
			if comparison := strings.Compare(leftKeys[index], rightKeys[index]); comparison != 0 {
				return comparison
			}
			leftValue, _ := leftObject.Get(leftKeys[index])
			rightValue, _ := rightObject.Get(rightKeys[index])
			if comparison := compareValues(leftValue, rightValue); comparison != 0 {
				return comparison
			}
		}
		return compareInts(len(leftKeys), len(rightKeys))
	default:
		return 0
	}
}

func sortTypeRank(kind model.Kind) int {
	switch kind {
	case model.BoolKind:
		return 0
	case model.NumberKind:
		return 1
	case model.StringKind:
		return 2
	case model.ArrayKind:
		return 3
	case model.ObjectKind:
		return 4
	default:
		return -1
	}
}

func compareInts(left, right int) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}
