package gif

import (
	"bytes"
	"context"
	"errors"
	"image/gif"
	"slices"
	"strings"
	"testing"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

func source(b []byte) handler.Source {
	return handler.Source{ReaderAt: bytes.NewReader(b), Size: int64(len(b)), Name: "image.gif"}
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

func imageBlocks(t *testing.T, b []byte) [][]byte {
	t.Helper()
	var blocks [][]byte
	pos := 0
	if len(b) < 13 {
		t.Fatalf("gif too small")
	}
	packed := b[10]
	pos = 13
	if packed&0x80 != 0 {
		gct := 3 * (1 << ((packed & 0x07) + 1))
		pos += gct
	}
	for pos < len(b) {
		switch b[pos] {
		case 0x3B:
			return blocks
		case 0x2C:
			start := pos
			pos += 10
			if pos > len(b) {
				t.Fatalf("truncated image descriptor")
			}
			p := b[start+9]
			if p&0x80 != 0 {
				lct := 3 * (1 << ((p & 0x07) + 1))
				pos += lct
			}
			pos++ // LZW min code size
			for {
				if pos >= len(b) {
					t.Fatalf("truncated image data")
				}
				n := int(b[pos])
				pos++
				pos += n
				if n == 0 {
					break
				}
			}
			blocks = append(blocks, append([]byte{}, b[start:pos]...))
		case 0x21:
			pos += 2
			for {
				if pos >= len(b) {
					t.Fatalf("truncated extension")
				}
				n := int(b[pos])
				pos++
				pos += n
				if n == 0 {
					break
				}
			}
		default:
			t.Fatalf("unknown block 0x%02X at %d", b[pos], pos)
		}
	}
	return blocks
}

func hasSubseq(b, sub []byte) bool { return bytes.Contains(b, sub) }

func TestShow(t *testing.T) {
	ids := map[string]string{}
	for _, f := range inspect(t, gen.SecretGIF()) {
		ids[f.ID] += f.Value + "\n"
	}
	if got := ids["gif.comment"]; !strings.Contains(got, "Asha Rao") {
		t.Fatalf("gif.comment = %q", got)
	}
	foundXMP := false
	for id := range ids {
		if strings.HasPrefix(id, "gif.xmp.") {
			foundXMP = true
		}
	}
	if !foundXMP {
		t.Fatalf("no gif.xmp.* finding, got %v", ids)
	}
}

func TestCleanRemovesSecretsKeepsImageBlocksAndAnimation(t *testing.T) {
	in := gen.SecretGIF()
	out, err := clean(in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte(gen.Canary)) {
		t.Fatal("a secret is still in the clean copy")
	}
	if fs := inspect(t, out); finding.Leaks(fs) {
		t.Fatalf("still reported: %v", fs)
	}
	// Image blocks must be identical before and after.
	before := imageBlocks(t, in)
	after := imageBlocks(t, out)
	if len(before) == 0 || len(before) != len(after) {
		t.Fatalf("image block count before=%d after=%d", len(before), len(after))
	}
	for i := range before {
		if !bytes.Equal(before[i], after[i]) {
			t.Fatalf("image block %d changed", i)
		}
	}
	// Animated GIF still repeats after the clean step.
	if !hasSubseq(out, []byte("NETSCAPE2.0")) {
		t.Fatal("NETSCAPE2.0 loop block is gone")
	}
	g, err := gif.DecodeAll(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode clean gif: %v", err)
	}
	if len(g.Image) < 2 {
		t.Fatalf("frames = %d, want >=2", len(g.Image))
	}
	if g.LoopCount != 0 {
		// Go uses 0 for infinite loop.
		t.Fatalf("loop count = %d, want 0", g.LoopCount)
	}
}

func TestPlainFileDoesNotChange(t *testing.T) {
	plain := gen.PlainGIF()
	if fs := inspect(t, plain); len(fs) != 0 {
		t.Fatalf("findings in a plain file: %v", fs)
	}
	out, err := clean(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, plain) {
		t.Fatal("a plain file changed")
	}
}

func TestBadFiles(t *testing.T) {
	plain := gen.PlainGIF()
	trunc := slices.Clone(plain[:len(plain)-2])
	badHeader := slices.Clone(plain)
	copy(badHeader[:6], []byte("GIF00a"))
	tests := map[string]struct {
		b    []byte
		want error
	}{
		"cut":        {trunc, handler.ErrDamaged},
		"bad header": {badHeader, handler.ErrDamaged},
		"no trailer": {plain[:len(plain)-1], handler.ErrDamaged},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := clean(tt.b)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestLoopExtensionDropsExtraSubBlocks(t *testing.T) {
	extra := append([]byte{0x21, 0xFF, 0x0B}, "NETSCAPE2.0"...)
	extra = append(extra, 0x03, 0x01, 0x00, 0x00) // normal loop sub-block
	extra = append(extra, 0x06)
	extra = append(extra, "SECRET"...)
	extra = append(extra, 0x00)

	in := gen.GIFWith(gen.PlainGIF(), extra)
	fs := inspect(t, in)
	found := false
	for _, f := range fs {
		if f.ID == "gif.application" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected gif.application finding for extra loop sub-block, got %v", fs)
	}
	out, err := clean(in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("SECRET")) {
		t.Fatal("extra NETSCAPE2.0 sub-block text remained in clean output")
	}
	if !bytes.Contains(out, []byte("NETSCAPE2.0")) {
		t.Fatal("NETSCAPE2.0 loop block was dropped")
	}
}

func TestPlainTextAndExtraGCEDropped(t *testing.T) {
	plainExt := append([]byte{0x21, 0x01, 0x0C}, make([]byte, 12)...)
	plainExt = append(plainExt, 0x06)
	plainExt = append(plainExt, "HIDDEN"...)
	plainExt = append(plainExt, 0x00)

	gceExtra := []byte{0x21, 0xF9, 0x04, 0x04, 0x05, 0x00, 0x00, 0x05, 'X', 'T', 'R', 'A', '!', 0x00}

	in := gen.GIFWith(gen.PlainGIF(), plainExt, gceExtra)
	fs := inspect(t, in)
	if len(fs) < 2 {
		t.Fatalf("expected findings for plain text and extra GCE data, got %v", fs)
	}
	out, err := clean(in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("HIDDEN")) {
		t.Fatal("plain text extension remained in clean output")
	}
	if bytes.Contains(out, []byte("XTRA!")) {
		t.Fatal("extra GCE sub-block remained in clean output")
	}
	if fs2 := inspect(t, out); finding.Leaks(fs2) {
		t.Fatalf("clean copy still reports findings: %v", fs2)
	}
}
