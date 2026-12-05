package query

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/alecthomas/participle/v2"
	"github.com/alecthomas/participle/v2/lexer"

	"filebase/internal/model"
)

var whereLexer = lexer.MustSimple([]lexer.SimpleRule{
	{Name: "Whitespace", Pattern: `\s+`},
	{Name: "String", Pattern: `"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'`},
	{Name: "Number", Pattern: `-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?`},
	{Name: "Ident", Pattern: `[A-Za-z_][A-Za-z0-9_.\\]*`},
	{Name: "Operator", Pattern: `!=|>=|<=|=|>|<|[()\[\],]`},
})

var whereParser = participle.MustBuild[orExpression](
	participle.Lexer(whereLexer),
	participle.Elide("Whitespace"),
)

type orExpression struct {
	Left  *andExpression   `parser:"@@"`
	Right []*andExpression `parser:"{\"OR\" @@}"`
}

type andExpression struct {
	Left  *notExpression   `parser:"@@"`
	Right []*notExpression `parser:"{\"AND\" @@}"`
}

type notExpression struct {
	Not     bool     `parser:"@\"NOT\"?"`
	Primary *primary `parser:"@@"`
}

type primary struct {
	Group     *orExpression `parser:"  \"(\" @@ \")\""`
	Predicate *predicate    `parser:"| @@"`
}

type predicate struct {
	Field     string             `parser:"@Ident"`
	Condition predicateCondition `parser:"@@"`
}

type predicateCondition struct {
	NotExists  bool        `parser:"  @\"not\" \"exists\""`
	Exists     bool        `parser:"| @\"exists\""`
	Comparison *comparison `parser:"| @@"`
}

type comparison struct {
	Operator string   `parser:"@(\"=\" | \"!=\" | \">\" | \">=\" | \"<\" | \"<=\" | \"contains\" | \"in\")"`
	Value    *literal `parser:"@@"`
}

type literal struct {
	Array   *arrayLiteral `parser:"  @@"`
	String  *string       `parser:"| @String"`
	Number  *string       `parser:"| @Number"`
	Boolean *string       `parser:"| @(\"true\" | \"false\")"`
	Null    bool          `parser:"| @\"null\""`
}

type arrayLiteral struct {
	Values []*literal `parser:"\"[\" [@@ {\",\" @@}] \"]\""`
}

// Where is a prevalidated conjunction of where expressions.
type Where struct {
	expressions []*orExpression
}

// CompileWhere parses and validates one or more expressions, joined with AND.
func CompileWhere(expressions []string) (*Where, error) {
	compiled := &Where{expressions: make([]*orExpression, 0, len(expressions))}
	for index, expression := range expressions {
		if strings.TrimSpace(expression) == "" {
			return nil, fmt.Errorf("where[%d] must not be empty", index)
		}
		parsed, err := whereParser.ParseString(fmt.Sprintf("where[%d]", index), expression)
		if err != nil {
			return nil, fmt.Errorf("parse where[%d]: %w", index, err)
		}
		if err := validateExpression(parsed); err != nil {
			return nil, fmt.Errorf("validate where[%d]: %w", index, err)
		}
		compiled.expressions = append(compiled.expressions, parsed)
	}
	return compiled, nil
}

// Match reports whether object satisfies every compiled expression.
func (where *Where) Match(object *model.OrderedObject) bool {
	if where == nil {
		return true
	}
	for _, expression := range where.expressions {
		if !matchOr(expression, object) {
			return false
		}
	}
	return true
}

func validateExpression(expression *orExpression) error {
	if err := validateAnd(expression.Left); err != nil {
		return err
	}
	for _, right := range expression.Right {
		if err := validateAnd(right); err != nil {
			return err
		}
	}
	return nil
}

func validateAnd(expression *andExpression) error {
	if err := validateNot(expression.Left); err != nil {
		return err
	}
	for _, right := range expression.Right {
		if err := validateNot(right); err != nil {
			return err
		}
	}
	return nil
}

func validateNot(expression *notExpression) error {
	return validatePrimary(expression.Primary)
}

func validatePrimary(expression *primary) error {
	if expression.Group != nil {
		return validateExpression(expression.Group)
	}
	if expression.Predicate == nil {
		return fmt.Errorf("expected a predicate")
	}
	if _, err := model.ParsePath(expression.Predicate.Field); err != nil {
		return fmt.Errorf("invalid field path %q: %w", expression.Predicate.Field, err)
	}
	if comparison := expression.Predicate.Condition.Comparison; comparison != nil {
		if comparison.Operator == "in" && comparison.Value.Array == nil {
			return fmt.Errorf("right-hand side of in must be an array")
		}
		if _, err := comparison.Value.toValue(); err != nil {
			return fmt.Errorf("invalid comparison value: %w", err)
		}
	}
	return nil
}

