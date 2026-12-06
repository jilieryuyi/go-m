package runtime

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestResourceRecoveryTaskConsumerWALFrameV1RoundTrip(t *testing.T) {
	input := ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 42, Payload: []byte("snapshot delta")}
	encoded, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(input)
	if err != nil { t.Fatal(err) }
	got, consumed, err := UnmarshalResourceRecoveryTaskConsumerWALFrameV1(encoded)
	if err != nil { t.Fatal(err) }
	if consumed != len(encoded) { t.Fatalf("consumed %d bytes, want %d", consumed, len(encoded)) }
	if got.Sequence != input.Sequence || !bytes.Equal(got.Payload, input.Payload) {
		t.Fatalf("round trip mismatch: got %#v", got)
	}
	got.Payload[0] = 'X'
	if input.Payload[0] != 's' { t.Fatal("decoded payload aliases caller input") }
}

func TestResourceRecoveryTaskConsumerWALFrameV1RejectsInvalidInputs(t *testing.T) {
	if _, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Payload: []byte("x")}); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALInvalidSequence) {
		t.Fatalf("zero sequence error = %v", err)
	}
	encoded, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("payload")})
	if err != nil { t.Fatal(err) }
	badMagic := append([]byte(nil), encoded...)
	badMagic[0] ^= 0xff
	if _, _, err := UnmarshalResourceRecoveryTaskConsumerWALFrameV1(badMagic); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALInvalidMagic) {
		t.Fatalf("bad magic error = %v", err)
	}
	badVersion := append([]byte(nil), encoded...)
	binary.BigEndian.PutUint16(badVersion[4:6], 99)
	if _, _, err := UnmarshalResourceRecoveryTaskConsumerWALFrameV1(badVersion); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALUnsupportedVersion) {
		t.Fatalf("bad version error = %v", err)
	}
	badChecksum := append([]byte(nil), encoded...)
	badChecksum[len(badChecksum)-1] ^= 0x01
	if _, _, err := UnmarshalResourceRecoveryTaskConsumerWALFrameV1(badChecksum); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALChecksumMismatch) {
		t.Fatalf("bad checksum error = %v", err)
	}
	oversized := make([]byte, resourceRecoveryTaskConsumerWALHeaderSizeV1)
	copy(oversized[:4], resourceRecoveryTaskConsumerWALMagicV1)
	binary.BigEndian.PutUint16(oversized[4:6], resourceRecoveryTaskConsumerWALVersionV1)
	binary.BigEndian.PutUint64(oversized[6:14], 1)
	binary.BigEndian.PutUint32(oversized[14:18], resourceRecoveryTaskConsumerWALMaxPayloadV1+1)
	if _, _, err := UnmarshalResourceRecoveryTaskConsumerWALFrameV1(oversized); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALFrameTooLarge) {
		t.Fatalf("oversized payload error = %v", err)
	}
	if _, err := ReadResourceRecoveryTaskConsumerWALFrameV1(bytes.NewReader(oversized)); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALFrameTooLarge) {
		t.Fatalf("stream oversized payload error = %v", err)
	}
	if _, _, err := UnmarshalResourceRecoveryTaskConsumerWALFrameV1(encoded[:len(encoded)-1]); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) {
		t.Fatalf("truncated payload error = %v", err)
	}
	if _, err := ReadResourceRecoveryTaskConsumerWALFrameV1(bytes.NewReader(encoded[:7])); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) {
		t.Fatalf("truncated header error = %v", err)
	}
}

func TestResourceRecoveryTaskConsumerWALFrameV1StreamAndSequence(t *testing.T) {
	var stream bytes.Buffer
	for _, frame := range []ResourceRecoveryTaskConsumerWALFrameV1{
		{Sequence: 3, Payload: []byte("a")},
		{Sequence: 8, Payload: []byte("b")},
	} {
		if err := WriteResourceRecoveryTaskConsumerWALFrameV1(&stream, frame); err != nil { t.Fatal(err) }
	}
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(stream.Bytes())
	if err != nil { t.Fatal(err) }
	if len(frames) != 2 || consumed != stream.Len() { t.Fatalf("frames=%d consumed=%d", len(frames), consumed) }

	duplicate, _ := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 8, Payload: []byte("duplicate")})
	combined := append(append([]byte(nil), stream.Bytes()...), duplicate...)
	if _, _, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(combined); err == nil {
		t.Fatal("accepted non-increasing WAL sequence")
	}

	truncated := append(append([]byte(nil), stream.Bytes()...), 0x47, 0x4d, 0x57)
	if _, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(truncated); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) || consumed != stream.Len() {
		t.Fatalf("truncated tail consumed=%d err=%v", consumed, err)
	}
	if _, err := ReadResourceRecoveryTaskConsumerWALFrameV1(bytes.NewReader(nil)); !errors.Is(err, io.EOF) {
		t.Fatalf("empty stream error = %v", err)
	}
}

type shortWALWriterV1 struct{}
func (shortWALWriterV1) Write([]byte) (int, error) { return 0, nil }

func TestResourceRecoveryTaskConsumerWALFrameV1RejectsShortWrite(t *testing.T) {
	err := WriteResourceRecoveryTaskConsumerWALFrameV1(shortWALWriterV1{}, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1})
	if !errors.Is(err, io.ErrShortWrite) { t.Fatalf("write error = %v", err) }
}

type walReadFailureReaderV1 struct {
	data []byte
	err error
}

func (r *walReadFailureReaderV1) Read(p []byte) (int, error) {
	if len(r.data) == 0 { return 0, r.err }
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestResourceRecoveryTaskConsumerWALFrameV1PreservesReaderErrors(t *testing.T) {
	readFailure := errors.New("simulated disk read failure")
	frame, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("data")})
	if err != nil { t.Fatal(err) }
	for _, data := range [][]byte{nil, frame[:resourceRecoveryTaskConsumerWALHeaderSizeV1]} {
		reader := &walReadFailureReaderV1{data: data, err: readFailure}
		_, err := ReadResourceRecoveryTaskConsumerWALFrameV1(reader)
		if !errors.Is(err, readFailure) {
			t.Fatalf("reader error not preserved: %v", err)
		}
		if errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) {
			t.Fatalf("I/O failure misclassified as truncation: %v", err)
		}
	}
}
