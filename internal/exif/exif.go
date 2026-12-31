// Package exif reads the EXIF block that JPEG, PNG and other image formats share.
package exif

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf16"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
)

var errBad = errors.New("the EXIF data is damaged")

// Tags with their own meaning in the code below.
const (
	tagOrientation = 0x0112
	tagExifIFD     = 0x8769
	tagGPSIFD      = 0x8825
	tagInteropIFD  = 0xA005
)

// maxEntries limits the work on a file that has a loop or very large tables.
const maxEntries = 2000

type dir int

const (
	dirMain dir = iota
	dirExif
	dirGPS
	dirInterop
	dirThumb // the second main directory describes the thumbnail
)

type entry struct {
	dir   dir
	tag   uint16
	typ   uint16
	count uint32
	data  []byte // points into the file data, nothing is copied
}

// Exif is a parsed block.
type Exif struct {
	order   binary.ByteOrder
	entries []entry
}

var typeSize = map[uint16]uint64{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8, 13: 4}

// Parse reads a TIFF block, without the "Exif\0\0" prefix that JPEG adds. On an error it also
// returns what it read before the damage.
func Parse(b []byte) (*Exif, error) {
	x := &Exif{order: binary.BigEndian}
	if len(b) < 8 {
		return x, errBad
	}
	switch string(b[:4]) {
	case "II*\x00":
		x.order = binary.LittleEndian
	case "MM\x00*":
	default:
		return x, errBad
	}

	type todo struct {
		dir dir
		off uint32
	}
	queue := []todo{{dirMain, x.order.Uint32(b[4:])}}
	seen := map[uint32]bool{} // a directory can point back to itself
	var bad error
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		if d.off == 0 {
			continue
		}
		if seen[d.off] || uint64(d.off)+2 > uint64(len(b)) {
			bad = errBad
			continue
		}
		seen[d.off] = true
		n := uint64(x.order.Uint16(b[d.off:]))
		pos := uint64(d.off) + 2
		for range n {
			if pos+12 > uint64(len(b)) || len(x.entries) >= maxEntries {
				return x, errBad
			}
			e := entry{dir: d.dir, tag: x.order.Uint16(b[pos:]), typ: x.order.Uint16(b[pos+2:]), count: x.order.Uint32(b[pos+4:])}
			// uint64, so that a large count times the type size cannot wrap around.
			size := typeSize[e.typ] * uint64(e.count)
			at := pos + 8
			if size > 4 {
				at = uint64(x.order.Uint32(b[pos+8:]))
			}
			pos += 12
			if at+size > uint64(len(b)) {
				bad = errBad // keep the entry without data, so the report still lists it
			} else {
				e.data = b[at : at+size]
			}
			x.entries = append(x.entries, e)
			if len(e.data) >= 4 {
				switch e.tag {
				case tagExifIFD:
					queue = append(queue, todo{dirExif, x.order.Uint32(e.data)})
				case tagGPSIFD:
					queue = append(queue, todo{dirGPS, x.order.Uint32(e.data)})
				case tagInteropIFD:
					queue = append(queue, todo{dirInterop, x.order.Uint32(e.data)})
				}
			}
		}
		if d.dir == dirMain && pos+4 <= uint64(len(b)) {
			queue = append(queue, todo{dirThumb, x.order.Uint32(b[pos:])})
		}
	}
	return x, bad
}

func (x *Exif) find(d dir, tag uint16) (entry, bool) {
	for _, e := range x.entries {
		if e.dir == d && e.tag == tag {
			return e, true
		}
	}
	return entry{}, false
}

// Orientation returns how a viewer must turn the picture, from 1 (not at all) to 8.
func (x *Exif) Orientation() int {
	if e, ok := x.find(dirMain, tagOrientation); ok && e.typ == 3 && len(e.data) >= 2 {
		if v := int(x.order.Uint16(e.data)); v >= 1 && v <= 8 {
			return v
		}
	}
	return 1
}

// Orientation returns a new block that holds only the orientation.
func Orientation(v int) []byte {
	return []byte{'M', 'M', 0, '*', 0, 0, 0, 8, 0, 1, 1, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(v), 0, 0, 0, 0, 0, 0}
}

type kind struct {
	id    string
	group finding.Group
	risk  finding.Risk
}

var (
	kGPS         = kind{"gps", finding.Location, finding.High}
	kOwner       = kind{"owner", finding.Identity, finding.High}
	kSerial      = kind{"serial", finding.Device, finding.High}
	kThumbnail   = kind{"thumbnail", finding.Hidden, finding.High}
	kCamera      = kind{"camera", finding.Device, finding.Medium}
	kTime        = kind{"time", finding.Time, finding.Medium}
	kDescription = kind{"description", finding.Identity, finding.Medium}
	kMakerNote   = kind{"makernote", finding.Hidden, finding.Medium}
	kUniqueID    = kind{"uniqueid", finding.Identity, finding.Medium}
	kSoftware    = kind{"software", finding.Device, finding.Low}
	kOther       = kind{"other", finding.Device, finding.Low}

	// report order
	kinds = []kind{kGPS, kOwner, kSerial, kThumbnail, kCamera, kTime, kDescription, kMakerNote, kUniqueID, kSoftware, kOther}
)