func matchOr(expression *orExpression, object *model.OrderedObject) bool {
	if matchAnd(expression.Left, object) {
		return true
	}
	for _, right := range expression.Right {
		if matchAnd(right, object) {
			return true
		}
	}
	return false
}

func matchAnd(expression *andExpression, object *model.OrderedObject) bool {
	if !matchNot(expression.Left, object) {
		return false
	}
	for _, right := range expression.Right {
		if !matchNot(right, object) {
			return false
		}
	}
	return true
}

func matchNot(expression *notExpression, object *model.OrderedObject) bool {
	matched := matchPrimary(expression.Primary, object)
	if expression.Not {
		return !matched
	}
	return matched
}

func matchPrimary(expression *primary, object *model.OrderedObject) bool {
	if expression.Group != nil {
		return matchOr(expression.Group, object)
	}
	return matchPredicate(expression.Predicate, object)
}

func matchPredicate(predicate *predicate, object *model.OrderedObject) bool {
	value, exists, err := object.GetPath(predicate.Field)
	if err != nil {
		exists = false
	}
	condition := predicate.Condition
	if condition.NotExists {
		return !exists
	}
	if condition.Exists {
		return exists
	}
	if !exists || condition.Comparison == nil {
		return false
	}

	comparison := condition.Comparison
	target, err := comparison.Value.toValue()
	if err != nil {
		return false
	}
	switch comparison.Operator {
	case "=":
		return value.Kind() == target.Kind() && value.Equal(target)
	case "!=":
		return value.Kind() == target.Kind() && !value.Equal(target)
	case ">", ">=", "<", "<=":
		ordered, ok := compareWhereValues(value, target)
		if !ok {
			return false
		}
		switch comparison.Operator {
		case ">":
			return ordered > 0
		case ">=":
			return ordered >= 0
		case "<":
			return ordered < 0
		default:
			return ordered <= 0
		}
	case "contains":
		if left, ok := value.StringValue(); ok {
			right, ok := target.StringValue()
			return ok && strings.Contains(left, right)
		}
		if values, ok := value.ArrayValues(); ok {
			for _, item := range values {
				if item.Kind() == target.Kind() && item.Equal(target) {
					return true
				}
			}
		}
		return false
	case "in":
		candidates, ok := target.ArrayValues()
		if !ok {
			return false
		}
		for _, candidate := range candidates {
			if candidate.Kind() == value.Kind() && candidate.Equal(value) {
				return true
			}
		}
	}
	return false
}

func compareWhereValues(left, right model.Value) (int, bool) {
	if left.Kind() != right.Kind() {
		return 0, false
	}
	switch left.Kind() {
	case model.BoolKind:
		leftValue, _ := left.BoolValue()
		rightValue, _ := right.BoolValue()
		if leftValue == rightValue {
			return 0, true
		}
		if !leftValue {
			return -1, true
		}
		return 1, true
	case model.NumberKind:
		leftValue, _ := left.NumberValue()
		rightValue, _ := right.NumberValue()
		leftRat, leftOK := new(big.Rat).SetString(leftValue)
		rightRat, rightOK := new(big.Rat).SetString(rightValue)
		if !leftOK || !rightOK {
			return 0, false
		}
		return leftRat.Cmp(rightRat), true
	case model.StringKind:
		leftValue, _ := left.StringValue()
		rightValue, _ := right.StringValue()
		return strings.Compare(leftValue, rightValue), true
	default:
		return 0, false
	}
}

func (value *literal) toValue() (model.Value, error) {
	if value.Array != nil {
		items := make([]model.Value, 0, len(value.Array.Values))
		for _, item := range value.Array.Values {
			converted, err := item.toValue()
			if err != nil {
				return model.Value{}, err
			}
			items = append(items, converted)
		}
		return model.Array(items...), nil
	}
	if value.String != nil {
		text, err := decodeString(*value.String)
		if err != nil {
			return model.Value{}, err
		}
		return model.String(text), nil
	}
	if value.Number != nil {
		return model.Number(*value.Number)
	}
	if value.Boolean != nil {
		return model.Bool(*value.Boolean == "true"), nil
	}
	if value.Null {
		return model.Null(), nil
	}
	return model.Value{}, fmt.Errorf("invalid literal")
}

func decodeString(raw string) (string, error) {
	if raw[0] == '"' {
		return strconv.Unquote(raw)
	}
	var inner strings.Builder
	for index := 1; index < len(raw)-1; index++ {
		character := raw[index]
		if character == '\\' {
			index++
			if index >= len(raw)-1 {
				return "", fmt.Errorf("invalid escape in string literal")
			}
			if raw[index] == '\'' {
				inner.WriteByte('\'')
			} else {
				inner.WriteByte('\\')
				inner.WriteByte(raw[index])
			}
			continue
		}
		if character == '"' {
			inner.WriteByte('\\')
		}
		inner.WriteByte(character)
	}
	return strconv.Unquote("\"" + inner.String() + "\"")
}
