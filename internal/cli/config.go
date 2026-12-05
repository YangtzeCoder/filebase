package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"filebase/internal/codec"
	"filebase/internal/config"
	"filebase/internal/errs"
	"filebase/internal/model"
	"filebase/internal/output"
)

type configShowResult struct {
	Status string          `json:"status"`
	Path   string          `json:"path"`
	Exists bool            `json:"exists"`
	Config json.RawMessage `json:"config"`
}

type configGetResult struct {
	Status string          `json:"status"`
	Path   string          `json:"path"`
	Key    string          `json:"key"`
	Exists bool            `json:"exists"`
	Value  json.RawMessage `json:"value"`
}

type configWriteResult struct {
	Status  string            `json:"status"`
	DryRun  bool              `json:"dry_run,omitempty"`
	Path    string            `json:"path"`
	Changed bool              `json:"changed"`
	Changes []output.ChangeOp `json:"changes,omitempty"`
}

func newConfigCommand(workdir func() string) *cobra.Command {
	var root, configPath string
	command := &cobra.Command{
		Use:   "config",
		Short: "Inspect and manage project configuration",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return errs.New(errs.CodeInvalidArg, "args", "missing subcommand, expected one of: show, get, set, unset (use --help for usage)")
		},
	}
	command.PersistentFlags().StringVar(&root, "root", "", "Target directory or file")
	command.PersistentFlags().StringVar(&configPath, "config", "", "Explicit config file path")
	command.AddCommand(
		newConfigShowCommand(workdir, &root, &configPath),
		newConfigGetCommand(workdir, &root, &configPath),
		newConfigSetCommand(workdir, &root, &configPath),
		newConfigUnsetCommand(workdir, &root, &configPath),
	)
	return command
}

func newConfigShowCommand(workdir func() string, root, configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show the current project configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, values, exists, err := readConfigForCommand(workdir(), *root, *configPath)
			if err != nil {
				return err
			}
			encoded, err := encodeObject(values)
			if err != nil {
				return err
			}
			return writeSingleResult(cmd.OutOrStdout(), configShowResult{
				Status: "ok", Path: config.DisplayPath(path, workdir()), Exists: exists, Config: encoded,
			})
		},
	}
}

func newConfigGetCommand(workdir func() string, root, configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "get <key>",
		Short: "Get one project configuration value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, values, _, err := readConfigForCommand(workdir(), *root, *configPath)
			if err != nil {
				return err
			}
			value, exists, err := values.GetPath(args[0])
			if err != nil {
				return errs.New(errs.CodeInvalidArg, "args", err.Error())
			}
			raw := json.RawMessage("null")
			if exists {
				raw, err = encodeValueRaw(value)
				if err != nil {
					return err
				}
			}
			return writeSingleResult(cmd.OutOrStdout(), configGetResult{
				Status: "ok", Path: config.DisplayPath(path, workdir()), Key: args[0], Exists: exists, Value: raw,
			})
		},
	}
}

func newConfigSetCommand(workdir func() string, root, configPath *string) *cobra.Command {
	var dryRun, verbose bool
	command := &cobra.Command{
		Use:   "set <key>=<value>...",
		Short: "Set one or more project configuration values",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, original, _, err := readConfigForCommand(workdir(), *root, *configPath)
			if err != nil {
				return err
			}
			updated := original.Clone()
			collector := &errs.Collector{}
			keys := make([]string, 0, len(args))
			for index, assignment := range args {
				key, rawValue, ok := strings.Cut(assignment, "=")
				at := fmt.Sprintf("args[%d]", index)
				if !ok || key == "" {
					collector.Add(errs.New(errs.CodeInvalidArg, at, "expected key=value"))
					continue
				}
				value, err := parseConfigValue(rawValue)
				if err != nil {
					collector.Add(errs.New(errs.CodeInvalidArg, at, err.Error()))
					continue
				}
				next, err := config.Set(*updated, key, value)
				if err != nil {
					collector.Add(errs.New(errs.CodeInvalidArg, key, singleLine(err.Error())))
					continue
				}
				updated = next
				keys = append(keys, key)
			}
			if len(collector.Errors()) > 0 {
				return collector
			}
			changed := !original.Equal(updated)
			if changed && !dryRun {
				if err := config.Write(path, *updated); err != nil {
					return errs.New(errs.Code("io_error"), config.DisplayPath(path, workdir()), singleLine(err.Error()))
				}
			}
			result := configWriteResult{
				Status: "ok", DryRun: dryRun, Path: config.DisplayPath(path, workdir()), Changed: changed,
			}
			if changed && (verbose || dryRun) {
				result.Changes, err = configSetChanges(*original, *updated, keys)
				if err != nil {
					return err
				}
			}
			return writeSingleResult(cmd.OutOrStdout(), result)
		},
	}
	command.Flags().BoolVar(&dryRun, "dry-run", false, "Preview changes without writing")
	command.Flags().BoolVar(&verbose, "verbose", false, "Include field-level changes")
	return command
}

