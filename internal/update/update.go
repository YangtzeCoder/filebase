package update

import (
	"encoding/json"
	"errors"
	"fmt"

	"filebase/internal/codec"
	"filebase/internal/fs"
	"filebase/internal/model"
	"filebase/internal/output"
)

var ErrRenameConflict = errors.New("rename target already exists")

// Operation describes one ordered field mutation.
type Operation struct {
	Op        string
	Path      string
	From      string
	To        string
	Value     model.Value
	HasValue  bool
	Overwrite bool
}

// FileOptions controls decoding and write behavior for one file.
type FileOptions struct {
	Strict bool
	DryRun bool
	Ops    []Operation
}

// FileResult describes the outcome of processing one candidate file.
type FileResult struct {
	Ignored   bool
	Modified  bool
	Unchanged bool
	Changes   []output.ChangeOp
}

// ValidateOps validates operation shapes and rejects any virtual metadata writes.
func ValidateOps(operations []Operation) error {
	for index, operation := range operations {
		at := fmt.Sprintf("ops[%d]", index)
		switch operation.Op {
		case "set", "add":
			if operation.Path == "" {
				return fmt.Errorf("%s.path is required", at)
			}
			if !operation.HasValue {
				return fmt.Errorf("%s.value is required", at)
			}
			if operation.From != "" || operation.To != "" || operation.Overwrite {
				return fmt.Errorf("%s contains fields not valid for %s", at, operation.Op)
			}
			if err := validateMutablePath(at+".path", operation.Path); err != nil {
				return err
			}
		case "unset":
			if operation.Path == "" {
				return fmt.Errorf("%s.path is required", at)
			}
			if operation.HasValue || operation.From != "" || operation.To != "" || operation.Overwrite {
				return fmt.Errorf("%s contains fields not valid for unset", at)
			}
			if err := validateMutablePath(at+".path", operation.Path); err != nil {
				return err
			}
		case "rename":
			if operation.From == "" || operation.To == "" {
				return fmt.Errorf("%s.from and %s.to are required", at, at)
			}
			if operation.Path != "" || operation.HasValue {
				return fmt.Errorf("%s contains fields not valid for rename", at)
			}
			if err := validateMutablePath(at+".from", operation.From); err != nil {
				return err
			}
			if err := validateMutablePath(at+".to", operation.To); err != nil {
				return err
			}
			source, _ := model.ParsePath(operation.From)
			destination, _ := model.ParsePath(operation.To)
			if pathPrefix(source, destination) || pathPrefix(destination, source) {
				return fmt.Errorf("%s.from and %s.to cannot overlap as nested paths", at, at)
			}
		default:
			return fmt.Errorf("%s.op must be set, add, unset, or rename", at)
		}
	}
	return nil
}

// Apply applies ordered operations to a copy of document data.
func Apply(document model.Document, operations []Operation) (model.Document, []output.ChangeOp, bool, error) {
	if err := ValidateOps(operations); err != nil {
		return model.Document{}, nil, false, err
	}
	original := document.Clone()
	updated := document.Clone()
	changes := make([]output.ChangeOp, 0, len(operations))
	for index, operation := range operations {
		change, changed, err := applyOperation(&updated.Data, operation)
		if err != nil {
			return model.Document{}, nil, false, fmt.Errorf("ops[%d] %s: %w", index, operation.Op, err)
		}
		if changed {
			changes = append(changes, change)
		}
	}
	if original.Data.Equal(&updated.Data) {
		return original, nil, false, nil
	}
	return updated, changes, true, nil
}

// ProcessFile decodes, updates, and atomically writes one file unless dry-run is set.
func ProcessFile(path string, fileCodec codec.Codec, options FileOptions) (FileResult, error) {
	if err := ValidateOps(options.Ops); err != nil {
		return FileResult{}, err
	}
	data, err := fs.ReadFile(path)
	if err != nil {
		return FileResult{}, err
	}
	decoded, err := fileCodec.Decode(data, codec.DecodeOptions{Strict: options.Strict})
	if err != nil {
		return FileResult{}, fmt.Errorf("decode file %q: %w", path, err)
	}
	if decoded.Ignored {
		return FileResult{Ignored: true}, nil
	}
	result, encoded, err := PrepareDocument(decoded.Document, fileCodec, options.Ops)
	if err != nil {
		return FileResult{}, fmt.Errorf("prepare update for %q: %w", path, err)
	}
	if !result.Modified || options.DryRun {
		return result, nil
	}
	if err := fs.WriteFileAtomic(path, encoded, 0o600); err != nil {
		return FileResult{}, fmt.Errorf("write updated file %q: %w", path, err)
	}
	return result, nil
}

