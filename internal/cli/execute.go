package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"filebase/internal/codec"
	"filebase/internal/errs"
	"filebase/internal/fs"
	"filebase/internal/model"
	"filebase/internal/output"
	"filebase/internal/query"
	"filebase/internal/update"
)

type queryResult struct {
	Cmd      string          `json:"cmd"`
	Status   string          `json:"status"`
	Total    int             `json:"total"`
	Returned *int            `json:"returned,omitempty"`
	Records  json.RawMessage `json:"records,omitempty"`
	Errors   []errs.Error    `json:"errors,omitempty"`
}

type updateResult struct {
	Cmd       string       `json:"cmd"`
	Status    string       `json:"status"`
	DryRun    bool         `json:"dry_run,omitempty"`
	Matched   int          `json:"matched"`
	Modified  int          `json:"modified"`
	Unchanged int          `json:"unchanged,omitempty"`
	Failed    int          `json:"failed,omitempty"`
	Changes   []fileChange `json:"changes,omitempty"`
	Errors    []errs.Error `json:"errors,omitempty"`
}

type fileChange struct {
	Path string            `json:"path"`
	Ops  []output.ChangeOp `json:"ops"`
}

type skippedResult struct {
	Cmd    string `json:"cmd"`
	Status string `json:"status"`
}

type stagedFile struct {
	file    fs.File
	encoded []byte
	changes []output.ChangeOp
}

func executeRequest(commands []preparedCommand) (output.Response, error) {
	response := output.Response{Status: output.StatusOK}
	for index, command := range commands {
		result, stop, err := executeCommand(command)
		if err != nil {
			return output.Response{}, err
		}
		encoded, err := marshalNoEscape(result)
		if err != nil {
			return output.Response{}, fmt.Errorf("encode command result: %w", err)
		}
		response.Results = append(response.Results, json.RawMessage(encoded))
		if commandStatus(result) != "ok" {
			response.Status = output.StatusFailed
		}
		if stop {
			for _, skipped := range commands[index+1:] {
				encoded, err := marshalNoEscape(skippedResult{Cmd: skipped.name, Status: "skipped"})
				if err != nil {
					return output.Response{}, fmt.Errorf("encode skipped command result: %w", err)
				}
				response.Results = append(response.Results, json.RawMessage(encoded))
			}
			break
		}
	}
	return response, nil
}

func executeCommand(command preparedCommand) (any, bool, error) {
	if command.name == "query" {
		return executeQuery(command)
	}
	return executeUpdate(command)
}

func executeQuery(command preparedCommand) (any, bool, error) {
	files, err := fs.Discover(command.root, command.discovery)
	if err != nil {
		queryResult := queryResult{
			Cmd: "query", Status: "failed",
			Errors: []errs.Error{errs.New(errs.Code("io_error"), ".", singleLine(err.Error()))},
		}
		if !command.queryOptions.Count {
			queryResult.Records = json.RawMessage("[]")
		}
		return queryResult, true, nil
	}
	records := make([]*model.OrderedObject, 0, len(files))
	var fileErrors []errs.Error
	for _, file := range files {
		data, err := fs.ReadFile(file.Path)
		if err != nil {
			fileErrors = append(fileErrors, fileError(file, "io_error", err))
			if command.strict {
				break
			}
			continue
		}
		decoded, err := codecForFormat(file.Format).Decode(data, codec.DecodeOptions{Strict: command.strict})
		if err != nil {
			fileErrors = append(fileErrors, fileError(file, queryErrorCode(err), err))
			if command.strict {
				break
			}
			continue
		}
		if decoded.Ignored {
			continue
		}
		records = append(records, file.WithMetadata(decoded.Document.Data))
	}
	if command.strict && len(fileErrors) > 0 {
		result := queryResult{
			Cmd: "query", Status: "failed", Total: 0, Errors: fileErrors,
		}
		if !command.queryOptions.Count {
			result.Records = json.RawMessage("[]")
		}
		return result, true, nil
	}
	result, err := query.Execute(records, command.queryOptions)
	if err != nil {
		return nil, false, fmt.Errorf("execute validated query: %w", err)
	}
	resultValue := queryResult{Cmd: "query", Status: "ok", Total: result.Total}
	if len(fileErrors) > 0 {
		resultValue.Status = "failed"
		resultValue.Errors = fileErrors
	}
	if !command.queryOptions.Count {
		if result.Returned != result.Total {
			returned := result.Returned
			resultValue.Returned = &returned
		}
		encodedRecords, err := encodeRecords(result.Records)
		if err != nil {
			return nil, false, err
		}
		resultValue.Records = encodedRecords
	}
	return resultValue, false, nil
}

