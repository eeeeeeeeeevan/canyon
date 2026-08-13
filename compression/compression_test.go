package compression

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	body := []byte(strings.Repeat("canyon stores keys in tables. ", 100))

	for _, mode := range All {
		t.Run(mode.String(), func(t *testing.T) {
			compressed, err := Compress(body, mode)
			if err != nil {
				t.Fatal(err)
			}
			decompressed, err := Decompress(compressed, len(body), mode)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(decompressed, body) {
				t.Errorf("got %d bytes back, want the original %d", len(decompressed), len(body))
			}
			if _, err := Decompress(compressed, len(body)-1, mode); !errors.Is(err, ErrSizeMismatch) {
				t.Errorf("short declared size returned %v, want ErrSizeMismatch", err)
			}
			if _, err := Decompress(compressed, len(body)+1, mode); !errors.Is(err, ErrSizeMismatch) {
				t.Errorf("long declared size returned %v, want ErrSizeMismatch", err)
			}
		})
	}
}

func TestParseMode(t *testing.T) {
	for _, mode := range All {
		parsed, err := ParseMode(byte(mode))
		if err != nil || parsed != mode {
			t.Errorf("ParseMode(%#08b) = %v, %v", byte(mode), parsed, err)
		}
	}
	// two codecs at once is not a codec
	if _, err := ParseMode(byte(Lz4 | Gzip)); err == nil {
		t.Error("expected a combined mode byte to be rejected")
	}
}

func TestModes(t *testing.T) {
	modes := Modes(byte(Lz4 | Gzip))
	if len(modes) != 2 || modes[0] != Lz4 || modes[1] != Gzip {
		t.Errorf("Modes() = %v, want [lz4 gzip]", modes)
	}
	if modes := Modes(0); modes != nil {
		t.Errorf("Modes(0) = %v, want none", modes)
	}
}
