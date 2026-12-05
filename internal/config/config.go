package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"filebase/internal/codec"
	"filebase/internal/fs"
	"filebase/internal/model"
)

const (
	defaultDirectory = ".filebase"
	defaultFilename  = "config.json"
)

var allowedFields = map[string]string{
	"format":    "string",
	"include":   "string_array",
	"exclude":   "string_array",
	"max_depth": "positive_integer",
	"strict":    "boolean",
	"verbose":   "boolean",
}

var allowedQueryFields = map[string]string{
	"select": "string_array",
	"sort":   "string_array",
	"limit":  "nonnegative_integer",
}

var allowedGlobalFields = map[string]string{
	"root":      "string",
	"format":    "string",
	"include":   "string_array",
	"exclude":   "string_array",
	"max_depth": "positive_integer",
	"strict":    "boolean",
	"config":    "string",
	"no_config": "boolean",
	"dry_run":   "boolean",
	"verbose":   "boolean",
}

// ResolvePath selects the explicit config path or the default path under root.
func ResolvePath(workdir, root, explicit string) (string, error) {
	if workdir == "" {
		workdir = "."
	}
	workdir = fs.NormalizePath(workdir)
	absoluteWorkdir, err := filepath.Abs(workdir)
	if err != nil {
		return "", fmt.Errorf("resolve workdir %q: %w", workdir, err)
	}
	if explicit != "" {
		explicit = fs.NormalizePath(explicit)
		if !filepath.IsAbs(explicit) {
			explicit = filepath.Join(absoluteWorkdir, explicit)
		}
		return filepath.Clean(explicit), nil
	}

	targetRoot := root
	if targetRoot == "" {
		targetRoot = absoluteWorkdir
	} else {
		targetRoot = fs.NormalizePath(targetRoot)
		if !filepath.IsAbs(targetRoot) {
			targetRoot = filepath.Join(absoluteWorkdir, targetRoot)
		}
	}
	targetRoot = filepath.Clean(targetRoot)
	if info, err := os.Stat(targetRoot); err == nil && !info.IsDir() {
		targetRoot = filepath.Dir(targetRoot)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect root %q: %w", targetRoot, err)
	}
	return filepath.Join(targetRoot, defaultDirectory, defaultFilename), nil
}

// DisplayPath formats a config path as a POSIX path relative to workdir when possible.
func DisplayPath(path, workdir string) string {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	absoluteWorkdir, err := filepath.Abs(workdir)
	if err == nil {
		if relative, err := filepath.Rel(absoluteWorkdir, absolutePath); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(relative)
		}
	}
	return filepath.ToSlash(absolutePath)
}

// Read loads and validates a config file. A missing optional file is an empty config.
func Read(path string, required bool) (*model.OrderedObject, bool, error) {
	data, err := fs.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !required {
			return model.NewOrderedObject(), false, nil
		}
		return nil, false, fmt.Errorf("read config %q: %w", path, err)
	}
	result, err := (codec.JSONCodec{}).Decode(data, codec.DecodeOptions{Strict: true})
	if err != nil {
		return nil, true, fmt.Errorf("parse config %q: %w", path, err)
	}
	if err := Validate(result.Document.Data); err != nil {
		return nil, true, fmt.Errorf("validate config %q: %w", path, err)
	}
	return result.Document.Data.Clone(), true, nil
}

// Write validates and atomically writes config data, creating its parent directory.
func Write(path string, object model.OrderedObject) error {
	if err := Validate(object); err != nil {
		return fmt.Errorf("validate config before write: %w", err)
	}
	data, err := (codec.JSONCodec{}).Encode(model.NewDocument(object, nil))
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory for %q: %w", path, err)
	}
	if err := fs.WriteFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf("write config %q: %w", path, err)
	}
	return nil
}

// Validate enforces the config-file allowlist and value types.
func Validate(object model.OrderedObject) error {
	for _, entry := range object.Entries() {
		if entry.Key == "query" {
			query, ok := entry.Value.ObjectValue()
			if !ok {
				return fmt.Errorf("query must be an object")
			}
			if err := validateQueryFields(query, "query"); err != nil {
				return err
			}
			continue
		}
		expected, allowed := allowedFields[entry.Key]
		if !allowed {
			return fmt.Errorf("%s is not allowed in config", entry.Key)
		}
		if err := validateValueType(entry.Key, entry.Value, expected); err != nil {
			return err
		}
		if entry.Key == "include" || entry.Key == "exclude" {
			if err := validateDiscoveryField(entry.Key, entry.Value, entry.Key); err != nil {
				return err
			}
		}
		if entry.Key == "format" && !validFormat(entry.Value) {
			return fmt.Errorf("format must be one of all, json, md, yaml, or toml")
		}
	}
	return nil
}

// ValidateGlobal enforces the exec global-parameter allowlist and value types.
func ValidateGlobal(object model.OrderedObject) error {
	for _, entry := range object.Entries() {
		if entry.Key == "query" {
			query, ok := entry.Value.ObjectValue()
			if !ok {
				return fmt.Errorf("global.query must be an object")
			}
			if err := validateQueryFields(query, "global.query"); err != nil {
				return err
			}
			continue
		}
		expected, allowed := allowedGlobalFields[entry.Key]
		if !allowed {
			return fmt.Errorf("global.%s is not allowed", entry.Key)
		}
		if err := validateValueType("global."+entry.Key, entry.Value, expected); err != nil {
			return err
		}
		if entry.Key == "include" || entry.Key == "exclude" {
			if err := validateDiscoveryField(entry.Key, entry.Value, "global."+entry.Key); err != nil {
				return err
			}
		}
		if entry.Key == "format" && !validFormat(entry.Value) {
			return fmt.Errorf("global.format must be one of all, json, md, yaml, or toml")
		}
	}
	return nil
}

