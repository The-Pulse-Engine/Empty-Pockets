package docx

import (
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
)

// Namespaces. Word uses these full names, and the short prefix can be different in each file.
const (
	nsW    = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	nsR    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsO    = "urn:schemas-microsoft-com:office:office"
	nsM    = "http://schemas.openxmlformats.org/officeDocument/2006/math"
	nsXML  = "http://www.w3.org/XML/1998/namespace"
	nsA    = "http://schemas.openxmlformats.org/drawingml/2006/main"
	nsWP   = "http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
	nsWP14 = "http://schemas.microsoft.com/office/word/2010/wordprocessingDrawing"
)

// known reports whether a namespace belongs to Office. Data from other programs goes.
func known(space string) bool {
	for _, p := range []string{"http://schemas.openxmlformats.org/", "http://schemas.microsoft.com/office/", "urn:schemas-microsoft-com:"} {
		if strings.HasPrefix(space, p) {
			return true
		}
	}
	return space == nsXML
}

// settings lists the parts of settings.xml that change how the document looks or works.
// All others go: edit sessions, the template path, mail merge sources, variables and passwords.
var settings = map[string]bool{}

func init() {
	for _, s := range strings.Fields(`view zoom removePersonalInformation removeDateAndTime doNotDisplayPageBoundaries displayBackgroundShape
		mirrorMargins alignBordersAndEdges bordersDoNotSurroundHeader bordersDoNotSurroundFooter gutterAtTop hideSpellingErrors hideGrammaticalErrors
		proofState trackRevisions defaultTabStop autoHyphenation consecutiveHyphenLimit hyphenationZone doNotHyphenateCaps evenAndOddHeaders
		bookFoldRevPrinting bookFoldPrinting bookFoldPrintingSheets drawingGridHorizontalSpacing drawingGridVerticalSpacing
		displayHorizontalDrawingGridEvery displayVerticalDrawingGridEvery characterSpacingControl noLineBreaksAfter noLineBreaksBefore
		footnotePr endnotePr compat themeFontLang clrSchemeMapping decimalSymbol listSeparator updateFields defaultTableStyle shapeDefaults hdrShapeDefaults`) {
		settings[s] = true
	}
}

// holdsText lists the tags that can hold text: the words and field codes of the document, and the
// position and size of a drawing. Word does not show text in any other tag, so that text goes.
var holdsText = map[[2]string]bool{
	{nsW, "t"}: true, {nsW, "delText"}: true, {nsW, "instrText"}: true, {nsW, "delInstrText"}: true, {nsM, "t"}: true, {nsA, "t"}: true,
	{nsWP, "posOffset"}: true, {nsWP, "align"}: true,
	{nsWP14, "pctPosHOffset"}: true, {nsWP14, "pctPosVOffset"}: true, {nsWP14, "pctWidth"}: true, {nsWP14, "pctHeight"}: true,
}

// part cleans one XML part. used collects the relationship IDs that stay in the text.
type part struct {
	p    *pkg
	root string // the name of the first tag, for example "document"
	used map[string]bool
}

