// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/xref"
)

const docxLabelLinksSource = `---
mode: strict
title: "Refs"
---

SECTION "Uno"

  TEXT
    Ver \ref{eq:euler}, \ref{fig:logo}, \ref{tab:datos}, \ref{eq:primero}, \ref{eq:heading}, [a mano](#eq-euler), [al encabezado](#eq-euler-2), [mayúsculas](#Eq-Euler) y [figura en mayúsculas](#Fig-Logo).

SECTION "Eq Euler"
  level: 2

  TEXT
    Antes de la ecuación.

  <<math>>
  e^{i\pi} + 1 = 0
  caption: "Pie de Euler"
  label: "eq:euler"
  <<end>>

  TEXT
    Antes de la figura.

  IMAGE "logo.png" "Logo"
    caption: "El logo"
    label: "fig:logo"

  TEXT
    Antes de la tabla.

  TABLE
    headers: ["Celda A", "Celda B"]
    rows: [
      ["1", "2"]
    ]
    caption: "Datos"
    label: "tab:datos"

  TEXT
    Antes de la primera.

  <<math>>
  x = 1
  label: "eq:primero"
  <<end>>

SECTION "Encabezado con id"
  level: 2
  id: eq-primero

SECTION "Primero el encabezado"
  level: 2
  id: eq-heading

  <<math>>
  y = 2
  label: "eq:heading"
  <<end>>
`

var docxBookmarkStartPattern = regexp.MustCompile(`<w:bookmarkStart w:id="([^"]*)" w:name="([^"]*)"`)

// docxParagraphAfter es el párrafo que sigue al primero cuyo texto visible es
// text, con los de las celdas de tabla contados en su orden.
func docxParagraphAfter(t *testing.T, xml, text string) string {
	t.Helper()
	paras := docxParagraphPattern.FindAllString(xml, -1)
	for i, p := range paras {
		if strings.TrimSpace(docxVisibleText(p)) == text && i+1 < len(paras) {
			return paras[i+1]
		}
	}
	t.Fatalf("no paragraph %q", text)
	return ""
}

// Un \ref (o un link escrito a mano) a una ecuación, una figura o una tabla
// etiquetadas es un w:hyperlink hacia un marcador en el párrafo donde empieza
// ese objeto: el de la ecuación o la imagen (o su marcador de no
// disponible) y, en una tabla, el de su primera celda. Antes ninguno de los
// tres tenía marcador y el link quedaba como texto con un aviso. Con dos
// destinos con la misma ancla gana el primero, como en el HTML.
func TestDOCXRefsTargetTheirLabeledObject(t *testing.T) {
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for x := 0; x < 40; x++ {
		img.Set(x, 10, color.RGBA{0x80, 0x80, 0x80, 0xff})
	}
	f, err := os.Create(filepath.Join(dir, "logo.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	doc, err := xref.Transform(parseDocLang(t, docxLabelLinksSource))
	if err != nil {
		t.Fatal(err)
	}
	// Sin Chromium la ecuación sale como marcador de no disponible, que es
	// donde va su marcador; con Chromium, en el párrafo de su imagen.
	noChromium := filepath.Join(dir, "no-chromium")
	for name, opts := range map[string]GeneratorOptions{
		"plain":             {AssetRoot: dir, ChromiumPath: noChromium},
		"toc and numbering": {AssetRoot: dir, ChromiumPath: noChromium, TOC: true, Numbering: true},
	} {
		t.Run(name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "refs.docx")
			opts.Format = "docx"
			if err := New(newTestLogger()).Generate(doc, output, opts); err != nil {
				t.Fatal(err)
			}
			xml := docxDocumentXML(t, output)
			links := map[string]string{}
			for _, l := range docxLinks(xml) {
				links[l.text] = l.attrs["w:anchor"]
			}
			headings := docxBookmarkHeadings(xml)
			for text, marker := range map[string]string{
				"Ecuación 1": "Antes de la ecuación.",
				"a mano":     "Antes de la ecuación.",
				"Figura 1":   "Antes de la figura.",
				"Tabla 1":    "Antes de la tabla.",
				// La ecuación va antes del encabezado con el mismo id.
				"Ecuación 2": "Antes de la primera.",
			} {
				anchor := links[text]
				if !strings.HasPrefix(anchor, "_Lbl") {
					t.Errorf("%q: w:anchor %q, want a label bookmark", text, anchor)
					continue
				}
				if p := docxParagraphAfter(t, xml, marker); !strings.Contains(p, `w:name="`+anchor+`"`) {
					t.Errorf("%q: the bookmark %q is not on the paragraph after %q:\n%s", text, anchor, marker, p)
				}
			}
			// El encabezado va antes de la ecuación con su mismo id.
			if got := headings[links["Ecuación 3"]]; !strings.HasSuffix(got, "Primero el encabezado") {
				t.Errorf("\\ref{eq:heading}: w:anchor %q is the bookmark of %q, want the heading", links["Ecuación 3"], got)
			}
			// El encabezado que evitó el id de la etiqueta sigue a su marcador.
			if got := headings[links["al encabezado"]]; !strings.HasSuffix(got, "Eq Euler") {
				t.Errorf("#eq-euler-2: w:anchor %q is the bookmark of %q, want the heading", links["al encabezado"], got)
			}
			// La derivación de GitHub vale para encabezados, no para el id
			// de una etiqueta: en el HTML #Fig-Logo no llega a id="fig-logo".
			for _, text := range []string{"mayúsculas", "figura en mayúsculas"} {
				if a, ok := links[text]; ok {
					t.Errorf("%q is a hyperlink to %q, want styled text", text, a)
				}
			}
			// Los w:id y los nombres no se repiten, y los de las etiquetas
			// no son _Toc<n>.
			ids, names := map[string]bool{}, map[string]bool{}
			for _, m := range docxBookmarkStartPattern.FindAllStringSubmatch(xml, -1) {
				if ids[m[1]] || names[m[2]] {
					t.Errorf("repeated bookmark w:id %q or name %q", m[1], m[2])
				}
				ids[m[1]], names[m[2]] = true, true
			}
			if len(names) < 8 {
				t.Errorf("got %d bookmarks, want the headings and the four label bookmarks: %v", len(names), names)
			}
		})
	}
}
