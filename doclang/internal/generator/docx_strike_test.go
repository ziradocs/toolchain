// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"html"
	"regexp"
	"strings"
	"testing"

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
			if strings.ContainsAny(all, "\x01\x02") {
				t.Errorf("quedó una marca interna en %q", all)
			}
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
