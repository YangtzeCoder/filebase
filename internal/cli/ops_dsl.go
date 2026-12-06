package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/alecthomas/participle/v2"
	"github.com/alecthomas/participle/v2/lexer"

	"filebase/internal/model"
	"filebase/internal/update"
)

var opsDSLLexer = lexer.MustSimple([]lexer.SimpleRule{
	{Name: "Whitespace", Pattern: `[ \t]+`},
	{Name: "Newline", Pattern: `\r\n|\r|\n`},
	{Name: "String", Pattern: `"(?:\\.|[^"\\\r\n])*"|'(?:\\.|[^'\\\r\n])*'`},
	{Name: "Number", Pattern: `-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?`},
	{Name: "Path", Pattern: `[-\p{L}\p{M}\p{N}_.\\]+`},
	{Name: "Punctuation", Pattern: `[\[\]\{\}:,=]`},
})

var opsDSLParser = participle.MustBuild[opsSyntax](
	participle.Lexer(opsDSLLexer),
	participle.Elide("Whitespace"),
)

type opsSyntax struct {
	Set    *opsSetSyntax    `parser:"  @@"`
	Add    *opsAddSyntax    `parser:"| @@"`
	Unset  *opsUnsetSyntax  `parser:"| @@"`
	Rename *opsRenameSyntax `parser:"| @@"`
}

type opsSetSyntax struct {
	Pos     lexer.Position
	Path    opsPath     `parser:"'set' @@"`
	Value   *opsValue   `parser:"'=' @@"`
	Options *opsOptions `parser:"@@?"`
}

type opsAddSyntax struct {
	Pos     lexer.Position
	Path    opsPath     `parser:"'add' @@"`
	Value   *opsValue   `parser:"'=' @@"`
	Options *opsOptions `parser:"@@?"`
}

type opsUnsetSyntax struct {
	Pos     lexer.Position
	Path    opsPath     `parser:"'unset' @@"`
	Options *opsOptions `parser:"@@?"`
}

type opsRenameSyntax struct {
	Pos     lexer.Position
	From    opsPath     `parser:"'rename' @@"`
	Keyword opsKeyword  `parser:"@@"`
	To      opsPath     `parser:"@@"`
	Options *opsOptions `parser:"@@?"`
}

type opsPath struct {
	Pos    lexer.Position
	EndPos lexer.Position
	Raw    string `parser:"@(Path | Number | String)"`
}

type opsKeyword struct {
	Pos    lexer.Position
	EndPos lexer.Position
	Value  string `parser:"@Path"`
}

type opsOptions struct {
	Pos     lexer.Position
	Options []*opsOption `parser:"'with' @@ {',' @@}"`
}

type opsOption struct {
	Pos   lexer.Position
	Name  string    `parser:"@(Path | Number)"`
	Value *opsValue `parser:"('=' @@)?"`
}

type opsValue struct {
	Pos     lexer.Position
	EndPos  lexer.Position
	String  *string    `parser:"  @String"`
	Number  *string    `parser:"| @Number"`
	Boolean *string    `parser:"| @(\"true\" | \"false\")"`
	Null    bool       `parser:"| @\"null\""`
	Array   *opsArray  `parser:"| @@"`
	Object  *opsObject `parser:"| @@"`
	Bare    *string    `parser:"| @Path"`
}

type opsArray struct {
	Pos    lexer.Position
	Values []*opsValue `parser:"'[' [@@ {',' @@}] ']'"`
}

type opsObject struct {
	Pos     lexer.Position
	Entries []*opsObjectEntry `parser:"'{' [@@ {',' @@}] '}'"`
}

type opsObjectEntry struct {
	Pos   lexer.Position
	Key   string    `parser:"@String"`
	Value *opsValue `parser:"':' @@"`
}

type opsDSLFailure struct {
	column  int
	message string
}

func (e *opsDSLFailure) Error() string {
	return e.message
}

func parseOpsDSL(input string) (update.Operation, int, error) {
	if strings.Trim(input, " \t") == "" {
		return update.Operation{}, 1, &opsDSLFailure{column: 1, message: "operation must not be empty"}
	}
	runes := []rune(input)
	for index, char := range runes {
		if char == '\n' || char == '\r' {
			return update.Operation{}, index + 1, &opsDSLFailure{column: index + 1, message: "operation must be written on one line"}
		}
	}

	syntax, err := opsDSLParser.ParseString("ops", input)
	if err != nil {
		var positioned participle.Error
		if ok := errors.As(err, &positioned); ok {
			position := positioned.Position()
			column := position.Column
			if column < 1 {
				column = 1
			}
			return update.Operation{}, column, &opsDSLFailure{column: column, message: positioned.Message()}
		}
		return update.Operation{}, 1, &opsDSLFailure{column: 1, message: err.Error()}
	}
	operation, err := syntax.operation()
	if err != nil {
		if positioned, ok := err.(*opsDSLFailure); ok {
			return update.Operation{}, positioned.column, err
		}
		return update.Operation{}, 1, &opsDSLFailure{column: 1, message: err.Error()}
	}
	return operation, 0, nil
}

