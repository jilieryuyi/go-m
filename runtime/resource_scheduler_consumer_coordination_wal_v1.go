package runtime

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

const (
	resourceRecoveryTaskConsumerWALMagicV1 = "GMWL"
	resourceRecoveryTaskConsumerWALVersionV1 uint16 = 1
	resourceRecoveryTaskConsumerWALHeaderSizeV1 = 22
	resourceRecoveryTaskConsumerWALMaxPayloadV1 uint32 = 64 << 20
)

var (
	ErrResourceRecoveryTaskConsumerWALInvalidMagic = errors.New("invalid WAL frame magic")
	ErrResourceRecoveryTaskConsumerWALUnsupportedVersion = errors.New("unsupported WAL frame version")
	ErrResourceRecoveryTaskConsumerWALInvalidSequence = errors.New("WAL sequence must be greater than zero")
	ErrResourceRecoveryTaskConsumerWALFrameTooLarge = errors.New("WAL frame payload exceeds maximum")
	ErrResourceRecoveryTaskConsumerWALChecksumMismatch = errors.New("WAL frame checksum mismatch")
	ErrResourceRecoveryTaskConsumerWALTruncatedFrame = errors.New("truncated WAL frame")
)

type ResourceRecoveryTaskConsumerWALFrameV1 struct {
	Sequence uint64
	Payload []byte
}

func MarshalResourceRecoveryTaskConsumerWALFrameV1(frame ResourceRecoveryTaskConsumerWALFrameV1) ([]byte, error) {
	if frame.Sequence == 0 {
		return nil, ErrResourceRecoveryTaskConsumerWALInvalidSequence
	}
	if uint64(len(frame.Payload)) > uint64(resourceRecoveryTaskConsumerWALMaxPayloadV1) {
		return nil, ErrResourceRecoveryTaskConsumerWALFrameTooLarge
	}
	out := make([]byte, resourceRecoveryTaskConsumerWALHeaderSizeV1+len(frame.Payload))
	copy(out[:4], resourceRecoveryTaskConsumerWALMagicV1)
	binary.BigEndian.PutUint16(out[4:6], resourceRecoveryTaskConsumerWALVersionV1)
	binary.BigEndian.PutUint64(out[6:14], frame.Sequence)
	binary.BigEndian.PutUint32(out[14:18], uint32(len(frame.Payload)))
	copy(out[resourceRecoveryTaskConsumerWALHeaderSizeV1:], frame.Payload)
	binary.BigEndian.PutUint32(out[18:22], resourceRecoveryTaskConsumerWALChecksumV1(out[4:18], frame.Payload))
	return out, nil
}

func UnmarshalResourceRecoveryTaskConsumerWALFrameV1(data []byte) (ResourceRecoveryTaskConsumerWALFrameV1, int, error) {
	if len(data) < resourceRecoveryTaskConsumerWALHeaderSizeV1 {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, 0, ErrResourceRecoveryTaskConsumerWALTruncatedFrame
	}
	if string(data[:4]) != resourceRecoveryTaskConsumerWALMagicV1 {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, 0, ErrResourceRecoveryTaskConsumerWALInvalidMagic
	}
	version := binary.BigEndian.Uint16(data[4:6])
	if version != resourceRecoveryTaskConsumerWALVersionV1 {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, 0, fmt.Errorf("%w: %d", ErrResourceRecoveryTaskConsumerWALUnsupportedVersion, version)
	}
	sequence := binary.BigEndian.Uint64(data[6:14])
	if sequence == 0 {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, 0, ErrResourceRecoveryTaskConsumerWALInvalidSequence
	}
	payloadLength := binary.BigEndian.Uint32(data[14:18])
	if payloadLength > resourceRecoveryTaskConsumerWALMaxPayloadV1 {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, 0, ErrResourceRecoveryTaskConsumerWALFrameTooLarge
	}
	total := resourceRecoveryTaskConsumerWALHeaderSizeV1 + int(payloadLength)
	if len(data) < total {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, 0, ErrResourceRecoveryTaskConsumerWALTruncatedFrame
	}
	payload := data[resourceRecoveryTaskConsumerWALHeaderSizeV1:total]
	want := binary.BigEndian.Uint32(data[18:22])
	if got := resourceRecoveryTaskConsumerWALChecksumV1(data[4:18], payload); got != want {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, 0, ErrResourceRecoveryTaskConsumerWALChecksumMismatch
	}
	return ResourceRecoveryTaskConsumerWALFrameV1{
		Sequence: sequence,
		Payload: append([]byte(nil), payload...),
	}, total, nil
}

