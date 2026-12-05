package codec

import (
	"bytes"
	"errors"
	"fmt"

	"filebase/internal/model"
)

type MarkdownCodec struct{}

var _ Codec = MarkdownCodec{}

func (MarkdownCodec) Decode(data []byte, options DecodeOptions) (DecodeResult, error) {
	firstLine, contentStart, hasLineEnding := readMarkdownLine(data, 0)
	if !bytes.Equal(firstLine, []byte("---")) {
		return DecodeResult{Ignored: true}, nil
	}
	if !hasLineEnding {
		return DecodeResult{}, errors.New("Markdown Front Matter has no closing delimiter")
	}

	frontMatterStart := contentStart
	for lineStart := contentStart; lineStart <= len(data); {
		line, next, hasEnding := readMarkdownLine(data, lineStart)
		if bytes.Equal(line, []byte("---")) {
			frontMatter := data[frontMatterStart:lineStart]
			body := data[next:]
			if len(bytes.TrimSpace(frontMatter)) == 0 {
				return DecodeResult{
					Document: model.NewDocument(*model.NewOrderedObject(), body),
				}, nil
			}
			result, err := (YAMLCodec{}).Decode(frontMatter, options)
			if err != nil {
				return DecodeResult{}, fmt.Errorf("decode Markdown Front Matter: %w", err)
			}
			if result.Ignored {
				return DecodeResult{Ignored: true}, nil
			}
			result.Document.Body = append([]byte(nil), body...)
			return result, nil
		}
		if !hasEnding {
			break
		}
		lineStart = next
	}
	return DecodeResult{}, errors.New("Markdown Front Matter has no closing delimiter")
}

func (MarkdownCodec) Encode(document model.Document) ([]byte, error) {
	header, err := (YAMLCodec{}).Encode(model.NewDocument(document.Data, nil))
	if err != nil {
		return nil, fmt.Errorf("encode Markdown Front Matter: %w", err)
	}
	header = bytes.TrimSuffix(header, []byte{'\n'})
	var output bytes.Buffer
	output.WriteString("---\n")
	output.Write(header)
	output.WriteString("\n---\n")
	output.Write(document.Body)
	return output.Bytes(), nil
}

func readMarkdownLine(data []byte, start int) (line []byte, next int, hasEnding bool) {
	if start > len(data) {
		return nil, len(data), false
	}
	relativeEnd := bytes.IndexByte(data[start:], '\n')
	if relativeEnd < 0 {
		return data[start:], len(data), false
	}
	end := start + relativeEnd
	line = data[start:end]
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	return line, end + 1, true
}
