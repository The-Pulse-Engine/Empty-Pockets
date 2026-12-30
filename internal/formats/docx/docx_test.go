package docx_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/engine"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/formats"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

// These tests use the real engine, because a document sends its images back to it.

func source(b []byte) handler.Source {
	return handler.Source{ReaderAt: bytes.NewReader(b), Size: int64(len(b)), Name: "letter.docx"}
}

func clean(t *testing.T, b []byte, changes handler.Changes) ([]byte, error) {
	t.Helper()
	return cleanWith(t, b, &engine.Engine{Handlers: formats.All, Limits: handler.DefaultLimits, Changes: changes})
}

func cleanWith(t *testing.T, b []byte, e *engine.Engine) ([]byte, error) {
	t.Helper()
	var out bytes.Buffer
	err := e.CleanStream(context.Background(), source(b), t.TempDir(), &out)
	return out.Bytes(), err
}

func inspect(b []byte) ([]finding.Finding, error) {
	for _, h := range formats.All {
		if h.Detect(source(b)) {
			env := handler.Env{Limits: handler.DefaultLimits}
			env.InspectNested = func(_ context.Context, src handler.Source) ([]finding.Finding, error) {
				b, err := handler.ReadAt(src, 0, int(src.Size))
				if err != nil {
					return nil, err
				}
				return inspect(b)
			}
			return h.Inspect(context.Background(), source(b), env)
		}
	}
	return nil, handler.ErrUnsupported
}

func unzip(t *testing.T, b []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(data)
		if f.Modified.Year() > 1980 || f.Comment != "" || len(f.Extra) > 0 {
			t.Errorf("%s: the ZIP entry stores extra data", f.Name)
		}
	}
	return files
}

var (
	paragraphEnd = regexp.MustCompile(`</w:p>`)
	tags         = regexp.MustCompile(`<[^>]*>`)
)

// text returns the visible text with one line for each paragraph.
func text(document string) string {
	return strings.TrimSpace(tags.ReplaceAllString(paragraphEnd.ReplaceAllString(document[strings.Index(document, "<w:body"):], "\n"), ""))
}

// Safety rule 1: only known parts stay.
func TestCleanRemovesEverySecret(t *testing.T) {
	out, err := clean(t, gen.SecretDOCX(), handler.AskChanges)
	if err != nil {
		t.Fatal(err)
	}
	files := unzip(t, out)
	for name, data := range files {
		if strings.Contains(name+data, gen.Canary) {
			t.Errorf("a secret is still in %s", name)
		}
		if strings.Contains(data, "00CA0001") || strings.Contains(data, "1A2B3C4D") || strings.Contains(data, "5E6F7A8B") || strings.Contains(data, "Q0FOQVJZ") {
			t.Errorf("an edit session number is still in %s", name)
		}
	}
	if got := text(files["word/document.xml"]); got != "Hello\nvisible \na link\nform text" {
		t.Errorf("text = %q", got)
	}
	for name, want := range map[string]string{
		"word/header1.xml": "a visible header", "word/footnotes.xml": "a visible note", "word/settings.xml": `<w:footnote w:id="-1"/>`,
		"word/media/image1.jpeg": "Exif\x00\x00MM", "word/_rels/document.xml.rels": "https://example.com/",
	} {
		if !strings.Contains(files[name], want) {
			t.Errorf("%s has no %q", name, want)
		}
	}
	for _, gone := range []string{"docProps/core.xml", "docProps/app.xml", "word/comments.xml", "word/header2.xml", "customXml/item1.xml"} {
		if _, ok := files[gone]; ok || strings.Contains(files["[Content_Types].xml"], gone) {
			t.Errorf("%s is still there", gone)
		}
	}
}

