package errs

import "strings"

type Code string

const (
	CodeInvalidArg     Code = "invalid_arg"
	CodeNotImplemented Code = "not_implemented"
)

type Error struct {
	Code Code   `json:"code"`
	At   string `json:"at,omitempty"`
	Msg  string `json:"msg"`
}

func (e Error) Error() string {
	return e.Msg
}

func New(code Code, at, msg string) Error {
	return Error{Code: code, At: at, Msg: msg}
}

type Collector struct {
	errors []Error
}

func (c *Collector) Add(err Error) {
	c.errors = append(c.errors, err)
}

func (c *Collector) Errors() []Error {
	if len(c.errors) == 0 {
		return nil
	}
	return append([]Error(nil), c.errors...)
}

func (c *Collector) Error() string {
	messages := make([]string, len(c.errors))
	for index, err := range c.errors {
		messages[index] = err.Error()
	}
	return strings.Join(messages, "; ")
}