func (syntax *opsSyntax) operation() (update.Operation, error) {
	switch {
	case syntax.Set != nil:
		if err := requireSpaceAfterKeyword(syntax.Set.Pos, syntax.Set.Path.Pos, "set"); err != nil {
			return update.Operation{}, err
		}
		path, err := syntax.Set.Path.value()
		if err != nil {
			return update.Operation{}, err
		}
		value, err := syntax.Set.Value.value()
		if err != nil {
			return update.Operation{}, err
		}
		return operationWithOptions(update.Operation{Op: "set", Path: path, Value: value, HasValue: true}, syntax.Set.Options, syntax.Set.Value.EndPos.Column)
	case syntax.Add != nil:
		if err := requireSpaceAfterKeyword(syntax.Add.Pos, syntax.Add.Path.Pos, "add"); err != nil {
			return update.Operation{}, err
		}
		path, err := syntax.Add.Path.value()
		if err != nil {
			return update.Operation{}, err
		}
		value, err := syntax.Add.Value.value()
		if err != nil {
			return update.Operation{}, err
		}
		return operationWithOptions(update.Operation{Op: "add", Path: path, Value: value, HasValue: true}, syntax.Add.Options, syntax.Add.Value.EndPos.Column)
	case syntax.Unset != nil:
		if err := requireSpaceAfterKeyword(syntax.Unset.Pos, syntax.Unset.Path.Pos, "unset"); err != nil {
			return update.Operation{}, err
		}
		path, err := syntax.Unset.Path.value()
		if err != nil {
			return update.Operation{}, err
		}
		return operationWithOptions(update.Operation{Op: "unset", Path: path}, syntax.Unset.Options, syntax.Unset.Path.EndPos.Column)
	case syntax.Rename != nil:
		if err := requireSpaceAfterKeyword(syntax.Rename.Pos, syntax.Rename.From.Pos, "rename"); err != nil {
			return update.Operation{}, err
		}
		if syntax.Rename.From.EndPos.Column >= syntax.Rename.Keyword.Pos.Column {
			return update.Operation{}, failureAt(syntax.Rename.Keyword.Pos, "expected horizontal whitespace before 'to'")
		}
		if syntax.Rename.Keyword.Value != "to" {
			return update.Operation{}, failureAt(syntax.Rename.Keyword.Pos, "expected 'to' after source path")
		}
		if syntax.Rename.To.Pos.Column <= syntax.Rename.Keyword.EndPos.Column {
			return update.Operation{}, failureAt(syntax.Rename.To.Pos, "expected horizontal whitespace after 'to'")
		}
		from, err := syntax.Rename.From.value()
		if err != nil {
			return update.Operation{}, err
		}
		to, err := syntax.Rename.To.value()
		if err != nil {
			return update.Operation{}, err
		}
		return operationWithOptions(update.Operation{Op: "rename", From: from, To: to}, syntax.Rename.Options, syntax.Rename.To.EndPos.Column)
	default:
		return update.Operation{}, &opsDSLFailure{column: 1, message: "expected an operation"}
	}
}

func requireSpaceAfterKeyword(keyword, argument lexer.Position, name string) error {
	if argument.Column <= keyword.Column+len(name) {
		return failureAt(argument, fmt.Sprintf("expected horizontal whitespace after %s", name))
	}
	return nil
}

func operationWithOptions(operation update.Operation, options *opsOptions, previousEndColumn int) (update.Operation, error) {
	if options == nil {
		return operation, nil
	}
	if options.Pos.Column <= previousEndColumn {
		return update.Operation{}, failureAt(options.Pos, "expected horizontal whitespace before 'with'")
	}
	seen := make(map[string]bool, len(options.Options))
	if len(options.Options) == 0 || options.Options[0].Pos.Column <= options.Pos.Column+len("with") {
		return update.Operation{}, failureAt(options.Pos, "expected horizontal whitespace after 'with'")
	}
	for _, option := range options.Options {
		if seen[option.Name] {
			return update.Operation{}, failureAt(option.Pos, fmt.Sprintf("duplicate option %q", option.Name))
		}
		seen[option.Name] = true
		if option.Name != "overwrite" {
			return update.Operation{}, failureAt(option.Pos, fmt.Sprintf("unknown option %q", option.Name))
		}
		if option.Value != nil {
			return update.Operation{}, failureAt(option.Pos, "option 'overwrite' does not take a value")
		}
		if operation.Op != "rename" {
			return update.Operation{}, failureAt(option.Pos, "option 'overwrite' is only valid for rename")
		}
		operation.Overwrite = true
	}
	return operation, nil
}

func (path opsPath) value() (string, error) {
	value := path.Raw
	if isQuoted(value) {
		decoded, offset, err := decodeOpsString(value)
		if err != nil {
			return "", failureAtColumn(path.Pos.Column+offset, err.Error())
		}
		value = decoded
	}
	if _, err := model.ParsePath(value); err != nil {
		return "", failureAt(path.Pos, fmt.Sprintf("invalid field path: %v", err))
	}
	return value, nil
}

