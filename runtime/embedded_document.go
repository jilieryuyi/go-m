package runtime

// EmbeddedDocument is a validated host-side handle for an opaque, first-class
// embedded-document M value. Its linked exports remain lazy and identity-bearing.
type EmbeddedDocument struct {
	document *LinkedDocument
}

// EmbedLinkedDocument validates and wraps a linked document without forcing
// any exported member. The returned handle can be installed with
// Environment.DefineEmbeddedDocument or wrapped with EmbeddedDocumentValue.
func EmbedLinkedDocument(document *LinkedDocument) (*EmbeddedDocument, error) {
	if document == nil || document.exports.Kind() != KindRecord {
		return nil, ErrInvalidEmbeddedDocument
	}
	return &EmbeddedDocument{document: document}, nil
}

// Value retrieves the shared export record represented by the embedded
// document. The record's member thunks remain lazy and preserve their original
// evaluation context, memoization, and error behavior.
func (embedded *EmbeddedDocument) Value() (Value, error) {
	if embedded == nil || embedded.document == nil || embedded.document.exports.Kind() != KindRecord {
		return Value{}, ErrInvalidEmbeddedDocument
	}
	return embedded.document.exports, nil
}
