package codec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"filebase/internal/model"
)

type JSONCodec struct{}

var _ Codec = JSONCodec{}

func (JSONCodec) Decode(data []byte, options DecodeOptions) (DecodeResult, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	value, err := decodeJSONValue(decoder)
	if err != nil {
		return DecodeResult{}, fmt.Errorf("decode JSON: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return DecodeResult{}, errors.New("decode JSON: multiple top-level values")
		}
		return DecodeResult{}, fmt.Errorf("decode JSON trailing content: %w", err)
	}

	object, ok := value.ObjectValue()
	if !ok {
		if options.Strict {
			return DecodeResult{}, errors.New("JSON top-level value must be an object")
		}
		return DecodeResult{Ignored: true}, nil
	}
	return DecodeResult{Document: model.NewDocument(*object, nil)}, nil
}

func (JSONCodec) Encode(document model.Document) ([]byte, error) {
	if len(document.Body) != 0 {
		return nil, errors.New("JSON does not support a document body")
	}
	var output bytes.Buffer
	if err := writeJSONObject(&output, &document.Data, 0); err != nil {
		return nil, err
	}
	output.WriteByte('\n')
	return output.Bytes(), nil
}

func decodeJSONValue(decoder *json.Decoder) (model.Value, error) {
	token, err := decoder.Token()
	if err != nil {
		return model.Value{}, err
	}
	switch token := token.(type) {
	case json.Delim:
		switch token {
		case '{':
			object := model.NewOrderedObject()
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return model.Value{}, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return model.Value{}, errors.New("object key is not a string")
				}
				value, err := decodeJSONValue(decoder)
				if err != nil {
					return model.Value{}, err
				}
				object.Set(key, value)
			}
			if _, err := decoder.Token(); err != nil {
				return model.Value{}, err
			}
			return model.Object(*object), nil
		case '[':
			var values []model.Value
			for decoder.More() {
				value, err := decodeJSONValue(decoder)
				if err != nil {
					return model.Value{}, err
				}
				values = append(values, value)
			}
			if _, err := decoder.Token(); err != nil {
				return model.Value{}, err
			}
			return model.Array(values...), nil
		default:
			return model.Value{}, fmt.Errorf("unexpected delimiter %q", token)
		}
	case nil:
		return model.Null(), nil
	case bool:
		return model.Bool(token), nil
	case string:
		return model.String(token), nil
	case json.Number:
		return model.Number(token.String())
	default:
		return model.Value{}, fmt.Errorf("unsupported JSON token %T", token)
	}
}

func writeJSONObject(output *bytes.Buffer, object *model.OrderedObject, depth int) error {
	entries := object.Entries()
	if len(entries) == 0 {
		output.WriteString("{}")
		return nil
	}
	output.WriteString("{\n")
	for i, entry := range entries {
		writeIndent(output, depth+1)
		if err := writeJSONString(output, entry.Key); err != nil {
			return err
		}
		output.WriteString(": ")
		if err := writeJSONValue(output, entry.Value, depth+1); err != nil {
			return err
		}
		if i < len(entries)-1 {
			output.WriteByte(',')
		}
		output.WriteByte('\n')
	}
	writeIndent(output, depth)
	output.WriteByte('}')
	return nil
}

func writeJSONValue(output *bytes.Buffer, value model.Value, depth int) error {
	switch value.Kind() {
	case model.NullKind:
		output.WriteString("null")
	case model.BoolKind:
		boolean, _ := value.BoolValue()
		output.WriteString(strconv.FormatBool(boolean))
	case model.NumberKind:
		number, _ := value.NumberValue()
		output.WriteString(number)
	case model.StringKind:
		text, _ := value.StringValue()
		return writeJSONString(output, text)
	case model.ArrayKind:
		values, _ := value.ArrayValues()
		if len(values) == 0 {
			output.WriteString("[]")
			return nil
		}
		output.WriteString("[\n")
		for i, item := range values {
			writeIndent(output, depth+1)
			if err := writeJSONValue(output, item, depth+1); err != nil {
				return err
			}
			if i < len(values)-1 {
				output.WriteByte(',')
			}
			output.WriteByte('\n')
		}
		writeIndent(output, depth)
		output.WriteByte(']')
	case model.ObjectKind:
		object, ok := value.ObjectValue()
		if !ok {
			return errors.New("invalid object value")
		}
		return writeJSONObject(output, object, depth)
	default:
		return fmt.Errorf("unsupported value kind %d", value.Kind())
	}
	return nil
}

func writeJSONString(output *bytes.Buffer, value string) error {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return err
	}
	encodedValue := bytes.TrimSuffix(encoded.Bytes(), []byte{'\n'})
	// encoding/json escapes these line separators even with HTML escaping disabled.
	encodedValue = bytes.ReplaceAll(encodedValue, []byte(`\u2028`), []byte("\u2028"))
	encodedValue = bytes.ReplaceAll(encodedValue, []byte(`\u2029`), []byte("\u2029"))
	output.Write(encodedValue)
	return nil
}

func writeIndent(output *bytes.Buffer, depth int) {
	for range depth * 2 {
		output.WriteByte(' ')
	}
}
