package gen

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
)

func gifPalette() []color.Color {
	return []color.Color{
		color.RGBA{0xFF, 0x00, 0x00, 0xFF},
		color.RGBA{0x00, 0xFF, 0x00, 0xFF},
		color.RGBA{0x00, 0x00, 0xFF, 0xFF},
		color.RGBA{0xFF, 0xFF, 0xFF, 0xFF},
	}
}

func gifFrame(idx int) *image.Paletted {
	p := image.NewPaletted(image.Rect(0, 0, 2, 2), gifPalette())
	for i := range p.Pix {
		p.Pix[i] = uint8((i + idx) % len(p.Palette))
	}
	return p
}

// PlainGIF is an animated GIF with two frames and no hidden data.
func PlainGIF() []byte {
	g := &gif.GIF{
		Image:     []*image.Paletted{gifFrame(0), gifFrame(1)},
		Delay:     []int{5, 5},
		LoopCount: 0,
		Disposal:  []byte{gif.DisposalNone, gif.DisposalNone},
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func gifSubBlocks(data []byte) []byte {
	var out []byte
	for len(data) > 0 {
		n := len(data)
		if n > 255 {
			n = 255
		}
		out = append(out, byte(n))
		out = append(out, data[:n]...)
		data = data[n:]
	}
	out = append(out, 0)
	return out
}

func gifComment(text string) []byte {
	b := []byte{0x21, 0xFE}
	b = append(b, gifSubBlocks([]byte(text))...)
	return b
}

func gifApp(name string, payload []byte) []byte {
	if len(name) != 11 {
		panic("app name must be 11 bytes")
	}
	b := []byte{0x21, 0xFF, 0x0B}
	b = append(b, name...)
	b = append(b, gifSubBlocks(payload)...)
	return b
}

func gifXMP(packet string) []byte {
	b := []byte{0x21, 0xFF, 0x0B}
	b = append(b, "XMP DataXMP"...)
	b = append(b, packet...)
	// 258-byte magic trailer (0x01, 0xFF down to 0x00, plus terminating 0x00), no sub-blocks.
	b = append(b, 0x01)
	for i := 0xFF; i >= 0x00; i-- {
		b = append(b, byte(i))
	}
	b = append(b, 0x00)
	return b
}

// GIFWith inserts extra blocks after the global color table (or after LSD if none) of a GIF.
func GIFWith(plain []byte, blocks ...[]byte) []byte {
	if len(plain) < 13 {
		panic("gif too small")
	}
	packed := plain[10]
	pos := 13
	if packed&0x80 != 0 {
		gct := 3 * (1 << ((packed & 0x07) + 1))
		pos += gct
	}
	out := append([]byte{}, plain[:pos]...)
	for _, bl := range blocks {
		out = append(out, bl...)
	}
	out = append(out, plain[pos:]...)
	return out
}

// SecretGIF has hidden data in comment and XMP application blocks.
// It keeps an animated GIF structure (NETSCAPE2.0 loop + two frames).
func SecretGIF() []byte {
	return GIFWith(PlainGIF(),
		gifComment("made by Asha Rao CANARY"),
		gifXMP(SecretXMP),
		gifApp("MYAPP1.0XYZ", []byte("hidden CANARY")),
	)
}
