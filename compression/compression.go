// Package compression implements the codecs a canyon message body may use.
// The codec is identified by a single byte on the wire, so every mode is a
// distinct bit.
package compression

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/lzw"
	"compress/zlib"
	"errors"
	"fmt"
	"io"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/snappy"
	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
)

// Mode is a compression codec. None means the body is sent as-is.
type Mode byte

const (
	None    Mode = 0
	Lz4     Mode = 1 << 0
	Zstd    Mode = 1 << 1
	Snappy  Mode = 1 << 2
	Brotli  Mode = 1 << 3
	Deflate Mode = 1 << 4
	Zlib    Mode = 1 << 5
	Gzip    Mode = 1 << 6
	Lzw     Mode = 1 << 7
)

// All lists every supported mode, in bit order.
var All = []Mode{Lz4, Zstd, Snappy, Brotli, Deflate, Zlib, Gzip, Lzw}

var names = map[Mode]string{
	None: "none", Lz4: "lz4", Zstd: "zstd", Snappy: "snappy",
	Brotli: "brotli", Deflate: "deflate", Zlib: "zlib", Gzip: "gzip", Lzw: "lzw",
}

// ErrSizeMismatch means the expanded body did not have the length declared by
// its frame.
var ErrSizeMismatch = errors.New("decompressed size does not match frame")

func (m Mode) String() string {
	if name, ok := names[m]; ok {
		return name
	}
	return fmt.Sprintf("Mode(%#08b)", byte(m))
}

// ParseMode reads the mode byte, which must name exactly one codec.
func ParseMode(b byte) (Mode, error) {
	mode := Mode(b)
	if _, ok := names[mode]; !ok {
		return None, fmt.Errorf("invalid compression mode: %#08b", b)
	}
	return mode, nil
}

// Modes unpacks a set of modes, as advertised by a peer.
func Modes(b byte) []Mode {
	var modes []Mode
	for _, mode := range All {
		if b&byte(mode) != 0 {
			modes = append(modes, mode)
		}
	}
	return modes
}

// Compress encodes data with the given mode.
func Compress(data []byte, mode Mode) ([]byte, error) {
	var out bytes.Buffer
	w, err := writer(&out, mode)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	// most codecs only flush their trailer on close
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Decompress expands one complete compressed frame body. Taking the body as a
// slice keeps codecs with internal read-ahead inside the frame boundary.
func Decompress(data []byte, size int, mode Mode) (out []byte, err error) {
	if size < 0 {
		return nil, fmt.Errorf("%w: invalid length %d", ErrSizeMismatch, size)
	}

	src, err := reader(bytes.NewReader(data), mode)
	if err != nil {
		return nil, err
	}
	if closer, ok := src.(io.Closer); ok {
		defer func() {
			if closeErr := closer.Close(); err == nil {
				err = closeErr
			}
		}()
	}

	out = make([]byte, size)
	if _, err := io.ReadFull(src, out); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSizeMismatch, err)
	}

	var extra [1]byte
	n, tailErr := io.ReadFull(src, extra[:])
	if n != 0 {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrSizeMismatch, size)
	}
	if tailErr != io.EOF && tailErr != io.ErrUnexpectedEOF {
		return nil, tailErr
	}
	return out, nil
}

func writer(w io.Writer, mode Mode) (io.WriteCloser, error) {
	switch mode {
	case Lz4:
		return lz4.NewWriter(w), nil
	case Zstd:
		return zstd.NewWriter(w)
	case Snappy:
		return snappy.NewBufferedWriter(w), nil
	case Brotli:
		return brotli.NewWriterLevel(w, brotli.BestSpeed), nil
	case Deflate:
		return flate.NewWriter(w, flate.BestSpeed)
	case Zlib:
		return zlib.NewWriterLevel(w, flate.BestSpeed)
	case Gzip:
		return gzip.NewWriterLevel(w, flate.BestSpeed)
	case Lzw:
		return lzw.NewWriter(w, lzw.MSB, 8), nil
	default:
		return nil, fmt.Errorf("cannot compress with mode %s", mode)
	}
}

func reader(r io.Reader, mode Mode) (io.Reader, error) {
	switch mode {
	case Lz4:
		return lz4.NewReader(r), nil
	case Zstd:
		d, err := zstd.NewReader(r)
		if err != nil {
			return nil, err
		}
		return d.IOReadCloser(), nil
	case Snappy:
		return snappy.NewReader(r), nil
	case Brotli:
		return brotli.NewReader(r), nil
	case Deflate:
		return flate.NewReader(r), nil
	case Zlib:
		return zlib.NewReader(r)
	case Gzip:
		return gzip.NewReader(r)
	case Lzw:
		return lzw.NewReader(r, lzw.MSB, 8), nil
	default:
		return nil, fmt.Errorf("cannot decompress with mode %s", mode)
	}
}