func TestShow(t *testing.T) {
	fs, err := inspect(gen.SecretDOCX())
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, f := range fs {
		values[f.ID] += f.Value + " | " + f.Where
	}
	for id, want := range map[string]string{
		"docx.author": "Asha Rao CANARY, Ravi", "docx.company": "Example Ltd", "docx.people": "Asha Rao", "docx.comment": "Is this salary correct?",
		"docx.thumbnail": "", "docx.unusedimage": "unused", "docx.unusednote": "an old note", "docx.permission": "asha", "docx.properties": "Client: CANARY",
		"docx.time": "created 2026-01-14", "docx.edittime": "95 minutes", "docx.template": "", "docx.imagename": "Asha at home", "docx.customxml": "",
		"docx.unusedlink": "https://example.com/CANARY", "docx.unknown": "word/no-link.xml", "docx.app": "Word", "docx.rsid": "", "docx.commentmark": "",
		"docx.setting": "docVars", "docx.fielddata": "", "docx.alttext": "a colour pattern", "jpeg.exif.gps": "word/media/image1.jpeg, APP1",
	} {
		if got, ok := values[id]; !ok || !strings.Contains(got, want) {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
}

func TestPlainFile(t *testing.T) {
	fs, err := inspect(gen.PlainDOCX())
	if err != nil || len(fs) != 0 {
		t.Fatalf("findings in a plain file: %v, %v", fs, err)
	}
}

func TestTrackedChanges(t *testing.T) {
	b := gen.ChangedDOCX()
	if _, err := clean(t, b, handler.AskChanges); !errors.Is(err, handler.ErrChanges) {
		t.Fatalf("error = %v, want ErrChanges", err)
	}
	tests := map[handler.Changes]struct {
		text      string
		has, gone []string
	}{
		handler.AcceptChanges: {"one\ntwo NEW\njoined\nadded line\nrow\nadded row\n end moved",
			[]string{`<w:jc w:val="center"/>`, `<w:rPr><w:b/></w:rPr><w:t>one`}, []string{`"left"`, `<w:i/>`}},
		handler.RejectChanges: {"one\ntwo OLD\njoi\nned\nrow\ndeleted row\nmoved end",
			[]string{`<w:pPr><w:jc w:val="left"/><w:rPr><w:b/></w:rPr></w:pPr>`, `<w:rPr><w:i/></w:rPr><w:t>one`}, []string{`"center"`, "delText"}},
	}
	for choice, tt := range tests {
		t.Run(string(choice), func(t *testing.T) {
			out, err := clean(t, b, choice)
			if err != nil {
				t.Fatal(err)
			}
			doc := unzip(t, out)["word/document.xml"]
			if got := text(doc); got != tt.text {
				t.Errorf("text\n got %q\nwant %q", got, tt.text)
			}
			for _, s := range tt.has {
				if !strings.Contains(doc, s) {
					t.Errorf("no %s in %s", s, doc)
				}
			}
			for _, s := range append(tt.gone, gen.Canary, "Change") {
				if strings.Contains(doc, s) {
					t.Errorf("%s is still there", s)
				}
			}
		})
	}
}

// An image that only deleted text uses must not stay in the file.
func TestDeletedImageGoes(t *testing.T) {
	f := gen.Files(`<w:p><w:del` + gen.By + `>` + gen.Image("rId1", "Object", "") + `</w:del><w:r><w:t>text</w:t></w:r></w:p>`)
	f["word/_rels/document.xml.rels"] = gen.Rels(gen.Rel("rId1", "image", "media/image1.jpeg"))
	f["word/media/image1.jpeg"] = string(gen.PlainJPEG())
	b := gen.Zip(f, time.Time{})
	out, err := clean(t, b, handler.AcceptChanges)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := unzip(t, out)["word/media/image1.jpeg"]; ok {
		t.Fatal("the deleted image is still in the file")
	}
	if out, err = clean(t, b, handler.RejectChanges); err != nil {
		t.Fatal(err)
	}
	if _, ok := unzip(t, out)["word/media/image1.jpeg"]; !ok {
		t.Fatal("the image is gone after the deletion was rejected")
	}
}

func TestKeptItemsAreReported(t *testing.T) {
	fs, err := inspect(gen.KeptDOCX())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range fs {
		if f.Action != finding.Keep {
			t.Errorf("%s has the action %s", f.ID, f.Action)
		}
		got = append(got, f.ID+"="+f.Value)
	}
	want := `docx.hiddentext=; docx.localpath=file:///C:/Users/asha/plan.docx; docx.addin=ADDIN CITATION {"library":"asha"}; docx.label=salary_table; docx.alttext=a colour pattern`
	if strings.Join(got, "; ") != want {
		t.Errorf("findings\n got %s\nwant %s", strings.Join(got, "; "), want)
	}
}

// Safety rule 6: files that the tool cannot clean give an error.
func TestRefusedFiles(t *testing.T) {
	with := func(body string, change func(f map[string]string)) []byte {
		f := gen.Files(body)
		change(f)
		return gen.Zip(f, time.Time{})
	}
	text := `<w:p><w:r><w:t>text</w:t></w:r></w:p>`
	locked := make([]byte, 2048)
	copy(locked, "\xD0\xCF\x11\xE0")
	for i, c := range "EncryptedPackage" {
		locked[1024+2*i] = byte(c)
	}
	locked[48] = 1

	tests := map[string]struct {
		b    []byte
		want error
	}{
		"password": {locked, handler.ErrRefused},
		"signature": {with(text, func(f map[string]string) {
			f["_rels/.rels"] = gen.Rels(gen.Rel("rId1", "officeDocument", "word/document.xml"),
				gen.Rel("rId2", "http://schemas.openxmlformats.org/package/2006/relationships/digital-signature/origin", "_xmlsignatures/origin.sigs"))
		}), handler.ErrRefused},
		"macros": {with(text, func(f map[string]string) {
			f["[Content_Types].xml"] = gen.Types("word/document.xml", "application/vnd.ms-word.document.macroEnabled.main+xml")
		}), handler.ErrRefused},
		"chart": {with(`<w:p><w:r><w:drawing><c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="rId1"/></w:drawing></w:r></w:p>`, func(f map[string]string) {
			f["word/_rels/document.xml.rels"] = gen.Rels(gen.Rel("rId1", "chart", "charts/chart1.xml"))
			f["word/charts/chart1.xml"] = "<c/>"
		}), handler.ErrRefused},
		"unknown image format": {with(`<w:p>`+gen.Image("rId1", "Object", "")+`</w:p>`, func(f map[string]string) {
			f["word/_rels/document.xml.rels"] = gen.Rels(gen.Rel("rId1", "image", "media/image1.emf"))
			f["word/media/image1.emf"] = "emf"
		}), handler.ErrRefused},
		"image from outside": {with(`<w:p>`+gen.Image("rId1", "Object", "")+`</w:p>`, func(f map[string]string) {
			f["word/_rels/document.xml.rels"] = gen.Rels(gen.Rel("rId1", "image", "https://example.com/a.jpg"))
		}), handler.ErrRefused},
		"document type": {with("", func(f map[string]string) {
			f["word/document.xml"] = "<!DOCTYPE x>" + f["word/document.xml"]
		}), handler.ErrRefused},
		"XML that ends early": {with(text, func(f map[string]string) {
			f["word/document.xml"] = f["word/document.xml"][:len(f["word/document.xml"])-20]
		}), handler.ErrDamaged},
		"missing document": {with(text, func(f map[string]string) { delete(f, "word/document.xml") }), handler.ErrDamaged},
		"too many tags":    {with(strings.Repeat("<w:p>", 5000)+strings.Repeat("</w:p>", 5000), func(map[string]string) {}), handler.ErrLimit},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if out, err := clean(t, tt.b, handler.AskChanges); !errors.Is(err, tt.want) || len(out) > 0 {
				t.Fatalf("error = %v with %d bytes, want %v", err, len(out), tt.want)
			}
			// Inspect must agree, so that show and check never call such a file clean.
			if _, err := inspect(tt.b); !errors.Is(err, tt.want) {
				t.Fatalf("Inspect error = %v, want %v", err, tt.want)
			}
		})
	}
}