// PrepareDocument applies operations and encodes a modified document without writing it.
func PrepareDocument(document model.Document, fileCodec codec.Codec, operations []Operation) (FileResult, []byte, error) {
	updated, changes, modified, err := Apply(document, operations)
	if err != nil {
		return FileResult{}, nil, err
	}
	if !modified {
		return FileResult{Unchanged: true}, nil, nil
	}
	encoded, err := fileCodec.Encode(updated)
	if err != nil {
		return FileResult{}, nil, fmt.Errorf("encode updated document: %w", err)
	}
	return FileResult{Modified: true, Changes: changes}, encoded, nil
}

func applyOperation(object *model.OrderedObject, operation Operation) (output.ChangeOp, bool, error) {
	switch operation.Op {
	case "set":
		old, exists, err := object.GetPath(operation.Path)
		if err != nil {
			return output.ChangeOp{}, false, err
		}
		if exists && old.Equal(operation.Value) {
			return output.ChangeOp{}, false, nil
		}
		if err := object.SetPath(operation.Path, operation.Value.Clone()); err != nil {
			return output.ChangeOp{}, false, err
		}
		change := output.ChangeOp{Op: "set", Path: operation.Path}
		if exists {
			change.Old, err = encodeValue(old)
			if err != nil {
				return output.ChangeOp{}, false, err
			}
		}
		change.New, err = encodeValue(operation.Value)
		return change, true, err
	case "add":
		if _, exists, err := object.GetPath(operation.Path); err == nil && exists {
			return output.ChangeOp{}, false, nil
		} else if err != nil {
			return output.ChangeOp{}, false, err
		}
		if err := object.SetPath(operation.Path, operation.Value.Clone()); err != nil {
			return output.ChangeOp{}, false, err
		}
		value, err := encodeValue(operation.Value)
		return output.ChangeOp{Op: "add", Path: operation.Path, New: value}, true, err
	case "unset":
		old, exists, err := object.GetPath(operation.Path)
		if err != nil {
			return output.ChangeOp{}, false, err
		}
		if !exists {
			return output.ChangeOp{}, false, nil
		}
		if _, deleted, err := object.DeletePath(operation.Path); err != nil {
			return output.ChangeOp{}, false, err
		} else if !deleted {
			return output.ChangeOp{}, false, nil
		}
		value, err := encodeValue(old)
		return output.ChangeOp{Op: "unset", Path: operation.Path, Old: value}, true, err
	case "rename":
		if samePath(operation.From, operation.To) {
			return output.ChangeOp{}, false, nil
		}
		_, exists, err := object.GetPath(operation.From)
		if err != nil {
			return output.ChangeOp{}, false, err
		}
		if !exists {
			return output.ChangeOp{}, false, nil
		}
		previousTarget, targetExists, err := object.GetPath(operation.To)
		if err != nil {
			return output.ChangeOp{}, false, err
		}
		if targetExists && !operation.Overwrite {
			return output.ChangeOp{}, false, fmt.Errorf("%w: %q", ErrRenameConflict, operation.To)
		}
		if targetExists {
			if _, _, err := object.DeletePath(operation.To); err != nil {
				return output.ChangeOp{}, false, err
			}
		}
		if err := object.MovePath(operation.From, operation.To); err != nil {
			return output.ChangeOp{}, false, err
		}
		change := output.ChangeOp{Op: "rename", From: operation.From, To: operation.To}
		if targetExists {
			change.Old, err = encodeValue(previousTarget)
		}
		return change, true, err
	default:
		return output.ChangeOp{}, false, fmt.Errorf("unsupported operation %q", operation.Op)
	}
}

func validateMutablePath(at, path string) error {
	parts, err := model.ParsePath(path)
	if err != nil {
		return fmt.Errorf("%s is invalid: %w", at, err)
	}
	switch parts[0] {
	case "_path", "_dir", "_name", "_format":
		return fmt.Errorf("%s targets read-only virtual field %q", at, parts[0])
	default:
		return nil
	}
}

func encodeValue(value model.Value) (json.RawMessage, error) {
	object := model.NewOrderedObject()
	object.Set("value", value)
	encoded, err := (codec.JSONCodec{}).Encode(model.NewDocument(*object, nil))
	if err != nil {
		return nil, fmt.Errorf("encode change value: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, fmt.Errorf("decode encoded change value: %w", err)
	}
	return fields["value"], nil
}

func pathPrefix(prefix, path []string) bool {
	if len(prefix) >= len(path) {
		return false
	}
	for index := range prefix {
		if prefix[index] != path[index] {
			return false
		}
	}
	return true
}

func samePath(left, right string) bool {
	leftParts, leftErr := model.ParsePath(left)
	rightParts, rightErr := model.ParsePath(right)
	if leftErr != nil || rightErr != nil || len(leftParts) != len(rightParts) {
		return false
	}
	for index := range leftParts {
		if leftParts[index] != rightParts[index] {
			return false
		}
	}
	return true
}
