//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mmonterroca/pptxgo/pptx"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Un encabezado `###` y una celda de tabla dicen en el PPTX lo mismo que en
// el HTML de slidelang: el encabezado sin sus `#` (issue #583) y la celda con
// su Markdown inline resuelto (issue #294). El oráculo es el HTML del mismo
// deck, no una cadena escrita a mano.

// pptxTextRuns son los párrafos de un cuerpo de texto del PPTX (un shape o
// una celda), cada uno como sus runs.
type pptxTextRuns struct {
	cell  bool
	paras [][]delimiterRun
}

// pptxSlideRuns lee las runs de cada cuerpo de texto de una lámina, en orden:
// la negrita y la cursiva de su rPr, y el código por la fuente Courier New
// que le pone pptxApplyInlineBase. También comprueba que el XML esté bien
// formado.
func pptxSlideRuns(t *testing.T, data []byte) []pptxTextRuns {
	t.Helper()
	const a = "http://schemas.openxmlformats.org/drawingml/2006/main"
	dec := xml.NewDecoder(bytes.NewReader(data))
	var bodies []pptxTextRuns
	var para []delimiterRun
	var run *delimiterRun
	inCell, inText := false, false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("slide XML is not well formed: %v", err)
		}
		switch tk := tok.(type) {
		case xml.StartElement:
			switch {
			case tk.Name.Local == "tc" && tk.Name.Space == a:
				inCell = true
			case tk.Name.Local == "txBody":
				bodies = append(bodies, pptxTextRuns{cell: inCell})
			case tk.Name.Local == "p" && tk.Name.Space == a:
				para = []delimiterRun{}
			case tk.Name.Local == "r" && tk.Name.Space == a:
				run = &delimiterRun{}
			case tk.Name.Local == "rPr" && run != nil:
				for _, at := range tk.Attr {
					switch at.Name.Local {
					case "b":
						run.bold = at.Value == "1" || at.Value == "true"
					case "i":
						run.italic = at.Value == "1" || at.Value == "true"
					}
				}
			case tk.Name.Local == "latin" && run != nil:
				for _, at := range tk.Attr {
					if at.Name.Local == "typeface" && at.Value == "Courier New" {
						run.code = true
					}
				}
			case tk.Name.Local == "t" && run != nil:
				inText = true
			}
		case xml.EndElement:
			switch {
			case tk.Name.Local == "tc" && tk.Name.Space == a:
				inCell = false
			case tk.Name.Local == "r" && tk.Name.Space == a && run != nil:
				para = append(para, *run)
				run = nil
			case tk.Name.Local == "p" && tk.Name.Space == a && para != nil:
				b := &bodies[len(bodies)-1]
				b.paras = append(b.paras, para)
				para = nil
			case tk.Name.Local == "t":
				inText = false
			}
		case xml.CharData:
			if inText && run != nil {
				run.text += string(tk)
			}
		}
	}
	return bodies
}

// pptxCellRuns son las runs de cada celda de la lámina, en orden de fila.
func pptxCellRuns(t *testing.T, data []byte) [][]delimiterRun {
	t.Helper()
	var cells [][]delimiterRun
	for _, b := range pptxSlideRuns(t, data) {
		if !b.cell {
			continue
		}
		var runs []delimiterRun
		for _, p := range b.paras {
			runs = append(runs, p...)
		}
		cells = append(cells, mergeRuns(runs))
	}
	return cells
}

var (
	htmlCellRe    = regexp.MustCompile(`(?s)<(th|td)\b[^>]*>(.*?)</(?:th|td)>`)
	htmlHeadingRe = regexp.MustCompile(`(?s)<h([3-6]) id="[^"]*">(.*?)</h[3-6]>`)
	htmlSpanRe    = regexp.MustCompile(`</?span\b[^>]*>`)
	htmlKbdRe     = regexp.MustCompile(`</?kbd\b[^>]*>`)
)

// htmlInlineRuns son las runs de un fragmento de HTML inline: negrita,
// cursiva y código. Un <span> (token de clase o idioma) no cambia esos
// formatos y se quita; un <kbd> es código, como lo escribe el PPTX
// (pptxSpanTokenStyle). ok es false si queda otra etiqueta (<a>, <mark>,
// <del>), cuyo formato el PPTX no tiene.
func htmlInlineRuns(s string) ([]delimiterRun, bool) {
	s = htmlSpanRe.ReplaceAllString(strings.TrimSpace(s), "")
	s = htmlKbdRe.ReplaceAllStringFunc(s, func(tag string) string {
		if strings.HasPrefix(tag, "</") {
			return "</code>"
		}
		return "<code>"
	})
	return htmlRuns(s)
}

