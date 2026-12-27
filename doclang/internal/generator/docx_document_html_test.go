// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/renderer"
)

// El DOCX de un documento contra su HTML: los dos se generan enteros y se
// reducen a la misma lista de párrafos, cada uno con sus tramos de texto y
// formato. docx_inline_html_test.go compara lo mismo dentro de una línea.

// docBlock es un párrafo, un item, una celda o un renglón de código.
type docBlock []inlineSpan

func (b docBlock) text() string {
	var out strings.Builder
	for _, s := range b {
		out.WriteString(s.text)
	}
	return out.String()
}

var (
	htmlBlockTag = regexp.MustCompile(`<(/?)(p|ul|ol|li|table|thead|tbody|tr|th|td|h[1-6]|blockquote|div|pre)\b([^>]*)>`)
	htmlTaskBox  = regexp.MustCompile(`<input type="checkbox" (checked)? ?disabled>`)
	htmlIcon     = regexp.MustCompile(`<span class="alert-icon">[^<]*</span>`)
)

// htmlDocBlocks son los párrafos del cuerpo de page, con el estilo que les da
// el lugar: negrita en un encabezado, cursiva en una cita.
func htmlDocBlocks(t *testing.T, page string) []docBlock {
	t.Helper()
	_, body, _ := strings.Cut(page, "<body")
	_, body, _ = strings.Cut(body, ">")
	body, _, _ = strings.Cut(body, "<script")
	body = htmlIcon.ReplaceAllString(body, "")
	body = htmlTaskBox.ReplaceAllStringFunc(body, func(box string) string {
		if strings.Contains(box, " checked") {
			return "☑"
		}
		return "☐"
	})
	var out []docBlock
	var stack []string
	in := func(tag string) bool { return slices.Contains(stack, tag) }
	flush := func(content string) {
		if in("pre") {
			content = strings.TrimSuffix(content[strings.Index(content, ">")+1:], "</code>")
			for _, line := range strings.Split(content, "\n") {
				if line = renderer.UnescapeHTML(line); strings.TrimSpace(line) != "" {
					out = append(out, docBlock{{text: line, code: true}})
				}
			}
			return
		}
		spans, ok := htmlSpans(strings.TrimSpace(content))
		if !ok {
			t.Fatalf("HTML mal anidado: %q", content)
		}
		for i := range spans {
			s := &spans[i]
			s.bold = s.bold || slices.ContainsFunc(stack, func(tag string) bool { return tag == "th" || tag[0] == 'h' })
			s.italic = s.italic || in("blockquote")
		}
		if b := docBlock(mergeSpans(spans)); strings.TrimSpace(b.text()) != "" {
			out = append(out, b)
		}
	}
	pos := 0
	for _, m := range htmlBlockTag.FindAllStringSubmatchIndex(body, -1) {
		flush(body[pos:m[0]])
		pos = m[1]
		if m[2] != m[3] {
			stack = stack[:len(stack)-1]
		} else {
			stack = append(stack, body[m[4]:m[5]])
		}
	}
	return out
}

func mergeSpans(spans []inlineSpan) []inlineSpan {
	var out []inlineSpan
	for _, s := range spans {
		out = appendInlineSpan(out, s)
	}
	return out
}

