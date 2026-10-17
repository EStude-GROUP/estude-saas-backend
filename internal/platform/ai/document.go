package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"golang.org/x/text/unicode/norm"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const MaxPDFBytes = 10 << 20
const MaxPages = 100
const MaxChunks = 128
const MaxTextBytes = 384 << 10

// A worker can handle several tenants; bound Poppler processes globally as well
// as each subprocess, independently of the provider concurrency limit.
var pdfSlots = make(chan struct{}, 1)

type Chunk struct {
	Index int    `json:"index"`
	Page  int    `json:"page"`
	Text  string `json:"text"`
	Hash  string `json:"hash"`
}

func Digest(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func Normalize(s string) string {
	return strings.Join(strings.FieldsFunc(norm.NFC.String(s), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

type limitedBuffer struct {
	bytes.Buffer
	max      int
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.max {
		b.exceeded = true
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(p)
}

// ExtractPDF never invokes a shell or accepts a URL. Poppler runs in the runtime
// container as uid 10001; CPU/wall time, pages, input and output are bounded.
func ExtractPDF(ctx context.Context, data []byte) ([]Chunk, error) {
	if len(data) == 0 || len(data) > MaxPDFBytes || !bytes.HasPrefix(data, []byte("%PDF-")) {
		return nil, &Error{Code: "PDF_INVALID"}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case pdfSlots <- struct{}{}:
		defer func() { <-pdfSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	f, e := os.CreateTemp("", "estude-ai-*.pdf")
	if e != nil {
		return nil, e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(data); e != nil {
		_ = f.Close()
		return nil, e
	}
	if e = f.Close(); e != nil {
		return nil, e
	}
	info := exec.CommandContext(ctx, "prlimit", "--as=268435456", "--cpu=8", "--nofile=32", "--", "pdfinfo", f.Name())
	var meta limitedBuffer
	meta.max = 16384
	info.Stdout = &meta
	info.Stderr = io.Discard
	if e = info.Run(); e != nil {
		return nil, &Error{Code: "PDF_UNREADABLE"}
	}
	pages := 0
	for _, line := range strings.Split(meta.String(), "\n") {
		if strings.HasPrefix(line, "Pages:") {
			pages, e = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Pages:")))
			if e != nil {
				return nil, &Error{Code: "PDF_UNREADABLE"}
			}
		}
	}
	if pages < 1 || pages > MaxPages {
		return nil, &Error{Code: "PDF_PAGE_LIMIT"}
	}
	cmd := exec.CommandContext(ctx, "prlimit", "--as=268435456", "--cpu=8", "--nofile=32", "--", "pdftotext", "-enc", "UTF-8", "-layout", f.Name(), "-")
	var out limitedBuffer
	out.max = MaxTextBytes
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if e = cmd.Run(); e != nil || out.exceeded {
		return nil, &Error{Code: "PDF_TEXT_LIMIT"}
	}
	return ChunkPages(strings.Split(out.String(), "\f"))
}
func ChunkPages(pages []string) ([]Chunk, error) {
	if len(pages) > MaxPages+1 {
		return nil, &Error{Code: "PDF_PAGE_LIMIT"}
	}
	chunks := []Chunk{}
	total := 0
	for page, s := range pages {
		total += len(s)
		if total > MaxTextBytes {
			return nil, &Error{Code: "PDF_TEXT_LIMIT"}
		}
		r := []rune(Normalize(s))
		for start := 0; start < len(r); {
			end := min(start+1200, len(r))
			text := string(r[start:end])
			if len([]rune(text)) >= 20 {
				chunks = append(chunks, Chunk{len(chunks), page + 1, text, Digest([]byte(text))})
				if len(chunks) > MaxChunks {
					return nil, &Error{Code: "PDF_CHUNK_LIMIT"}
				}
			}
			if end == len(r) {
				break
			}
			start = end - 150
		}
	}
	if len(chunks) == 0 {
		return nil, &Error{Code: "PDF_NO_TEXT"}
	}
	return chunks, nil
}
