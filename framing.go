package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"google.golang.org/protobuf/proto"
)

// MaxMessageSize is the maximum size of a single length-delimited protobuf
// message accepted from a client. It bounds the memory a single connection can
// make the broker allocate.
const MaxMessageSize = 16 << 20 // 16 MiB

// ErrMessageTooLarge is returned when a client announces a message larger than
// MaxMessageSize.
var ErrMessageTooLarge = errors.New("message exceeds size limit")

// readDelimited reads one length-delimited protobuf message from r and
// unmarshals it into m. Unlike protodelim.UnmarshalFrom it enforces
// MaxMessageSize before allocating the message buffer, so a malicious length
// prefix cannot exhaust memory.
func readDelimited(r *bufio.Reader, m proto.Message) error {
	size, err := binary.ReadUvarint(r)
	if err != nil {
		return err
	}
	if size > MaxMessageSize {
		return fmt.Errorf("%w: %d > %d", ErrMessageTooLarge, size, MaxMessageSize)
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(r, buf); err != nil {
		return err
	}
	return proto.Unmarshal(buf, m)
}
