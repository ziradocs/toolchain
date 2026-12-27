// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"html"
	"regexp"
	"slices"
	"strings"
	"testing"

	docx "github.com/mmonterroca/docxgo/v2"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

var (
	strikeRunPattern  = regexp.MustCompile(`(?s)<w:r>.*?</w:r>|<w:r [^>]*>.*?</w:r>`)
	strikeTextPattern = regexp.MustCompile(`(?s)<w:t(?: [^>]*)?>(.*?)</w:t>`)
	strikeTagPattern  = regexp.MustCompile(`<[^>]+>`)
	strikeDelPattern  = regexp.MustCompile(`(?s)<del>(.*?)</del>`)
)

// docxStrikeText devuelve el texto de las runs tachadas de xml y el de todas.
func docxStrikeText(xml string) (struck, all string) {
	var s, a strings.Builder
	for _, run := range strikeRunPattern.FindAllString(xml, -1) {
		for _, m := range strikeTextPattern.FindAllStringSubmatch(run, -1) {
			text := html.UnescapeString(m[1])
			a.WriteString(text)
			if strings.Contains(run, "<w:strike") {
				s.WriteString(text)
			}
		}
	}
	return s.String(), a.String()
}

// htmlStrikeText es lo mismo para el HTML de una línea, el de core.
func htmlStrikeText(line string) (struck, all string) {
	out := renderer.ProcessInlineMarkdownSecureLine(line)
	var s strings.Builder
	for _, m := range strikeDelPattern.FindAllStringSubmatch(out, -1) {
		s.WriteString(html.UnescapeString(strikeTagPattern.ReplaceAllString(m[1], "")))
	}
	return s.String(), html.UnescapeString(strikeTagPattern.ReplaceAllString(out, ""))
}

// assertNoStrikeMarks falla si text trae un carácter de control. El .docx los
// escribe como U+FFFD: XML no los admite.
func assertNoStrikeMarks(t *testing.T, text string) {
	t.Helper()
	for _, mark := range []string{"\x01", "\x02", "\ufffd", "%01", "%02"} {
		if strings.Contains(text, mark) {
			t.Errorf("quedó una marca interna en %q", text)
			return
		}
	}
}

func strikeDOCX(t *testing.T, source string) string {
	t.Helper()
	return docxDocumentXML(t, buildDOCXFile(t, parseDocLang(t, source)))
}

func TestDOCXStrikeMatchesHTML(t *testing.T) {
	cases := []string{
		"a ~~Marzo~~ b",
		"~~uno~~ y ~~dos~~",
		"~~**negrita**~~ y **~~negrita~~**",
		"**a ~~b~~ c** y ~~a **b** c~~",
		"~~*cursiva*~~ y *~~cursiva~~* y *a ~~b~~ c*",
		"***~~bi~~***",
		"~~`codigo`~~ y ~~a `b` c~~",
		"`~~codigo~~` y ~~a `~~` b~~",
		"[~~liga~~](http://a.com) y ~~[liga](http://a.com)~~",
		"**[~~liga~~](http://a.com)**",
		"[n ~~o](http://a.com) p~~",
		"**a ~~x** y~~",
		"a*b ~~c*d~~",
		"~~a [sp~~]{.kbd}",
		"[~~kbd~~]{.kbd} y ~~[kbd]{.kbd}~~",
		"[~~lang~~]{lang=fr} y ~~[lang]{lang=fr}~~",
		"[~~mal~~]{lang=es_MX} y ~~[mal]{lang=es_MX}~~",
		"==x ~~y== z~~",
		"~~a ==b~~ c== d",
		`\~\~escapado\~\~`,
		`~~a \~ b~~`,
		"[u](http://a.com/~~v~~) [t](http://a.com \"~~t~~\")",
		"http://a.com/~~u~~",
		"~~sin cerrar",
		"~uno~",
		"~~ con espacios ~~",
		"~~cierra con espacio ~~",
		"~~~q~~~",
		"~~~~",
		"~~ñandú 😀 é~~",
		"~~<b> & \"c\"~~",
		"~~x **a~~ y**b** z",
		"~~x *a~~ y*b* z",
		"[a](http://a.com/~~x) y~~",
	}
	for _, line := range cases {
		t.Run(line, func(t *testing.T) {
			wantStruck, wantAll := htmlStrikeText(line)
			xml := strikeDOCX(t, "# S\n\n"+line+"\n")
			struck, all := docxStrikeText(xml)
			if struck != wantStruck {
				t.Errorf("tachado = %q, HTML %q", struck, wantStruck)
			}
			// "S" es el encabezado. Otros marcadores (==, ***) ya difieren
			// del HTML, así que solo se cuentan las virgulillas.
			if got, want := strings.Count(all, "~"), strings.Count(wantAll, "~"); got != want {
				t.Errorf("virgulillas = %d en %q, HTML %d en %q", got, all, want, wantAll)
			}
			assertNoStrikeMarks(t, all)
		})
	}
}