// stream cleans a part block by block, so that a long document does not need much memory.
// It writes the outer tags directly and holds one paragraph or table at a time.
func (s *part) stream(r io.Reader, w io.Writer) error {
	if _, err := io.WriteString(w, `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+"\n"); err != nil {
		return err
	}
	x := newXMLReader(r)
	var open []*node // the outer tags: the root, and w:body inside w:document
	var j *joiner
	out := func(n *node) error { return n.write(w) }
	for {
		if err := s.p.ctx.Err(); err != nil {
			return err
		}
		tok, raw, err := x.next()
		if err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := newNode(t, raw)
			outer := len(open) == 0 || len(open) == 1 && open[0].is(nsW, "document") && n.is(nsW, "body")
			if outer {
				if !known(n.space) {
					return handler.Refused("it uses a form of Open XML that is not supported")
				}
				if len(open) == 0 {
					s.root = n.local
				}
				s.attrs(n)
				if err := n.writeStart(w, ">"); err != nil {
					return err
				}
				open = append(open, n)
				j = &joiner{out: out}
				continue
			}
			size := len(raw)
			if err := x.element(n, len(open), &size); err != nil {
				return err
			}
			if open[0].is(nsW, "settings") && !s.setting(n) {
				continue
			}
			clean, err := s.scrub(n)
			if err != nil {
				return err
			}
			for _, k := range clean {
				if err := j.add(k); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if err := j.end(); err != nil {
				return err
			}
			if err := open[len(open)-1].writeEnd(w); err != nil {
				return err
			}
			open = open[:len(open)-1]
		case xml.Directive:
			return handler.Refused("an XML part has a document type, which Word does not allow")
		case xml.Comment:
			s.p.note("docx.unknown", "XML comment")
		}
	}
	return nil
}

func (s *part) setting(n *node) bool {
	switch {
	case n.space == nsW && settings[n.local], n.is(nsM, "mathPr"):
		return true
	case n.is(nsW, "attachedTemplate"):
		s.p.note("docx.template", "")
	case n.is(nsW, "rsids"), n.local == "docId":
		s.p.note("docx.rsid", "")
	default:
		s.p.note("docx.setting", n.local)
	}
	return false
}

// scrub cleans an element and everything in it. It returns what takes its place: nothing, the
// element, or only its content.
func (s *part) scrub(n *node) ([]*node, error) {
	if n.local == "" {
		return []*node{n}, nil
	}
	if !known(n.space) {
		s.p.note("docx.unknown", "data from another program")
		return nil, nil
	}
	if n.space == nsW {
		switch n.local {
		case "commentRangeStart", "commentRangeEnd", "commentReference":
			s.p.note("docx.commentmark", "")
			return nil, nil
		case "permStart", "permEnd":
			s.p.note("docx.permission", n.attr(nsW, "ed"))
			return nil, nil
		case "rsid":
			s.p.note("docx.rsid", "")
			return nil, nil
		case "ins", "moveTo", "del", "moveFrom":
			s.p.change(n)
			added := n.local == "ins" || n.local == "moveTo"
			if added != s.p.accept() {
				return nil, nil
			}
			return s.kids(n)
		case "moveFromRangeStart", "moveFromRangeEnd", "moveToRangeStart", "moveToRangeEnd",
			"customXmlInsRangeStart", "customXmlInsRangeEnd", "customXmlDelRangeStart", "customXmlDelRangeEnd",
			"customXmlMoveFromRangeStart", "customXmlMoveFromRangeEnd", "customXmlMoveToRangeStart", "customXmlMoveToRangeEnd",
			"numberingChange":
			s.p.change(n)
			return nil, nil
		case "cellIns", "cellDel", "cellMerge":
			s.p.change(n)
			return nil, s.p.refuse("it has tracked changes of single table cells, so accept or reject them in Word first")
		case "delText": // only a rejected deletion comes here, and its text is normal text again
			n.rename("t")
		case "delInstrText":
			n.rename("instrText")
		case "tr":
			if pr := n.child(nsW, "trPr"); pr != nil && s.gone(pr) {
				return nil, nil
			}
		case "p":
			if pr := n.child(nsW, "pPr"); pr != nil {
				if mark := pr.child(nsW, "rPr"); mark != nil && s.gone(mark) && pr.child(nsW, "sectPr") == nil {
					n.markGone = true
				}
			}
		case "numPr":
			if n.child(nsW, "ins") != nil && !s.p.accept() {
				s.p.change(n.child(nsW, "ins"))
				return nil, nil
			}
		case "footnote", "endnote":
			// Nobody can see a note without a link in the text. Notes with a type are the lines above
			// the notes, and settings.xml has a list of those.
			if s.root == n.local+"s" && n.attr(nsW, "type") == "" && !s.p.notes[n.local+n.attr(nsW, "id")] {
				s.p.note("docx.unusednote", n.plain())
				return nil, nil
			}
		case "footnoteReference", "endnoteReference":
			s.p.notes[strings.TrimSuffix(n.local, "Reference")+n.attr(nsW, "id")] = true
		case "vanish":
			if v := n.attr(nsW, "val"); v != "0" && v != "false" && v != "off" {
				s.p.note("docx.hiddentext", "")
			}
		case "instrText":
			s.field(n.plain())
		case "fldSimple":
			s.field(n.attr(nsW, "instr"))
		case "fldData":
			s.p.note("docx.fielddata", "")
			return nil, nil
		case "alias", "tag": // the name of a form field
			s.p.note("docx.label", n.attr(nsW, "val"))
		case "bookmarkStart":
			if v := n.attr(nsW, "name"); !strings.HasPrefix(v, "_") { // Word makes the names that start with _
				s.p.note("docx.label", v)
			}
		}
	}
	if n.local == "dataBinding" { // it points to custom XML data, which goes
		s.p.note("docx.customxml", "")
		return nil, nil
	}
	if n.local == "creationId" { // the ID of a picture or shape, which stays the same in every copy
		s.p.note("docx.rsid", "")
		return nil, nil
	}
	s.attrs(n)
	hadRows := n.is(nsW, "tbl") && n.child(nsW, "tr") != nil
	s.oldFormat(n)
	kids, err := s.kids(n)
	if err != nil {
		return nil, err
	}
	n.kids = kids
	if hadRows && n.child(nsW, "tr") == nil && n.child(nsW, "sdt") == nil {
		return nil, nil // all rows were deleted
	}
	if n.is(nsW, "tc") && n.child(nsW, "p") == nil && n.child(nsW, "sdt") == nil {
		// Word needs a paragraph in each cell.
		n.kids = append(n.kids, &node{space: nsW, local: "p", tag: strings.TrimSuffix(n.tag, "tc") + "p"})
	}
	return []*node{n}, nil
}

func (s *part) kids(n *node) ([]*node, error) {
	var out []*node
	j := joiner{out: func(k *node) error { out = append(out, k); return nil }}
	for _, k := range n.kids {
		if k.local == "" && !holdsText[[2]string{n.space, n.local}] && !blank(k.text) {
			s.p.note("docx.unknown", "text that Word does not show")
			continue
		}
		clean, err := s.scrub(k)
		if err != nil {
			return nil, err
		}
		for _, c := range clean {
			j.add(c)
		}
	}
	return out, j.end()
}

// blank reports whether text has only spaces and line breaks. Some programs write them as numbers, such as &#9;.
func blank(text []byte) bool {
	var s string
	return xml.Unmarshal([]byte("<t>"+string(text)+"</t>"), &s) == nil && strings.TrimSpace(s) == ""
}

func (n *node) rename(local string) {
	n.tag = strings.TrimSuffix(n.tag, n.local) + local
	n.local = local
}

// gone reports whether the user's choice removes the paragraph mark or table row that has
// these properties.
func (s *part) gone(properties *node) bool {
	has := func(name string) bool { return properties.child(nsW, name) != nil }
	if s.p.accept() && (has("del") || has("moveFrom")) || !s.p.accept() && (has("ins") || has("moveTo")) {
		for _, k := range properties.kids {
			if k.local == "del" || k.local == "ins" || k.local == "moveFrom" || k.local == "moveTo" {
				s.p.change(k)
			}
		}
		return true
	}
	return false
}

// oldFormat handles a tracked format change. Word stores the old format inside the new one:
//
//	<w:rPr> new <w:rPrChange> <w:rPr> old </w:rPr> </w:rPrChange> </w:rPr>
func (s *part) oldFormat(n *node) {
	i := slices.IndexFunc(n.kids, func(k *node) bool { return k.is(nsW, n.local+"Change") })
	if i < 0 || n.space != nsW {
		return
	}
	change := n.kids[i]
	s.p.change(change)
	n.kids = slices.Delete(n.kids, i, i+1)
	if s.p.accept() {
		return
	}
	var old, keep []*node
	if o := change.child(nsW, n.local); o != nil {
		old = o.kids
	}
	// The old format does not list these, because they did not change. Word needs a fixed order.
	stay := map[string][]string{"pPr": {"rPr", "sectPr"}, "sectPr": {"headerReference", "footerReference"}}[n.local]
	for _, k := range n.kids {
		if k.space == nsW && slices.Contains(stay, k.local) {
			keep = append(keep, k)
		}
	}
	if n.local == "sectPr" {
		n.kids = append(keep, old...)
	} else {
		n.kids = append(slices.Clone(old), keep...)
	}
}

// attrs removes attributes that identify an edit session or a file on the author's computer.
func (s *part) attrs(n *node) {
	n.attrs = slices.DeleteFunc(n.attrs, func(a attr) bool {
		switch {
		case a.space == "xmlns" || a.local == "xmlns" || a.space == "":
			return false
		case a.space == nsR:
			if s.used != nil {
				s.used[a.value] = true
			}
			return false
		case !known(a.space):
			s.p.note("docx.unknown", "data from another program")
			return true
		case a.space == nsW && strings.HasPrefix(a.local, "rsid"),
			strings.HasPrefix(a.space, "http://schemas.microsoft.com/office/word/") && slices.Contains([]string{"paraId", "textId", "anchorId", "editId"}, a.local):
			s.p.note("docx.rsid", "")
			return true
		case a.space == nsO && a.local == "title":
			s.p.note("docx.imagename", a.value)
			return true
		case a.space == nsO && a.local == "gfxdata":
			s.p.note("docx.unknown", "a packed copy of a drawing")
			return true
		}
		return false
	})
	if n.local == "cNvPr" || n.local == "docPr" { // pictures and shapes
		for i := range n.attrs {
			a := &n.attrs[i]
			switch {
			case a.space != "":
			case a.local == "name" && a.value != "" && a.value != "Object":
				s.p.note("docx.imagename", a.value)
				a.set("Object")
			case (a.local == "descr" || a.local == "title") && a.value != "":
				s.p.note("docx.alttext", a.value)
			}
		}
	}
	if v := n.attr("", "alt"); v != "" { // pictures from older versions of Word
		s.p.note("docx.alttext", v)
	}
}

var localPath = regexp.MustCompile(`(?i)file:|\b[a-z]:[\\/]|^\\\\|["\s]\\\\\w`)

// path reports a link to a file on the author's computer. It is a part of the document, so it stays.
func (s *part) path(text string) {
	if localPath.MatchString(text) {
		s.p.note("docx.localpath", strings.TrimSpace(text))
	}
}

// field reports a field code that holds more than Word shows.
func (s *part) field(code string) {
	s.path(code)
	if strings.HasPrefix(strings.TrimSpace(code), "ADDIN") {
		s.p.note("docx.addin", strings.TrimSpace(code))
	}
}

// joiner writes paragraphs and joins a paragraph with the next one when its end mark is deleted.
type joiner struct {
	out  func(*node) error
	held *node
}

func (j *joiner) add(n *node) error {
	if j.held != nil {
		switch {
		case n.is(nsW, "p"):
			at := 0
			if len(n.kids) > 0 && n.kids[0].is(nsW, "pPr") {
				at = 1
			}
			n.kids = slices.Insert(n.kids, at, content(j.held)...)
			j.held = nil
		case n.local == "" || strings.HasPrefix(n.local, "bookmark"):
			j.held.kids = append(j.held.kids, n)
			return nil
		default: // a table: nothing to join with
			held := j.held
			j.held = nil
			if len(content(held)) > 0 {
				if err := j.out(held); err != nil {
					return err
				}
			}
		}
	}
	if n.markGone {
		n.markGone = false
		j.held = n
		return nil
	}
	return j.out(n)
}

func (j *joiner) end() error {
	if j.held == nil {
		return nil
	}
	held := j.held
	j.held = nil
	return j.out(held)
}

func content(p *node) []*node {
	return slices.DeleteFunc(slices.Clone(p.kids), func(k *node) bool { return k.is(nsW, "pPr") })
}
