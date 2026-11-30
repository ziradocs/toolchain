// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/util"
)

// gridColumnHeadingCases son documentos con líneas "## x"/"### x" dentro de
// columnas de grid (issue #562). subs son los subtítulos de columna que el
// DOCX tiene que escribir (párrafo en negritas, sin los "#", sin estilo de
// encabezado, sin marcador y sin nivel de esquema); text, párrafos normales
// con su texto tal cual; heads, los encabezados de Word del cuerpo, en orden;
// toc, los títulos del TOC estático.
var gridColumnHeadingCases = map[string]struct {
	src                    string
	subs, text, heads, toc []string
}{
	"flex raw column": {
		src: "# Uno\n\n[a](#notas) [b](#notas-2) [c](#notas-3)\n\n" +
			"::: grid\n::: column\n### Notas\n\nc1\n:::\n::: column\n### Notas\n\nc2\n:::\n:::\n\n## Notas\n\nfuera\n",
		subs:  []string{"Notas", "Notas"},
		text:  []string{"c1", "c2"},
		heads: []string{"Heading1: Uno", "Heading2: Notas"},
		toc:   []string{"Uno", "Notas"},
	},
	// "### Notas" seguida de "c2" sin línea en blanco es un solo TextElement,
	// "### Notas c2" (el parser junta las líneas y el HTML escribe
	// <p>### Notas c2</p>), así que el subtítulo es "Notas c2".
	"flex typed column": {
		src: "# Uno\n\n[a](#notas) [b](#notas-2) [c](#notas-3)\n\n" +
			"::: grid\n::: column typed\n### Notas\n\nc1\n:::\n::: column typed\n### Notas\nc2\n:::\n:::\n\n## Notas\n\nfuera\n",
		subs:  []string{"Notas", "Notas c2"},
		text:  []string{"c1"},
		heads: []string{"Heading1: Uno", "Heading2: Notas"},
		toc:   []string{"Uno", "Notas"},
	},
	// <h3> crudo es texto (el HTML lo escapa), igual que una línea indentada
	// o con cinco "#": ninguna era encabezado en el DOCX antes.
	"other levels, raw html and literal lines": {
		src: "# Uno\n\n[a](#dos) [b](#cuatro) [c](#crudo)\n\n" +
			"::: grid\n::: column\n## Dos\n#### Cuatro\n<h3>Crudo</h3>\n  ### Sangrada\n##### Cinco\n:::\n" +
			"::: column typed\n## Dos\n\n#### Cuatro\n\n<h3>Crudo</h3>\n:::\n:::\n\n## Dos\n",
		subs:  []string{"Dos", "Cuatro", "Dos", "Cuatro"},
		text:  []string{"<h3>Crudo</h3>", "  ### Sangrada", "##### Cinco"},
		heads: []string{"Heading1: Uno", "Heading2: Dos"},
		toc:   []string{"Uno", "Dos"},
	},
	"inline markdown": {
		src:   "# Uno\n\n::: grid\n::: column\n### Ver **esto** y `x`\n:::\n::: column typed\n### Ver *aquello*\n:::\n:::\n",
		subs:  []string{"Ver esto y x", "Ver aquello"},
		heads: []string{"Heading1: Uno"},
		toc:   []string{"Uno"},
	},
	"grid inside a note": {
		src: "# Uno\n\n[a](#notas) [b](#notas-2)\n\n" +
			":::note\n::: grid\n::: column\n### Notas\n:::\n::: column typed\n### Notas\n:::\n:::\n:::\n\n## Notas\n",
		subs:  []string{"Notas", "Notas"},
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
		subs:  []string{"Notas", "Notas"},
		text:  []string{"c1"},
		heads: []string{"Heading1: Uno", "Heading2: Notas"},
		toc:   []string{"Uno", "Notas"},
	},
}

// docxColumnParagraph es lo que las pruebas del issue #562 leen de un w:p.
type docxColumnParagraph struct {
	text, style                          string
	bold, keepNext, bookmark, outlineLvl bool
}

var (
	docxColumnParagraphXMLPattern = regexp.MustCompile(`(?s)<w:p[ >].*?</w:p>`)
	docxColumnRunXMLPattern       = regexp.MustCompile(`(?s)<w:r>.*?</w:r>`)
)