// docxDocBlocks son los párrafos con texto del .docx de path.
func docxDocBlocks(t *testing.T, path string) []docBlock {
	t.Helper()
	targets := map[string]string{}
	for _, m := range regexp.MustCompile(`(?s)<Relationship\b[^>]*>`).FindAllString(docxZipPart(t, path, "word/_rels/document.xml.rels"), -1) {
		id := regexp.MustCompile(`\bId="([^"]*)"`).FindStringSubmatch(m)
		to := regexp.MustCompile(`\bTarget="([^"]*)"`).FindStringSubmatch(m)
		targets[id[1]] = renderer.UnescapeHTML(to[1])
	}
	code := GetStyleForTheme("professional", newTestLogger()).CodeFontFamily
	var out []docBlock
	var block docBlock
	var run inlineSpan
	link, inText := "", false
	d := xml.NewDecoder(strings.NewReader(docxZipPart(t, path, "word/document.xml")))
	attr := func(e xml.StartElement, name string) string {
		for _, a := range e.Attr {
			if a.Name.Local == name {
				return a.Value
			}
		}
		return ""
	}
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch e := tok.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "p":
				block = nil
			case "hyperlink":
				link = targets[attr(e, "id")]
			case "r":
				run = inlineSpan{dest: link}
			case "b":
				run.bold = true
			case "i":
				run.italic = true
			case "strike":
				run.strike = true
			case "highlight":
				run.mark = true
			case "u":
				run.underline = true
			case "rFonts":
				run.code = attr(e, "ascii") == code
			case "lang":
				run.lang = attr(e, "val")
			case "br":
				run.text = "\n"
				block = appendInlineSpan(block, run)
			case "t":
				inText = true
			}
		case xml.CharData:
			if inText {
				run.text = string(e)
				block = appendInlineSpan(block, run)
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				inText = false
			case "hyperlink":
				link = ""
			case "p":
				if b := docBlock(trimInlineSpans(block)); b.text() != "" {
					out = append(out, b)
				}
			}
		}
	}
	return out
}

