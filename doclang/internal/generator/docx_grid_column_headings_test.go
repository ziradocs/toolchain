// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/util"
)

// gridColumnHeadingCases son documentos con líneas "## x"/"### x" dentro de
// columnas de grid (issue #562). text son párrafos que el DOCX tiene que
// escribir sin estilo de encabezado, como el HTML; heads, los encabezados de
// Word del cuerpo, en orden; toc, los títulos del TOC estático.
var gridColumnHeadingCases = map[string]struct {
	src              string
	text, heads, toc []string
}{
	"flex raw column": {
		src: "# Uno\n\n[a](#notas) [b](#notas-2) [c](#notas-3)\n\n" +
			"::: grid\n::: column\n### Notas\n\nc1\n:::\n::: column\n### Notas\n\nc2\n:::\n:::\n\n## Notas\n\nfuera\n",
		text:  []string{"### Notas", "c1", "c2"},
		heads: []string{"Heading1: Uno", "Heading2: Notas"},
		toc:   []string{"Uno", "Notas"},
	},
	"flex typed column": {
		src: "# Uno\n\n[a](#notas) [b](#notas-2) [c](#notas-3)\n\n" +
			"::: grid\n::: column typed\n### Notas\n\nc1\n:::\n::: column typed\n### Notas\n\nc2\n:::\n:::\n\n## Notas\n\nfuera\n",
		text:  []string{"### Notas", "c1", "c2"},
		heads: []string{"Heading1: Uno", "Heading2: Notas"},
		toc:   []string{"Uno", "Notas"},
	},
	"other levels and raw html": {
		src: "# Uno\n\n[a](#dos) [b](#cuatro) [c](#crudo)\n\n" +
			"::: grid\n::: column\n## Dos\n#### Cuatro\n<h3>Crudo</h3>\n:::\n::: column typed\n## Dos\n\n#### Cuatro\n\n<h3>Crudo</h3>\n:::\n:::\n\n## Dos\n",
		text:  []string{"## Dos", "#### Cuatro", "<h3>Crudo</h3>"},
		heads: []string{"Heading1: Uno", "Heading2: Dos"},
		toc:   []string{"Uno", "Dos"},
	},
	"grid inside a note": {
		src: "# Uno\n\n[a](#notas) [b](#notas-2)\n\n" +
			":::note\n::: grid\n::: column\n### Notas\n:::\n::: column typed\n### Notas\n:::\n:::\n:::\n\n## Notas\n",
		text:  []string{"### Notas"},
		heads: []string{"Heading1: Uno", "Heading2: Notas"},
		toc:   []string{"Uno", "Notas"},
	},
	// Un bloque ::: dentro de una columna tipada sí tiene encabezados, con
	// su id en la cuenta: el arreglo no los toca. (El TOC estático no lista
	// los encabezados de un bloque :::, tampoco fuera de un grid.)
	"note inside a typed column": {
		src: "# Uno\n\n[a](#notas) [b](#notas-2)\n\n" +
			"::: grid\n::: column typed\n:::note\n### Notas\n\ndentro\n:::\n:::\n:::\n\n## Notas\n",
		heads: []string{"Heading1: Uno", "Heading3: Notas", "Heading2: Notas"},
		toc:   []string{"Uno", "Notas"},
	},
	"strict raw and typed columns": {
		src: "---\nmode: strict\n---\nSECTION \"Uno\"\n  TEXT\n    [a](#notas) [b](#notas-2)\n\n" +
			"  <<grid>>\n  <<column>>\n  ### Notas\n  c1\n  <<column typed>>\n    TEXT\n      ### Notas\n  <<end>>\n\n" +
			"SECTION \"Notas\"\n  level: 2\n",
		text:  []string{"### Notas", "c1"},
		heads: []string{"Heading1: Uno", "Heading2: Notas"},
		toc:   []string{"Uno", "Notas"},
	},
}

var (
	htmlHeadingIDPattern = regexp.MustCompile(`<h[1-6] id="([^"]*)"`)
	sourceLinkPattern    = regexp.MustCompile(`\[([a-z])\]\(#([^)]*)\)`)
)