func (value *opsValue) value() (model.Value, error) {
	switch {
	case value.String != nil:
		decoded, offset, err := decodeOpsString(*value.String)
		if err != nil {
			return model.Value{}, &opsDSLFailure{column: value.Pos.Column + offset, message: err.Error()}
		}
		return model.String(decoded), nil
	case value.Number != nil:
		number, err := model.Number(*value.Number)
		if err != nil {
			return model.Value{}, failureAt(value.Pos, err.Error())
		}
		return number, nil
	case value.Boolean != nil:
		return model.Bool(*value.Boolean == "true"), nil
	case value.Null:
		return model.Null(), nil
	case value.Array != nil:
		values := make([]model.Value, 0, len(value.Array.Values))
		for _, item := range value.Array.Values {
			parsed, err := item.value()
			if err != nil {
				return model.Value{}, err
			}
			values = append(values, parsed)
		}
		return model.Array(values...), nil
	case value.Object != nil:
		object := model.NewOrderedObject()
		for _, entry := range value.Object.Entries {
			key, offset, err := decodeOpsString(entry.Key)
			if err != nil {
				return model.Value{}, failureAtColumn(entry.Pos.Column+offset, err.Error())
			}
			if _, exists := object.Get(key); exists {
				return model.Value{}, failureAt(entry.Pos, fmt.Sprintf("duplicate object key %q", key))
			}
			parsed, err := entry.Value.value()
			if err != nil {
				return model.Value{}, err
			}
			object.Set(key, parsed)
		}
		return model.Object(*object), nil
	case value.Bare != nil:
		return model.Value{}, failureAt(value.Pos, fmt.Sprintf("invalid value %q", *value.Bare))
	default:
		return model.Value{}, failureAt(value.Pos, "expected a value")
	}
}

func failureAt(position lexer.Position, message string) *opsDSLFailure {
	return failureAtColumn(position.Column, message)
}

func failureAtColumn(column int, message string) *opsDSLFailure {
	if column < 1 {
		column = 1
	}
	return &opsDSLFailure{column: column, message: message}
}

func isQuoted(value string) bool {
	return len(value) >= 2 && (value[0] == '\'' || value[0] == '"')
}

func decodeOpsString(raw string) (string, int, error) {
	runes := []rune(raw)
	if len(runes) < 2 || (runes[0] != '\'' && runes[0] != '"') || runes[len(runes)-1] != runes[0] {
		return "", 0, fmt.Errorf("invalid quoted string")
	}
	var decoded strings.Builder
	for index := 1; index < len(runes)-1; {
		char := runes[index]
		if char < 0x20 {
			return "", index, fmt.Errorf("unescaped control character in string")
		}
		if char != '\\' {
			decoded.WriteRune(char)
			index++
			continue
		}
		escapeColumn := index
		index++
		if index >= len(runes)-1 {
			return "", escapeColumn, fmt.Errorf("incomplete string escape")
		}
		escaped := runes[index]
		index++
		switch escaped {
		case '\\', '\'', '"', '/':
			decoded.WriteRune(escaped)
		case 'b':
			decoded.WriteByte('\b')
		case 'f':
			decoded.WriteByte('\f')
		case 'n':
			decoded.WriteByte('\n')
		case 'r':
			decoded.WriteByte('\r')
		case 't':
			decoded.WriteByte('\t')
		case 'u':
			first, next, err := parseHexEscape(runes, index)
			if err != nil {
				return "", next, err
			}
			index = next
			if 0xD800 <= first && first <= 0xDBFF {
				if index+1 >= len(runes)-1 || runes[index] != '\\' || runes[index+1] != 'u' {
					return "", escapeColumn, fmt.Errorf("high surrogate must be followed by a low surrogate")
				}
				second, next, err := parseHexEscape(runes, index+2)
				if err != nil {
					return "", index, err
				}
				if second < 0xDC00 || second > 0xDFFF {
					return "", index, fmt.Errorf("invalid low surrogate")
				}
				decoded.WriteRune(utf16.DecodeRune(rune(first), rune(second)))
				index = next
			} else if 0xDC00 <= first && first <= 0xDFFF {
				return "", escapeColumn, fmt.Errorf("unpaired low surrogate")
			} else {
				decoded.WriteRune(rune(first))
			}
		default:
			return "", escapeColumn, fmt.Errorf("invalid string escape \\%c", escaped)
		}
	}
	return decoded.String(), 0, nil
}

func parseHexEscape(runes []rune, start int) (uint16, int, error) {
	if start+4 > len(runes)-1 {
		return 0, start, fmt.Errorf("incomplete Unicode escape")
	}
	var code uint16
	for index := start; index < start+4; index++ {
		digit, err := strconv.ParseUint(string(runes[index]), 16, 4)
		if err != nil {
			return 0, index, fmt.Errorf("invalid Unicode escape")
		}
		code = code<<4 | uint16(digit)
	}
	return code, start + 4, nil
}