// docHTMLCases son documentos y el texto de sus párrafos en Word. Los vacíos,
// que solo dan aire, no cuentan.
var docHTMLCases = map[string]struct {
	source string
	want   []string
}{
	"comentario en un bloque":           {"Antes.\n\n<!-- nota -->\n\nDespués.\n", []string{"Antes.", "Después."}},
	"comentario de varias líneas":       {"Antes.\n\n<!-- una\notra\n\ntercera -->\n\nDespués.\n", []string{"Antes.", "Después."}},
	"comentario en una línea":           {"Hola <!-- nota --> mundo.\n", []string{"Hola mundo."}},
	"comentario en una lista":           {"- uno <!-- nota -->\n- <!-- nota -->\n- dos\n\n1. <!-- nota --> tres\n", []string{"uno", "dos", "tres"}},
	"comentario en una celda":           {"| A | B |\n|---|---|\n| x <!-- nota --> | <!-- nota --> |\n", []string{"A", "B", "x"}},
	"comentario en un encabezado":       {"# Uno <!-- nota -->\n\n## Dos <!-- nota --> tres\n\nx\n", []string{"Uno", "Dos tres", "x"}},
	"comentario en una cita y un aviso": {"> uno <!-- nota -->\n>\n> <!-- nota -->\n\n:::tip Aviso\n<!-- nota -->\n\ndos\n:::\n", []string{"uno", "Aviso", "dos"}},
	"comentario en código":              {"```html\n<!-- a la vista -->\n```\n\nY `<!-- también -->`.\n", []string{"<!-- a la vista -->", "Y <!-- también -->."}},
	"comentario sin cerrar":             {"Hola <!-- mundo.\n", []string{"Hola <!-- mundo."}},

	"salto forzado con espacios": {"uno  \ndos\n", []string{"uno\ndos"}},
	"salto forzado con diagonal": {"uno\\\ndos\\\ntres\n", []string{"uno\ndos\ntres"}},
	"formato que cruza un salto": {"**uno\\\ndos** y [tres\\\ncuatro](https://example.com/a)\n", []string{"uno\ndos y tres\ncuatro"}},
	"diagonal en un valor": {"---\nvariables:\n  v: \"uno\\\\\\ndos\"\n---\n\nT {{v}}\n\n- {{v}}\n\n> {{v}}\n\n:::tip Aviso\n{{v}}\n:::\n\n| {{v}} |\n|---|\n| x |\n",
		[]string{"T uno\\\ndos", "uno\\\ndos", "uno\\\ndos", "Aviso", "uno\\\ndos", "uno\\\ndos", "x"}},
	"backtick en un valor": {"---\nvariables:\n  cmd: \"`npm install`\"\n  uno: \"5` de pared\"\n  fin: \"a\\\\`\"\n---\n\n## {{uno}} y `a &amp; b`\n\nCorre {{cmd}} y luego `a <!-- b --> c`.\n\nMide {{uno}} y usa `a <!-- b --> c` y `**x**`.\n\nSuelto {{fin}} y ` con {{uno}}.\n\n- {{uno}} `a <!-- b --> c`\n\n> {{uno}} `a <!-- b --> c`\n\n:::tip Aviso\n{{uno}} `*a*`\n:::\n\n| {{uno}} `a <!-- b --> c` |\n|---|\n| {{cmd}} |\n",
		[]string{"5` de pared y a &amp; b", "Corre `npm install` y luego a <!-- b --> c.", "Mide 5` de pared y usa a <!-- b --> c y **x**.", "Suelto a\\` y ` con 5` de pared.",
			"5` de pared a <!-- b --> c", "5` de pared a <!-- b --> c", "Aviso", "5` de pared *a*", "5` de pared a <!-- b --> c", "`npm install`"}},
	"br":                     {"uno<br>dos<br/>tres<br />*cuatro<br>cinco*\n", []string{"uno\ndos\ntres\ncuatro\ncinco"}},
	"salto en listas":        {"- uno\\\n  dos\n- tres<br>**cuatro**\n  1. cinco\\\n     seis\n\n- [ ] siete\\\n  ocho\n", []string{"uno\ndos", "tres\ncuatro", "cinco\nseis", "☐ siete\nocho"}},
	"salto en una tabla":     {"| **A<br>B** |\n|---|\n| x<br>`y` |\n", []string{"A\nB", "x\ny"}},
	"salto en un encabezado": {"# Uno<br>dos\n\n## Tres<br>*cuatro*\n\nx\n", []string{"Uno\ndos", "Tres\ncuatro", "x"}},
	"salto en una cita y un aviso": {"> uno\\\n> dos\n> - tres<br>cuatro\n\n:::tip Aviso\ncinco\\\nseis\n\n- siete<br>ocho\n:::\n",
		[]string{"uno\ndos", "tres\ncuatro", "Aviso", "cinco\nseis", "siete\nocho"}},

	"ligas sueltas": {"Ver https://example.com/a_b_c?x=1&y=2, www.example.com y <https://example.com/*z> o <hola@example.com>.\n",
		[]string{"Ver https://example.com/a_b_c?x=1&y=2, www.example.com y https://example.com/*z o hola@example.com."}},
	"ligas sueltas en otros lugares": {"# Ver https://example.com/1\n\n- **https://example.com/2**\n\n| A |\n|---|\n| www.example.com/3 |\n\n> <https://example.com/4>\n",
		[]string{"Ver https://example.com/1", "https://example.com/2", "A", "www.example.com/3", "https://example.com/4"}},
	"ligas por referencia": {"Ver [guía][1], [Guía][] y *[guía]*, no [otra].\n\n[1]: https://example.com/1 \"T\"\n[guía]: https://example.com/2\n",
		[]string{"Ver guía, Guía y guía, no [otra]."}},
	"referencias en otros lugares": {"# La [guía]\n\n## Otra [guía]\n\n- [guía]\n\n> [guía]\n\n| [guía] |\n|---|\n| a |\n\n[guía]: https://example.com/2\n",
		[]string{"La guía", "Otra guía", "guía", "guía", "guía", "a"}},
	"imagen por referencia": {"Mira ![el plano][im].\n\n[im]: https://example.com/a.png\n", []string{"Mira el plano."}},
	"etiquetas con corchetes": {"[a [b] c](https://example.com/1) y [sin [cerrar](https://example.com/2) y [`a`](https://example.com/`b`)\n",
		[]string{"a [b] c y [sin cerrar y a"}},

	"encabezados con formato": {"# Uno **dos** y `tres` *cuatro* ==cinco==\n\n## Seis *siete* ~~ocho~~ [nueve](https://example.com) `diez`\n\n### ==Once==\n\nx\n",
		[]string{"Uno dos y tres cuatro cinco", "Seis siete ocho nueve diez", "Once", "x"}},
	"entidades": {"a&nbsp;b &copy; &amp;amp; &lt;x&gt; 5&deg; &nada; `&copy;`\n", []string{"a\u00a0b © &amp; <x> 5° &nada; &copy;"}},
	"escapes":   {"\\*no\\* \\_no\\_ \\# \\` \\~~no~~ \\==no== \\!x \\<b> \\& C:\\Users `\\*`\n", []string{"*no* _no_ # ` ~~no~~ ==no== !x <b> & C:\\Users \\*"}},
	"resaltado": {"Un ==resaltado *con* `código`== aquí, 1 == 2.\n", []string{"Un resaltado con código aquí, 1 == 2."}},

	"cita con párrafos":    {"> uno\n>\n> **dos**\n>\n> - tres\n>\n> cuatro\n", []string{"uno", "dos", "tres", "cuatro"}},
	"cita anidada":         {"> uno\n>\n> dos\n> > anidada\n> >\n> > > más\n>\n> tres\n", []string{"uno", "dos", "anidada", "más", "tres"}},
	"definiciones sin uso": {"[Nota]: importante\n\n[Fecha]: 01/02/2026\n\n[guía]: https://example.com/a\n\nuno\n", []string{"[Nota]: importante", "[Fecha]: 01/02/2026", "uno"}},
	"diecisiete citas":     {strings.Repeat("> ", 17) + "honda\n", []string{"honda"}},
	"dieciocho citas":      {strings.Repeat("> ", 18) + "honda\n", []string{"> honda"}},
	"tareas en una lista":  {"- uno\n  - [ ] dos **tres**\n  - cuatro\n- [x] cinco\n  - seis\n", []string{"uno", "☐ dos tres", "cuatro", "☑ cinco", "seis"}},

	"fórmula en un párrafo": {"Sea \\[\nx = \\frac{a}{b} \\\\\ny = 2*a \\, b*c + d*e\n\\] y *fin*.\n\nUna \\[nota\\].\n", []string{"Sea \\[ x = \\frac{a}{b} \\\\ y = 2a \\, bc + de \\] y fin*.", "Una [nota]."}},
	"fórmula en una cita":   {"> Sea \\[\n> x = \\frac{a}{b} \\\\\n> y = 2*a \\, b*c + d*e\n> \\] y *fin*.\n\nx\n\n> Sea \\[\n> x = \\frac{a}{b} \\\\\n> y = 2*a \\, b*c + d*e\n> \\] y *fin*.\n> - uno\n", []string{"Sea \\[\nx = \\frac{a}{b} \\\\\ny = 2a \\, bc + d*e\n\\] y fin.", "x", "Sea \\[\nx = \\frac{a}{b} \\\\\ny = 2a \\, bc + d*e\n\\] y fin.", "uno"}},
	"fórmula en un aviso y una columna": {":::tip Aviso\nSea \\[\nx = \\frac{a}{b} \\\\\ny = 2*a \\, b*c + d*e\n\\] y *fin*.\n:::\n\n:::grid cols=1\n::: column\nSea \\[\nx = \\frac{a}{b} \\\\\ny = 2*a \\, b*c + d*e\n\\] y *fin*.\n:::\n:::\n",
		[]string{"Aviso", "Sea \\[\nx = \\frac{a}{b} \\\\\ny = 2a \\, bc + d*e\n\\] y fin.", "Sea \\[\nx = \\frac{a}{b} \\\\\ny = 2a \\, bc + d*e\n\\] y fin."}},
	"columna": {":::grid cols=1\n::: column\n### Notas\nuno\\\ndos https://example.com/a <!-- nota -->\n:::\n:::\n", []string{"Notas", "uno\ndos https://example.com/a"}},
}

func TestDOCXDocumentMatchesHTML(t *testing.T) {
	for name, tc := range docHTMLCases {
		t.Run(name, func(t *testing.T) {
			page := filepath.Join(t.TempDir(), "d.html")
			if err := New(newTestLogger()).Generate(parseInline(t, tc.source), page, GeneratorOptions{Format: "html"}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(page)
			if err != nil {
				t.Fatal(err)
			}
			html := htmlDocBlocks(t, string(data))
			docx := docxDocBlocks(t, buildDOCXFile(t, parseInline(t, tc.source)))
			var texts []string
			for _, b := range docx {
				texts = append(texts, b.text())
			}
			if !slices.Equal(texts, tc.want) {
				t.Errorf("texto del DOCX\n %q\nwant\n %q", texts, tc.want)
			}
			if !slices.EqualFunc(docx, html, func(a, b docBlock) bool { return slices.Equal(a, b) }) {
				t.Errorf("DOCX\n %v\nHTML\n %v", docx, html)
			}
		})
	}
}