// docxColumnParagraphs son los párrafos con texto de document.xml; bold es que
// todas sus runs con texto lleven <w:b>.
func docxColumnParagraphs(xml string) []docxColumnParagraph {
	var out []docxColumnParagraph
	for _, p := range docxColumnParagraphXMLPattern.FindAllString(xml, -1) {
		texts := docxStyledTexts(p)
		if len(texts) == 0 {
			continue
		}
		para := docxColumnParagraph{
			text:       texts[0],
			keepNext:   strings.Contains(p, "<w:keepNext"),
			bookmark:   strings.Contains(p, "<w:bookmarkStart"),
			outlineLvl: strings.Contains(p, "<w:outlineLvl"),
			bold:       true,
		}
		if m := regexp.MustCompile(`<w:pStyle w:val="([^"]+)"`).FindStringSubmatch(p); m != nil {
			para.style = m[1]
			para.text = strings.TrimPrefix(para.text, m[1]+": ")
		}
		for _, r := range docxColumnRunXMLPattern.FindAllString(p, -1) {
			if strings.Contains(r, "<w:t") && !strings.Contains(r, "<w:b ") && !strings.Contains(r, "<w:b>") && !strings.Contains(r, "<w:b/>") {
				para.bold = false
			}
		}
		out = append(out, para)
	}
	return out
}

