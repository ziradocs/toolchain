// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// Un comentario, una definición o un item que sólo tenía un comentario no dejan
// un párrafo vacío en el .docx: el mismo documento sin ellos da el mismo XML.
func TestDOCXCommentsLeaveNothing(t *testing.T) {
	for with, without := range map[string]string{
		"# S\n\nuno\n\n<!-- nota -->\n\ndos\n":                  "# S\n\nuno\n\ndos\n",
		"# S\n\n- uno\n- <!-- nota -->\n- dos\n":                "# S\n\n- uno\n- dos\n",
		"# S\n\nuno <!-- nota --> dos\n":                        "# S\n\nuno dos\n",
		"# S\n\n> uno\n>\n> <!-- nota -->\n":                    "# S\n\n> uno\n",
		"# S\n\n> <!-- nota -->\n\nuno\n":                       "# S\n\nuno\n",
		"# S\n\n| A |\n|---|\n| <!-- nota --> |\n":              "# S\n\n| A |\n|---|\n|  |\n",
		"# S\n\n[uno](https://example.com)\n":                   "# S\n\n[uno][1]\n\n[1]: https://example.com\n",
		"# S <!-- nota -->\n\n## T <!-- nota -->\n\nuno\n":      "# S\n\n## T\n\nuno\n",
		"# S\n\n:::tip\n<!-- nota -->\n\nuno\n:::\n":            "# S\n\n:::tip\nuno\n:::\n",
		"# S\n\n- [x] uno <!-- nota -->\n- [ ] <!-- nota -->\n": "# S\n\n- [x] uno\n",
	} {
		got := docxDocumentXML(t, buildDOCXFile(t, parseInline(t, with)))
		if want := docxDocumentXML(t, buildDOCXFile(t, parseInline(t, without))); got != want {
			t.Errorf("%q no da lo mismo que %q", with, without)
		}
	}
}

// El salto forzado y el <br> son un w:br, también dentro de un hipervínculo,
// donde docxgo no parte el texto.
func TestDOCXLineBreaks(t *testing.T) {
	xml := docxDocumentXML(t, buildDOCXFile(t, parseInline(t, "# S\n\nuno\\\ndos [tres<br>cuatro](https://example.com) cinco<br>seis\n")))
	if got := strings.Count(xml, "<w:br"); got != 3 {
		t.Errorf("%d w:br, want 3", got)
	}
	if m := regexp.MustCompile(`<w:t[^>]*>[^<]*\n[^<]*</w:t>`).FindString(xml); m != "" {
		t.Errorf("quedó un salto dentro de un w:t: %q", m)
	}
}

// El índice y los metadatos llevan el título en texto plano y en una línea; los
// ids no cambian por la marca.
func TestDOCXTitlesInTOCAndMetadata(t *testing.T) {
	doc := parseInline(t, "---\ntitle: \"Plan *anual*<br>2027 &amp; metas\"\n---\n\nVer [uno](#uno-dos).\n\n# Uno **dos**\n\n## La *guía*<br>[breve](https://example.com) ![logo](https://example.com/a.png)\n\n# Cierre <!-- nota --> `x`\n\nFin.\n")
	path := filepath.Join(t.TempDir(), "d.docx")
	if err := New(newTestLogger()).Generate(doc, path, GeneratorOptions{Format: "docx", TOC: true}); err != nil {
		t.Fatal(err)
	}
	xml := html.UnescapeString(docxDocumentXML(t, path))
	for _, entry := range []string{"Uno dos", "La guía breve", "Cierre x"} {
		if !regexp.MustCompile(`<w:t[^>]*>\s*` + entry + `\s*</w:t>`).MatchString(xml) {
			t.Errorf("falta la entrada %q del índice", entry)
		}
	}
	if core := html.UnescapeString(docxZipPart(t, path, "docProps/core.xml")); !strings.Contains(core, "<dc:title>Plan anual 2027 & metas</dc:title>") {
		t.Errorf("dc:title: %s", core)
	}
	if !strings.Contains(xml, `<w:hyperlink w:anchor="_Toc`) {
		t.Error("el vínculo interno no llegó a la sección")
	}
}

// El título del documento lleva sus formatos y su salto.
func TestDOCXDocumentTitleFormats(t *testing.T) {
	doc := parseInline(t, "---\ntitle: \"Plan *anual*<br>2027 &amp; metas\"\n---\n\n# Uno\n\nx\n")
	blocks := docxDocBlocks(t, buildDOCXFile(t, doc))
	if got, want := blocks[0].text(), "Plan anual\n2027 & metas"; got != want {
		t.Errorf("título %q, want %q", got, want)
	}
	if !blocks[0][1].italic || blocks[0][0].italic {
		t.Errorf("título %v", blocks[0])
	}
}