// En cada lugar donde el DOCX escribe Markdown en línea.
func TestDOCXStrikeContexts(t *testing.T) {
	cases := map[string]string{
		"parrafo":          "~~x~~",
		"viñeta":           "- ~~x~~",
		"numerada":         "2. **Certificación.** ~~x~~ Abril.",
		"tarea":            "- [x] ~~x~~",
		"cita":             "> ~~x~~",
		"bloque":           ":::info\n~~x~~\n:::",
		"lista en bloque":  ":::warning\n- ~~x~~\n:::",
		"encabezado":       "## ~~x~~",
		"encabezado 3":     "### a ~~x~~",
		"celda":            "| A |\n|---|\n| ~~x~~ |",
		"encabezado tabla": "| ~~x~~ |\n|---|\n| a |",
		"columna":          ":::grid\n::: column\n~~x~~\n:::\n:::",
		"subtitulo":        ":::grid\n::: column\n### ~~x~~\n:::\n:::",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			struck, all := docxStrikeText(strikeDOCX(t, "# S\n\n"+source+"\n"))
			if struck != "x" {
				t.Errorf("tachado = %q, want x (texto %q)", struck, all)
			}
			if strings.Contains(all, "~") {
				t.Errorf("quedaron virgulillas en %q", all)
			}
		})
	}
}

// El valor de una variable se tacha con el texto que lo rodea.
func TestDOCXStrikeVariables(t *testing.T) {
	xml := strikeDOCX(t, "---\nvariables:\n  mes: Marzo\n---\n\n# S\n\n~~{{mes}}~~\n\n## ~~{{mes}}~~ fin\n")
	if struck, all := docxStrikeText(xml); struck != "MarzoMarzo" || strings.Contains(all, "~") {
		t.Errorf("tachado = %q, texto %q", struck, all)
	}
}

// Un bloque de código no se toca.
func TestDOCXStrikeCodeBlock(t *testing.T) {
	struck, all := docxStrikeText(strikeDOCX(t, "# S\n\n```\n~~x~~\n```\n"))
	if struck != "" || !strings.Contains(all, "~~x~~") {
		t.Errorf("tachado = %q, texto %q", struck, all)
	}
}

// El índice y los marcadores salen del texto sin tachado, y el título del
// frontmatter se tacha como el del HTML.
func TestDOCXStrikeHeadingsTOC(t *testing.T) {
	doc := parseDocLang(t, "---\ntitle: \"Plan ~~T1~~\"\n---\n\n# S\n\n## Sub ~~h2~~ fin\n\n[ir](#sub-h2-fin)\n")
	parts := docxXMLParts(t, doc, GeneratorOptions{TOC: true})
	xml := parts["word/document.xml"]
	struck, all := docxStrikeText(xml)
	if struck != "T1h2" || strings.Contains(all, "~") {
		t.Errorf("tachado = %q, texto %q", struck, all)
	}
	if !strings.Contains(xml, `w:anchor="`) || strings.Contains(xml, "del&gt;") {
		t.Errorf("vínculo o índice sin destino limpio")
	}
}

// El alt de una imagen que no se inserta va sin las marcas, como en el HTML.
func TestDOCXStrikeImageAlt(t *testing.T) {
	_, all := docxStrikeText(strikeDOCX(t, "# S\n\nver ![~~alt~~](https://example.com/a.png) aquí\n"))
	if !strings.Contains(all, "ver alt aquí") {
		t.Errorf("texto %q", all)
	}
}

// Los anchos de columna se miden sin los ~~ que no se ven.
func TestDOCXStrikeTableWidths(t *testing.T) {
	if got := docxHeaderText("~~a **b**~~ [~~c~~](u) `~~d~~`"); got != "a b c ~~d~~" {
		t.Errorf("docxHeaderText = %q", got)
	}
	if got := docxCellWords("~~RF-12~~"); got != "RF-12" {
		t.Errorf("docxCellWords = %q", got)
	}
	if got := docxHeaderText("~~__init__~~"); got != "__init__" {
		t.Errorf("docxHeaderText = %q", got)
	}
	var cell strings.Builder
	for _, sr := range docxCellRunes("~~ab~~") {
		cell.WriteRune(sr.r)
	}
	if cell.String() != "ab" {
		t.Errorf("docxCellRunes = %q", cell.String())
	}
	if !docxIsShortToken("~~RF-12~~") {
		t.Errorf("un ID tachado sigue siendo un ID corto")
	}
}

