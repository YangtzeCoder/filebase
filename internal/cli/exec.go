package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"filebase/internal/codec"
	"filebase/internal/config"
	"filebase/internal/errs"
	"filebase/internal/fs"
	"filebase/internal/model"
	"filebase/internal/output"
	"filebase/internal/query"
	"filebase/internal/update"
)

type preparedCommand struct {
	name         string
	root         string
	rootIsDir    bool
	discovery    fs.DiscoverOptions
	strict       bool
	verbose      bool
	dryRun       bool
	where        []string
	queryOptions query.Options
	all          bool
	operations   []update.Operation
}

type execFailedError struct{}

func (execFailedError) Error() string {
	return "exec execution failed"
}

func newExecCommand(workdir func() string) *cobra.Command {
	return &cobra.Command{
		Use:   "exec <json|->",
		Short: "Run a versioned JSON request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			source := "args"
			input := []byte(args[0])
			if args[0] == "-" {
				source = "stdin"
				var err error
				input, err = io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return errs.New(errs.CodeInvalidArg, "stdin", fmt.Sprintf("read request from stdin: %v", err))
				}
			}
			commands, validationErrors := prepareRequest(input, source, workdir())
			if len(validationErrors) > 0 {
				collector := &errs.Collector{}
				for _, validationError := range validationErrors {
					collector.Add(validationError)
				}
				return collector
			}
			response, err := executeRequest(commands)
			if err != nil {
				return err
			}
			if err := output.Write(cmd.OutOrStdout(), response); err != nil {
				return err
			}
			if response.Status == output.StatusFailed {
				return execFailedError{}
			}
			return nil
		},
	}
}

func prepareRequest(input []byte, source, workdir string) ([]preparedCommand, []errs.Error) {
	request, err := (codec.JSONCodec{}).Decode(input, codec.DecodeOptions{Strict: true})
	if err != nil {
		return nil, []errs.Error{errs.New(errs.Code("invalid_json"), source, singleLine(err.Error()))}
	}
	top := &request.Document.Data
	var validationErrors []errs.Error
	for _, entry := range top.Entries() {
		if entry.Key != "version" && entry.Key != "global" && entry.Key != "commands" {
			validationErrors = append(validationErrors, errs.New(errs.Code("forbidden_field"), entry.Key, fmt.Sprintf("%q is not allowed at the request top level", entry.Key)))
		}
	}

	version, exists := top.Get("version")
	if !exists {
		validationErrors = append(validationErrors, errs.New(errs.CodeInvalidArg, "version", "version is required"))
	} else if parsed, ok := integerValue(version); !ok {
		validationErrors = append(validationErrors, errs.New(errs.CodeInvalidArg, "version", "version must be an integer"))
	} else if parsed != 1 {
		validationErrors = append(validationErrors, errs.New(errs.Code("unsupported_version"), "version", fmt.Sprintf("unsupported protocol version %d, expected 1", parsed)))
	}

	global := model.NewOrderedObject()
	if value, ok := top.Get("global"); ok {
		object, ok := value.ObjectValue()
		if !ok {
			validationErrors = append(validationErrors, errs.New(errs.CodeInvalidArg, "global", "global must be an object"))
		} else {
			global = object
			validationErrors = append(validationErrors, validateGlobalFields(*global)...)
		}
	}

	commandsValue, exists := top.Get("commands")
	if !exists {
		validationErrors = append(validationErrors, errs.New(errs.CodeInvalidArg, "commands", "commands is required"))
		return nil, validationErrors
	}
	commandValues, ok := commandsValue.ArrayValues()
	if !ok || len(commandValues) == 0 {
		validationErrors = append(validationErrors, errs.New(errs.CodeInvalidArg, "commands", "commands must be a non-empty array"))
		return nil, validationErrors
	}

	prepared := make([]preparedCommand, 0, len(commandValues))
	for index, value := range commandValues {
		at := fmt.Sprintf("commands[%d]", index)
		commandObject, ok := value.ObjectValue()
		if !ok {
			validationErrors = append(validationErrors, errs.New(errs.CodeInvalidArg, at, "command must be an object"))
			continue
		}
		commandNameValue, exists := commandObject.Get("cmd")
		commandName, isString := commandNameValue.StringValue()
		if !exists || !isString {
			validationErrors = append(validationErrors, errs.New(errs.CodeInvalidArg, at+".cmd", "cmd must be query or update"))
			continue
		}
		if commandName != "query" && commandName != "update" {
			validationErrors = append(validationErrors, errs.New(errs.Code("invalid_command"), at+".cmd", fmt.Sprintf("unsupported command %q; expected query or update", commandName)))
			continue
		}
		validationErrors = append(validationErrors, validateCommandFields(*commandObject, commandName, at)...)
		preparedCommand, errors := prepareCommand(*commandObject, *global, commandName, at, workdir)
		validationErrors = append(validationErrors, errors...)
		prepared = append(prepared, preparedCommand)
	}
	return prepared, validationErrors
}