// Un # igual al título del front matter sigue siendo el título aunque lleve un
// comentario o marcas.
func TestDOCXTitleHeadingWithMarks(t *testing.T) {
	for _, heading := range []string{"# Informe **anual**", "# Informe anual <!-- nota -->"} {
		blocks := docxDocBlocks(t, buildDOCXFile(t, parseInline(t, "---\ntitle: Informe **anual**\n---\n\n"+heading+"\n\nx\n")))
		if len(blocks) != 2 {
			t.Errorf("%s: %v, want el título una vez y el párrafo", heading, blocks)
		}
	}
	// También si lo que comparten es un valor con backticks.
	if blocks := docxDocBlocks(t, buildDOCXFile(t, parseInline(t, "---\ntitle: \"{{v}} x\"\nvariables:\n  v: \"`a` *b*\"\n---\n\n# {{v}} x\n\nx\n"))); len(blocks) != 2 || blocks[0].text() != "`a` b x" {
		t.Errorf("con un valor: %v", blocks)
	}
}

// Un encabezado sin su fuente (un --filter lo cambió, o el AST vino de JSON)
// también lleva su salto, su resaltado y su liga.
func TestDOCXHeadingFromHTML(t *testing.T) {
	h := ast.NewRawHTMLTextElement(diagnostics.NewPosition(1, 1), `<h2 id="a">uno<br><mark>dos</mark> <a href="https://example.com/a">tres</a></h2>`)
	h.Level = 2
	blocks := docxDocBlocks(t, buildDOCXFile(t, astWithElements(h)))
	last := blocks[len(blocks)-1]
	if last.text() != "uno\ndos tres" {
		t.Fatalf("encabezado %v", last)
	}
	marked, linked := "", ""
	for _, s := range last {
		if s.mark {
			marked += s.text
		}
		if s.dest == "https://example.com/a" {
			linked += s.text
		}
	}
	if marked != "dos" || linked != "tres" {
		t.Errorf("resaltado %q, liga %q", marked, linked)
	}
}

// Los campos que el HTML muestra sin marcas salen con sus entidades y escapes
// resueltos y sin comentarios.
func TestDOCXPlainFields(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	table := ast.NewTableElement(pos)
	table.Headers, table.Rows = []string{"A"}, [][]string{{"1"}}
	table.Caption = `Ventas &amp; costos \# 1<!-- nota -->`
	quote := ast.NewQuoteElement(pos, "x")
	quote.Author, quote.Source = "Ana &amp; Luis", `Acta \#2`
	texts := ""
	for _, b := range docxDocBlocks(t, buildDOCXFile(t, astWithElements(table, quote))) {
		texts += b.text() + "|"
	}
	for _, want := range []string{"Ventas & costos # 1|", "— Ana & Luis, Acta #2|"} {
		if !strings.Contains(texts, want) {
			t.Errorf("falta %q en %q", want, texts)
		}
	}
}

// Un aviso de tipo note tiene su etiqueta, como los demás, en Word y en
// Markdown.
func TestNoteCalloutLabel(t *testing.T) {
	for lang, want := range map[string]string{"es": "Nota", "en": "Note", "pt-BR": "Nota", "fr": "Note", "de": "Hinweis", "it": "Nota", "ca": "Nota", "nl": "Opmerking"} {
		for _, body := range []string{"> [!NOTE]\n> Hola.\n", ":::note\nHola.\n:::\n"} {
			src := "---\ntitle: D\nlang: " + lang + "\n---\n\n# S\n\n" + body
			blocks := docxDocBlocks(t, buildDOCXFile(t, parseInline(t, src)))
			last := blocks[len(blocks)-1]
			if last.text() != want+": Hola." || !last[0].bold {
				t.Errorf("%s: DOCX %v", lang, last)
			}
			if md := markdownOf(t, src); !strings.Contains(md, "**"+strings.ToUpper(want)+": **") {
				t.Errorf("%s: Markdown %q", lang, md)
			}
		}
	}
	// Con título propio no lleva etiqueta.
	blocks := docxDocBlocks(t, buildDOCXFile(t, parseInline(t, "# S\n\n:::note Ojo\nHola.\n:::\n")))
	if got := blocks[len(blocks)-2].text(); got != "Ojo" {
		t.Errorf("título %q", got)
	}
}