// The default limits must give an error too. If Detect does not know the file, check skips it.
func TestDamagedAndLargeFilesAreStillWordFiles(t *testing.T) {
	whole := gen.SecretDOCX()
	many := gen.Files("")
	for i := range handler.DefaultLimits.Files {
		many[fmt.Sprintf("x%d", i)] = ""
	}
	e := &engine.Engine{Handlers: formats.All, Limits: handler.DefaultLimits}
	for name, b := range map[string][]byte{"cut": whole[:len(whole)/2], "no directory": whole[:len(whole)-30], "too many entries": gen.Zip(many, time.Time{})} {
		if _, err := cleanWith(t, b, e); err == nil || errors.Is(err, handler.ErrUnsupported) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}

// Safety rule 7: limits stop ZIP bombs.
func TestLimits(t *testing.T) {
	bomb := gen.DOCX(`<w:p><w:r><w:t>` + strings.Repeat("a", 5<<20) + `</w:t></w:r></w:p>`)
	many := gen.Files("")
	for i := range 50 {
		many["word/x"+strings.Repeat("x", i)] = ""
	}
	image := gen.Files(`<w:p>` + gen.Image("rId1", "Object", "") + `</w:p>`)
	image["word/_rels/document.xml.rels"] = gen.Rels(gen.Rel("rId1", "image", "media/image1.jpeg"))
	image["word/media/image1.jpeg"] = string(gen.PlainJPEG())

	small := func(change func(*handler.Limits)) *engine.Engine {
		l := handler.DefaultLimits
		change(&l)
		return &engine.Engine{Handlers: formats.All, Limits: l}
	}
	tests := map[string]struct {
		b []byte
		e *engine.Engine
	}{
		"unpacked size": {bomb, small(func(l *handler.Limits) { l.Unpacked = 1 << 20 })},
		"file count":    {gen.Zip(many, time.Time{}), small(func(l *handler.Limits) { l.Files = 20 })},
		"depth":         {gen.Zip(image, time.Time{}), small(func(l *handler.Limits) { l.Depth = 0 })},
		"image size":    {gen.Zip(image, time.Time{}), small(func(l *handler.Limits) { l.Nested = 100 })},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := cleanWith(t, tt.b, tt.e); !errors.Is(err, handler.ErrLimit) {
				t.Fatalf("error = %v, want ErrLimit", err)
			}
		})
	}
}