// Set returns a validated copy with one allowed config key set.
func Set(object model.OrderedObject, key string, value model.Value) (*model.OrderedObject, error) {
	if err := validateKey(key); err != nil {
		return nil, err
	}
	updated := object.Clone()
	if err := updated.SetPath(key, value); err != nil {
		return nil, fmt.Errorf("set config key %q: %w", key, err)
	}
	if err := Validate(*updated); err != nil {
		return nil, err
	}
	return updated, nil
}

// Unset returns a validated copy with one allowed config key removed.
func Unset(object model.OrderedObject, key string) (*model.OrderedObject, bool, error) {
	if err := validateKey(key); err != nil {
		return nil, false, err
	}
	updated := object.Clone()
	_, changed, err := updated.DeletePath(key)
	if err != nil {
		return nil, false, fmt.Errorf("unset config key %q: %w", key, err)
	}
	if changed {
		if queryValue, exists := updated.Get("query"); exists {
			query, ok := queryValue.ObjectValue()
			if ok && query.Len() == 0 {
				updated.Delete("query")
			}
		}
	}
	if err := Validate(*updated); err != nil {
		return nil, false, err
	}
	return updated, changed, nil
}

// Merge applies config, global, and command values in precedence order.
func Merge(configValues, globalValues, commandValues model.OrderedObject, command string) *model.OrderedObject {
	merged := configValues.Clone()
	merged.Delete("query")
	mergeFlat(merged, globalValues)
	if command == "query" {
		mergeNestedQuery(merged, configValues)
		mergeNestedQuery(merged, globalValues)
		for _, key := range []string{"select", "sort", "limit"} {
			if value, ok := commandValues.Get(key); ok {
				merged.Set(key, value.Clone())
			}
		}
	}
	for _, entry := range commandValues.Entries() {
		merged.Set(entry.Key, entry.Value.Clone())
	}
	return merged
}

func mergeFlat(destination *model.OrderedObject, source model.OrderedObject) {
	for _, entry := range source.Entries() {
		if entry.Key == "query" {
			continue
		}
		destination.Set(entry.Key, entry.Value.Clone())
	}
}

func mergeNestedQuery(destination *model.OrderedObject, source model.OrderedObject) {
	queryValue, exists := source.Get("query")
	if !exists {
		return
	}
	query, ok := queryValue.ObjectValue()
	if !ok {
		return
	}
	for _, entry := range query.Entries() {
		destination.Set(entry.Key, entry.Value.Clone())
	}
}

func validateQueryFields(query *model.OrderedObject, prefix string) error {
	for _, entry := range query.Entries() {
		expected, allowed := allowedQueryFields[entry.Key]
		if !allowed {
			return fmt.Errorf("%s.%s is not allowed", prefix, entry.Key)
		}
		if err := validateValueType(prefix+"."+entry.Key, entry.Value, expected); err != nil {
			return err
		}
		switch entry.Key {
		case "select":
			values, _ := entry.Value.ArrayValues()
			for index, value := range values {
				field, _ := value.StringValue()
				if _, err := model.ParsePath(field); err != nil {
					return fmt.Errorf("%s.select[%d]: %w", prefix, index, err)
				}
			}
		case "sort":
			values, _ := entry.Value.ArrayValues()
			for index, value := range values {
				field, _ := value.StringValue()
				if strings.HasPrefix(field, "+") || strings.HasPrefix(field, "-") {
					field = field[1:]
				}
				if _, err := model.ParsePath(field); err != nil {
					return fmt.Errorf("%s.sort[%d]: %w", prefix, index, err)
				}
			}
		}
	}
	return nil
}

func validateDiscoveryField(key string, value model.Value, path string) error {
	values, _ := value.ArrayValues()
	patterns := make([]string, len(values))
	for index, item := range values {
		patterns[index], _ = item.StringValue()
	}
	options := fs.DiscoverOptions{}
	if key == "include" {
		options.Include = patterns
	} else {
		options.Exclude = patterns
	}
	if err := fs.ValidateDiscoveryOptions(options); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func validFormat(value model.Value) bool {
	format, ok := value.StringValue()
	if !ok {
		return false
	}
	switch format {
	case "all", "json", "md", "yaml", "toml":
		return true
	default:
		return false
	}
}

func validateKey(key string) error {
	if _, ok := allowedFields[key]; ok {
		return nil
	}
	if strings.HasPrefix(key, "query.") {
		field := strings.TrimPrefix(key, "query.")
		if !strings.Contains(field, ".") {
			if _, ok := allowedQueryFields[field]; ok {
				return nil
			}
		}
	}
	return fmt.Errorf("config key %q is not allowed", key)
}

func validateValueType(path string, value model.Value, expected string) error {
	switch expected {
	case "string":
		if value.Kind() != model.StringKind {
			break
		}
		return nil
	case "boolean":
		if value.Kind() != model.BoolKind {
			break
		}
		return nil
	case "string_array":
		values, ok := value.ArrayValues()
		if !ok {
			break
		}
		for index, item := range values {
			if item.Kind() != model.StringKind {
				return fmt.Errorf("%s[%d] must be a string", path, index)
			}
		}
		return nil
	case "positive_integer":
		raw, ok := value.NumberValue()
		if !ok {
			break
		}
		number, err := strconv.ParseInt(raw, 10, 64)
		if err == nil && number > 0 {
			return nil
		}
	case "nonnegative_integer":
		raw, ok := value.NumberValue()
		if !ok {
			break
		}
		number, err := strconv.ParseInt(raw, 10, 64)
		if err == nil && number >= 0 {
			return nil
		}
	}
	return fmt.Errorf("%s must be %s", path, expected)
}
