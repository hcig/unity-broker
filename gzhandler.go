package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"sync"
)

// MaxUnpackedSize limits how many bytes a single gzip message may expand to.
// It protects the broker against decompression bombs sent by a client.
const MaxUnpackedSize = 64 << 20 // 64 MiB

// ErrUnpackedTooLarge is returned when a compressed message expands beyond
// MaxUnpackedSize.
var ErrUnpackedTooLarge = errors.New("unpacked message exceeds size limit")

// GzHandler represents a middleware to gzip the messages for transmission
type GzHandler struct {
	writeBuffer *bytes.Buffer
	mu          sync.RWMutex
	gw          *gzip.Writer
	gr          *gzip.Reader
}

// Setup creates the buffer and a gzip.Writer to it.
func (gh *GzHandler) Setup() {
	gh.writeBuffer = &bytes.Buffer{}
	gh.gw = gzip.NewWriter(gh.writeBuffer)
}

// cleanup empties the buffers and unlocks the write-mutex
func (gh *GzHandler) cleanup() {
	gh.writeBuffer.Reset()
	gh.gw.Reset(gh.writeBuffer)
	gh.mu.Unlock()
}

// Pack gzips a message and returns the resulting byte slice
func (gh *GzHandler) Pack(data []byte) ([]byte, error) {
	gh.mu.Lock()
	if gh.gw == nil || gh.writeBuffer == nil {
		gh.mu.Unlock()
		return nil, errors.New("gz handler not set up")
	}
	_, err := gh.gw.Write(data)
	if err != nil {
		gh.cleanup()
		return nil, err
	}
	if err = gh.gw.Close(); err != nil {
		gh.cleanup()
		return nil, err
	}
	result := append([]byte(nil), gh.writeBuffer.Bytes()...)
	gh.cleanup()
	return result, nil
}

// Unpack unzips a message using gzip and returns the plain message as byte slice.
// At most MaxUnpackedSize bytes are returned; larger messages yield
// ErrUnpackedTooLarge.
func (gh *GzHandler) Unpack(data []byte) (result []byte, err error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	result, err = io.ReadAll(io.LimitReader(reader, MaxUnpackedSize+1))
	if err != nil {
		return nil, err
	}
	if len(result) > MaxUnpackedSize {
		return nil, ErrUnpackedTooLarge
	}
	return result, nil
}