// El tachado conserva el formato de la run en los dos órdenes de anidado.
func TestDOCXStrikeKeepsFormat(t *testing.T) {
	cases := map[string]string{
		"~~**x**~~":               "<w:b ",
		"**~~x~~**":               "<w:b ",
		"~~*x*~~":                 "<w:i ",
		"*~~x~~*":                 "<w:i ",
		"~~`x`~~":                 "<w:rFonts",
		"~~[x](http://a.com)~~":   "<w:u ",
		"[~~x~~](http://a.com)":   "<w:u ",
		"~~[x]{lang=fr}~~":        `<w:lang w:val="fr"`,
		"[~~x~~]{.underline}":     "<w:u ",
		"| ~~x~~ |\n|---|\n| a |": "<w:b ",
	}
	for source, mark := range cases {
		xml := strikeDOCX(t, "# S\n\n"+source+"\n")
		found := false
		for _, run := range strikeRunPattern.FindAllString(xml, -1) {
			if strings.Contains(run, ">x</w:t>") {
				found = strings.Contains(run, "<w:strike") && strings.Contains(run, mark)
			}
		}
		if !found {
			t.Errorf("%q: la run de x no lleva tachado y %s", source, mark)
		}
	}
}

// Quiz y encuesta escriben su texto con el mismo renderer inline.
func TestDOCXStrikeQuizPoll(t *testing.T) {
	doc := &ast.AST{FrontMatter: &ast.FrontMatterNode{}, ContentBlocks: []ast.ContentBlock{{Elements: []ast.Element{
		&ast.QuizElement{Question: "~~q~~", Options: []string{"~~o~~", "n"}, Explanation: "~~e~~"},
		&ast.PollElement{Question: "~~p~~", Options: []string{"~~r~~"}},
	}}}}
	struck, all := docxStrikeText(docxDocumentXML(t, buildDOCXFile(t, doc)))
	if struck != "qoepr" || strings.Contains(all, "~") {
		t.Errorf("tachado = %q, texto %q", struck, all)
	}
}

// Un tag de idioma inválido deja el span literal, con el tachado del HTML; sin
// ~~ sale como antes, con sus barras.
func TestDOCXStrikeInvalidLang(t *testing.T) {
	_, all := docxStrikeText(strikeDOCX(t, "# S\n\n[a\\*b]{lang=x}\n"))
	if !strings.Contains(all, `[a\*b]{lang=x}`) {
		t.Errorf("texto %q", all)
	}
	struck, all := docxStrikeText(strikeDOCX(t, "# S\n\n[~~a~~]{lang=x}\n"))
	if struck != "a" || !strings.Contains(all, "[a]{lang=x}") {
		t.Errorf("tachado = %q, texto %q", struck, all)
	}
}

// Un match que empieza en un code span tachado y cruza su cierre no se lleva
// el formato que empieza después.
func TestDOCXStrikeCodeSpanKeepsNextFormat(t *testing.T) {
	cases := map[string]struct{ text, mark string }{
		"~~Usa `**kwargs`~~ y **lee esto**":        {"lee esto", "<w:b "},
		"~~`*.log`~~ y *importante*":               {"importante", "<w:i "},
		"~~`[`~~ ver [guia](http://a.com)":         {"guia", "<w:u "},
		"~~`![`~~ ver ![logo](http://a.com/i.png)": {"logo", ""},
		"~~`**`~~ a ~~`**`~~ y **lee**":            {"lee", "<w:b "},
	}
	for line, want := range cases {
		t.Run(line, func(t *testing.T) {
			xml := strikeDOCX(t, "# S\n\n"+line+"\n")
			found := false
			for _, run := range strikeRunPattern.FindAllString(xml, -1) {
				if strings.Contains(run, ">"+want.text+"</w:t>") {
					found = strings.Contains(run, want.mark) && !strings.Contains(run, "<w:strike")
				}
			}
			if !found {
				_, all := docxStrikeText(xml)
				t.Errorf("sin la run %q con %q en %q", want.text, want.mark, all)
			}
		})
	}
}

