package codec

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"filebase/internal/model"

	"gopkg.in/yaml.v3"
)

type YAMLCodec struct{}

var (
	_                 Codec = YAMLCodec{}
	yamlIntegerNumber       = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
	yamlFloatNumber         = regexp.MustCompile(`^-?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))([eE][+-]?[0-9]+)?$`)
)

func (YAMLCodec) Decode(data []byte, options DecodeOptions) (DecodeResult, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return ignoredOrError(options.Strict, "YAML document is empty")
		}
		return DecodeResult{}, fmt.Errorf("decode YAML: %w", err)
	}

	var extra yaml.Node
	if err := decoder.Decode(&extra); err == nil {
		return ignoredOrError(options.Strict, "YAML must contain exactly one document")
	} else if !errors.Is(err, io.EOF) {
		return DecodeResult{}, fmt.Errorf("decode YAML trailing content: %w", err)
	}

	if document.Kind != yaml.DocumentNode || len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return ignoredOrError(options.Strict, "YAML top-level value must be an object")
	}
	value, err := decodeYAMLNode(document.Content[0], make(map[*yaml.Node]bool))
	if err != nil {
		return DecodeResult{}, fmt.Errorf("decode YAML value: %w", err)
	}
	object, ok := value.ObjectValue()
	if !ok {
		return DecodeResult{}, errors.New("YAML top-level value must be an object")
	}
	return DecodeResult{Document: model.NewDocument(*object, nil)}, nil
}

func (YAMLCodec) Encode(document model.Document) ([]byte, error) {
	if len(document.Body) != 0 {
		return nil, errors.New("YAML does not support a document body")
	}
	root, err := encodeYAMLObject(&document.Data)
	if err != nil {
		return nil, err
	}
	yamlDocument := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	if err := encoder.Encode(yamlDocument); err != nil {
		return nil, fmt.Errorf("encode YAML: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("finish YAML: %w", err)
	}
	return output.Bytes(), nil
}

func ignoredOrError(strict bool, message string) (DecodeResult, error) {
	if strict {
		return DecodeResult{}, errors.New(message)
	}
	return DecodeResult{Ignored: true}, nil
}

func decodeYAMLNode(node *yaml.Node, ancestors map[*yaml.Node]bool) (model.Value, error) {
	if node == nil {
		return model.Value{}, errors.New("nil YAML node")
	}
	if ancestors[node] {
		return model.Value{}, errors.New("recursive YAML alias is not supported")
	}
	ancestors[node] = true
	defer delete(ancestors, node)

	switch node.Kind {
	case yaml.AliasNode:
		return decodeYAMLNode(node.Alias, ancestors)
	case yaml.ScalarNode:
		return decodeYAMLScalar(node)
	case yaml.SequenceNode:
		values := make([]model.Value, 0, len(node.Content))
		for _, child := range node.Content {
			value, err := decodeYAMLNode(child, ancestors)
			if err != nil {
				return model.Value{}, err
			}
			values = append(values, value)
		}
		return model.Array(values...), nil
	case yaml.MappingNode:
		if len(node.Content)%2 != 0 {
			return model.Value{}, errors.New("YAML mapping has an unmatched key")
		}
		object := model.NewOrderedObject()
		for i := 0; i < len(node.Content); i += 2 {
			keyNode := node.Content[i]
			if keyNode.Kind != yaml.ScalarNode {
				return model.Value{}, errors.New("YAML object keys must be scalars")
			}
			if _, exists := object.Get(keyNode.Value); exists {
				return model.Value{}, fmt.Errorf("duplicate YAML object key %q", keyNode.Value)
			}
			value, err := decodeYAMLNode(node.Content[i+1], ancestors)
			if err != nil {
				return model.Value{}, err
			}
			object.Set(keyNode.Value, value)
		}
		return model.Object(*object), nil
	default:
		return model.Value{}, fmt.Errorf("unsupported YAML node kind %d", node.Kind)
	}
}

func decodeYAMLScalar(node *yaml.Node) (model.Value, error) {
	switch node.Tag {
	case "!!null":
		return model.Null(), nil
	case "!!bool":
		switch strings.ToLower(node.Value) {
		case "true":
			return model.Bool(true), nil
		case "false":
			return model.Bool(false), nil
		default:
			return model.String(node.Value), nil
		}
	case "!!int":
		number := strings.TrimPrefix(node.Value, "+")
		if !yamlIntegerNumber.MatchString(number) {
			return model.Value{}, fmt.Errorf("unsupported YAML integer %q", node.Value)
		}
		return model.Number(number)
	case "!!float":
		number := normalizeYAMLFloat(node.Value)
		if !yamlFloatNumber.MatchString(number) {
			return model.Value{}, fmt.Errorf("unsupported YAML number %q", node.Value)
		}
		return model.Number(number)
	case "!!str", "!!timestamp":
		return model.String(node.Value), nil
	default:
		return model.Value{}, fmt.Errorf("unsupported YAML scalar tag %q", node.Tag)
	}
}

func normalizeYAMLFloat(raw string) string {
	number := strings.TrimPrefix(raw, "+")
	if strings.HasPrefix(number, ".") || strings.HasPrefix(number, "-.") {
		sign := ""
		if strings.HasPrefix(number, "-") {
			sign = "-"
			number = number[1:]
		}
		number = sign + "0" + number
	}
	if strings.HasSuffix(number, ".") {
		number += "0"
	}
	return number
}

func encodeYAMLObject(object *model.OrderedObject) (*yaml.Node, error) {
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, entry := range object.Entries() {
		key := &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: entry.Key,
			Style: yaml.DoubleQuotedStyle,
		}
		value, err := encodeYAMLValue(entry.Value)
		if err != nil {
			return nil, err
		}
		node.Content = append(node.Content, key, value)
	}
	return node, nil
}

func encodeYAMLValue(value model.Value) (*yaml.Node, error) {
	switch value.Kind() {
	case model.NullKind:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
	case model.BoolKind:
		boolean, _ := value.BoolValue()
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: fmt.Sprint(boolean)}, nil
	case model.NumberKind:
		number, _ := value.NumberValue()
		tag := "!!int"
		if strings.ContainsAny(number, ".eE") {
			tag = "!!float"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: number}, nil
	case model.StringKind:
		text, _ := value.StringValue()
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text, Style: yaml.DoubleQuotedStyle}, nil
	case model.ArrayKind:
		values, _ := value.ArrayValues()
		node := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range values {
			child, err := encodeYAMLValue(item)
			if err != nil {
				return nil, err
			}
			node.Content = append(node.Content, child)
		}
		return node, nil
	case model.ObjectKind:
		object, ok := value.ObjectValue()
		if !ok {
			return nil, errors.New("invalid object value")
		}
		return encodeYAMLObject(object)
	default:
		return nil, fmt.Errorf("unsupported value kind %d", value.Kind())
	}
}
