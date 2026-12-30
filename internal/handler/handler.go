// Package handler is the contract between the engine and the file formats.
package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
)

// Source is a read-only file. Handlers read only the parts they need.
type Source struct {
	io.ReaderAt
	Size int64
	Name string
}

// Handler reads and cleans one file format. It never opens or writes a file itself.
type Handler interface {
	Name() string
	// Detect looks at the content. It does not trust the file extension.
	Detect(src Source) bool
	// Inspect lists the hidden data. It can return findings together with an error:
	// the error then says why Clean refuses the file.
	Inspect(ctx context.Context, src Source, env Env) ([]finding.Finding, error)
	// Clean writes a clean copy to dst. After an error, the engine deletes what was written.
	Clean(ctx context.Context, src Source, dst io.Writer, env Env) error
}

// Env is what the engine gives to a handler.
type Env struct {
	Limits  Limits
	Changes Changes
	// Nested files, for example an image inside a DOCX, go back through the engine.
	InspectNested func(ctx context.Context, src Source) ([]finding.Finding, error)
	CleanNested   func(ctx context.Context, src Source, dst io.Writer) error
}

// Limits stop files that unpack to a huge size (ZIP bombs).
type Limits struct {
	Unpacked int64 // bytes of all entries of one ZIP file together
	Files    int   // entries in one ZIP file
	Depth    int   // files inside files
	Nested   int64 // bytes of one nested file, because it is held in memory
}

var DefaultLimits = Limits{Unpacked: 1 << 30, Files: 10_000, Depth: 3, Nested: 32 << 20}

// Changes says what to do with tracked changes in a document.
type Changes string

const (
	AskChanges    Changes = ""
	AcceptChanges Changes = "accept"
	RejectChanges Changes = "reject"
)

// The engine and the user tell refusals apart with errors.Is. Error text can name an offset
// or a part of the format, but never a value from the file.
var (
	ErrDamaged     = errors.New("the file is damaged")
	ErrRefused     = errors.New("Empty Pockets cannot clean this file safely")
	ErrUnsupported = errors.New("the file format is not supported")
	ErrChanges     = errors.New("the document has tracked changes, so you must choose: use --accept-changes or --reject-changes")
	ErrLimit       = errors.New("the file goes over a safety limit")
)

// Damaged returns an ErrDamaged with a detail. Do not put values from the file in it.
func Damaged(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrDamaged, fmt.Sprintf(format, args...))
}

// Refused returns an ErrRefused with a detail. Do not put values from the file in it.
func Refused(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}

// ReadAt reads exactly n bytes at off, or returns ErrDamaged.
func ReadAt(src Source, off int64, n int) ([]byte, error) {
	if off < 0 || n < 0 || off+int64(n) > src.Size {
		return nil, Damaged("it ends too early, at offset %d", src.Size)
	}
	b := make([]byte, n)
	if got, err := src.ReadAt(b, off); got < n {
		if err == io.EOF {
			return nil, Damaged("it ends too early, at offset %d", off+int64(got))
		}
		return nil, fmt.Errorf("cannot read at offset %d: %w", off, err)
	}
	return b, nil
}

// Trailing describes the data from off to the end of the file, for a picture that ends at off.
func Trailing(src Source, off int64) (value, where string, err error) {
	head, err := ReadAt(src, off, int(min(8, src.Size-off)))
	if err != nil {
		return "", "", err
	}
	kind := ""
	switch s := string(head); {
	case len(s) == 8 && s[4:] == "ftyp":
		kind = "MP4 video, "
	case strings.HasPrefix(s, "PK\x03\x04"):
		kind = "ZIP file, "
	}
	return fmt.Sprintf("%s%d bytes", kind, src.Size-off), fmt.Sprintf("after the end of the picture, offset %d", off), nil
}
