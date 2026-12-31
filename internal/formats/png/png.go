// Package png shows and removes the hidden data in PNG images.
//
// A PNG file is a list of chunks: length, name, data, checksum. The clean step copies the
// chunks that a viewer needs for the picture and drops all others. The picture data is copied
// byte for byte and never decoded.
package png

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/exif"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/xmp"
)

type Handler struct{}

const signature = "\x89PNG\r\n\x1a\n"

func (Handler) Name() string { return "PNG" }

func (Handler) Detect(src handler.Source) bool {
	b, err := handler.ReadAt(src, 0, len(signature))
	return err == nil && string(b) == signature
}

func (Handler) Inspect(ctx context.Context, src handler.Source, _ handler.Env) ([]finding.Finding, error) {
	w := walker{src: src}
	err := w.run(ctx)
	return w.findings, err
}

func (Handler) Clean(ctx context.Context, src handler.Source, dst io.Writer, _ handler.Env) error {
	w := walker{src: src, dst: dst}
	return w.run(ctx)
}

// picture has the chunks that hold image data. They can be very large.
var picture = map[string]bool{"IDAT": true, "fdAT": true}

// needed has the other chunks that a viewer needs, with the largest size that the PNG
// standard allows. A longer chunk could hide something.
var needed = map[string]uint32{
	"IHDR": 13, "PLTE": 768, "IEND": 0,
	"tRNS": 256, "gAMA": 4, "cHRM": 32, "sRGB": 1, "sBIT": 4, "bKGD": 6, "pHYs": 9, "hIST": 512,
	"cICP": 4, "mDCV": 24, "cLLI": 8, // colours for HDR
	"acTL": 8, "fcTL": 26, // animation
}

const (
	maxFindings = 1000    // stops a file with millions of small chunks from filling the memory
	maxMeta     = 4 << 20 // the largest metadata chunk that is read, in bytes
	maxText     = 64 << 10
	bufSize     = 256 << 10
)

type walker struct {
	src      handler.Source
	dst      io.Writer // nil for Inspect, which then does not read the picture data
	buf      []byte
	findings []finding.Finding
}

func (w *walker) run(ctx context.Context) error {
	if !(Handler{}).Detect(w.src) {
		return handler.Damaged("the start of the file is wrong")
	}
	if err := w.write([]byte(signature)); err != nil {
		return err
	}
	pos := int64(len(signature))
	data := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		head, err := handler.ReadAt(w.src, pos, 8)
		if err != nil {
			return err
		}
		size, name := binary.BigEndian.Uint32(head), string(head[4:])
		end := pos + 12 + int64(size)
		if size > 1<<31-1 || end > w.src.Size {
			return handler.Damaged("bad chunk length at offset %d", pos)
		}
		if first := pos == int64(len(signature)); first != (name == "IHDR") {
			return handler.Damaged("the header chunk is not the first chunk")
		}
		max, need := needed[name]
		switch {
		case picture[name]:
			data = data || name == "IDAT"
			err = w.copyChunk(ctx, pos, size)
		case need:
			if size > max {
				return handler.Damaged("chunk too long at offset %d", pos)
			}
			err = w.copyChunk(ctx, pos, size)
		case name == "iCCP":
			w.add("png.icc", finding.Device, finding.Low, "", "iCCP chunk", pos, finding.Keep)
			err = w.copyChunk(ctx, pos, size)
		case head[4] >= 'A' && head[4] <= 'Z':
			// A capital letter means that nobody can show the picture correctly without this chunk.
			return handler.Refused("it has an unknown chunk that the picture needs, at offset %d", pos)
		default:
			err = w.metadata(name, pos, size)
		}
		if err != nil {
			return err
		}
		pos = end
		if name == "IEND" {
			break
		}
	}
	if !data {
		return handler.Damaged("there is no picture data")
	}
	if pos < w.src.Size {
		value, where, err := handler.Trailing(w.src, pos)
		if err != nil {
			return err
		}
		w.addAll([]finding.Finding{{ID: "png.trailing", Group: finding.Hidden, Risk: finding.High,
			Value: value, Where: where, Action: finding.Remove}})
	}
	return nil
}

