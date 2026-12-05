package model

import (
	"fmt"
	"strings"
)

// ParsePath splits a dotted path; \. and \\ escape a literal dot and backslash.
func ParsePath(path string) ([]string, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: path is empty", ErrInvalidPath)
	}
	var (
		parts   []string
		current strings.Builder
		escaped bool
	)
	for _, char := range path {
		if escaped {
			if char != '.' && char != '\\' {
				return nil, fmt.Errorf("%w: unsupported escape \\%c", ErrInvalidPath, char)
			}
			current.WriteRune(char)
			escaped = false
			continue
		}
		switch char {
		case '\\':
			escaped = true
		case '.':
			if current.Len() == 0 {
				return nil, fmt.Errorf("%w: empty path component", ErrInvalidPath)
			}
			parts = append(parts, current.String())
			current.Reset()
		default:
			current.WriteRune(char)
		}
	}
	if escaped {
		return nil, fmt.Errorf("%w: trailing escape", ErrInvalidPath)
	}
	if current.Len() == 0 {
		return nil, fmt.Errorf("%w: empty path component", ErrInvalidPath)
	}
	return append(parts, current.String()), nil
}

// GetPath reads a dotted path. A missing field returns ok=false.
func (o *OrderedObject) GetPath(path string) (Value, bool, error) {
	parts, err := ParsePath(path)
	if err != nil {
		return Value{}, false, err
	}
	current := o
	for i, part := range parts {
		value, ok := current.Get(part)
		if !ok {
			return Value{}, false, nil
		}
		if i == len(parts)-1 {
			return value, true, nil
		}
		current, ok = value.ObjectValue()
		if !ok {
			return Value{}, false, fmt.Errorf("%w: %q", ErrPathTypeConflict, strings.Join(parts[:i+1], "."))
		}
	}
	return Value{}, false, nil
}

// SetPath writes a dotted path, creating missing intermediate objects.
func (o *OrderedObject) SetPath(path string, value Value) error {
	if o == nil {
		return ErrNilObject
	}
	parts, err := ParsePath(path)
	if err != nil {
		return err
	}
	parent, err := o.parent(parts, true)
	if err != nil {
		return err
	}
	parent.Set(parts[len(parts)-1], value)
	return nil
}

// DeletePath removes a dotted path. A missing field returns ok=false.
func (o *OrderedObject) DeletePath(path string) (Value, bool, error) {
	parts, err := ParsePath(path)
	if err != nil {
		return Value{}, false, err
	}
	parent, err := o.parent(parts, false)
	if err != nil || parent == nil {
		return Value{}, false, err
	}
	value, ok := parent.Delete(parts[len(parts)-1])
	return value, ok, nil
}

// MovePath moves a field and refuses to overwrite an existing destination.
// Same-object renames retain the source position; cross-object moves append.
func (o *OrderedObject) MovePath(from, to string) error {
	if o == nil {
		return ErrNilObject
	}
	source, err := ParsePath(from)
	if err != nil {
		return err
	}
	destination, err := ParsePath(to)
	if err != nil {
		return err
	}
	if equalPath(source, destination) {
		return nil
	}
	if pathPrefix(source, destination) {
		return fmt.Errorf("%w: destination is inside source", ErrInvalidPath)
	}

	sourceParent, err := o.parent(source, false)
	if err != nil {
		return err
	}
	if sourceParent == nil {
		return fmt.Errorf("%w: %q", ErrPathNotFound, from)
	}
	value, exists := sourceParent.Get(source[len(source)-1])
	if !exists {
		return fmt.Errorf("%w: %q", ErrPathNotFound, from)
	}

	destinationParent, err := o.parent(destination, false)
	if err != nil {
		return err
	}
	if destinationParent != nil {
		if _, exists := destinationParent.Get(destination[len(destination)-1]); exists {
			return fmt.Errorf("%w: %q", ErrPathConflict, to)
		}
		if destinationParent == sourceParent {
			return sourceParent.RenameKey(source[len(source)-1], destination[len(destination)-1])
		}
	} else {
		destinationParent, err = o.parent(destination, true)
		if err != nil {
			return err
		}
	}

	destinationParent.Set(destination[len(destination)-1], value)
	sourceParent.Delete(source[len(source)-1])
	return nil
}

func (o *OrderedObject) parent(parts []string, create bool) (*OrderedObject, error) {
	current := o
	for i, part := range parts[:len(parts)-1] {
		value, exists := current.Get(part)
		if !exists {
			if !create {
				return nil, nil
			}
			child := NewOrderedObject()
			current.Set(part, Object(*child))
			value, _ = current.Get(part)
		}
		child, ok := value.ObjectValue()
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrPathTypeConflict, strings.Join(parts[:i+1], "."))
		}
		current = child
	}
	return current, nil
}

func equalPath(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func pathPrefix(prefix, path []string) bool {
	if len(prefix) >= len(path) {
		return false
	}
	for i := range prefix {
		if prefix[i] != path[i] {
			return false
		}
	}
	return true
}
