// Package backup seals database dumps client-side and stores them in an S3
// bucket with Object Lock, so a compromised host or storage credential cannot
// read, overwrite or delete earlier recovery points before retention ends.
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// Format v1: header (magic, salt, nonce prefix) followed by AES-256-GCM chunks.
// Every plaintext chunk except the last is exactly chunkSize; the last is always
// shorter (possibly empty) and sealed with a final flag in its nonce, so dropping,
// reordering, truncating or appending chunks fails authentication.
const (
	chunkSize    = 1 << 20
	saltSize     = 32
	prefixSize   = 7
	tagSize      = 16
	magicText    = "ESTBK\x01"
	headerSize   = len(magicText) + saltSize + prefixSize
	keyInfo      = "estude-backup-v1"
	maxChunkSeq  = math.MaxUint32
	sealedChunk  = chunkSize + tagSize
	lastChunkBit = 1
)

var magic = []byte(magicText)

// ErrCorrupt means the object is not an intact backup sealed with this key.
var ErrCorrupt = errors.New("backup is corrupt, truncated or sealed with a different key")

// EncryptedSize returns the exact ciphertext length for a plaintext of n bytes.
func EncryptedSize(n int64) int64 {
	if n < 0 {
		return -1
	}
	return int64(headerSize) + n + tagSize*(n/chunkSize+1)
}

// Encrypt returns a reader producing the sealed form of src.
func Encrypt(src io.Reader, masterKey []byte) (io.Reader, error) {
	header := make([]byte, headerSize)
	copy(header, magic)
	if _, err := rand.Read(header[len(magic):]); err != nil {
		return nil, err
	}
	aead, err := chunkCipher(masterKey, header)
	if err != nil {
		return nil, err
	}
	return &sealer{src: src, aead: aead, header: header, pending: bytes.NewReader(header), plain: make([]byte, chunkSize)}, nil
}

// Decrypt returns a reader producing plaintext. Each chunk is authenticated
// before it is returned; truncation is reported as ErrCorrupt at the end, so
// callers must treat output as unusable unless reading reaches io.EOF.
func Decrypt(src io.Reader, masterKey []byte) (io.Reader, error) {
	header := make([]byte, headerSize)
	if _, err := io.ReadFull(src, header); err != nil || !bytes.Equal(header[:len(magic)], magic) {
		return nil, ErrCorrupt
	}
	aead, err := chunkCipher(masterKey, header)
	if err != nil {
		return nil, err
	}
	return &opener{src: src, aead: aead, header: header, sealed: make([]byte, sealedChunk)}, nil
}

func chunkCipher(masterKey, header []byte) (cipher.AEAD, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("backup encryption key must be 32 bytes")
	}
	salt := header[len(magic) : len(magic)+saltSize]
	key, err := hkdf.Key(sha256.New, masterKey, salt, keyInfo, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func chunkNonce(header []byte, seq uint64, last bool) ([]byte, error) {
	if seq > maxChunkSeq {
		return nil, errors.New("backup exceeds maximum chunk count")
	}
	nonce := make([]byte, 12)
	copy(nonce, header[len(magic)+saltSize:])
	binary.BigEndian.PutUint32(nonce[prefixSize:], uint32(seq))
	if last {
		nonce[11] = lastChunkBit
	}
	return nonce, nil
}

type sealer struct {
	src     io.Reader
	aead    cipher.AEAD
	header  []byte
	pending *bytes.Reader
	plain   []byte
	seq     uint64
	done    bool
	err     error
}

func (s *sealer) Read(p []byte) (int, error) {
	for {
		if s.pending.Len() > 0 {
			return s.pending.Read(p)
		}
		if s.err != nil {
			return 0, s.err
		}
		if s.done {
			return 0, io.EOF
		}
		n, err := io.ReadFull(s.src, s.plain)
		last := false
		switch {
		case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
			last = true
		case err != nil:
			s.err = err
			return 0, err
		}
		nonce, err := chunkNonce(s.header, s.seq, last)
		if err != nil {
			s.err = err
			return 0, err
		}
		s.pending = bytes.NewReader(s.aead.Seal(nil, nonce, s.plain[:n], s.header))
		s.seq++
		s.done = last
	}
}

type opener struct {
	src    io.Reader
	aead   cipher.AEAD
	header []byte
	sealed []byte
	plain  []byte
	seq    uint64
	done   bool
}

func (o *opener) Read(p []byte) (int, error) {
	for len(o.plain) == 0 {
		if o.done {
			return 0, io.EOF
		}
		n, err := io.ReadFull(o.src, o.sealed)
		last := false
		switch {
		case errors.Is(err, io.EOF):
			return 0, ErrCorrupt
		case errors.Is(err, io.ErrUnexpectedEOF):
			last = true
		case err != nil:
			return 0, fmt.Errorf("read backup: %w", err)
		}
		if n < tagSize {
			return 0, ErrCorrupt
		}
		nonce, err := chunkNonce(o.header, o.seq, last)
		if err != nil {
			return 0, ErrCorrupt
		}
		plain, err := o.aead.Open(o.sealed[:0:0], nonce, o.sealed[:n], o.header)
		if err != nil {
			return 0, ErrCorrupt
		}
		o.plain, o.seq, o.done = plain, o.seq+1, last
	}
	n := copy(p, o.plain)
	o.plain = o.plain[n:]
	return n, nil
}