func executeUpdate(command preparedCommand) (any, bool, error) {
	files, err := fs.Discover(command.root, command.discovery)
	if err != nil {
		result := updateResult{
			Cmd: "update", Status: "failed", DryRun: command.dryRun,
			Errors: []errs.Error{errs.New(errs.Code("io_error"), ".", singleLine(err.Error()))},
		}
		return result, true, nil
	}
	where, err := query.CompileWhere(command.where)
	if err != nil {
		return nil, false, fmt.Errorf("execute validated update filter: %w", err)
	}
	result := updateResult{Cmd: "update", Status: "ok", DryRun: command.dryRun}
	pending := make([]stagedFile, 0)
	for _, file := range files {
		data, err := fs.ReadFile(file.Path)
		if err != nil {
			result.Errors = append(result.Errors, fileError(file, "io_error", err))
			result.Failed++
			if command.strict {
				break
			}
			continue
		}
		decoded, err := codecForFormat(file.Format).Decode(data, codec.DecodeOptions{Strict: command.strict})
		if err != nil {
			result.Errors = append(result.Errors, fileError(file, queryErrorCode(err), err))
			result.Failed++
			if command.strict {
				break
			}
			continue
		}
		if decoded.Ignored || !where.Match(file.WithMetadata(decoded.Document.Data)) {
			continue
		}
		result.Matched++
		fileResult, encoded, err := update.PrepareDocument(decoded.Document, codecForFormat(file.Format), command.operations)
		if err != nil {
			result.Errors = append(result.Errors, fileError(file, updateErrorCode(err), err))
			result.Failed++
			if command.strict {
				break
			}
			continue
		}
		if fileResult.Unchanged {
			result.Unchanged++
			continue
		}
		if fileResult.Modified {
			pending = append(pending, stagedFile{file: file, encoded: encoded, changes: fileResult.Changes})
		}
	}
	if command.strict && result.Failed > 0 {
		result.Status = "failed"
		return result, true, nil
	}
	for _, file := range pending {
		if command.dryRun {
			result.Modified++
			if command.verbose || command.dryRun {
				result.Changes = append(result.Changes, fileChange{Path: file.file.RelativePath, Ops: file.changes})
			}
			continue
		}
		if err := fs.WriteFileAtomic(file.file.Path, file.encoded, 0o600); err != nil {
			result.Errors = append(result.Errors, fileError(file.file, "io_error", err))
			result.Failed++
			if command.strict {
				break
			}
			continue
		}
		result.Modified++
		if command.verbose {
			result.Changes = append(result.Changes, fileChange{Path: file.file.RelativePath, Ops: file.changes})
		}
	}
	if result.Failed > 0 {
		result.Status = "failed"
	}
	return result, command.strict && result.Failed > 0, nil
}

func encodeRecords(records []*model.OrderedObject) (json.RawMessage, error) {
	encoded := make([]json.RawMessage, 0, len(records))
	for _, record := range records {
		data, err := (codec.JSONCodec{}).Encode(model.NewDocument(*record, nil))
		if err != nil {
			return nil, fmt.Errorf("encode query record: %w", err)
		}
		encoded = append(encoded, json.RawMessage(data[:len(data)-1]))
	}
	raw, err := marshalNoEscape(encoded)
	if err != nil {
		return nil, fmt.Errorf("encode query records: %w", err)
	}
	return raw, nil
}

func fileError(file fs.File, code string, err error) errs.Error {
	return errs.New(errs.Code(code), file.RelativePath, singleLine(err.Error()))
}

func queryErrorCode(err error) string {
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "top-level") || strings.Contains(message, "must be an object") {
		return "non_object_root"
	}
	return "parse_error"
}

func updateErrorCode(err error) string {
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "null"):
		return "unsupported_null"
	case strings.Contains(message, "destination") || strings.Contains(message, "target"):
		return "rename_conflict"
	case strings.Contains(message, "path type conflict") || strings.Contains(message, "cannot traverse"):
		return "path_conflict"
	default:
		return "file_error"
	}
}

func commandStatus(result any) string {
	switch typed := result.(type) {
	case queryResult:
		return typed.Status
	case updateResult:
		return typed.Status
	default:
		return "failed"
	}
}

func codecForFormat(format fs.Format) codec.Codec {
	switch format {
	case fs.FormatJSON:
		return codec.JSONCodec{}
	case fs.FormatMarkdown:
		return codec.MarkdownCodec{}
	case fs.FormatYAML:
		return codec.YAMLCodec{}
	case fs.FormatTOML:
		return codec.TOMLCodec{}
	default:
		return codec.JSONCodec{}
	}
}