func validateGlobalFields(global model.OrderedObject) []errs.Error {
	var failures []errs.Error
	for _, entry := range global.Entries() {
		if entry.Key != "query" {
			candidate := model.NewOrderedObject()
			candidate.Set(entry.Key, entry.Value.Clone())
			if err := config.ValidateGlobal(*candidate); err != nil {
				failures = append(failures, globalFieldError("global."+entry.Key, err))
			}
			continue
		}

		query, ok := entry.Value.ObjectValue()
		if !ok {
			failures = append(failures, globalFieldError("global.query", config.ValidateGlobal(globalField("query", entry.Value))))
			continue
		}
		if query.Len() == 0 {
			continue
		}
		for _, queryEntry := range query.Entries() {
			queryFields := model.NewOrderedObject()
			queryFields.Set(queryEntry.Key, queryEntry.Value.Clone())
			candidate := model.NewOrderedObject()
			candidate.Set("query", model.Object(*queryFields))
			if err := config.ValidateGlobal(*candidate); err != nil {
				failures = append(failures, globalFieldError("global.query."+queryEntry.Key, err))
			}
		}
	}
	return failures
}

func globalField(key string, value model.Value) model.OrderedObject {
	object := model.NewOrderedObject()
	object.Set(key, value.Clone())
	return *object
}

func globalFieldError(at string, err error) errs.Error {
	code := errs.CodeInvalidArg
	if strings.Contains(err.Error(), "not allowed") {
		code = errs.Code("forbidden_field")
	}
	return errs.New(code, at, singleLine(err.Error()))
}

func validateCommandFields(command model.OrderedObject, name, at string) []errs.Error {
	allowed := map[string]bool{
		"cmd": true, "root": true, "format": true, "include": true, "exclude": true,
		"max_depth": true, "strict": true, "config": true, "no_config": true, "verbose": true,
	}
	if name == "query" {
		for _, field := range []string{"where", "select", "sort", "limit", "offset", "count"} {
			allowed[field] = true
		}
	} else {
		for _, field := range []string{"where", "all", "ops", "dry_run"} {
			allowed[field] = true
		}
	}

	var failures []errs.Error
	for _, entry := range command.Entries() {
		if !allowed[entry.Key] {
			failures = append(failures, errs.New(errs.Code("forbidden_field"), at+"."+entry.Key, fmt.Sprintf("%q is not allowed for %s", entry.Key, name)))
			continue
		}
		fieldAt := at + "." + entry.Key
		var err error
		switch entry.Key {
		case "cmd":
			continue
		case "root", "config":
			if text, ok := entry.Value.StringValue(); !ok || text == "" {
				err = fmt.Errorf("must be a non-empty string")
			}
		case "format":
			text, ok := entry.Value.StringValue()
			if !ok || !validFormat(text) {
				err = fmt.Errorf("must be all, json, md, yaml, or toml")
			}
		case "include", "exclude", "select", "sort":
			if entry.Key == "select" || entry.Key == "sort" {
				if name != "query" {
					break
				}
			}
			_, err = stringArray(entry.Value)
		case "where":
			_, err = whereExpressions(entry.Value)
		case "max_depth":
			_, err = positiveInteger(entry.Value)
		case "limit", "offset":
			_, err = nonnegativeInteger(entry.Value)
		case "strict", "no_config", "verbose", "dry_run", "count", "all":
			if entry.Value.Kind() != model.BoolKind {
				err = fmt.Errorf("must be a boolean")
			}
		case "ops":
			if name != "update" {
				break
			}
			if _, ok := entry.Value.ArrayValues(); !ok {
				err = fmt.Errorf("must be an array")
			}
		}
		if err != nil {
			failures = append(failures, errs.New(errs.CodeInvalidArg, fieldAt, singleLine(err.Error())))
		}
	}
	if name == "update" {
		if _, exists := command.Get("ops"); !exists {
			failures = append(failures, errs.New(errs.CodeInvalidArg, at+".ops", "ops is required"))
		}
	}
	return failures
}