// Issue #562: una línea "### Notas" en una columna de grid es texto en el
// HTML (no tiene id ni entra a la cuenta de ids únicos) y era un Heading3 con
// marcador en el DOCX, así que [a](#notas) llevaba a la columna en el Word y
// al encabezado de afuera en el HTML. Ahora el DOCX escribe esas líneas como
// párrafos: tiene un marcador por cada id del HTML, en el mismo orden, y cada
// vínculo interno llega al mismo encabezado en los dos (o, si el HTML no
// tiene ese id, no es un vínculo interno en el DOCX). Vale en columnas
// crudas y tipadas, en flex y strict, con ## y ###, con un grid dentro de un
// bloque ::: y con TOC y numeración.
func TestDOCXGridColumnHeadingLinesAreText(t *testing.T) {
	for name, tc := range gridColumnHeadingCases {
		t.Run(name, func(t *testing.T) {
			ids := htmlHeadingIDs(t, tc.src)
			position := map[string]int{}
			for i, id := range ids {
				position[id] = i
			}
			for optsName, opts := range map[string]GeneratorOptions{
				"plain":             {},
				"toc and numbering": {TOC: true, Numbering: true},
			} {
				xml, _ := generateDocxFromSource(t, tc.src, opts)
				var bookmarks []string
				for _, m := range docxBookmarkNamePattern.FindAllStringSubmatch(xml, -1) {
					bookmarks = append(bookmarks, "_Toc"+m[1])
				}
				if len(bookmarks) != len(ids) {
					t.Errorf("%s: marcadores del DOCX %v, ids del HTML %v", optsName, bookmarks, ids)
				}
				order := map[string]int{}
				for i, b := range bookmarks {
					order[b] = i
				}
				anchors := map[string]string{}
				for _, l := range docxLinks(xml) {
					if a := l.attrs["w:anchor"]; a != "" {
						anchors[l.text] = a
					}
				}
				for _, m := range sourceLinkPattern.FindAllStringSubmatch(tc.src, -1) {
					text, id := m[1], m[2]
					want, inHTML := position[id]
					anchor, linked := anchors[text]
					switch {
					case !inHTML && linked:
						t.Errorf("%s: [%s](#%s) va a %s en el DOCX y a ningún encabezado en el HTML", optsName, text, id, anchor)
					case inHTML && (!linked || order[anchor] != want):
						t.Errorf("%s: [%s](#%s) va al marcador %q del DOCX (posición %d), want el encabezado %d %v", optsName, text, id, anchor, order[anchor], want, ids)
					}
				}

				paras := docxStyledTexts(xml)
				if optsName == "plain" {
					var heads []string
					for _, p := range paras {
						if strings.HasPrefix(p, "Heading") {
							heads = append(heads, p)
						}
					}
					if strings.Join(heads, "|") != strings.Join(tc.heads, "|") {
						t.Errorf("%s: encabezados del DOCX = %q, want %q", optsName, heads, tc.heads)
					}
				}
				for _, want := range tc.text {
					if !hasParagraph(paras, want) {
						t.Errorf("%s: falta el párrafo %q en %q", optsName, want, paras)
					}
				}
			}

			var toc []string
			for _, e := range NewDOCXGenerator(util.NewNoop(), "").collectHeadings(parseDocLang(t, tc.src), false) {
				toc = append(toc, e.Title)
			}
			if strings.Join(toc, "|") != strings.Join(tc.toc, "|") {
				t.Errorf("TOC estático = %q, want %q", toc, tc.toc)
			}
		})
	}
}

// Una línea "### {{v}}" de una columna, ya como párrafo, sustituye su
// variable como la prosa de al lado: un valor de dos líneas queda en dos
// líneas del párrafo, como en el HTML (<br>), no aplanado en una línea como
// en un encabezado.
func TestDOCXGridColumnHeadingLineVariables(t *testing.T) {
	src := "---\ntitle: T\nvariables:\n  v: |\n    uno\n    dos\n---\n\n# Uno\n\n" +
		"::: grid\n::: column\n### A {{v}}\nx {{v}}\n:::\n::: column typed\n### B {{v}}\n\ny {{v}}\n:::\n:::\n"
	xml, _ := generateDocxFromSource(t, src, GeneratorOptions{})
	paras := docxStyledTexts(xml)
	for _, want := range []string{"### A uno\ndos", "x uno\ndos", "### B uno\ndos", "y uno\ndos"} {
		if !hasParagraph(paras, want) {
			t.Errorf("falta el párrafo %q en %q", want, paras)
		}
	}
	for _, p := range paras {
		if strings.HasPrefix(p, "Heading3") {
			t.Errorf("línea de columna como encabezado: %q", p)
		}
	}
}

// htmlHeadingIDs son los id de los <hN> del HTML de src, en orden.
func htmlHeadingIDs(t *testing.T, src string) []string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "doc.html")
	if err := New(util.NewNoop()).Generate(parseDocLang(t, src), out, GeneratorOptions{Format: "html"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range htmlHeadingIDPattern.FindAllStringSubmatch(string(b), -1) {
		ids = append(ids, m[1])
	}
	return ids
}