func newConfigUnsetCommand(workdir func() string, root, configPath *string) *cobra.Command {
	var dryRun, verbose bool
	command := &cobra.Command{
		Use:   "unset <key>...",
		Short: "Remove one or more project configuration values",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, original, _, err := readConfigForCommand(workdir(), *root, *configPath)
			if err != nil {
				return err
			}
			updated := original.Clone()
			collector := &errs.Collector{}
			for _, key := range args {
				next, _, err := config.Unset(*updated, key)
				if err != nil {
					collector.Add(errs.New(errs.CodeInvalidArg, key, singleLine(err.Error())))
					continue
				}
				updated = next
			}
			if len(collector.Errors()) > 0 {
				return collector
			}
			changed := !original.Equal(updated)
			if changed && !dryRun {
				if err := config.Write(path, *updated); err != nil {
					return errs.New(errs.Code("io_error"), config.DisplayPath(path, workdir()), singleLine(err.Error()))
				}
			}
			result := configWriteResult{
				Status: "ok", DryRun: dryRun, Path: config.DisplayPath(path, workdir()), Changed: changed,
			}
			if changed && (verbose || dryRun) {
				result.Changes, err = configUnsetChanges(*original, *updated, args)
				if err != nil {
					return err
				}
			}
			return writeSingleResult(cmd.OutOrStdout(), result)
		},
	}
	command.Flags().BoolVar(&dryRun, "dry-run", false, "Preview changes without writing")
	command.Flags().BoolVar(&verbose, "verbose", false, "Include field-level changes")
	return command
}

func readConfigForCommand(workdir, root, explicitPath string) (string, *model.OrderedObject, bool, error) {
	path, err := config.ResolvePath(workdir, root, explicitPath)
	if err != nil {
		return "", nil, false, errs.New(errs.Code("invalid_config"), "--config", singleLine(err.Error()))
	}
	values, exists, err := config.Read(path, false)
	if err != nil {
		return "", nil, false, errs.New(errs.Code("invalid_config"), config.DisplayPath(path, workdir), singleLine(err.Error()))
	}
	return path, values, exists, nil
}

func configSetChanges(original, updated model.OrderedObject, keys []string) ([]output.ChangeOp, error) {
	changes := make([]output.ChangeOp, 0)
	seen := make(map[string]bool)
	for _, key := range keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		old, oldExists, err := original.GetPath(key)
		if err != nil {
			return nil, err
		}
		newValue, newExists, err := updated.GetPath(key)
		if err != nil {
			return nil, err
		}
		if oldExists && newExists && old.Equal(newValue) || !oldExists && !newExists {
			continue
		}
		change := output.ChangeOp{Op: "set", Path: key}
		if oldExists {
			change.Old, err = encodeValueRaw(old)
			if err != nil {
				return nil, err
			}
		}
		if newExists {
			change.New, err = encodeValueRaw(newValue)
			if err != nil {
				return nil, err
			}
		}
		changes = append(changes, change)
	}
	return changes, nil
}

func configUnsetChanges(original, updated model.OrderedObject, keys []string) ([]output.ChangeOp, error) {
	changes := make([]output.ChangeOp, 0)
	seen := make(map[string]bool)
	for _, key := range keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		old, oldExists, err := original.GetPath(key)
		if err != nil {
			return nil, err
		}
		_, newExists, err := updated.GetPath(key)
		if err != nil {
			return nil, err
		}
		if !oldExists || newExists {
			continue
		}
		raw, err := encodeValueRaw(old)
		if err != nil {
			return nil, err
		}
		changes = append(changes, output.ChangeOp{Op: "unset", Path: key, Old: raw})
	}
	return changes, nil
}

func parseConfigValue(raw string) (model.Value, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err == nil {
		var trailing any
		if err := decoder.Decode(&trailing); err == io.EOF {
			converted, err := fromJSONValue(value)
			if err == nil {
				return converted, nil
			}
		}
	}
	return model.String(raw), nil
}

func fromJSONValue(value any) (model.Value, error) {
	switch typed := value.(type) {
	case nil:
		return model.Null(), nil
	case bool:
		return model.Bool(typed), nil
	case string:
		return model.String(typed), nil
	case json.Number:
		return model.Number(typed.String())
	case []any:
		items := make([]model.Value, len(typed))
		for index, item := range typed {
			converted, err := fromJSONValue(item)
			if err != nil {
				return model.Value{}, err
			}
			items[index] = converted
		}
		return model.Array(items...), nil
	case map[string]any:
		object := model.NewOrderedObject()
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			converted, err := fromJSONValue(typed[key])
			if err != nil {
				return model.Value{}, err
			}
			object.Set(key, converted)
		}
		return model.Object(*object), nil
	default:
		return model.Value{}, fmt.Errorf("unsupported JSON value %T", value)
	}
}

func encodeObject(object *model.OrderedObject) (json.RawMessage, error) {
	data, err := (codec.JSONCodec{}).Encode(model.NewDocument(*object, nil))
	if err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSuffix(data, []byte{'\n'})), nil
}

func encodeValueRaw(value model.Value) (json.RawMessage, error) {
	object := model.NewOrderedObject()
	object.Set("value", value)
	encoded, err := encodeObject(object)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, err
	}
	return fields["value"], nil
}

func writeSingleResult(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return fmt.Errorf("encode config response: %w", err)
	}
	return nil
}
