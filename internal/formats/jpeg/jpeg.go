// Package jpeg shows and removes the hidden data in JPEG photos.
//
// A JPEG file is a list of segments. Each one starts with FF and a marker byte. The clean step
// copies the segments that a viewer needs for the picture and drops all others. The picture
// data is copied byte for byte and never decoded.
package jpeg

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/exif"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/xmp"
)

type Handler struct{}

func (Handler) Name() string { return "JPEG" }

func (Handler) Detect(src handler.Source) bool {
	b, err := handler.ReadAt(src, 0, 3)
	return err == nil && b[0] == 0xFF && b[1] == mSOI && b[2] == 0xFF
}

func (Handler) Inspect(ctx context.Context, src handler.Source, _ handler.Env) ([]finding.Finding, error) {
	return walk(ctx, src, io.Discard)
}

func (Handler) Clean(ctx context.Context, src handler.Source, dst io.Writer, _ handler.Env) error {
	_, err := walk(ctx, src, dst)
	return err
}

// Marker bytes.
const (
	mSOI   = 0xD8 // start of image
	mEOI   = 0xD9 // end of image
	mSOS   = 0xDA // start of picture data
	mDRI   = 0xDD
	mAPP0  = 0xE0
	mAPP1  = 0xE1
	mAPP2  = 0xE2
	mAPP13 = 0xED
	mAPP14 = 0xEE
	mAPP15 = 0xEF
	mCOM   = 0xFE
)

// needed reports whether a decoder needs the segment: frame headers, tables and scan headers.
func needed(m byte) bool {
	switch m {
	case 0xC8: // reserved
		return false
	case 0xDB, 0xDC, mDRI, 0xDE, 0xDF, mSOS: // tables, line count, restart interval, hierarchy, scan
		return true
	}
	return m >= 0xC0 && m <= 0xCF
}

// maxFindings stops a file with millions of small segments from filling the memory.
const maxFindings = 1000

const bufSize = 256 << 10

type walker struct {
	r        *bufio.Reader
	dst      io.Writer
	pos      int64 // offset in the source
	findings []finding.Finding
	oriented bool // the orientation is written
	icc      bool // the colour profile is reported
}

// walk reads the file once. It writes the safe parts to dst and reports everything else, so
// the report and the clean step can never disagree.
func walk(ctx context.Context, src handler.Source, dst io.Writer) ([]finding.Finding, error) {
	w := &walker{r: bufio.NewReaderSize(io.NewSectionReader(src, 0, src.Size), bufSize), dst: dst}
	err := w.run(ctx, src)
	return w.findings, err
}

func (w *walker) run(ctx context.Context, src handler.Source) error {
	start, err := w.read(2)
	if err != nil {
		return err
	}
	if start[0] != 0xFF || start[1] != mSOI {
		return handler.Damaged("the start marker is missing")
	}
	if _, err := w.dst.Write(start); err != nil {
		return err
	}
	frame, scan := false, false
	for {
		at := w.pos
		m, err := w.marker()
		if err != nil {
			return err
		}
		if m == mEOI {
			if !scan {
				return handler.Damaged("there is no picture data")
			}
			if _, err := w.dst.Write([]byte{0xFF, mEOI}); err != nil {
				return err
			}
			if w.pos < src.Size {
				value, where, err := handler.Trailing(src, w.pos)
				if err != nil {
					return err
				}
				w.add("jpeg.trailing", finding.Hidden, finding.High, value, where, finding.Remove)
			}
			return nil
		}
		if !needed(m) && m != mCOM && (m < mAPP0 || m > mAPP15) {
			return handler.Damaged("unknown marker %02X at offset %d", m, at)
		}
		head, err := w.read(2)
		if err != nil {
			return err
		}
		n := int(binary.BigEndian.Uint16(head))
		if n < 2 {
			return handler.Damaged("bad segment length at offset %d", at)
		}
		body, err := w.read(n - 2)
		if err != nil {
			return err
		}
		if !needed(m) {
			if err := w.metadata(m, body, at); err != nil {
				return err
			}
			continue
		}
		if m == mDRI && len(body) != 2 {
			return handler.Damaged("bad segment length at offset %d", at)
		}
		if err := w.write(m, body); err != nil {
			return err
		}
		if m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xCC {
			frame = true
		}
		if m == mSOS {
			if !frame {
				return handler.Damaged("picture data comes before its header, at offset %d", at)
			}
			scan = true
			// Metadata can sit between two scans, so only the data of this scan is copied here.
			if err := w.scanData(ctx); err != nil {
				return err
			}
		}
	}
}