func prepareCommand(command, global model.OrderedObject, name, at, workdir string) (preparedCommand, []errs.Error) {
	var failures []errs.Error
	rootValue, rootIsSet := chooseValue(command, global, "root")
	rootText := workdir
	if rootIsSet {
		rootText, _ = rootValue.StringValue()
	}
	rootText = fs.NormalizePath(rootText)
	if !filepath.IsAbs(rootText) {
		rootText = filepath.Join(workdir, rootText)
	}
	root, err := filepath.Abs(filepath.Clean(rootText))
	if err != nil {
		failures = append(failures, errs.New(errs.CodeInvalidArg, at+".root", fmt.Sprintf("cannot resolve root: %v", err)))
		return preparedCommand{}, failures
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		failures = append(failures, errs.New(errs.CodeInvalidArg, at+".root", fmt.Sprintf("root %q cannot be accessed: %v", rootText, err)))
		return preparedCommand{}, failures
	}
	if !rootInfo.IsDir() && !rootInfo.Mode().IsRegular() {
		failures = append(failures, errs.New(errs.CodeInvalidArg, at+".root", "root must be a directory or regular file"))
	}

	explicitConfig, hasExplicitConfig := chooseValue(command, global, "config")
	explicitConfigPath := ""
	if hasExplicitConfig {
		explicitConfigPath, _ = explicitConfig.StringValue()
	}
	noConfigValue, hasNoConfig := chooseValue(command, global, "no_config")
	noConfig := false
	if hasNoConfig {
		noConfig, _ = noConfigValue.BoolValue()
	}
	configValues := model.NewOrderedObject()
	configPath := ""
	if !noConfig {
		configPath, err = config.ResolvePath(workdir, root, explicitConfigPath)
		if err != nil {
			failures = append(failures, errs.New(errs.Code("invalid_config"), at+".config", singleLine(err.Error())))
		} else {
			loaded, _, readErr := config.Read(configPath, hasExplicitConfig)
			if readErr != nil {
				failures = append(failures, errs.New(errs.Code("invalid_config"), config.DisplayPath(configPath, workdir), singleLine(readErr.Error())))
			} else {
				configValues = loaded
			}
		}
	}

	effective := config.Merge(*configValues, global, command, name)
	discovery, discoveryErr := discoveryOptions(*effective)
	if discoveryErr != nil {
		failures = append(failures, errs.New(errs.CodeInvalidArg, at, singleLine(discoveryErr.Error())))
	}
	if err := fs.ValidateDiscoveryOptions(discovery); err != nil {
		failures = append(failures, errs.New(errs.CodeInvalidArg, at, singleLine(err.Error())))
	}
	strict := boolSetting(*effective, "strict", false)
	verbose := boolSetting(*effective, "verbose", false)
	conditions, whereErr := commandWhere(command)
	if whereErr != nil {
		failures = append(failures, errs.New(errs.Code("invalid_where"), at+".where", singleLine(whereErr.Error())))
	}

	prepared := preparedCommand{
		name:      name,
		root:      root,
		rootIsDir: rootInfo.IsDir(),
		discovery: discovery,
		strict:    strict,
		verbose:   verbose,
		where:     conditions,
	}
	_, compileErr := query.CompileWhere(conditions)
	if compileErr != nil && whereErr == nil {
		failures = append(failures, errs.New(errs.Code("invalid_where"), at+".where", singleLine(compileErr.Error())))
	}
	if name == "query" {
		prepared.queryOptions = queryOptions(*effective, conditions, command)
		validationOptions := prepared.queryOptions
		validationOptions.Where = nil
		if _, err := query.Execute(nil, validationOptions); err != nil {
			failures = append(failures, errs.New(errs.Code("invalid_query"), at, singleLine(err.Error())))
		}
	} else {
		prepared.dryRun = boolSetting(*effective, "dry_run", false)
		prepared.all = boolSetting(command, "all", false)
		var operationErrors []errs.Error
		prepared.operations, operationErrors = parseOperations(command, at)
		failures = append(failures, operationErrors...)
		if rootInfo.IsDir() && len(conditions) == 0 && !prepared.all {
			failures = append(failures, errs.New(errs.Code("missing_filter"), at, `directory update requires "where" or "all":true`))
		}
	}
	return prepared, failures
}

