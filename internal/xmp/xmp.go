// Package xmp reads the XMP block that JPEG, PNG and other formats share.
package xmp

import (
	"bytes"
	"encoding/xml"
	"io"
	"slices"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
)

type kind struct {
	id    string
	group finding.Group
	risk  finding.Risk
}

var (
	kGPS      = kind{"gps", finding.Location, finding.High}
	kPlace    = kind{"place", finding.Location, finding.High}
	kPerson   = kind{"person", finding.Identity, finding.High}
	kSerial   = kind{"serial", finding.Device, finding.High}
	kHistory  = kind{"history", finding.History, finding.Medium}
	kTime     = kind{"time", finding.Time, finding.Medium}
	kSoftware = kind{"software", finding.Device, finding.Low}
	kOther    = kind{"other", finding.Hidden, finding.Low}

	kinds = []kind{kGPS, kPlace, kPerson, kSerial, kHistory, kTime, kSoftware, kOther} // report order
)

// Property names without their namespace. A wrong guess only changes the text of the
// report, because the clean step always removes the whole block.
var names = map[string]kind{
	"GPSLatitude": kGPS, "GPSLongitude": kGPS, "GPSAltitude": kGPS,
	"City": kPlace, "State": kPlace, "Country": kPlace, "Location": kPlace,
	"creator": kPerson, "Author": kPerson, "rights": kPerson, "Owner": kPerson, "OwnerName": kPerson, "CameraOwnerName": kPerson,
	"PersonInImage": kPerson, "PersonDisplayName": kPerson, "Credit": kPerson,
	"SerialNumber": kSerial, "BodySerialNumber": kSerial, "LensSerialNumber": kSerial,
	"History": kHistory, "DerivedFrom": kHistory, "Ingredients": kHistory, "DocumentID": kHistory, "OriginalDocumentID": kHistory, "InstanceID": kHistory,
	"CreateDate": kTime, "ModifyDate": kTime, "MetadataDate": kTime, "DateCreated": kTime, "DateTimeOriginal": kTime,
	"CreatorTool": kSoftware, "Toolkit": kSoftware,
}

func property(name xml.Name) (kind, bool) {
	// Token resolves declared prefixes to their URI. Fragments can omit the declaration.
	if name.Local == "Name" && (name.Space == "mwg-rs" || name.Space == "http://www.metadataworkinggroup.com/schemas/regions/") {
		return kPerson, true
	}
	if name.Local == "xmptk" && (name.Space == "x" || name.Space == "adobe:ns:meta/") {
		return kSoftware, true
	}
	k, ok := names[name.Local]
	return k, ok
}

func declaration(name xml.Name) bool {
	switch name.Space {
	case "xmlns":
		return true
	case "":
		return name.Local == "xmlns"
	case "rdf", "http://www.w3.org/1999/02/22-rdf-syntax-ns#":
		return name.Local == "about" || name.Local == "parseType"
	case "xml", "http://www.w3.org/XML/1998/namespace":
		return name.Local == "lang"
	}
	return false
}

// Findings lists what the block reveals. The IDs start with format, for example "jpeg.xmp.gps".
func Findings(b []byte, format, where string) []finding.Finding {
	values := map[kind][]string{}
	other := false
	add := func(k kind, v string) {
		if k == kOther {
			other = other || strings.TrimSpace(v) != ""
			return
		}
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(values[k], v) && len(values[k]) < 10 {
			values[k] = append(values[k], v)
		}
	}
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.Strict = false
	var open []kind // for each open element, the kind that it or its parent has
	for {
		tok, err := dec.Token()
		if err != nil {
			if err != io.EOF {
				// The unread part may contain more than the properties already found.
				other = true
			}
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			k := kOther
			if len(open) > 0 {
				k = open[len(open)-1]
			}
			if named, ok := property(t.Name); ok {
				k = named
			}
			open = append(open, k)
			for _, a := range t.Attr {
				if declaration(a.Name) {
					continue
				}
				if named, ok := property(a.Name); ok {
					add(named, a.Value)
				} else if k == kHistory {
					add(k, a.Value)
				} else {
					add(kOther, a.Value)
				}
			}
		case xml.EndElement:
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		case xml.CharData:
			if len(open) > 0 {
				add(open[len(open)-1], string(t))
			}
		}
	}

	var out []finding.Finding
	for _, k := range kinds {
		if v := values[k]; len(v) > 0 {
			out = append(out, finding.Finding{ID: format + ".xmp." + k.id, Group: k.group, Risk: k.risk,
				Value: finding.Clip(strings.Join(v, ", ")), Where: where, Action: finding.Remove})
		}
	}
	if other || out == nil {
		// Even a block with nothing we know is reported, because it goes.
		out = append(out, finding.Finding{ID: format + ".xmp.other", Group: kOther.group, Risk: kOther.risk, Where: where, Action: finding.Remove})
	}
	return out
}