var tagKind = map[uint16]kind{
	0x010E: kDescription, 0x9286: kDescription, 0x9C9B: kDescription, 0x9C9C: kDescription, 0x9C9E: kDescription, 0x9C9F: kDescription,
	0x010F: kCamera, 0x0110: kCamera, 0xA433: kCamera, 0xA434: kCamera,
	0x0131: kSoftware,
	0x0132: kTime, 0x9003: kTime, 0x9004: kTime, 0x9010: kTime, 0x9011: kTime, 0x9012: kTime, 0x9290: kTime, 0x9291: kTime, 0x9292: kTime,
	0x013B: kOwner, 0x013C: kOwner, 0x8298: kOwner, 0x9C9D: kOwner, 0xA430: kOwner,
	0xA431: kSerial, 0xA435: kSerial, 0xC62F: kSerial,
	0x927C: kMakerNote,
	0xA420: kUniqueID,
}

// Findings lists what the block reveals. The IDs start with format, for example "jpeg.exif.gps".
// Everything goes, except the orientation when it turns the picture.
func Findings(b []byte, format, where string) []finding.Finding {
	x, err := Parse(b)
	values := map[kind][]string{}
	others := 0
	for _, e := range x.entries {
		switch {
		case e.tag == tagOrientation && e.dir == dirMain, e.tag == tagExifIFD, e.tag == tagGPSIFD, e.tag == tagInteropIFD:
			// not data on their own
		case e.dir == dirGPS:
			values[kGPS] = nil // the value comes from x.position below
		case e.dir == dirThumb:
			values[kThumbnail] = []string{"a small copy of the picture"}
		default:
			k, ok := tagKind[e.tag]
			if !ok {
				others++
				continue
			}
			v := x.text(e)
			if v == "" {
				v = fmt.Sprintf("%d bytes", len(e.data))
			}
			values[k] = append(values[k], v)
		}
	}
	if _, ok := values[kGPS]; ok {
		values[kGPS] = []string{x.position()}
	}
	if others > 0 {
		values[kOther] = append(values[kOther], fmt.Sprintf("%d camera settings", others))
	}
	if err != nil {
		values[kOther] = append(values[kOther], "a part that is damaged")
	}

	var out []finding.Finding
	for _, k := range kinds {
		if v, ok := values[k]; ok {
			out = append(out, finding.Finding{ID: format + ".exif." + k.id, Group: k.group, Risk: k.risk,
				Value: finding.Clip(strings.Join(v, ", ")), Where: where, Action: finding.Remove})
		}
	}
	if o := x.Orientation(); o != 1 {
		out = append(out, finding.Finding{ID: format + ".exif.orientation", Group: finding.Device, Risk: finding.Low,
			Value: fmt.Sprint(o), Where: where, Action: finding.Keep})
	}
	return out
}

func utf16Text(data []byte, order binary.ByteOrder) string {
	u := make([]uint16, len(data)/2) // ignore a trailing incomplete code unit
	for i := range u {
		u[i] = order.Uint16(data[2*i:])
	}
	return strings.Trim(string(utf16.Decode(u)), "\x00 ")
}

func (x *Exif) text(e entry) string {
	if e.tag >= 0x9C9B && e.tag <= 0x9C9F { // Windows Explorer always uses little-endian UTF-16
		return utf16Text(e.data, binary.LittleEndian)
	}
	data := e.data
	if e.tag == 0x9286 && len(data) >= 8 { // the first 8 bytes name the text encoding
		if string(data[:8]) == "UNICODE\x00" {
			return utf16Text(data[8:], x.order)
		}
		data = data[8:]
	} else if e.typ != 2 {
		return ""
	}
	return strings.Trim(string(data), "\x00 ")
}

// position returns "latitude, longitude" in degrees, or a general text when there is no full position.
func (x *Exif) position() string {
	lat, ok1 := x.degrees(2, 1, "S")
	lon, ok2 := x.degrees(4, 3, "W")
	if !ok1 || !ok2 {
		return "GPS data without a full position"
	}
	return fmt.Sprintf("%.4f, %.4f", lat, lon)
}

// degrees turns degrees, minutes and seconds into one number.
func (x *Exif) degrees(tag, refTag uint16, negative string) (float64, bool) {
	e, ok := x.find(dirGPS, tag)
	if !ok || e.typ != 5 || len(e.data) < 24 {
		return 0, false
	}
	v := 0.0
	for i, unit := range []float64{1, 60, 3600} {
		num, den := x.order.Uint32(e.data[8*i:]), x.order.Uint32(e.data[8*i+4:])
		if den == 0 {
			if num != 0 || i == 0 {
				return 0, false
			}
			continue
		}
		v += float64(num) / float64(den) / unit
	}
	if ref, ok := x.find(dirGPS, refTag); ok && strings.HasPrefix(string(ref.data), negative) {
		v = -v
	}
	return v, !math.IsNaN(v)
}
