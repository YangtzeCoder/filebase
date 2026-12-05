package model

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// Kind identifies one of the model's six JSON-compatible value types.
type Kind uint8

const (
	NullKind Kind = iota
	BoolKind
	NumberKind
	StringKind
	ArrayKind
	ObjectKind
)

// Value is a tagged value. Constructors and accessors preserve the selected kind.
type Value struct {
	kind    Kind
	boolean bool
	number  string
	text    string
	array   []Value
	object  *OrderedObject
}

var jsonNumberPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// Null constructs a null value.
func Null() Value {
	return Value{kind: NullKind}
}

// Bool constructs a boolean value.
func Bool(value bool) Value {
	return Value{kind: BoolKind, boolean: value}
}

// Number constructs a number from its JSON decimal representation.
func Number(value string) (Value, error) {
	if !jsonNumberPattern.MatchString(value) {
		return Value{}, fmt.Errorf("%w: %q", ErrInvalidNumber, value)
	}
	return Value{kind: NumberKind, number: value}, nil
}

// String constructs a string value.
func String(value string) Value {
	return Value{kind: StringKind, text: value}
}

// Array constructs an array value and copies the supplied slice.
func Array(values ...Value) Value {
	return Value{kind: ArrayKind, array: append([]Value(nil), values...)}
}

// Object constructs an object value with a deep copy of value.
func Object(value OrderedObject) Value {
	cloned := value.Clone()
	return Value{kind: ObjectKind, object: cloned}
}

// Kind returns the value's type.
func (v Value) Kind() Kind {
	return v.kind
}

// BoolValue returns the boolean and whether the value is a boolean.
func (v Value) BoolValue() (bool, bool) {
	return v.boolean, v.kind == BoolKind
}

// NumberValue returns the original JSON number text and whether the value is a number.
func (v Value) NumberValue() (string, bool) {
	return v.number, v.kind == NumberKind
}

// StringValue returns the string and whether the value is a string.
func (v Value) StringValue() (string, bool) {
	return v.text, v.kind == StringKind
}

// ArrayValues returns a copy of the array elements and whether the value is an array.
func (v Value) ArrayValues() ([]Value, bool) {
	if v.kind != ArrayKind {
		return nil, false
	}
	return append([]Value(nil), v.array...), true
}

// ObjectValue returns the mutable object held by the value.
func (v Value) ObjectValue() (*OrderedObject, bool) {
	if v.kind != ObjectKind || v.object == nil {
		return nil, false
	}
	return v.object, true
}

// Clone returns a deep copy of the value.
func (v Value) Clone() Value {
	switch v.kind {
	case ArrayKind:
		cloned := make([]Value, len(v.array))
		for i, item := range v.array {
			cloned[i] = item.Clone()
		}
		v.array = cloned
	case ObjectKind:
		if v.object != nil {
			v.object = v.object.Clone()
		}
	}
	return v
}

// Equal compares values logically; object key order is not significant.
func (v Value) Equal(other Value) bool {
	if v.kind != other.kind {
		return false
	}
	switch v.kind {
	case NullKind:
		return true
	case BoolKind:
		return v.boolean == other.boolean
	case NumberKind:
		return canonicalNumber(v.number) == canonicalNumber(other.number)
	case StringKind:
		return v.text == other.text
	case ArrayKind:
		if len(v.array) != len(other.array) {
			return false
		}
		for i := range v.array {
			if !v.array[i].Equal(other.array[i]) {
				return false
			}
		}
		return true
	case ObjectKind:
		return v.object.Equal(other.object)
	default:
		return false
	}
}

func canonicalNumber(raw string) string {
	exponentPart := ""
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		exponentPart = raw[i+1:]
		raw = raw[:i]
	}

	exponent := new(big.Int)
	if exponentPart != "" {
		exponent.SetString(exponentPart, 10)
	}
	sign := ""
	if strings.HasPrefix(raw, "-") {
		sign = "-"
		raw = raw[1:]
	}

	integer, fraction, _ := strings.Cut(raw, ".")
	digits := strings.TrimLeft(integer+fraction, "0")
	if digits == "" {
		return "0"
	}
	exponent.Sub(exponent, big.NewInt(int64(len(fraction))))
	trimmed := strings.TrimRight(digits, "0")
	exponent.Add(exponent, big.NewInt(int64(len(digits)-len(trimmed))))
	return sign + trimmed + "e" + exponent.String()
}
