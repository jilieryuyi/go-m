package runtime

// EmbeddedDocument is a validated host-side embedding handle. It deliberately
// remains outside the M Value tag set until the runtime has a first-class
// embedded-document value kind and the corresponding equality/serialization
// semantics.
type EmbeddedDocument struct {
	document *LinkedDocument
}

// EmbedLinkedDocument validates and wraps a linked document without forcing
// any exported member. The returned handle can be installed with
// Environment.DefineEmbeddedDocument.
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