// checkColumnSubtitles comprueba que cada texto de subs sea, en orden, un
// subtítulo de columna, que cada uno de text sea un párrafo normal y que
// ningún párrafo empiece con "## ", "### " o "#### ".
func checkColumnSubtitles(t *testing.T, label, xml string, subs, text []string) {
	t.Helper()
	paras := docxColumnParagraphs(xml)
	var got []string
	for _, p := range paras {
		if p.style == "" && p.bold && p.keepNext {
			got = append(got, p.text)
			if p.bookmark || p.outlineLvl {
				t.Errorf("%s: el subtítulo %q lleva marcador o nivel de esquema", label, p.text)
			}
		}
		if regexp.MustCompile(`^#{2,4} `).MatchString(p.text) {
			t.Errorf("%s: el párrafo %q conserva los #", label, p.text)
		}
	}
	if strings.Join(got, "|") != strings.Join(subs, "|") {
		t.Errorf("%s: subtítulos de columna = %q, want %q", label, got, subs)
	}
	for _, want := range text {
		found := false
		for _, p := range paras {
			if p.text == want && p.style == "" && !p.bold {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: falta el párrafo normal %q en %+v", label, want, paras)
		}
	}
}

var (
	htmlHeadingIDPattern = regexp.MustCompile(`<h[1-6] id="([^"]*)"`)
	sourceLinkPattern    = regexp.MustCompile(`\[([a-z])\]\(#([^)]*)\)`)
)

// Issue #562: una línea "### Notas" en una columna de grid es texto en el
// HTML (no tiene id ni entra a la cuenta de ids únicos) y era un Heading3 con
// marcador en el DOCX, así que [a](#notas) llevaba a la columna en el Word y
// al encabezado de afuera en el HTML. Ahora el DOCX escribe esas líneas como
// subtítulos de columna (negritas, sin marcador ni nivel de esquema): tiene
// un marcador por cada id del HTML, en el mismo orden, y cada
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
				checkColumnSubtitles(t, optsName, xml, tc.subs, tc.text)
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

// Una línea "### {{v}}" de una columna, ya como subtítulo, sustituye su
// variable como la prosa de al lado: un valor de dos líneas queda en dos
// líneas del párrafo, como en el HTML (<br>), no aplanado en una línea como
// en un encabezado.
func TestDOCXGridColumnHeadingLineVariables(t *testing.T) {
	src := "---\ntitle: T\nvariables:\n  v: |\n    uno\n    dos\n---\n\n# Uno\n\n" +
		"::: grid\n::: column\n### A {{v}}\nx {{v}}\n:::\n::: column typed\n### B {{v}}\n\ny {{v}}\n:::\n:::\n"
	xml, _ := generateDocxFromSource(t, src, GeneratorOptions{})
	checkColumnSubtitles(t, "variables", xml, []string{"A uno\ndos", "B uno\ndos"}, []string{"x uno\ndos", "y uno\ndos"})
}

// Un TextElement de una columna tipada cuya primera línea es "### Notas" y
// que trae más líneas: la primera sale como subtítulo y el resto como
// párrafo normal. El parser de hoy nunca deja un "\n" en ese texto (une las
// líneas con espacio), así que esta rama de renderColumnElement solo la usa
// un AST que llega por un --filter; por eso el elemento se arma a mano.
func TestDOCXGridColumnSubtitleFirstLineOfFilteredText(t *testing.T) {
	doc := newTestAST()
	pos := diagnostics.NewPosition(3, 1)
	grid := ast.NewGridElement(pos)
	col := ast.NewColumnElement(pos, "")
	col.Elements = []ast.Element{ast.NewTextElement(pos, "### Notas\nc2")}
	grid.Columns = append(grid.Columns, *col)
	doc.ContentBlocks[0].Elements = append(doc.ContentBlocks[0].Elements, grid)

	output := filepath.Join(t.TempDir(), "filtered.docx")
	if err := New(newTestLogger()).Generate(doc, output, GeneratorOptions{Format: "docx"}); err != nil {
		t.Fatal(err)
	}
	checkColumnSubtitles(t, "--filter", docxDocumentXML(t, output), []string{"Notas"}, []string{"c2"})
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

// Una línea dentro de una cerca de código de una columna cruda es código,
// nunca un subtítulo (columnFenceLines, la regla de cercas de core), y "###"
// seguido solo de espacios es un párrafo tal cual, como en el HTML. Antes el
// "## comentario" de un ```bash salía como subtítulo y "###   " como un
// subtítulo vacío.
func TestDOCXGridColumnFencedLinesAreNotSubtitles(t *testing.T) {
	src := "# Uno\n\n::: grid\n::: column\n```bash\n## comentario\nls\n```\n````md\n```\n### x\n```\n````\n### Notas\n###   \n:::\n:::\n"
	xml, _ := generateDocxFromSource(t, src, GeneratorOptions{})
	var got []string
	for _, p := range docxColumnParagraphs(xml) {
		if p.style != "" {
			continue
		}
		kind := "p"
		if p.bold && p.keepNext {
			kind = "sub"
		}
		got = append(got, kind+":"+strings.TrimSpace(p.text))
	}
	want := []string{"p:```bash", "p:## comentario", "p:ls", "p:```", "p:````md", "p:```", "p:### x", "p:```", "p:````", "sub:Notas", "p:###"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("column paragraphs\n got %q\nwant %q", got, want)
	}
}

// columnFenceLines lee las cercas como internal/fence de core: los mismos
// casos que TestEndAndLines de core, con el cierre corto.
func TestColumnFenceLinesFollowsCoreRule(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want string // una marca por línea: c código, . no
	}{
		{"````md\n```\nx\n```\n````\ntexto", "ccccc."},
		{"````js\nx\n```\ntexto", "ccc."},
		{"```js\nx\ntexto", "ccc"},
		{"~~~js\nx\ntexto", "..."},
		{"~~~js\nx\n~~~~\ntexto", "ccc."},
		{"````\na\n```\nt\n````\nb\n````", "ccc.ccc"},
		{"````\na\n```\nt\n````md\nb\n````", "ccc.ccc"},
		{"````md\n```js\nz\n```\n## x\n````\nt", "cccccc."},
		{"````md\n```\nz\n```\n## x\n````\nt", "cccccc."},
		{"````\na\n```\nt\n```python\nb\n```\nu\n````\nv", "ccc.ccc.cc"},
		{"````\na\n```\nt\n```\nb\n```\nu\n````\nv", "ccc.ccc.cc"},
		// Una ```` sin cierre propio que guarda un bloque completo cierra en el
		// respaldo si llega a otra lámina y su cierre de CommonMark es de una
		// pareja de más abajo (openCut); sin otra lámina en medio, o bien
		// cerrada, sigue siendo CommonMark.
		{"````md\n```py\nx\n```\n---\n````\nb\n````", "cccc.ccc"},
		{"````md\n```py\nx\n```\n## Dos\n````md\nb\n````", "cccc.ccc"},
		{"````md\n```py\nx\n```\nt\n````\nb\n````", "cccccc.c"},
		{"````md\n```py\nx\n```\n````\nt\n````\nb\n````", "ccccc.ccc"},
	} {
		var got strings.Builder
		for _, c := range columnFenceLines(strings.Split(tc.src, "\n")) {
			if c {
				got.WriteByte('c')
			} else {
				got.WriteByte('.')
			}
		}
		if got.String() != tc.want {
			t.Errorf("%q: %s, want %s", tc.src, got.String(), tc.want)
		}
	}
}