// Safety rule 1: Word does not show text outside the text tags, so it must not stay.
func TestLooseTextGoes(t *testing.T) {
	const ok = `<w:r><w:t>Hello</w:t></w:r>`
	for name, body := range map[string]string{
		"in a paragraph":       `<w:p>CANARY` + ok + `</w:p>`,
		"in a run":             `<w:p><w:r>CANARY<w:t>Hello</w:t></w:r></w:p>`,
		"in properties":        `<w:p><w:pPr><w:jc w:val="center">CANARY</w:jc></w:pPr>` + ok + `</w:p>`,
		"in a table":           `<w:tbl>CANARY<w:tr><w:tc><w:p>` + ok + `</w:p></w:tc></w:tr></w:tbl>`,
		"in a tracked change":  `<w:p><w:ins` + gen.By + `>CANARY` + ok + `</w:ins></w:p>`,
		"in a drawing":         `<w:p>` + ok + `<w:r><w:drawing><wp:inline>CANARY</wp:inline></w:drawing></w:r></w:p>`,
		"in a character block": `<w:p><![CDATA[CANARY]]>` + ok + `</w:p>`,
	} {
		t.Run(name, func(t *testing.T) {
			b := gen.DOCX(body)
			fs, err := inspect(b)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(fs, func(f finding.Finding) bool { return f.ID == "docx.unknown" }) {
				t.Errorf("no finding for the text: %v", fs)
			}
			out, err := clean(t, b, handler.AcceptChanges)
			if err != nil {
				t.Fatal(err)
			}
			doc := unzip(t, out)["word/document.xml"]
			if strings.Contains(doc, gen.Canary) || !strings.Contains(doc, "Hello") {
				t.Errorf("clean copy = %s", doc)
			}
		})
	}
}

func TestNeededTextStays(t *testing.T) {
	const needed = `<w:p>
&#9;<w:r><w:t xml:space="preserve"> Hello </w:t><w:instrText> PAGE </w:instrText></w:r>
  <m:oMath xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math"><m:r><m:t>x+1</m:t></m:r></m:oMath>
  <w:r><w:drawing><wp:anchor xmlns:wp14="http://schemas.microsoft.com/office/word/2010/wordprocessingDrawing">` +
		`<wp:positionH relativeFrom="page"><wp:posOffset>914400</wp:posOffset></wp:positionH><wp:positionV relativeFrom="page"><wp:align>top</wp:align></wp:positionV>` +
		`<wp14:sizeRelH relativeFrom="page"><wp14:pctWidth>40000</wp14:pctWidth></wp14:sizeRelH></wp:anchor></w:drawing></w:r>
</w:p>`
	b := gen.DOCX(needed)
	if fs, err := inspect(b); err != nil || len(fs) != 0 {
		t.Fatalf("findings = %v, %v", fs, err)
	}
	out, err := clean(t, b, handler.AskChanges)
	if err != nil {
		t.Fatal(err)
	}
	if doc := unzip(t, out)["word/document.xml"]; !strings.Contains(doc, needed) {
		t.Errorf("the text changed:\n%s", doc)
	}
}
