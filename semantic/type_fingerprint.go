package semantic

import (
	"bytes"
	"encoding/binary"
	"io"
	"sort"
)

// writeTypeFingerprint streams an unambiguous structural encoding to a writer.
// It avoids Type.String(), whose diagnostic formatting recursively builds
// complete subtrees and intermediate strings.
func writeTypeFingerprint(dst io.Writer, typ Type) {
	active := make(map[*Type]uint64)
	var nextID uint64
	writeTypeFingerprintValue(dst, typ, active, &nextID)
}

// encodeTypeFingerprint returns the canonical structural encoding used to order
// bounds. The caller can hash these bytes directly after sorting, avoiding a
// second traversal of every type graph.
func encodeTypeFingerprint(typ Type) []byte {
	var encoded bytes.Buffer
	writeTypeFingerprint(&encoded, typ)
	return encoded.Bytes()
}

// writeTypeFingerprintValue encodes value nodes inline. Pointer edges carry
// deterministic traversal IDs so a back-reference identifies its exact active
// ancestor instead of collapsing every cycle to the same marker.
func writeTypeFingerprintValue(dst io.Writer, typ Type, active map[*Type]uint64, nextID *uint64) {
	writeFingerprintUint(dst, uint64(typ.Kind))
	writeFingerprintString(dst, typ.Name)
	writeFingerprintBool(dst, typ.Open)

	writeFingerprintOptionalType(dst, typ.Item, active, nextID)
	writeFingerprintOptionalType(dst, typ.Row, active, nextID)
	writeFingerprintOptionalType(dst, typ.Return, active, nextID)

	writeFingerprintUint(dst, uint64(len(typ.Fields)))
	// Record field declaration order does not affect structural compatibility.
	// Encode fields in name order so equivalent record shapes share cache keys.
	fieldOrder := make([]int, len(typ.Fields))
	for index := range fieldOrder {
		fieldOrder[index] = index
	}
	sort.SliceStable(fieldOrder, func(i, j int) bool {
		return typ.Fields[fieldOrder[i]].Name < typ.Fields[fieldOrder[j]].Name
	})
	for _, index := range fieldOrder {
		field := &typ.Fields[index]
		writeFingerprintString(dst, field.Name)
		writeFingerprintBool(dst, field.Optional)
		writeTypeFingerprintValue(dst, field.Type, active, nextID)
	}

	writeFingerprintUint(dst, uint64(len(typ.Parameters)))
	for index := range typ.Parameters {
		parameter := &typ.Parameters[index]
		// M function-type conformance ignores formal parameter names.
		// Keep names out of canonical type identity and generic cache keys.
		writeFingerprintBool(dst, parameter.Optional)
		effectiveType := effectiveFunctionParameterType(*parameter)
		writeTypeFingerprintValue(dst, effectiveType, active, nextID)
	}
}

func writeFingerprintOptionalType(dst io.Writer, typ *Type, active map[*Type]uint64, nextID *uint64) {
	if typ == nil {
		writeFingerprintBool(dst, false)
		return
	}
	writeFingerprintBool(dst, true)
	if id, exists := active[typ]; exists {
		writeFingerprintTag(dst, 2)
		writeFingerprintUint(dst, id)
		return
	}
	id := *nextID
	*nextID = *nextID + 1
	active[typ] = id
	writeFingerprintTag(dst, 1)
	writeFingerprintUint(dst, id)
	writeTypeFingerprintValue(dst, *typ, active, nextID)
	delete(active, typ)
}

func writeFingerprintString(dst io.Writer, value string) {
	writeFingerprintUint(dst, uint64(len(value)))
	if stringWriter, ok := dst.(io.StringWriter); ok {
		_, _ = stringWriter.WriteString(value)
		return
	}
	_, _ = dst.Write([]byte(value))
}

func writeFingerprintTag(dst io.Writer, value byte) {
	_, _ = dst.Write([]byte{value})
}

func writeFingerprintBool(dst io.Writer, value bool) {
	if value {
		_, _ = dst.Write([]byte{1})
		return
	}
	_, _ = dst.Write([]byte{0})
}

func writeFingerprintUint(dst io.Writer, value uint64) {
	var buffer [binary.MaxVarintLen64]byte
	size := binary.PutUvarint(buffer[:], value)
	_, _ = dst.Write(buffer[:size])
}
