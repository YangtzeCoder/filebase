package codec

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"filebase/internal/model"

	"github.com/BurntSushi/toml"
)

type TOMLCodec struct{}

var _ Codec = TOMLCodec{}

var ErrUnsupportedNull = errors.New("TOML does not support null")

func (TOMLCodec) Decode(data []byte, _ DecodeOptions) (DecodeResult, error) {
	raw := make(map[string]interface{})
	metadata, err := toml.Decode(string(data), &raw)
	if err != nil {
		return DecodeResult{}, fmt.Errorf("decode TOML: %w", err)
	}
	object, err := decodeTOMLObject(raw, nil, metadata.Keys())
	if err != nil {
		return DecodeResult{}, fmt.Errorf("decode TOML value: %w", err)
	}
	return DecodeResult{Document: model.NewDocument(*object, nil)}, nil
}

func (TOMLCodec) Encode(document model.Document) ([]byte, error) {
	if len(document.Body) != 0 {
		return nil, errors.New("TOML does not support a document body")
	}
	var output bytes.Buffer
	for _, entry := range document.Data.Entries() {
		if !isBareTOMLKey(entry.Key) {
			quoted, err := quoteTOMLString(entry.Key)
			if err != nil {
				return nil, err
			}
			output.WriteString(quoted)
		} else {
			output.WriteString(entry.Key)
		}
		output.WriteString(" = ")
		if err := writeTOMLValue(&output, entry.Value, entry.Key); err != nil {
			return nil, err
		}
		output.WriteByte('\n')
	}
	if output.Len() == 0 {
		output.WriteByte('\n')
	}
	return output.Bytes(), nil
}

func decodeTOMLObject(raw map[string]interface{}, prefix []string, keys []toml.Key) (*model.OrderedObject, error) {
	object := model.NewOrderedObject()
	for _, key := range orderedTOMLKeys(raw, prefix, keys) {
		childPath := appendPath(prefix, key)
		value, err := decodeTOMLValue(raw[key], childPath, childPath, keys)
		if err != nil {
			return nil, err
		}
		object.Set(key, value)
	}
	return object, nil
}

func orderedTOMLKeys(raw map[string]interface{}, prefix []string, keys []toml.Key) []string {
	ordered := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, key := range keys {
		parts := []string(key)
		if len(parts) <= len(prefix) {
			continue
		}
		matchesPrefix := true
		for i, part := range prefix {
			if parts[i] != part {
				matchesPrefix = false
				break
			}
		}
		if !matchesPrefix {
			continue
		}
		child := parts[len(prefix)]
		if _, exists := raw[child]; exists && !seen[child] {
			ordered = append(ordered, child)
			seen[child] = true
		}
	}
	remaining := make([]string, 0, len(raw)-len(ordered))
	for key := range raw {
		if !seen[key] {
			remaining = append(remaining, key)
		}
	}
	sort.Strings(remaining)
	return append(ordered, remaining...)
}

func decodeTOMLValue(raw interface{}, path, keyPath []string, keys []toml.Key) (model.Value, error) {
	switch value := raw.(type) {
	case nil:
		return model.Value{}, fmt.Errorf("%w at %q", ErrUnsupportedNull, strings.Join(path, "."))
	case bool:
		return model.Bool(value), nil
	case int64:
		return model.Number(strconv.FormatInt(value, 10))
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return model.Value{}, fmt.Errorf("unsupported non-finite TOML number at %q", strings.Join(path, "."))
		}
		return model.Number(strconv.FormatFloat(value, 'g', -1, 64))
	case string:
		return model.String(value), nil
	case time.Time:
		return model.String(formatTOMLTime(value)), nil
	case []map[string]interface{}:
		return decodeTOMLObjectArray(value, keyPath, keys)
	case []interface{}:
		objectItems := make([]map[string]interface{}, len(value))
		allObjects := len(value) > 0
		for i, item := range value {
			object, ok := item.(map[string]interface{})
			if !ok {
				allObjects = false
				break
			}
			objectItems[i] = object
		}
		if allObjects {
			return decodeTOMLObjectArray(objectItems, keyPath, keys)
		}
		values := make([]model.Value, 0, len(value))
		for index, item := range value {
			arrayPath := appendPath(path, strconv.Itoa(index))
			decoded, err := decodeTOMLValue(item, arrayPath, keyPath, keys)
			if err != nil {
				return model.Value{}, err
			}
			values = append(values, decoded)
		}
		return model.Array(values...), nil
	case map[string]interface{}:
		object, err := decodeTOMLObject(value, keyPath, keys)
		if err != nil {
			return model.Value{}, err
		}
		return model.Object(*object), nil
	default:
		return model.Value{}, fmt.Errorf("unsupported TOML value %T at %q", raw, strings.Join(path, "."))
	}
}

func decodeTOMLObjectArray(items []map[string]interface{}, keyPath []string, keys []toml.Key) (model.Value, error) {
	itemKeys := tomlArrayItemKeys(items, keyPath, keys)
	values := make([]model.Value, 0, len(items))
	for index, item := range items {
		object, err := decodeTOMLObject(item, keyPath, itemKeys[index])
		if err != nil {
			return model.Value{}, err
		}
		values = append(values, model.Object(*object))
	}
	return model.Array(values...), nil
}