func discoveryOptions(settings model.OrderedObject) (fs.DiscoverOptions, error) {
	options := fs.DiscoverOptions{Format: "all"}
	if value, ok := settings.Get("format"); ok {
		options.Format, _ = value.StringValue()
	}
	var err error
	if value, ok := settings.Get("include"); ok {
		options.Include, err = stringArray(value)
		if err != nil {
			return options, err
		}
	}
	if value, ok := settings.Get("exclude"); ok {
		options.Exclude, err = stringArray(value)
		if err != nil {
			return options, err
		}
	}
	if value, ok := settings.Get("max_depth"); ok {
		options.MaxDepth, err = positiveInteger(value)
		if err != nil {
			return options, err
		}
	}
	return options, nil
}

func queryOptions(settings model.OrderedObject, conditions []string, command model.OrderedObject) query.Options {
	options := query.Options{Where: conditions}
	if value, exists := settings.Get("select"); exists {
		options.Select, _ = stringArray(value)
		options.HasSelect = true
	}
	if value, exists := settings.Get("sort"); exists {
		options.Sort, _ = stringArray(value)
	}
	if value, exists := settings.Get("limit"); exists {
		limit, _ := nonnegativeInteger(value)
		options.Limit = &limit
	}
	if value, exists := command.Get("offset"); exists {
		options.Offset, _ = nonnegativeInteger(value)
	}
	if value, exists := command.Get("count"); exists {
		options.Count, _ = value.BoolValue()
	}
	return options
}

func commandWhere(command model.OrderedObject) ([]string, error) {
	value, exists := command.Get("where")
	if !exists {
		return nil, nil
	}
	return whereExpressions(value)
}

func whereExpressions(value model.Value) ([]string, error) {
	if text, ok := value.StringValue(); ok {
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("where expression must not be empty")
		}
		return []string{text}, nil
	}
	return stringArray(value)
}

func parseOperations(command model.OrderedObject, at string) ([]update.Operation, []errs.Error) {
	value, exists := command.Get("ops")
	if !exists {
		return nil, nil
	}
	items, ok := value.ArrayValues()
	if !ok {
		return nil, []errs.Error{errs.New(errs.CodeInvalidArg, at+".ops", "ops must be an array")}
	}
	var operations []update.Operation
	var failures []errs.Error
	for index, item := range items {
		opAt := fmt.Sprintf("%s.ops[%d]", at, index)
		initialFailures := len(failures)
		object, ok := item.ObjectValue()
		if !ok {
			failures = append(failures, errs.New(errs.CodeInvalidArg, opAt, "operation must be an object"))
			continue
		}
		operationName, exists := stringSetting(*object, "op")
		if !exists {
			failures = append(failures, errs.New(errs.CodeInvalidArg, opAt+".op", "op is required"))
			continue
		}
		allowed := map[string]bool{"op": true}
		switch operationName {
		case "set", "add":
			allowed["path"], allowed["value"] = true, true
		case "unset":
			allowed["path"] = true
		case "rename":
			allowed["from"], allowed["to"], allowed["overwrite"] = true, true, true
		}
		for _, entry := range object.Entries() {
			if !allowed[entry.Key] {
				failures = append(failures, errs.New(errs.Code("forbidden_field"), opAt+"."+entry.Key, fmt.Sprintf("%q is not valid for operation %q", entry.Key, operationName)))
			}
		}
		operation := update.Operation{Op: operationName}
		switch operationName {
		case "set", "add", "unset":
			operation.Path, exists = stringSetting(*object, "path")
			if !exists || operation.Path == "" {
				failures = append(failures, errs.New(errs.CodeInvalidArg, opAt+".path", "path is required and must be a non-empty string"))
			}
			if operationName != "unset" {
				operation.Value, operation.HasValue = object.Get("value")
				if !operation.HasValue {
					failures = append(failures, errs.New(errs.CodeInvalidArg, opAt+".value", "value is required"))
				}
			}
		case "rename":
			operation.From, exists = stringSetting(*object, "from")
			if !exists || operation.From == "" {
				failures = append(failures, errs.New(errs.CodeInvalidArg, opAt+".from", "from is required and must be a non-empty string"))
			}
			operation.To, exists = stringSetting(*object, "to")
			if !exists || operation.To == "" {
				failures = append(failures, errs.New(errs.CodeInvalidArg, opAt+".to", "to is required and must be a non-empty string"))
			}
			if overwriteValue, exists := object.Get("overwrite"); exists {
				var isBool bool
				operation.Overwrite, isBool = overwriteValue.BoolValue()
				if !isBool {
					failures = append(failures, errs.New(errs.CodeInvalidArg, opAt+".overwrite", "overwrite must be a boolean"))
				}
			}
		default:
			failures = append(failures, errs.New(errs.Code("invalid_ops"), opAt+".op", fmt.Sprintf("unsupported operation %q", operationName)))
		}
		if isReservedOperation(operation) {
			field, atField := reservedOperationField(operation)
			failures = append(failures, errs.New(errs.Code("reserved_field"), opAt+"."+atField, fmt.Sprintf("cannot modify reserved meta field %q", field)))
		}
		if len(failures) == initialFailures {
			if err := update.ValidateOps([]update.Operation{operation}); err != nil {
				failures = append(failures, errs.New(errs.Code("invalid_ops"), opAt, singleLine(err.Error())))
			}
		}
		if operationName == "set" || operationName == "add" || operationName == "unset" || operationName == "rename" {
			operations = append(operations, operation)
		}
	}
	if len(failures) > 0 {
		return operations, failures
	}
	return operations, nil
}

