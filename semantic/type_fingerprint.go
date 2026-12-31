package semantic

import (
	"bytes"
	"encoding/binary"
	"io"
	"sort"
)

type fingerprintTaskKind uint8

const (
	fingerprintValue fingerprintTaskKind = iota
	fingerprintPointer
	fingerprintField
	fingerprintParameter
	fingerprintExitPointer
	fingerprintParameterCount
	fingerprintFieldCount
)

type fingerprintTask struct {
	kind fingerprintTaskKind
	typ Type
	pointer *Type
	field *TypeField
	parameter *FunctionTypeParameter
}

// writeTypeFingerprint streams an unambiguous structural encoding to a writer.
// Its explicit work stack avoids consuming the Go call stack for deeply nested
// or adversarial type graphs.
func writeTypeFingerprint(dst io.Writer, typ Type) {
	writeTypeFingerprintWithParameterNames(dst, typ, false)
}

// writeTypeFingerprintWithParameterNames emits the same canonical structural
// encoding while optionally including formal function parameter names. Names
// are omitted by ordinary type equivalence, but are part of the materialized
// invocation contract used by generic instantiation cache entries.
func writeTypeFingerprintWithParameterNames(dst io.Writer, typ Type, includeParameterNames bool) {
	active := make(map[*Type]uint64)
	var nextID uint64
	stack := []fingerprintTask{{kind: fingerprintValue, typ: typ}}
	for len(stack) > 0 {
		last := len(stack) - 1
		task := stack[last]
		stack = stack[:last]
		switch task.kind {
		case fingerprintExitPointer:
			delete(active, task.pointer)
		case fingerprintParameterCount:
			writeFingerprintUint(dst, uint64(len(task.typ.Parameters)))
		case fingerprintFieldCount:
			writeFingerprintUint(dst, uint64(len(task.typ.Fields)))
		case fingerprintPointer:
			if task.pointer == nil {
				writeFingerprintBool(dst, false)
				continue
			}
			writeFingerprintBool(dst, true)
			if id, exists := active[task.pointer]; exists {
				writeFingerprintTag(dst, 2)
				writeFingerprintUint(dst, id)
				continue
			}
			id := nextID
			nextID++
			active[task.pointer] = id
			writeFingerprintTag(dst, 1)
			writeFingerprintUint(dst, id)
			stack = append(stack,
				fingerprintTask{kind: fingerprintExitPointer, pointer: task.pointer},
				fingerprintTask{kind: fingerprintValue, typ: *task.pointer},
			)
		case fingerprintField:
			writeFingerprintString(dst, task.field.Name)
			writeFingerprintBool(dst, task.field.Optional)
			stack = append(stack, fingerprintTask{kind: fingerprintValue, typ: task.field.Type})
		case fingerprintParameter:
			if includeParameterNames && !task.parameter.Optional {
				writeFingerprintString(dst, task.parameter.Name)
			}
			writeFingerprintBool(dst, task.parameter.Optional)
			effectiveType := effectiveFunctionParameterType(*task.parameter)
			stack = append(stack, fingerprintTask{kind: fingerprintValue, typ: effectiveType})
		case fingerprintValue:
			node := task.typ
			writeFingerprintUint(dst, uint64(node.Kind))
			writeFingerprintString(dst, node.Name)
			writeFingerprintBool(dst, node.Open)
			fieldOrder := make([]int, len(node.Fields))
			for index := range fieldOrder {
				fieldOrder[index] = index
			}
			sort.SliceStable(fieldOrder, func(i, j int) bool {
					return node.Fields[fieldOrder[i]].Name < node.Fields[fieldOrder[j]].Name
			})
			// Reverse-push tasks so the stack emits Item, Row, Return, fields,
			// then parameters in the original canonical byte order.
			for index := len(node.Parameters) - 1; index >= 0; index-- {
				stack = append(stack, fingerprintTask{kind: fingerprintParameter, parameter: &node.Parameters[index]})
			}
			stack = append(stack, fingerprintTask{kind: fingerprintParameterCount, typ: node})
			for index := len(fieldOrder) - 1; index >= 0; index-- {
				stack = append(stack, fingerprintTask{kind: fingerprintField, field: &node.Fields[fieldOrder[index]]})
			}
			stack = append(stack, fingerprintTask{kind: fingerprintFieldCount, typ: node})
			stack = append(stack,
				fingerprintTask{kind: fingerprintPointer, pointer: node.Return},
				fingerprintTask{kind: fingerprintPointer, pointer: node.Row},
				fingerprintTask{kind: fingerprintPointer, pointer: node.Item},
			)
		}
	}
}

// encodeTypeFingerprint returns the canonical structural encoding used to order
// bounds and construct generic-instantiation cache keys.
func encodeTypeFingerprint(typ Type) []byte {
	var encoded bytes.Buffer
	writeTypeFingerprint(&encoded, typ)
	return encoded.Bytes()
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


// encodeInstantiationTypeFingerprint returns a canonical structural encoding
// for cached instantiated callables. Unlike type-equivalence fingerprints it
// retains formal parameter names, including those in nested callback types.
func encodeInstantiationTypeFingerprint(typ Type) []byte {
	var encoded bytes.Buffer
	writeTypeFingerprintWithParameterNames(&encoded, typ, true)
	return encoded.Bytes()
}
