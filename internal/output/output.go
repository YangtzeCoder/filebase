package output

import (
	"encoding/json"
	"io"

	"filebase/internal/errs"
)

type Status string

const (
	StatusOK     Status = "ok"
	StatusFailed Status = "failed"
)

type Response struct {
	Status  Status            `json:"status"`
	Results []json.RawMessage `json:"results,omitempty"`
	Errors  []errs.Error      `json:"errors,omitempty"`
}

type ChangeOp struct {
	Op   string          `json:"op"`
	Path string          `json:"path,omitempty"`
	From string          `json:"from,omitempty"`
	To   string          `json:"to,omitempty"`
	Old  json.RawMessage `json:"old,omitempty"`
	New  json.RawMessage `json:"new,omitempty"`
}

func Write(w io.Writer, response Response) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(response)
}

func ExitCode(status Status) int {
	if status == StatusOK {
		return 0
	}
	return 1
}
