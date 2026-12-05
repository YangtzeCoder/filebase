package codec

import "filebase/internal/model"

// DecodeOptions contains options that affect parsing.
type DecodeOptions struct {
	// Strict enables strict handling of top-level content normally ignored by a format.
	// JSON and YAML use it to reject non-object inputs; Markdown without Front Matter
	// remains ignorable.
	Strict bool
}

// DecodeResult distinguishes a parsed document from valid input to ignore.
type DecodeResult struct {
	Document model.Document
	// Ignored is true when the input is valid but does not represent a record.
	// Callers must not use Document when Ignored is true.
	Ignored bool
}

// Codec decodes and encodes one supported file format.
// The caller selects the codec based on the input format.
type Codec interface {
	// Decode returns an error for malformed or strict-mode-invalid input.
	Decode(data []byte, options DecodeOptions) (DecodeResult, error)
	// Encode serializes the complete file, including Markdown body bytes when applicable.
	Encode(document model.Document) ([]byte, error)
}
