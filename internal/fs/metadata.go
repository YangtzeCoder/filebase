package fs

import (
	"path"

	"filebase/internal/model"
)

// Metadata returns the read-only virtual fields for a discovered file.
func (file File) Metadata() *model.OrderedObject {
	metadata := model.NewOrderedObject()
	metadata.Set("_path", model.String(file.RelativePath))
	directory := path.Dir(file.RelativePath)
	metadata.Set("_dir", model.String(directory))
	metadata.Set("_name", model.String(path.Base(file.RelativePath)))
	metadata.Set("_format", model.String(string(file.Format)))
	return metadata
}

// WithMetadata returns a copy of data with virtual fields overriding same-named fields.
func (file File) WithMetadata(data model.OrderedObject) *model.OrderedObject {
	result := data.Clone()
	for _, entry := range file.Metadata().Entries() {
		result.Set(entry.Key, entry.Value)
	}
	return result
}
