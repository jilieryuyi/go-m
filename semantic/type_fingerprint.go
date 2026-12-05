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
	writeTypeFingerprintValue(dst, typ, make(map[*Type]bool))
}

// encodeTypeFingerprint returns the canonical structural encoding used to order
// bounds. The caller can hash these bytes directly after sorting, avoiding a
// second traversal of every type graph.
func encodeTypeFingerprint(typ Type) []byte {
	var encoded bytes.Buffer
	writeTypeFingerprint(&encoded, typ)
	return encoded.Bytes()
}

func writeTypeFingerprintValue(dst io.Writer, typ Type, active map[*Type]bool) {
	writeFingerprintUint(dst, uint64(typ.Kind))
	writeFingerprintString(dst, typ.Name)
	writeFingerprintBool(dst, typ.Open)

	writeFingerprintOptionalType(dst, typ.Item, active)
	writeFingerprintOptionalType(dst, typ.Row, active)
	writeFingerprintOptionalType(dst, typ.Return, active)

	writeFingerprintUint(dst, uint64(len(typ.Fields)))
	// Record field declaration order does not affect structural compatibility.
	// Encode fields in name order so equivalent record shapes share cache keys.
	fieldOrder := make([]int, len(typ.Fields))
	for index := range fieldOrder { fieldOrder[index] = index }
	sort.SliceStable(fieldOrder, func(i, j int) bool {
		return typ.Fields[fieldOrder[i]].Name < typ.Fields[fieldOrder[j]].Name
	})
	for _, index := range fieldOrder {
		field := &typ.Fields[index]
		writeFingerprintString(dst, field.Name)
		writeFingerprintBool(dst, field.Optional)
		writeTypeFingerprintValue(dst, field.Type, active)
	}

	writeFingerprintUint(dst, uint64(len(typ.Parameters)))
	for index := range typ.Parameters {
		parameter := &typ.Parameters[index]
		// M function-type conformance ignores formal parameter names.
		// Keep names out of canonical type identity and generic cache keys.
		writeFingerprintBool(dst, parameter.Optional)
		effectiveType := effectiveFunctionParameterType(*parameter)
		writeTypeFingerprintValue(dst, effectiveType, active)
	}
}

func writeFingerprintOptionalType(dst io.Writer, typ *Type, active map[*Type]bool) {
	if typ == nil {
		writeFingerprintBool(dst, false)
		return
	}
	writeFingerprintBool(dst, true)
	if active[typ] {
		// Cyclic type graphs are invalid as generic bounds, but the encoder
		// remains total for defensive use and never embeds pointer addresses.
		writeFingerprintTag(dst, 2)
		return
	}
	writeFingerprintTag(dst, 1)
	active[typ] = true
	writeTypeFingerprintValue(dst, *typ, active)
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
