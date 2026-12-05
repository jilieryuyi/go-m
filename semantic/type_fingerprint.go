package semantic

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
)

// writeTypeFingerprint writes an unambiguous structural encoding directly to
// the hash. It deliberately avoids Type.String(), whose diagnostic formatting
// allocates intermediate strings and recursively builds complete subtrees.
func writeTypeFingerprint(dst hash.Hash, typ Type) {
	writeTypeFingerprintValue(dst, typ, make(map[*Type]bool))
}

func typeFingerprint(typ Type) string {
	hash := sha256.New()
	writeTypeFingerprint(hash, typ)
	return hex.EncodeToString(hash.Sum(nil))
}

func writeTypeFingerprintValue(dst hash.Hash, typ Type, active map[*Type]bool) {
	writeFingerprintUint(dst, uint64(typ.Kind))
	writeFingerprintString(dst, typ.Name)
	writeFingerprintBool(dst, typ.Open)

	writeFingerprintOptionalType(dst, typ.Item, active)
	writeFingerprintOptionalType(dst, typ.Row, active)
	writeFingerprintOptionalType(dst, typ.Return, active)

	writeFingerprintUint(dst, uint64(len(typ.Fields)))
	for index := range typ.Fields {
		field := &typ.Fields[index]
		writeFingerprintString(dst, field.Name)
		writeFingerprintBool(dst, field.Optional)
		writeTypeFingerprintValue(dst, field.Type, active)
	}

	writeFingerprintUint(dst, uint64(len(typ.Parameters)))
	for index := range typ.Parameters {
		parameter := &typ.Parameters[index]
		writeFingerprintString(dst, parameter.Name)
		writeFingerprintBool(dst, parameter.Optional)
		writeTypeFingerprintValue(dst, parameter.Type, active)
	}
}

func writeFingerprintOptionalType(dst hash.Hash, typ *Type, active map[*Type]bool) {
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

func writeFingerprintString(dst hash.Hash, value string) {
	writeFingerprintUint(dst, uint64(len(value)))
	_, _ = dst.Write([]byte(value))
}

func writeFingerprintTag(dst hash.Hash, value byte) {
	_, _ = dst.Write([]byte{value})
}

func writeFingerprintBool(dst hash.Hash, value bool) {
	if value {
		_, _ = dst.Write([]byte{1})
		return
	}
	_, _ = dst.Write([]byte{0})
}

func writeFingerprintUint(dst hash.Hash, value uint64) {
	var buffer [binary.MaxVarintLen64]byte
	size := binary.PutUvarint(buffer[:], value)
	_, _ = dst.Write(buffer[:size])
}