func isReservedOperation(operation update.Operation) bool {
	_, field := reservedOperationField(operation)
	return field != ""
}

func reservedOperationField(operation update.Operation) (string, string) {
	paths := []struct{ value, field string }{
		{operation.Path, "path"},
		{operation.From, "from"},
		{operation.To, "to"},
	}
	for _, candidate := range paths {
		parts, err := model.ParsePath(candidate.value)
		if err != nil || len(parts) == 0 {
			continue
		}
		switch parts[0] {
		case "_path", "_dir", "_name", "_format":
			return parts[0], candidate.field
		}
	}
	return "", ""
}

func chooseValue(command, global model.OrderedObject, key string) (model.Value, bool) {
	if value, exists := command.Get(key); exists {
		return value, true
	}
	return global.Get(key)
}

func stringSetting(object model.OrderedObject, key string) (string, bool) {
	value, exists := object.Get(key)
	if !exists {
		return "", false
	}
	text, ok := value.StringValue()
	return text, ok
}

func boolSetting(object model.OrderedObject, key string, fallback bool) bool {
	value, exists := object.Get(key)
	if !exists {
		return fallback
	}
	boolean, ok := value.BoolValue()
	if !ok {
		return fallback
	}
	return boolean
}

func stringArray(value model.Value) ([]string, error) {
	items, ok := value.ArrayValues()
	if !ok {
		return nil, fmt.Errorf("must be an array of strings")
	}
	result := make([]string, len(items))
	for index, item := range items {
		text, ok := item.StringValue()
		if !ok {
			return nil, fmt.Errorf("[%d] must be a string", index)
		}
		result[index] = text
	}
	return result, nil
}

func positiveInteger(value model.Value) (int, error) {
	result, ok := integerValue(value)
	if !ok || result <= 0 || int64(int(result)) != result {
		return 0, fmt.Errorf("must be a positive integer")
	}
	return int(result), nil
}

func nonnegativeInteger(value model.Value) (int, error) {
	result, ok := integerValue(value)
	if !ok || result < 0 || int64(int(result)) != result {
		return 0, fmt.Errorf("must be a nonnegative integer")
	}
	return int(result), nil
}

func integerValue(value model.Value) (int64, bool) {
	raw, ok := value.NumberValue()
	if !ok {
		return 0, false
	}
	result, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return result, true
}

func validFormat(format string) bool {
	switch format {
	case "all", "json", "md", "yaml", "toml":
		return true
	default:
		return false
	}
}

func singleLine(message string) string {
	return strings.Join(strings.Fields(message), " ")
}

func marshalNoEscape(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}