func markdownOf(t *testing.T, src string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "d.md")
	if err := New(newTestLogger()).Generate(parseInline(t, src), out, GeneratorOptions{Format: "markdown", TOC: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// La salida Markdown conserva las marcas, y la línea que sigue a un salto queda
// dentro de su item.
func TestMarkdownKeepsLineBreaks(t *testing.T) {
	md := markdownOf(t, "# Uno <!-- nota -->\n\n## Dos<br>*tres*\n\n- a\\\n  b\n  1. c\\\n     d\n\n- [ ] e\\\n  f\n")
	for _, want := range []string{"- [Uno](#uno)\n", "# Uno\n", "Dos<br>tres", "- a\\\n  b\n", "  1. c\\\n     d\n", "- [ ] e\\\n  f\n"} {
		if !strings.Contains(md, want) {
			t.Errorf("falta %q en\n%s", want, md)
		}
	}
}

// Las líneas de una cita y las de un item se juntan con un salto de línea sólo
// después de un salto forzado.
func TestSplitBodyHardBreak(t *testing.T) {
	items := splitBody("- a\\\n  b\n  c")[0].items
	if got, want := items[0].text, "a\\\nb c"; got != want {
		t.Errorf("item %q, want %q", got, want)
	}
	if got, want := strings.Join(hardBreakLines([]string{"a\\", " b", "c", "d\\", ""}), "|"), "a\\\nb|c|d\\|"; got != want {
		t.Errorf("líneas %q, want %q", got, want)
	}
}

// Una tarea en una lista de viñetas lleva su casilla en vez de la viñeta; en
// una numerada, después del número.
func TestDOCXTaskInList(t *testing.T) {
	path := buildDOCXFile(t, parseInline(t, "# S\n\n- uno\n  - [ ] dos\n  - [x] tres\n  - cuatro\n"))
	checkListItems(t, path, []wantListItem{
		{"uno", 0, "bullet", 1}, {"☐ dos", 1, "none", 1}, {"☑ tres", 1, "none", 1}, {"cuatro", 1, "bullet", 1},
	})
	points := ast.NewPointsElement(diagnostics.NewPosition(1, 1))
	points.ListType = "ordered"
	points.Items = []ast.PointItem{{Content: "uno"}, {Content: "[x] dos", Task: true}, {Content: "[x] tres"}}
	checkListItems(t, buildDOCXFile(t, astWithElements(points)), []wantListItem{
		{"uno", 0, "decimal", 1}, {"☑ dos", 0, "decimal", 1}, {"[x] tres", 0, "decimal", 1},
	})
}

// El resaltado se lee en un tema de texto claro: el amarillo no cambia.
func TestDOCXHighlightContrast(t *testing.T) {
	g := newInlineTestGenerator(t)
	for ink, want := range map[string]string{"1F2937": "1F2937", "F5F5F5": "000000"} {
		g.style.TextColor = ink
		p, err := g.doc.AddParagraph()
		if err != nil {
			t.Fatal(err)
		}
		if err := g.renderInlineMarkdown(p, "==a=="); err != nil {
			t.Fatal(err)
		}
		if got := p.Runs()[0].Color(); got != g.parseColor(want) {
			t.Errorf("texto %s: resaltado en %v, want %s", ink, got, want)
		}
	}
	// En un encabezado de tabla queda el color del texto, no el de la fila.
	g.style.TextColor, g.style.TableHeaderBg, g.style.TableHeaderColor = "1F2937", "1E3A5F", "FFFFFF"
	table := ast.NewTableElement(diagnostics.NewPosition(1, 1))
	table.Headers, table.Rows = []string{"uno ==dos=="}, [][]string{{"tres"}}
	if err := g.renderTable(g.doc, table); err != nil {
		t.Fatal(err)
	}
	row, err := g.doc.Tables()[0].Row(0)
	if err != nil {
		t.Fatal(err)
	}
	cell, err := row.Cell(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range cell.Paragraphs()[0].Runs() {
		want := "FFFFFF"
		if r.Text() == "dos" {
			want = "1F2937"
		}
		if got := r.Color(); got != g.parseColor(want) {
			t.Errorf("encabezado %q en %v, want %s", r.Text(), got, want)
		}
	}
}

// El costo crece con el largo del texto: 32,000 marcas en una línea tardan
// décimas de segundo, y con un recorrido cuadrático serían muchos segundos.
func TestDOCXInlineCostIsLinear(t *testing.T) {
	for name, unit := range map[string]string{
		"comentarios": "a <!-- b --> ", "abiertos": "<!-- a ", "saltos": "a<br>b\\\n", "ligas sueltas": "https://example.com/a_b ",
		"corchetes": "[a [b ", "cerrados": "a] b] ", "ligas": "[a [b] c](https://example.com/x) ", "marcas": "==a **b *c ", "entidades": "&amp;&nada; ",
		"escapes": "\\[\\*", "ligas en una etiqueta": "[a <https://example.com/x> ", "destinos": "](https://example.com",
	} {
		text := strings.Repeat(unit, 32000)
		if d := parseTime(text, 2); d > 3*time.Second {
			t.Errorf("%s: %v con %d bytes", name, d, len(text))
		}
	}
	quote := strings.Repeat("uno\n> dos\n\n", 2000)
	start := time.Now()
	quoteBlocks(quote, 1)
	if d := time.Since(start); d > time.Second {
		t.Errorf("una cita de %d bytes tardó %v", len(quote), d)
	}
}
