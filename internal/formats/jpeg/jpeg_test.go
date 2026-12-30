package jpeg

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	stdjpeg "image/jpeg"
	"slices"
	"strings"
	"testing"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/exif"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

func source(b []byte) handler.Source {
	return handler.Source{ReaderAt: bytes.NewReader(b), Size: int64(len(b)), Name: "photo.jpg"}
}

func inspect(t *testing.T, b []byte) []finding.Finding {
	t.Helper()
	fs, err := Handler{}.Inspect(context.Background(), source(b), handler.Env{})
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func clean(t *testing.T, b []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := (Handler{}).Clean(context.Background(), source(b), &out, handler.Env{}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func ids(fs []finding.Finding) []string {
	var out []string
	for _, f := range fs {
		if !slices.Contains(out, f.ID) {
			out = append(out, f.ID)
		}
	}
	slices.Sort(out)
	return out
}

func decode(t *testing.T, b []byte) image.Image {
	t.Helper()
	m, err := stdjpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func samePixels(t *testing.T, a, b image.Image) {
	t.Helper()
	x, y := a.(*image.YCbCr), b.(*image.YCbCr)
	if x.Rect != y.Rect || !bytes.Equal(x.Y, y.Y) || !bytes.Equal(x.Cb, y.Cb) || !bytes.Equal(x.Cr, y.Cr) {
		t.Fatal("the pixels changed")
	}
}

func TestShow(t *testing.T) {
	fs := inspect(t, gen.SecretJPEG(6))
	want := []string{
		"jpeg.comment", "jpeg.exif.camera", "jpeg.exif.description", "jpeg.exif.gps", "jpeg.exif.makernote", "jpeg.exif.orientation",
		"jpeg.exif.other", "jpeg.exif.owner", "jpeg.exif.serial", "jpeg.exif.software", "jpeg.exif.thumbnail", "jpeg.exif.time",
		"jpeg.exif.uniqueid", "jpeg.icc", "jpeg.photoshop", "jpeg.thumbnail", "jpeg.trailing", "jpeg.unknown", "jpeg.xmp.gps",
		"jpeg.xmp.history", "jpeg.xmp.other", "jpeg.xmp.person", "jpeg.xmp.place", "jpeg.xmp.serial", "jpeg.xmp.software", "jpeg.xmp.time",
	}
	if got := ids(fs); !slices.Equal(got, want) {
		t.Errorf("IDs\n got %v\nwant %v", got, want)
	}
	for _, f := range fs {
		if f.ID == "jpeg.exif.gps" && f.Value != "19.2183, 72.9781" {
			t.Errorf("GPS value = %q", f.Value)
		}
		if f.ID == "jpeg.photoshop" && !strings.Contains(f.Value, "Asha Rao") {
			t.Errorf("photoshop value = %q", f.Value)
		}
	}
}

func TestPlainFileHasNoFindings(t *testing.T) {
	if fs := inspect(t, gen.PlainJPEG()); len(fs) != 0 {
		t.Fatalf("findings in a plain file: %v", fs)
	}
	if !bytes.Equal(clean(t, gen.PlainJPEG()), gen.PlainJPEG()) {
		t.Fatal("a plain file changed")
	}
}

// Safety rules 1 and 4: only known parts stay, and the pixels are identical.
func TestCleanRemovesEverySecretAndKeepsPixels(t *testing.T) {
	for name, b := range map[string][]byte{"baseline": gen.SecretJPEG(6), "several scans": gen.MultiScanJPEG()} {
		t.Run(name, func(t *testing.T) {
			out := clean(t, b)
			if bytes.Contains(out, []byte(gen.Canary)) {
				t.Fatal("a secret is still in the clean copy")
			}
			if fs := inspect(t, out); finding.Leaks(fs) {
				t.Fatalf("still reported: %v", ids(fs))
			}
			samePixels(t, decode(t, b), decode(t, out))
		})
	}
}

func TestOrientationStays(t *testing.T) {
	out := clean(t, gen.SecretJPEG(6))
	i := bytes.Index(out, []byte("Exif\x00\x00"))
	if i < 0 {
		t.Fatal("the orientation is gone")
	}
	x, err := exif.Parse(out[i+6:])
	if err != nil || x.Orientation() != 6 {
		t.Fatalf("orientation = %d, %v", x.Orientation(), err)
	}
	if out := clean(t, gen.SecretJPEG(1)); bytes.Contains(out, []byte("Exif")) {
		t.Fatal("a photo that is upright needs no EXIF")
	}
}

func TestColourSegmentsStay(t *testing.T) {
	adobe := gen.Segment(0xEE, "Adobe\x00\x64\x00\x00\x00\x00\x01")
	out := clean(t, gen.JPEGWith(gen.PlainJPEG(), adobe, gen.Segment(0xE2, "ICC_PROFILE\x00\x01\x01 profile")))
	if !bytes.Contains(out, adobe) || !bytes.Contains(out, []byte("ICC_PROFILE")) {
		t.Fatal("a colour segment is gone")
	}
}

// Safety rule 6: a damaged file gives an error.
func TestDamagedFiles(t *testing.T) {
	plain := gen.PlainJPEG()
	big := gen.BigJPEG(1000)
	tests := map[string][]byte{
		"cut in the header":    plain[:100],
		"cut in the picture":   plain[:len(plain)-10],
		"no end marker":        plain[:len(plain)-2],
		"no picture":           {0xFF, 0xD8, 0xFF, 0xD9},
		"no frame header":      append([]byte{0xFF, 0xD8}, append(gen.Segment(0xDA, "\x01\x01\x00\x00\x3f\x00"), 1, 0xFF, 0xD9)...),
		"bad segment length":   {0xFF, 0xD8, 0xFF, 0xE0, 0, 1, 0xFF, 0xD9},
		"unknown marker":       {0xFF, 0xD8, 0xFF, 0x02, 0, 2, 0xFF, 0xD9},
		"bytes between parts":  append([]byte{0xFF, 0xD8, 'x'}, plain[2:]...),
		"cut in a big picture": big[:len(big)-500],
	}
	for name, b := range tests {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := (Handler{}).Clean(context.Background(), source(b), &out, handler.Env{}); !errors.Is(err, handler.ErrDamaged) {
				t.Fatalf("Clean error = %v, want ErrDamaged", err)
			}
		})
	}
}

func TestDamagedEXIFGoesWithoutAnError(t *testing.T) {
	bad := gen.SecretEXIF(binary.BigEndian, 8)
	bad = bad[:len(bad)/2]
	out := clean(t, gen.JPEGWith(gen.PlainJPEG(), gen.Segment(0xE1, "Exif\x00\x00"+string(bad))))
	if bytes.Contains(out, []byte(gen.Canary)) {
		t.Fatal("a secret is still in the clean copy")
	}
}

func TestStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Handler{}).Inspect(ctx, source(gen.PlainJPEG()), handler.Env{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestTrailingData(t *testing.T) {
	// The thumbnail in the EXIF data is a JPEG with its own end marker.
	thumbnail := gen.Segment(0xE1, "Exif\x00\x00"+string(gen.SecretEXIF(binary.BigEndian, 1)))
	plain := slices.Insert(gen.PlainJPEG(), 2, thumbnail...)
	for extra, value := range map[string]string{
		"\x00\x00\x00\x18ftypmp42 CANARY": "MP4 video, 19 bytes",
		"PK\x03\x04 CANARY":               "ZIP file, 11 bytes",
		"x":                               "1 bytes",
	} {
		b := append(slices.Clone(plain), extra...)
		var got []finding.Finding
		for _, f := range inspect(t, b) {
			if f.ID == "jpeg.trailing" {
				got = append(got, f)
			}
		}
		where := fmt.Sprintf("after the end of the picture, offset %d", len(plain))
		if len(got) != 1 || got[0].Value != value || got[0].Where != where {
			t.Errorf("findings = %+v, want %q %q", got, value, where)
		}
		if !bytes.Equal(clean(t, b), clean(t, plain)) {
			t.Errorf("%s: the clean copy is not the same as without the extra data", value)
		}
	}
}