// Tachados alrededor de code spans y destinos que se cruzan: nunca sale un
// carácter de control, y el vínculo conserva su destino.
func TestDOCXStrikeNoMarkLeaks(t *testing.T) {
	cases := []struct{ line, dest string }{
		{"![a `](http://a.com/i.png) y **c` ~~d~~ `e**", ""},
		{"[~~](~~`)`", ""},
		{"Ver ![~~](http://a.com/~~`) y `x", ""},
		// El code span se lleva el "](" y no hay vínculo, como en el HTML.
		{"*a ` b* **x [l`](http://c.com/~~d~~e) y**", ""},
		{"*a* **x [l](http://c.com/~~d~~e) y**", "http://c.com/~~d~~e"},
	}
	for _, tc := range cases {
		parts := docxXMLParts(t, parseDocLang(t, "# S\n\n"+tc.line+"\n"), GeneratorOptions{})
		_, all := docxStrikeText(parts["word/document.xml"])
		assertNoStrikeMarks(t, all)
		rels := html.UnescapeString(parts["word/_rels/document.xml.rels"])
		assertNoStrikeMarks(t, rels)
		if tc.dest != "" && !strings.Contains(strings.ReplaceAll(rels, "%7E", "~"), tc.dest) {
			t.Errorf("%q: sin el destino %q en %s", tc.line, tc.dest, rels)
		}
	}
}

// Los espacios de Unicode cuentan igual que en core, tanto para abrir un
// tachado como para que un resaltado exista y lo cruce.
func TestDOCXStrikeSpacesMatchHTML(t *testing.T) {
	for _, space := range []string{" ", "\t", "\u00a0", "\u1680", "\u2002", "\u2009", "\u200b", "\u202f", "\u205f", "\u3000", "\u0085", "\v"} {
		for _, line := range []string{"x ~~" + space + "a~~ y", "x ==" + space + "a ~~b== c~~ y"} {
			want, _ := htmlStrikeText(line)
			p, err := docx.NewDocument().AddParagraph()
			if err != nil {
				t.Fatal(err)
			}
			g := NewDOCXGenerator(newTestLogger(), "")
			g.style = GetStyleForTheme("professional", newTestLogger())
			if err := g.renderInlineMarkdown(p, line); err != nil {
				t.Fatal(err)
			}
			var got strings.Builder
			for _, r := range p.Runs() {
				if r.Strike() {
					got.WriteString(r.Text())
				}
			}
			if got.String() != want {
				t.Errorf("%q: tachado = %q, HTML %q", line, got.String(), want)
			}
		}
	}
}

// Las columnas de una tabla con celdas tachadas miden lo mismo que sin ~~.
func TestDOCXStrikeColumnWidthsMatchPlain(t *testing.T) {
	long := "Administración responsabilidades extraordinariamente"
	tables := map[string][][]string{
		"peso": {{"~~una descripción bastante larga~~", "b"}},
		"id":   {{"~~NFR-SEG-123~~", long, long, long, long, long}},
	}
	for name, rows := range tables {
		headers := make([]string, len(rows[0]))
		for i := range headers {
			headers[i] = "H"
		}
		plain := [][]string{slices.Clone(rows[0])}
		for i := range plain[0] {
			plain[0][i] = strings.ReplaceAll(plain[0][i], "~~", "")
		}
		got := docxTableColumnWidths(&ast.TableElement{Headers: headers, Rows: rows}, len(headers), 9026, 21)
		want := docxTableColumnWidths(&ast.TableElement{Headers: headers, Rows: plain}, len(headers), 9026, 21)
		if !slices.Equal(got, want) {
			t.Errorf("%s: anchos %v, sin ~~ %v", name, got, want)
		}
	}
}

// Un match que empieza en texto normal y cruza un tachado se salta entero,
// como en core: lo que empieza dentro de él no abre formato.
func TestDOCXStrikeRejectedMatchSkipsWhole(t *testing.T) {
	for line, mark := range map[string]string{"~~x *a~~ y*b* z": "<w:i ", "~~x **a~~ y**b** z": "<w:b "} {
		xml := strikeDOCX(t, "# S\n\n"+line+"\n")
		for _, run := range strikeRunPattern.FindAllString(xml, -1) {
			// El encabezado "S" lleva negrita propia.
			if strings.Contains(run, mark) && !strings.Contains(run, ">S</w:t>") {
				t.Errorf("%q: formato que el HTML no tiene en %s", line, run)
			}
		}
	}
}
