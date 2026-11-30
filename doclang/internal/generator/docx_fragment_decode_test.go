// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/xref"
)

const docxEncodedFragmentSource = `---
mode: strict
title: "Fragmentos"
---

SECTION "Uno"

  TEXT
    Ver [guion](#eq%2Deuler), [letra](#%65q-euler), [tal cual](#eq-euler), [porcentaje suelto](#eq%zz), [inválido](#%FF), [acento](#secci%C3%B3n-dos) y [encabezado](#ANTES).

SECTION "Antes"
  level: 2

  TEXT
    Antes de la ecuación.

  <<math>>
  e = mc^2
  label: "eq:euler"
  <<end>>

SECTION "Con el mismo id"
  level: 2
  id: eq-euler

SECTION "Sección dos"
  level: 2
`

// Como un navegador, el fragmento se busca tal cual y, si no hay, con su
// porcentaje decodificado: #eq%2Deuler y #%65q-euler llegan a la ecuación
// (el primer elemento con id="eq-euler"), no al encabezado con id: eq-euler
// por la derivación de GitHub. Un % suelto no se decodifica, y una
// decodificación que no es UTF-8 no encuentra nada.
func TestDOCXEncodedFragmentsDecodeLikeABrowser(t *testing.T) {
	doc, err := xref.Transform(parseDocLang(t, docxEncodedFragmentSource))
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "frag.docx")
	if err := New(newTestLogger()).Generate(doc, output, GeneratorOptions{Format: "docx", ChromiumPath: filepath.Join(t.TempDir(), "no-chromium")}); err != nil {
		t.Fatal(err)
	}
	xml := docxDocumentXML(t, output)
	links := map[string]string{}
	for _, l := range docxLinks(xml) {
		links[l.text] = l.attrs["w:anchor"]
	}
	eq := docxParagraphAfter(t, xml, "Antes de la ecuación.")
	for _, text := range []string{"guion", "letra", "tal cual"} {
		a := links[text]
		if !strings.HasPrefix(a, "_Lbl") || !strings.Contains(eq, `w:name="`+a+`"`) {
			t.Errorf("%q: w:anchor %q, want the equation's bookmark", text, a)
		}
	}
	headings := docxBookmarkHeadings(xml)
	if got := headings[links["acento"]]; !strings.HasSuffix(got, "Sección dos") {
		t.Errorf("#secci%%C3%%B3n-dos: w:anchor %q is the bookmark of %q, want the heading", links["acento"], got)
	}
	// La derivación de GitHub sigue siendo solo de encabezados.
	if got := headings[links["encabezado"]]; !strings.HasSuffix(got, "Antes") {
		t.Errorf("#ANTES: w:anchor %q is the bookmark of %q, want the heading", links["encabezado"], got)
	}
	for _, text := range []string{"porcentaje suelto", "inválido"} {
		if a, ok := links[text]; ok {
			t.Errorf("%q is a hyperlink to %q, want styled text", text, a)
		}
	}
}

func TestPercentDecodeFragment(t *testing.T) {
	for _, tc := range []struct {
		in, out string
		valid   bool
	}{
		{"eq-euler", "eq-euler", true},
		{"eq%2Deuler", "eq-euler", true},
		{"%65q-euler", "eq-euler", true},
		{"secci%C3%B3n", "sección", true},
		{"eq%zz", "eq%zz", true},
		{"eq%2", "eq%2", true},
		{"%", "%", true},
		{"%FF", "\xff", false},
	} {
		got, valid := percentDecodeFragment(tc.in)
		if got != tc.out || valid != tc.valid {
			t.Errorf("percentDecodeFragment(%q) = %q, %v; want %q, %v", tc.in, got, valid, tc.out, tc.valid)
		}
	}
}