// withBold pone en negrita cada run: así se ve una celda <th> y un <hN>.
func withBold(runs []delimiterRun) []delimiterRun {
	out := make([]delimiterRun, len(runs))
	for i, r := range runs {
		r.bold = true
		out[i] = r
	}
	return mergeRuns(out)
}

// pptxBuildHTMLAndSlide genera el HTML y el PPTX de doc y devuelve el HTML y
// la primera lámina.
func pptxBuildHTMLAndSlide(t *testing.T, doc *ast.AST) (string, []byte) {
	t.Helper()
	dir := t.TempDir()
	for _, format := range []string{"html", "pptx"} {
		if err := New(util.NewNoop()).GenerateWithOptions(doc, format, dir, GeneratorOptions{AssetRoot: dir, EmbedAssets: true}, renderer.NewDefaultRenderContext()); err != nil {
			t.Fatalf("%s: %v", format, err)
		}
	}
	page, err := os.ReadFile(filepath.Join(dir, "deck.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(page), pptxZipParts(t, filepath.Join(dir, "deck.pptx"))["ppt/slides/slide1.xml"]
}

func sameRuns(got, want []delimiterRun) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

const pptxCellsDeck = "---\ntitle: T\nmode: flex\n---\n\n## Tabla\n\n" +
	"| Col `a` | **B** y *c* | `h*1*` |\n" +
	"|---|---|---|\n" +
	"| `42` | *cursiva* y **negrita** | c \\*c\\* y \\=\\= |\n" +
	"| celda [x]{.danger} | otra [Ctrl]{.kbd} | dice [bonjour]{lang=fr} |\n" +
	"| **[b]{.success}** | `[c]{.info}` | **a** *b* `c` d |\n" +
	"|  | sin formato | 2 * 3 * 4 |\n"

// La celda dice en el PPTX lo mismo que en el HTML, por las dos rutas de la
// tabla: la vista plana Headers/Rows y la de Cells (aquí con una celda de
// encabezado de fila, que activa esa ruta sin cambiar la grilla).
func TestPPTXTableCells_InlineLikeHTML(t *testing.T) {
	for _, structured := range []bool{false, true} {
		doc := parseSlideLang(t, pptxCellsDeck)
		table, ok := doc.ContentBlocks[0].Elements[0].(*ast.TableElement)
		if !ok {
			t.Fatalf("the deck does not start with a table: %#v", doc.ContentBlocks[0].Elements)
		}
		if structured {
			table.Cells[1][0].IsHeader = true
			table.Cells[1][0].Scope = "row"
			if !pptxTableUsesCellStructure(table) {
				t.Fatal("the table does not take the Cells path")
			}
		}
		page, slide := pptxBuildHTMLAndSlide(t, doc)

		htmlCells := htmlCellRe.FindAllStringSubmatch(page, -1)
		pptxCells := pptxCellRuns(t, slide)
		if len(htmlCells) != len(pptxCells) || len(htmlCells) != 15 {
			t.Fatalf("structured=%v: %d cells in the HTML, %d in the PPTX, want 15", structured, len(htmlCells), len(pptxCells))
		}
		for i, m := range htmlCells {
			want, ok := htmlInlineRuns(m[2])
			if !ok {
				t.Fatalf("structured=%v: cell %d has a tag this test does not read: %q", structured, i, m[2])
			}
			if m[1] == "th" {
				want = withBold(want)
			}
			if !sameRuns(pptxCells[i], want) {
				t.Errorf("structured=%v: cell %d\n  PPTX %+v\n  HTML %+v (%q)", structured, i, pptxCells[i], want, m[2])
			}
		}
	}
}

// La tabla de delimitadores de core por una celda: las runs de cada celda son
// las que dice el HTML de core para esa fuente, igual que en un párrafo.
func TestPPTXTableCells_MatchCoreDelimiterTable(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	table := ast.NewTableElement(pos)
	table.Headers = []string{"h"}
	var want [][]delimiterRun
	for _, tc := range loadDelimiterTable(t) {
		if tc.Kind == "regression" {
			continue
		}
		runs, ok := htmlRuns(tc.HTML)
		if !ok {
			continue
		}
		table.Rows = append(table.Rows, []string{tc.Src})
		want = append(want, runs)
	}
	block := ast.NewContentBlock(pos, "content")
	block.Title = "Tabla"
	block.Elements = []ast.Element{table}
	doc := &ast.AST{ContentBlocks: []ast.ContentBlock{*block}, FilePath: "test.slidelang"}

	dir := t.TempDir()
	if err := New(util.NewNoop()).generatePPTX(doc, dir, GeneratorOptions{AssetRoot: dir}); err != nil {
		t.Fatal(err)
	}
	cells := pptxCellRuns(t, pptxZipParts(t, filepath.Join(dir, "test.pptx"))["ppt/slides/slide1.xml"])
	if len(cells) != len(want)+1 {
		t.Fatalf("%d cells, want %d", len(cells), len(want)+1)
	}
	for i, w := range want {
		if got := cells[i+1]; !sameRuns(got, w) {
			t.Errorf("%q: runs %+v, want %+v", table.Rows[i][0], got, w)
		}
	}
}

// Una celda vacía conserva su run vacío y una celda sin formato sale en un
// solo run, como antes, también con un token desconocido o un span de idioma
// inválido, que salen literales: el arreglo no cambia el PPTX de una tabla
// sin formato.
func TestPPTXTableCells_PlainCellsUnchanged(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	table := ast.NewTableElement(pos)
	table.Headers = []string{"H", "", "h [y]{.inventado} b"}
	table.Rows = [][]string{{"", "c", "[z]{lang=!!} c \\*d\\*"}}
	block := ast.NewContentBlock(pos, "content")
	block.Title = "Tabla"
	block.Elements = []ast.Element{table}
	doc := &ast.AST{ContentBlocks: []ast.ContentBlock{*block}, FilePath: "test.slidelang"}
	dir := t.TempDir()
	if err := New(util.NewNoop()).generatePPTX(doc, dir, GeneratorOptions{AssetRoot: dir}); err != nil {
		t.Fatal(err)
	}
	slide := zipEntryContent(t, filepath.Join(dir, "test.pptx"), "ppt/slides/slide1.xml")
	header := regexp.MustCompile(`<a:r>\s*<a:rPr b="1"></a:rPr>\s*<a:t xml:space="preserve">H</a:t>\s*</a:r>`)
	emptyHeader := regexp.MustCompile(`<a:r>\s*<a:rPr b="1"></a:rPr>\s*<a:t xml:space="preserve"></a:t>\s*</a:r>`)
	empty := regexp.MustCompile(`<a:p>\s*<a:r>\s*<a:t xml:space="preserve"></a:t>\s*</a:r>\s*</a:p>`)
	token := regexp.MustCompile(`<a:r>\s*<a:rPr b="1"></a:rPr>\s*<a:t xml:space="preserve">h \[y\]\{\.inventado\} b</a:t>\s*</a:r>`)
	lang := regexp.MustCompile(`<a:p>\s*<a:r>\s*<a:t xml:space="preserve">\[z\]\{lang=!!\} c \*d\*</a:t>\s*</a:r>\s*</a:p>`)
	for _, re := range []*regexp.Regexp{header, emptyHeader, empty, token, lang} {
		if !re.MatchString(slide) {
			t.Errorf("plain cell changed, %s not found:\n%s", re, slide)
		}
	}
}

const pptxHeadingsDeck = "---\ntitle: T\nmode: flex\n---\n\n## Lámina\n\n" +
	"### Un **subtítulo** con `code` y *cursiva*\n\n" +
	"Texto.\n\n" +
	"#### Cuatro [hola]{lang=es}\n\n" +
	"##### Cinco \\*literal\\*\n\n" +
	"###### Seis\n"

// Un encabezado de subsección sale sin sus `#` y en negrita, con el formato
// inline del <hN> del HTML, en los niveles 3 a 6.
func TestPPTXHeadings_LikeHTML(t *testing.T) {
	page, slide := pptxBuildHTMLAndSlide(t, parseSlideLang(t, pptxHeadingsDeck))
	headings := htmlHeadingRe.FindAllStringSubmatch(page, -1)
	if len(headings) != 4 {
		t.Fatalf("%d in-slide headings in the HTML, want 4", len(headings))
	}
	var paras [][]delimiterRun
	for _, b := range pptxSlideRuns(t, slide) {
		for _, p := range b.paras {
			paras = append(paras, mergeRuns(p))
		}
	}
	for _, m := range headings {
		want, ok := htmlInlineRuns(m[2])
		if !ok {
			t.Fatalf("h%s has a tag this test does not read: %q", m[1], m[2])
		}
		want = withBold(want)
		found := false
		for _, p := range paras {
			if sameRuns(p, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("h%s %q: no paragraph of the slide has the runs %+v\n%+v", m[1], m[2], want, paras)
		}
	}
	for _, p := range paras {
		if len(p) > 0 && strings.HasPrefix(p[0].text, "#") {
			t.Errorf("a heading kept its marks: %+v", p)
		}
	}
}

// El mismo encabezado por la forma tipada (typed-headings-v1), llamando a
// generatePPTX sin bajar el AST: el PPTX es el de la forma legada.
func TestPPTXHeadings_TypedSameAsLegacy(t *testing.T) {
	legacy := parseSlideLang(t, pptxHeadingsDeck)
	typed := parseSlideLang(t, strings.Replace(pptxHeadingsDeck, "mode: flex\n", "mode: flex\nast_capabilities: [typed-headings-v1]\n", 1))
	if _, ok := typed.ContentBlocks[0].Elements[0].(*ast.HeadingElement); !ok {
		t.Fatalf("the typed deck has no typed heading: %#v", typed.ContentBlocks[0].Elements[0])
	}
	build := func(doc *ast.AST) []byte {
		dir := t.TempDir()
		doc.FilePath = "test.slidelang"
		if err := New(util.NewNoop()).generatePPTX(doc, dir, GeneratorOptions{AssetRoot: dir}); err != nil {
			t.Fatal(err)
		}
		return pptxZipParts(t, filepath.Join(dir, "test.pptx"))["ppt/slides/slide1.xml"]
	}
	if got, want := build(typed), build(legacy); !bytes.Equal(got, want) {
		t.Errorf("typed headings differ from legacy:\n%s\n---\n%s", got, want)
	}
}

// La rama *ast.HeadingElement de pptxAddElement, que GenerateWithOptions no
// alcanza porque baja antes los encabezados tipados: un encabezado tipado
// sale como el legado, sin sus `#` y en negritas.
func TestPPTXAddElement_TypedHeadingBranch(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	write := func(elem ast.Element) []pptxTextRuns {
		p := pptx.New()
		s := p.AddSlide(pptx.WithLayout(pptx.LayoutTitleAndContent))
		New(util.NewNoop()).pptxAddElement(s, elem, pptxContentTopEMU, GeneratorOptions{}, nil, &pptxKrokiContext{}, &pptxRichContext{})
		path := filepath.Join(t.TempDir(), "h.pptx")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Save(f); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		return pptxSlideRuns(t, pptxZipParts(t, path)["ppt/slides/slide1.xml"])
	}
	typed := ast.NewHeadingElement(pos, 3, "Un **sub** con `c`", "un-sub")
	got := write(typed)
	want := []delimiterRun{{text: "Un sub con ", bold: true}, {text: "c", bold: true, code: true}}
	var found bool
	for _, b := range got {
		for _, p := range b.paras {
			if sameRuns(mergeRuns(p), want) {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("the typed heading is not a bold paragraph without its marks: %+v", got)
	}
	if legacy := write(renderer.LegacyHeadingElement(typed)); !equalTextRuns(got, legacy) {
		t.Errorf("typed %+v, legacy %+v", got, legacy)
	}
}

func equalTextRuns(a, b []pptxTextRuns) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].cell != b[i].cell || len(a[i].paras) != len(b[i].paras) {
			return false
		}
		for j := range a[i].paras {
			if !sameRuns(a[i].paras[j], b[i].paras[j]) {
				return false
			}
		}
	}
	return true
}

// Una celda con solo un token de color o un span de idioma no es una celda
// sin formato: lleva su color y su idioma, como en la prosa.
func TestPPTXTableCells_ColorAndLangOnly(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	table := ast.NewTableElement(pos)
	table.Headers = []string{"h"}
	table.Rows = [][]string{{"[x]{.danger}"}, {"[hola]{lang=fr}"}, {"[u]{.underline}"}, {"[g]{.large}"}}
	block := ast.NewContentBlock(pos, "content")
	block.Title = "Tabla"
	block.Elements = []ast.Element{table}
	doc := &ast.AST{ContentBlocks: []ast.ContentBlock{*block}, FilePath: "test.slidelang"}
	dir := t.TempDir()
	if err := New(util.NewNoop()).generatePPTX(doc, dir, GeneratorOptions{AssetRoot: dir}); err != nil {
		t.Fatal(err)
	}
	slide := zipEntryContent(t, filepath.Join(dir, "test.pptx"), "ppt/slides/slide1.xml")
	for _, re := range []*regexp.Regexp{
		regexp.MustCompile(`<a:rPr>\s*<a:solidFill>\s*<a:srgbClr val="EF4444"></a:srgbClr>\s*</a:solidFill>\s*</a:rPr>\s*<a:t xml:space="preserve">x</a:t>`),
		regexp.MustCompile(`<a:rPr lang="fr"></a:rPr>\s*<a:t xml:space="preserve">hola</a:t>`),
		regexp.MustCompile(`<a:rPr u="sng"></a:rPr>\s*<a:t xml:space="preserve">u</a:t>`),
		regexp.MustCompile(`<a:rPr sz="2250"></a:rPr>\s*<a:t xml:space="preserve">g</a:t>`),
	} {
		if !re.MatchString(slide) {
			t.Errorf("cell format %s not found:\n%s", re, slide)
		}
	}
}
