package xmp

import (
	"slices"
	"testing"
)

func TestFindings(t *testing.T) {
	for _, tc := range []struct {
		name, block string
		want        []string
	}{
		{"mixed attributes", `<rdf:Description xmp:CreateDate="2026-01-01" crs:RawFileName="Asha passport.dng"/>`, []string{"time", "other"}},
		{"stray end tag", `<a xmp:CreateDate="2026-01-01"/></b><crs:RawFileName>CANARY</crs:RawFileName>`, []string{"time", "other"}},
		{"mixed elements", `<rdf:Description xmp:CreateDate="2026-01-01"><crs:RawFileName>CANARY</crs:RawFileName></rdf:Description>`, []string{"time", "other"}},
		{"face attribute", `<rdf:Description mwg-rs:Name="Asha"/>`, []string{"person"}},
		{"face element", `<region:Name xmlns:region="http://www.metadataworkinggroup.com/schemas/regions/">Asha</region:Name>`, []string{"person"}},
		{"unrelated name", `<rdf:Description other:Name="CANARY" xmp:CreateDate="2026-01-01"/>`, []string{"time", "other"}},
		{"known only", `<rdf:Description xmlns:x="adobe:ns:meta/" xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" rdf:about="urn:photo" xmp:CreateDate="2026-01-01">
			<dc:creator><rdf:Seq><rdf:li xml:lang="en">Asha</rdf:li></rdf:Seq></dc:creator>
		</rdf:Description>`, []string{"person", "time"}},
		{"unknown only", `<crs:RawFileName>CANARY</crs:RawFileName>`, []string{"other"}},
		{"extended XMP fragment", "", []string{"other"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, f := range Findings([]byte(tc.block), "jpeg", "APP1") {
				got = append(got, f.ID)
				if f.ID == "jpeg.xmp.other" && f.Value != "" {
					t.Error("unexpected value for unknown data")
				}
			}
			var want []string
			for _, id := range tc.want {
				want = append(want, "jpeg.xmp."+id)
			}
			if !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}
