//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func pptxTestPackage(t *testing.T, parts map[string]string, order []string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range order {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, parts[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pptxTestRead(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

const pptxTestHyperlink = `Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink"`

// Al fusionar dos relaciones al mismo destino se reescribe cualquier
// atributo r:* de la parte que nombraba a la que se quita, no solo el de
// a:hlinkClick: un a:hlinkHover o un r:link no quedan apuntando a una
// relación que ya no existe. La relación de una imagen (r:embed) no se toca.
func TestPPTXDedupeRewritesEveryRelationshipAttribute(t *testing.T) {
	slide := `<p:sld xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		`<a:hlinkClick r:id="rId2"></a:hlinkClick>` +
		`<a:hlinkClick r:id="rId3"></a:hlinkClick>` +
		`<a:hlinkHover r:id="rId3"></a:hlinkHover>` +
		`<a:x r:link="rId4"></a:x>` +
		`<a:blip r:embed="rId1"></a:blip></p:sld>`
	rels := `<Relationships>` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image1.png"></Relationship>` +
		`<Relationship Id="rId2" ` + pptxTestHyperlink + ` Target="https://a.com" TargetMode="External"></Relationship>` +
		`<Relationship Id="rId3" ` + pptxTestHyperlink + ` Target="https://a.com" TargetMode="External"></Relationship>` +
		`<Relationship Id="rId4" ` + pptxTestHyperlink + ` Target="https://a.com" TargetMode="External"></Relationship>` +
		`</Relationships>`
	order := []string{"[Content_Types].xml", "ppt/slides/slide1.xml", "ppt/slides/_rels/slide1.xml.rels"}
	in := pptxTestPackage(t, map[string]string{order[0]: "<Types/>", order[1]: slide, order[2]: rels}, order)
	out, err := pptxDedupeHyperlinkRels(in)
	if err != nil {
		t.Fatal(err)
	}
	got := pptxTestRead(t, out)
	if strings.Contains(got[order[2]], `Id="rId3"`) || strings.Contains(got[order[2]], `Id="rId4"`) || !strings.Contains(got[order[2]], `Id="rId2"`) || !strings.Contains(got[order[2]], `Id="rId1"`) {
		t.Errorf("relationships after the merge:\n%s", got[order[2]])
	}
	for _, want := range []string{`<a:hlinkClick r:id="rId2"></a:hlinkClick><a:hlinkClick r:id="rId2">`, `<a:hlinkHover r:id="rId2">`, `<a:x r:link="rId2">`, `<a:blip r:embed="rId1">`} {
		if !strings.Contains(got[order[1]], want) {
			t.Errorf("slide lacks %s:\n%s", want, got[order[1]])
		}
	}
	for _, gone := range []string{`"rId3"`, `"rId4"`} {
		if strings.Contains(got[order[1]], gone) {
			t.Errorf("slide still points to %s:\n%s", gone, got[order[1]])
		}
	}
	// Sin relaciones repetidas el paquete sale tal cual.
	same, err := pptxDedupeHyperlinkRels(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(same, out) {
		t.Errorf("a package with no repeated relationships was rewritten")
	}
}