// copyChunk copies a chunk without a change and compares its checksum.
func (w *walker) copyChunk(ctx context.Context, pos int64, size uint32) error {
	if w.dst == nil {
		return nil
	}
	if w.buf == nil {
		w.buf = make([]byte, bufSize)
	}
	head, err := handler.ReadAt(w.src, pos, 4)
	if err != nil {
		return err
	}
	if err := w.write(head); err != nil {
		return err
	}
	sum := crc32.NewIEEE()
	r := io.NewSectionReader(w.src, pos+4, int64(size)+4) // name and data
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := r.Read(w.buf)
		sum.Write(w.buf[:n])
		if err := w.write(w.buf[:n]); err != nil {
			return err
		}
		if err == io.EOF {
			break
		} else if err != nil {
			return fmt.Errorf("cannot read the chunk at offset %d: %w", pos, err)
		}
	}
	stored, err := handler.ReadAt(w.src, pos+8+int64(size), 4)
	if err != nil {
		return err
	}
	if binary.BigEndian.Uint32(stored) != sum.Sum32() {
		return handler.Damaged("wrong checksum in the chunk at offset %d", pos)
	}
	return w.write(stored)
}

// metadata reports a chunk that the picture does not need. Nothing of it is written, except
// the orientation.
func (w *walker) metadata(name string, pos int64, size uint32) error {
	if size > maxMeta {
		if name == "eXIf" { // it can hold the orientation, and dropping that turns the picture
			return handler.Refused("its EXIF data is too large, at offset %d", pos)
		}
		w.add("png.unknown", finding.Hidden, finding.Medium, fmt.Sprintf("%d bytes", size), "large chunk", pos, finding.Remove)
		return nil
	}
	body, err := handler.ReadAt(w.src, pos+8, int(size))
	if err != nil {
		return err
	}
	where := fmt.Sprintf("%s chunk, offset %d", name, pos)
	switch name {
	case "eXIf":
		w.addAll(exif.Findings(body, "png", where))
		x, _ := exif.Parse(body) // damaged EXIF goes too, and Findings reports it
		if o := x.Orientation(); o != 1 {
			return w.writeChunk("eXIf", exif.Orientation(o))
		}
	case "tIME":
		value := ""
		if len(body) == 7 {
			value = fmt.Sprintf("%04d-%02d-%02d %02d:%02d:%02d", binary.BigEndian.Uint16(body), body[2], body[3], body[4], body[5], body[6])
		}
		w.add("png.time", finding.Time, finding.Medium, value, "tIME chunk", pos, finding.Remove)
	case "tEXt", "zTXt", "iTXt":
		key, text := readText(name, body)
		if key == "XML:com.adobe.xmp" {
			w.addAll(xmp.Findings([]byte(text), "png", where))
			return nil
		}
		w.add("png.text", finding.Identity, finding.Medium, key+": "+text, name+" chunk", pos, finding.Remove)
	default:
		w.add("png.unknown", finding.Hidden, finding.Medium, fmt.Sprintf("%d bytes", size), "unknown chunk", pos, finding.Remove)
	}
	return nil
}

// readText returns the keyword and the text of a text chunk.
func readText(name string, b []byte) (key, text string) {
	k, rest, _ := bytes.Cut(b, []byte{0})
	if name == "iTXt" {
		key = string(k)
	} else {
		key = latin1Text(k)
	}
	packed := false
	switch {
	case name == "zTXt" && len(rest) >= 1:
		packed, rest = true, rest[1:]
	case name == "iTXt" && len(rest) >= 2:
		packed, rest = rest[0] == 1, rest[2:]
		_, rest, _ = bytes.Cut(rest, []byte{0}) // language
		_, rest, _ = bytes.Cut(rest, []byte{0}) // translated keyword
	}
	if packed {
		z, err := zlib.NewReader(bytes.NewReader(rest))
		if err != nil {
			return key, "text that is damaged"
		}
		rest, _ = io.ReadAll(io.LimitReader(z, maxText)) // the limit stops a text that unpacks to a huge size
	}
	if name == "iTXt" {
		return key, string(rest)
	}
	return key, latin1Text(rest)
}

// Some writers use UTF-8 in tEXt and zTXt even though PNG specifies Latin-1.
func latin1Text(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var s strings.Builder
	s.Grow(len(b))
	for _, c := range b {
		s.WriteRune(rune(c))
	}
	return s.String()
}

func (w *walker) writeChunk(name string, body []byte) error {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	b = append(append(b, name...), body...)
	return w.write(binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:])))
}

func (w *walker) write(b []byte) error {
	if w.dst == nil {
		return nil
	}
	_, err := w.dst.Write(b)
	return err
}

func (w *walker) add(id string, g finding.Group, r finding.Risk, value, what string, pos int64, a finding.Action) {
	w.addAll([]finding.Finding{{ID: id, Group: g, Risk: r, Value: finding.Clip(value), Where: fmt.Sprintf("%s, offset %d", what, pos), Action: a}})
}

func (w *walker) addAll(fs []finding.Finding) {
	if len(w.findings) < maxFindings {
		w.findings = append(w.findings, fs...)
	}
}