func ReadResourceRecoveryTaskConsumerWALFrameV1(reader io.Reader) (ResourceRecoveryTaskConsumerWALFrameV1, error) {
	var header [resourceRecoveryTaskConsumerWALHeaderSizeV1]byte
	n, err := io.ReadFull(reader, header[:])
	if err != nil {
		if errors.Is(err, io.EOF) && n == 0 {
			return ResourceRecoveryTaskConsumerWALFrameV1{}, io.EOF
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return ResourceRecoveryTaskConsumerWALFrameV1{}, fmt.Errorf("%w: header: %v", ErrResourceRecoveryTaskConsumerWALTruncatedFrame, err)
		}
		return ResourceRecoveryTaskConsumerWALFrameV1{}, fmt.Errorf("read WAL frame header: %w", err)
	}
	if string(header[:4]) != resourceRecoveryTaskConsumerWALMagicV1 {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, ErrResourceRecoveryTaskConsumerWALInvalidMagic
	}
	version := binary.BigEndian.Uint16(header[4:6])
	if version != resourceRecoveryTaskConsumerWALVersionV1 {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, fmt.Errorf("%w: %d", ErrResourceRecoveryTaskConsumerWALUnsupportedVersion, version)
	}
	sequence := binary.BigEndian.Uint64(header[6:14])
	if sequence == 0 {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, ErrResourceRecoveryTaskConsumerWALInvalidSequence
	}
	payloadLength := binary.BigEndian.Uint32(header[14:18])
	if payloadLength > resourceRecoveryTaskConsumerWALMaxPayloadV1 {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, ErrResourceRecoveryTaskConsumerWALFrameTooLarge
	}
	payload := make([]byte, int(payloadLength))
	if _, err := io.ReadFull(reader, payload); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return ResourceRecoveryTaskConsumerWALFrameV1{}, fmt.Errorf("%w: payload: %v", ErrResourceRecoveryTaskConsumerWALTruncatedFrame, err)
		}
		return ResourceRecoveryTaskConsumerWALFrameV1{}, fmt.Errorf("read WAL frame payload: %w", err)
	}
	want := binary.BigEndian.Uint32(header[18:22])
	if got := resourceRecoveryTaskConsumerWALChecksumV1(header[4:18], payload); got != want {
		return ResourceRecoveryTaskConsumerWALFrameV1{}, ErrResourceRecoveryTaskConsumerWALChecksumMismatch
	}
	return ResourceRecoveryTaskConsumerWALFrameV1{Sequence: sequence, Payload: payload}, nil
}

func resourceRecoveryTaskConsumerWALChecksumV1(metadata, payload []byte) uint32 {
	hash := crc32.NewIEEE()
	_, _ = hash.Write(metadata)
	_, _ = hash.Write(payload)
	return hash.Sum32()
}

func WriteResourceRecoveryTaskConsumerWALFrameV1(writer io.Writer, frame ResourceRecoveryTaskConsumerWALFrameV1) error {
	encoded, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(frame)
	if err != nil {
		return err
	}
	for len(encoded) > 0 {
		n, writeErr := writer.Write(encoded)
		if writeErr != nil {
			return writeErr
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		encoded = encoded[n:]
	}
	return nil
}

func DecodeResourceRecoveryTaskConsumerWALFramesV1(data []byte) ([]ResourceRecoveryTaskConsumerWALFrameV1, int, error) {
	reader := bytes.NewReader(data)
	frames := make([]ResourceRecoveryTaskConsumerWALFrameV1, 0)
	for {
		frameStart := len(data) - reader.Len()
		frame, err := ReadResourceRecoveryTaskConsumerWALFrameV1(reader)
		if errors.Is(err, io.EOF) {
			return frames, len(data) - reader.Len(), nil
		}
		if err != nil {
			if errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) {
				// A truncated tail is not part of the durable stream. Report
				// only the bytes covered by complete frames so callers can
				// truncate the incomplete tail without discarding valid ones.
				return frames, frameStart, err
			}
			return frames, len(data) - reader.Len(), err
		}
		if len(frames) > 0 && frame.Sequence <= frames[len(frames)-1].Sequence {
			return frames, len(data) - reader.Len(), fmt.Errorf("WAL sequence %d is not greater than previous sequence %d", frame.Sequence, frames[len(frames)-1].Sequence)
		}
		frames = append(frames, frame)
	}
}
