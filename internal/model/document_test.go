package model

import (
	"bytes"
	"testing"
)

// 测试 Document 构造和克隆时与输入及副本相互隔离。
func TestDocumentCopiesDataAndBody(t *testing.T) {
	data := NewOrderedObject()
	data.Set("title", String("before"))
	body := []byte("# body\n")
	document := NewDocument(*data, body)

	data.Set("title", String("source changed"))
	body[0] = '!'
	if title, ok := document.Data.Get("title"); !ok || !title.Equal(String("before")) {
		t.Fatal("document data shares state with constructor input")
	}
	if !bytes.Equal(document.Body, []byte("# body\n")) {
		t.Fatalf("document body = %q, want original bytes", document.Body)
	}

	clone := document.Clone()
	clone.Data.Set("title", String("clone changed"))
	clone.Body[0] = '!'
	if title, ok := document.Data.Get("title"); !ok || !title.Equal(String("before")) {
		t.Fatal("cloned data shares state with original document")
	}
	if !bytes.Equal(document.Body, []byte("# body\n")) {
		t.Fatal("cloned body shares state with original document")
	}
}