// TOML metadata omits item indexes, so recover each array object's key order from its source sequence.
func tomlArrayItemKeys(items []map[string]interface{}, prefix []string, keys []toml.Key) [][]toml.Key {
	markers := make([]int, 0, len(items))
	for i, key := range keys {
		if equalTOMLPath([]string(key), prefix) {
			markers = append(markers, i)
		}
	}
	if len(markers) == len(items) {
		groups := make([][]toml.Key, len(items))
		for i, marker := range markers {
			end := len(keys)
			if i+1 < len(markers) {
				end = markers[i+1]
			}
			groups[i] = keys[marker+1 : end]
		}
		return groups
	}

	groups := make([][]toml.Key, len(items))
	cursor := 0
	for itemIndex, item := range items {
		seen := make(map[string]bool, len(item))
		for cursor < len(keys) {
			parts := []string(keys[cursor])
			if len(parts) <= len(prefix) || !tomlPathHasPrefix(parts, prefix) {
				cursor++
				continue
			}
			child := parts[len(prefix)]
			if len(parts) == len(prefix)+1 {
				if _, exists := item[child]; !exists || seen[child] {
					break
				}
				seen[child] = true
			}
			groups[itemIndex] = append(groups[itemIndex], keys[cursor])
			cursor++
		}
	}
	return groups
}

func equalTOMLPath(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	return tomlPathHasPrefix(left, right)
}

func tomlPathHasPrefix(path, prefix []string) bool {
	if len(path) < len(prefix) {
		return false
	}
	for i, part := range prefix {
		if path[i] != part {
			return false
		}
	}
	return true
}

func formatTOMLTime(value time.Time) string {
	switch value.Location().String() {
	case "date-local":
		return value.Format("2006-01-02")
	case "time-local":
		return value.Format("15:04:05.999999999")
	case "datetime-local":
		return value.Format("2006-01-02T15:04:05.999999999")
	default:
		return value.Format(time.RFC3339Nano)
	}
}

func writeTOMLValue(output *bytes.Buffer, value model.Value, path string) error {
	switch value.Kind() {
	case model.NullKind:
		return fmt.Errorf("%w at %q", ErrUnsupportedNull, path)
	case model.BoolKind:
		boolean, _ := value.BoolValue()
		output.WriteString(strconv.FormatBool(boolean))
	case model.NumberKind:
		number, _ := value.NumberValue()
		if strings.ContainsAny(number, ".eE") {
			parsed, err := strconv.ParseFloat(number, 64)
			if err != nil {
				return fmt.Errorf("TOML number at %q is out of range: %w", path, err)
			}
			if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
				return fmt.Errorf("TOML number at %q must be finite", path)
			}
		} else if _, err := strconv.ParseInt(number, 10, 64); err != nil {
			return fmt.Errorf("TOML integer at %q is out of range: %w", path, err)
		}
		output.WriteString(number)
	case model.StringKind:
		text, _ := value.StringValue()
		quoted, err := quoteTOMLString(text)
		if err != nil {
			return err
		}
		output.WriteString(quoted)
	case model.ArrayKind:
		values, _ := value.ArrayValues()
		output.WriteByte('[')
		for i, item := range values {
			if i > 0 {
				output.WriteString(", ")
			}
			if err := writeTOMLValue(output, item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
		output.WriteByte(']')
	case model.ObjectKind:
		object, ok := value.ObjectValue()
		if !ok {
			return fmt.Errorf("invalid object at %q", path)
		}
		output.WriteString("{ ")
		for i, entry := range object.Entries() {
			if i > 0 {
				output.WriteString(", ")
			}
			key := entry.Key
			if !isBareTOMLKey(key) {
				quoted, err := quoteTOMLString(key)
				if err != nil {
					return err
				}
				key = quoted
			}
			output.WriteString(key)
			output.WriteString(" = ")
			if err := writeTOMLValue(output, entry.Value, path+"."+entry.Key); err != nil {
				return err
			}
		}
		output.WriteString(" }")
	default:
		return fmt.Errorf("unsupported value kind %d at %q", value.Kind(), path)
	}
	return nil
}

func quoteTOMLString(value string) (string, error) {
	var output bytes.Buffer
	if err := toml.NewEncoder(&output).Encode(struct {
		Value string `toml:"value"`
	}{Value: value}); err != nil {
		return "", fmt.Errorf("encode TOML string: %w", err)
	}
	line := strings.TrimSuffix(output.String(), "\n")
	_, quoted, ok := strings.Cut(line, " = ")
	if !ok {
		return "", errors.New("unexpected TOML string encoding")
	}
	return quoted, nil
}

func isBareTOMLKey(key string) bool {
	if key == "" {
		return false
	}
	for _, char := range key {
		if !((char >= 'A' && char <= 'Z') ||
			(char >= 'a' && char <= 'z') ||
			(char >= '0' && char <= '9') ||
			char == '_' || char == '-') {
			return false
		}
	}
	return true
}

func appendPath(path []string, part string) []string {
	next := make([]string, len(path)+1)
	copy(next, path)
	next[len(path)] = part
	return next
}
