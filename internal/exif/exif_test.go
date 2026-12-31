package exif

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"

	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

func TestParseBothByteOrders(t *testing.T) {
	for _, o := range []gen.Order{binary.LittleEndian, binary.BigEndian} {
		x, err := Parse(gen.SecretEXIF(o, 8))
		if err != nil {
			t.Fatal(err)
		}
		if x.Orientation() != 8 || x.position() != "19.2183, 72.9781" {
			t.Errorf("%v: orientation %d, position %q", o, x.Orientation(), x.position())
		}
	}
}

func TestCommentEncoding(t *testing.T) {
	for _, o := range []gen.Order{binary.LittleEndian, binary.BigEndian} {
		comment := []byte("UNICODE\x00")
		for _, u := range utf16.Encode([]rune("Hello Asha")) {
			comment = o.AppendUint16(comment, u)
		}
		for _, tc := range []struct {
			name string
			tag  uint16
			data []byte
			want string
		}{
			{"Unicode", 0x9286, comment, "Hello Asha"},
			{"odd byte", 0x9286, append(comment, 0xff), "Hello Asha"},
			{"ASCII", 0x9286, []byte("ASCII\x00\x00\x00Hello Asha\x00"), "Hello Asha"},
			{"Windows", 0x9C9C, []byte("H\x00i\x00\x00\x00"), "Hi"},
		} {
			tag := gen.Tag{ID: tc.tag, Type: 7, Count: uint32(len(tc.data)), Data: tc.data}
			block := gen.TIFF(o, nil, []gen.Tag{tag}, nil, nil)
			got := Findings(block, "jpeg", "")
			if len(got) != 1 || got[0].ID != "jpeg.exif.description" || got[0].Value != tc.want {
				t.Errorf("%v %s: got %+v, want %q", o, tc.name, got, tc.want)
			}
		}
	}
}

func TestSouthAndWestAreNegative(t *testing.T) {
	o := binary.BigEndian
	b := gen.TIFF(o, nil, nil, []gen.Tag{
		gen.ASCII(1, "S"), gen.Rational(o, 2, 10, 1, 30, 1, 0, 1),
		gen.ASCII(3, "W"), gen.Rational(o, 4, 20, 1, 15, 1, 0, 1),
	}, nil)
	x, err := Parse(b)
	if err != nil || x.position() != "-10.5000, -20.2500" {
		t.Fatalf("position = %q, %v", x.position(), err)
	}
}

func TestOrientationBlock(t *testing.T) {
	x, err := Parse(Orientation(6))
	if err != nil || x.Orientation() != 6 || len(x.entries) != 1 {
		t.Fatalf("got %d with %d entries, %v", x.Orientation(), len(x.entries), err)
	}
}

func TestBadBlocks(t *testing.T) {
	o := binary.BigEndian
	good := gen.SecretEXIF(o, 6)
	loop := gen.TIFF(o, []gen.Tag{gen.Long(o, tagExifIFD, 8)}, nil, nil, nil) // points to its own directory
	huge := gen.TIFF(o, []gen.Tag{{ID: 0x010E, Type: 12, Count: 0xFFFFFFFF, Data: []byte{0, 0, 0, 8}}}, nil, nil, nil)
	farAway := []byte("MM\x00*\xff\xff\xff\xff")
	for name, b := range map[string][]byte{"empty": nil, "wrong start": []byte("XX\x00*\x00\x00\x00\x08"), "loop": loop, "huge count": huge, "far away": farAway} {
		if _, err := Parse(b); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	for n := range good { // every possible cut must be safe
		Parse(good[:n])
		Findings(good[:n], "jpeg", "")
	}
}
