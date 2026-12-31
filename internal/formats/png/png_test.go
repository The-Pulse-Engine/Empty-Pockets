package png

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	stdpng "image/png"
	"slices"
	"strings"
	"testing"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/exif"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

func source(b []byte) handler.Source {
	return handler.Source{ReaderAt: bytes.NewReader(b), Size: int64(len(b)), Name: "image.png"}
}

func inspect(t *testing.T, b []byte) []finding.Finding {
	t.Helper()
	fs, err := Handler{}.Inspect(context.Background(), source(b), handler.Env{})
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func clean(b []byte) ([]byte, error) {
	var out bytes.Buffer
	err := Handler{}.Clean(context.Background(), source(b), &out, handler.Env{})
	return out.Bytes(), err
}

func pixels(t *testing.T, b []byte) []byte {
	t.Helper()
	m, err := stdpng.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return m.(*image.RGBA).Pix
}

func TestShow(t *testing.T) {
	values := map[string]string{}
	for _, f := range inspect(t, gen.SecretPNG()) {
		values[f.ID] += f.Value + "\n"
	}
	for id, want := range map[string]string{
		"png.exif.gps": "19.2183, 72.9781", "png.exif.orientation": "6", "png.icc": "", "png.time": "2026-01-14 10:15:00",
		"png.text": "Author: Asha Rao", "png.xmp.person": "Asha Rao", "png.unknown": "14 bytes", "png.trailing": "",
	} {
		if got, ok := values[id]; !ok || !strings.Contains(got, want) {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
	for _, want := range []string{"Comment: packed", "Title: Birthday"} {
		if !strings.Contains(values["png.text"], want) {
			t.Errorf("png.text = %q, want %q", values["png.text"], want)
		}
	}
}

func TestShowTextEncoding(t *testing.T) {
	for _, tc := range []struct{ name, chunk, body, want string }{
		{"Latin-1", "tEXt", "Author\x00CANARY Jos\xe9", "Author: CANARY José"},
		{"compressed Latin-1", "zTXt", "Cr\xe9dit\x00\x00" + gen.Deflate("CANARY Zo\xeb"), "Crédit: CANARY Zoë"},
		{"UTF-8", "tEXt", "Author\x00CANARY José", "Author: CANARY José"},
		{"compressed UTF-8", "zTXt", "Author\x00\x00" + gen.Deflate("CANARY Zoë"), "Author: CANARY Zoë"},
		{"international", "iTXt", "Title\x00\x00\x00ja\x00\x00CANARY 東京", "Title: CANARY 東京"},
		{"invalid international UTF-8", "iTXt", "Title\x00\x00\x00\x00\x00CANARY Jos\xe9", "Title: CANARY Jos?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := gen.PNGWith("", gen.Chunk(tc.chunk, tc.body))
			var got string
			for _, f := range inspect(t, b) {
				if f.ID == "png.text" {
					got = f.Value
				}
			}
			if got != tc.want {
				t.Errorf("png.text = %q, want %q", got, tc.want)
			}
			out, err := clean(b)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(out, []byte("CANARY")) || !bytes.Equal(pixels(t, b), pixels(t, out)) {
				t.Error("clean copy retained text or changed pixels")
			}
		})
	}
}

// Safety rules 1 and 4: only known parts stay, and the pixels are identical.
func TestCleanRemovesEverySecretAndKeepsPixels(t *testing.T) {
	out, err := clean(gen.SecretPNG())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte(gen.Canary)) || bytes.Contains(out, []byte("prVt")) || bytes.Contains(out, []byte("zTXt")) {
		t.Fatal("a secret is still in the clean copy")
	}
	if fs := inspect(t, out); finding.Leaks(fs) {
		t.Fatalf("still reported: %v", fs)
	}
	if !bytes.Equal(pixels(t, gen.SecretPNG()), pixels(t, out)) {
		t.Fatal("the pixels changed")
	}
	if !bytes.Contains(out, []byte("gAMA")) || !bytes.Contains(out, []byte("iCCP")) {
		t.Fatal("a colour chunk is gone")
	}
	if !bytes.Contains(out, exif.Orientation(6)) {
		t.Fatal("the orientation is gone")
	}
}

func TestPlainFileDoesNotChange(t *testing.T) {
	if fs := inspect(t, gen.PlainPNG()); len(fs) != 0 {
		t.Fatalf("findings in a plain file: %v", fs)
	}
	if out, err := clean(gen.PlainPNG()); err != nil || !bytes.Equal(out, gen.PlainPNG()) {
		t.Fatalf("a plain file changed, error %v", err)
	}
}

// Safety rule 6: a damaged file, or a file with an unknown needed part, gives an error.
func TestBadFiles(t *testing.T) {
	plain := gen.PlainPNG()
	flipped := slices.Clone(plain)
	flipped[len(flipped)-30]++ // a byte in the picture data
	tests := map[string]struct {
		b    []byte
		want error
	}{
		"cut":                   {plain[:len(plain)-5], handler.ErrDamaged},
		"wrong checksum":        {flipped, handler.ErrDamaged},
		"no header":             {append([]byte(signature), gen.Chunk("IEND", "")...), handler.ErrDamaged},
		"no picture":            {append(slices.Clone(plain[:33]), gen.Chunk("IEND", "")...), handler.ErrDamaged},
		"long gamma chunk":      {gen.PNGWith("", gen.Chunk("gAMA", "1234 hidden")), handler.ErrDamaged},
		"unknown needed chunk":  {gen.PNGWith("", gen.Chunk("CgBI", "1234")), handler.ErrRefused},
		"length past the end":   {gen.PNGWith("", []byte("\x7f\xff\xff\xfftEXt")), handler.ErrDamaged},
		"negative chunk length": {gen.PNGWith("", []byte("\xff\xff\xff\xfftEXt")), handler.ErrDamaged},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := clean(tt.b); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestPackedTextHasALimit(t *testing.T) {
	bomb := gen.PNGWith("", gen.Chunk("zTXt", "Comment\x00\x00"+gen.Deflate(strings.Repeat("a", 50<<20))))
	if _, text := readText("zTXt", []byte("Comment\x00\x00"+gen.Deflate(strings.Repeat("a", 50<<20)))); len(text) != maxText {
		t.Fatalf("read %d bytes", len(text))
	}
	inspect(t, bomb)
}

func TestTrailingData(t *testing.T) {
	plain := gen.PlainPNG()
	for extra, value := range map[string]string{
		"\x00\x00\x00\x18ftypmp42 CANARY": "MP4 video, 19 bytes",
		"PK\x03\x04 CANARY":               "ZIP file, 11 bytes",
		"x":                               "1 bytes",
	} {
		b := append(slices.Clone(plain), extra...)
		var got []finding.Finding
		for _, f := range inspect(t, b) {
			if f.ID == "png.trailing" {
				got = append(got, f)
			}
		}
		where := fmt.Sprintf("after the end of the picture, offset %d", len(plain))
		if len(got) != 1 || got[0].Value != value || got[0].Where != where {
			t.Errorf("findings = %+v, want %q %q", got, value, where)
		}
		if out, err := clean(b); err != nil || !bytes.Equal(out, plain) {
			t.Errorf("%s: the clean copy is not the same as without the extra data (%v)", value, err)
		}
	}
}
