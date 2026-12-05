package model

// Document contains the structured record and any opaque bytes following it.
// Body is reserved for Markdown Front Matter; other formats leave it empty.
type Document struct {
	Data OrderedObject
	Body []byte
}

// NewDocument creates a document with independent copies of its data and body.
func NewDocument(data OrderedObject, body []byte) Document {
	return Document{
		Data: *data.Clone(),
		Body: append([]byte(nil), body...),
	}
}

// Clone returns a deep copy of the document.
func (d Document) Clone() Document {
	return NewDocument(d.Data, d.Body)
}