// metadata handles the segments that a decoder does not need.
func (w *walker) metadata(m byte, body []byte, at int64) error {
	name := fmt.Sprintf("APP%d", m-mAPP0)
	where := fmt.Sprintf("%s segment, offset %d", name, at)
	switch {
	case m == mCOM:
		w.add("jpeg.comment", finding.Identity, finding.Medium, string(body), fmt.Sprintf("COM segment, offset %d", at), finding.Remove)
	case m == mAPP0 && bytes.HasPrefix(body, []byte("JFIF\x00")) && len(body) >= 14:
		if len(body) > 14 {
			w.add("jpeg.thumbnail", finding.Hidden, finding.High, "", where, finding.Remove)
		}
		clean := bytes.Clone(body[:14]) // version and pixel density
		clean[12], clean[13] = 0, 0     // thumbnail size
		return w.write(m, clean)
	case m == mAPP0 && bytes.HasPrefix(body, []byte("JFXX\x00")):
		w.add("jpeg.thumbnail", finding.Hidden, finding.High, "", where, finding.Remove)
	case m == mAPP1 && bytes.HasPrefix(body, []byte("Exif\x00")) && len(body) >= 6:
		return w.exif(body[6:], where)
	case m == mAPP1 && bytes.HasPrefix(body, []byte("http://ns.adobe.com/xap/1.0/\x00")):
		w.addAll(xmp.Findings(body[29:], "jpeg", where))
	case m == mAPP1 && bytes.HasPrefix(body, []byte("http://ns.adobe.com/xmp/extension/\x00")):
		w.addAll(xmp.Findings(nil, "jpeg", where)) // a part of a larger block
	case m == mAPP2 && bytes.HasPrefix(body, []byte("ICC_PROFILE\x00")):
		if !w.icc { // a large profile uses many segments
			w.add("jpeg.icc", finding.Device, finding.Low, "", where, finding.Keep)
		}
		w.icc = true
		return w.write(m, body)
	case m == mAPP13 && bytes.HasPrefix(body, []byte("Photoshop 3.0\x00")):
		w.add("jpeg.photoshop", finding.Identity, finding.Medium, iptc(body), where, finding.Remove)
	case m == mAPP14 && bytes.HasPrefix(body, []byte("Adobe")) && len(body) >= 12:
		// Without the colour transform in this segment, a viewer can show wrong colours.
		if len(body) > 12 {
			w.add("jpeg.unknown", finding.Hidden, finding.Medium, "", where, finding.Remove)
		}
		return w.write(m, body[:12])
	default:
		w.add("jpeg.unknown", finding.Hidden, finding.Medium, fmt.Sprintf("%s data, %d bytes", name, len(body)), where, finding.Remove)
	}
	return nil
}

func (w *walker) exif(b []byte, where string) error {
	x, _ := exif.Parse(b) // damaged EXIF goes too, and Findings reports it
	o := x.Orientation()
	w.addAll(exif.Findings(b, "jpeg", where))
	if o == 1 || w.oriented {
		return nil
	}
	w.oriented = true
	return w.write(mAPP1, append([]byte("Exif\x00\x00"), exif.Orientation(o)...))
}

// scanData copies picture data up to the next marker.
func (w *walker) scanData(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := w.r.Peek(2); err != nil {
			return w.readErr(err)
		}
		b, _ := w.r.Peek(w.r.Buffered())
		n, found := scanEnd(b)
		if _, err := w.dst.Write(b[:n]); err != nil {
			return err
		}
		w.r.Discard(n)
		w.pos += int64(n)
		if found {
			return nil
		}
	}
}

// scanEnd returns how many bytes of b are picture data, and whether a marker follows them.
// In picture data, FF 00 is the byte FF and FF D0 to FF D7 are restart points.
func scanEnd(b []byte) (int, bool) {
	n := 0
	for {
		i := bytes.IndexByte(b[n:], 0xFF)
		if i < 0 {
			return len(b), false
		}
		n += i
		if n+1 == len(b) {
			return n, false // the next read shows what follows
		}
		if c := b[n+1]; c != 0 && (c < 0xD0 || c > 0xD7) {
			return n, true
		}
		n += 2
	}
}

// marker reads FF and the marker byte. Extra FF bytes before a marker are allowed padding.
func (w *walker) marker() (byte, error) {
	b, err := w.read(1)
	if err != nil {
		return 0, err
	}
	if b[0] != 0xFF {
		return 0, handler.Damaged("a marker is missing at offset %d", w.pos-1)
	}
	for b[0] == 0xFF {
		if b, err = w.read(1); err != nil {
			return 0, err
		}
	}
	return b[0], nil
}

func (w *walker) read(n int) ([]byte, error) {
	b := make([]byte, n)
	got, err := io.ReadFull(w.r, b)
	w.pos += int64(got)
	if err != nil {
		return nil, w.readErr(err)
	}
	return b, nil
}

func (w *walker) readErr(err error) error {
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return handler.Damaged("it ends too early, at offset %d", w.pos)
	}
	return fmt.Errorf("cannot read at offset %d: %w", w.pos, err)
}

func (w *walker) write(m byte, body []byte) error {
	head := []byte{0xFF, m, 0, 0}
	binary.BigEndian.PutUint16(head[2:], uint16(len(body)+2))
	if _, err := w.dst.Write(head); err != nil {
		return err
	}
	_, err := w.dst.Write(body)
	return err
}

func (w *walker) add(id string, g finding.Group, r finding.Risk, value, where string, a finding.Action) {
	w.addAll([]finding.Finding{{ID: id, Group: g, Risk: r, Value: finding.Clip(value), Where: where, Action: a}})
}

func (w *walker) addAll(fs []finding.Finding) {
	if len(w.findings) < maxFindings {
		w.findings = append(w.findings, fs...)
	}
}

// iptc returns the news photo fields, such as the photographer and the caption, for the report.
func iptc(b []byte) string {
	var out string
	for i := 0; i+5 <= len(b); i++ {
		if b[i] != 0x1C || b[i+1] != 2 {
			continue
		}
		n := int(binary.BigEndian.Uint16(b[i+3:]))
		if i+5+n > len(b) {
			continue
		}
		switch b[i+2] {
		case 5, 25, 55, 80, 90, 101, 110, 116, 120: // title, keywords, date, author, city, country, credit, rights, caption
			if out != "" {
				out += ", "
			}
			out += string(b[i+5 : i+5+n])
		}
		i += 4 + n
	}
	return out
}
