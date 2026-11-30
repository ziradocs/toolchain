// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Una línea "## x", "### x" o "#### x" de una columna de grid es un
// subtítulo de columna: un párrafo en negritas sin los "#", sin <hN> ni id,
// como el DOCX de doclang (issue #562). Antes salía con los "#" a la vista y,
// en una columna cruda, pegada a lo que seguía ("### Notasc1").
func TestRenderGridElement_ColumnSubtitle(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	sub := func(inner string) string {
		return `<p class="grid-column-subtitle"><strong>` + inner + `</strong></p>`
	}
	raw := func(content string) *ast.GridElement {
		g := ast.NewGridElement(pos)
		g.Columns = []ast.ColumnElement{*ast.NewColumnElement(pos, content)}
		return g
	}
	typed := func(elems ...ast.Element) *ast.GridElement {
		g := ast.NewGridElement(pos)
		col := ast.NewColumnElement(pos, "")
		col.Elements = elems
		g.Columns = []ast.ColumnElement{*col}
		return g
	}
	text := func(content string) *ast.TextElement { return ast.NewTextElement(pos, content) }
	heading := ast.NewTextElement(pos, `<h3 id="notas">Notas</h3>`)
	heading.Level, heading.IsRawHTML = 3, true

	tests := []struct {
		name string
		grid *ast.GridElement
		vars map[string]interface{}
		want string // el cuerpo de la columna
	}{
		{"cruda, subtítulo y línea en blanco", raw("### Notas\n\nc1"), nil, sub("Notas") + "c1"},
		{"cruda, texto antes y después", raw("intro\n## Dos\nc1\n#### Cuatro"), nil, "intro" + sub("Dos") + "c1" + sub("Cuatro")},
		{"cruda, lo que no es subtítulo sigue igual", raw("##### cinco\n  ### sangrada\n#sin espacio\n<h3>x</h3>"), nil,
			"##### cinco<br>### sangrada<br>#sin espacio<br>&lt;h3&gt;x&lt;/h3&gt;"},
		{"cruda, Markdown inline", raw("### **a** `c` [l](https://e.com)"), nil,
			sub(`<strong>a</strong> <code>c</code> <a href="https://e.com">l</a>`)},
		{"cruda, un guion no abre una lista", raw("### - x"), nil, sub("- x")},
		{"cruda, variable de dos líneas", raw("### {{v}}\nc1"), map[string]interface{}{"v": "a\nb"}, sub("a<br>b") + "c1"},
		{"cruda, la variable no decide", raw("{{v}}"), map[string]interface{}{"v": "### x"}, "### x"},
		// Una línea dentro de una cerca de código nunca es un subtítulo, y
		// "###" seguido solo de espacios es texto (antes, <strong></strong>).
		{"cruda, ## dentro de una cerca", raw("```bash\n## comentario\nls\n```\n### Notas"), nil,
			"```bash<br>## comentario<br>ls<br>```" + sub("Notas")},
		{"cruda, cerca de cuatro con ``` adentro", raw("````md\n```\n## x\n```\n````"), nil,
			"````md<br>```<br>## x<br>```<br>````"},
		{"cruda, ### y solo espacios", raw("###   \nc1"), nil, "###<br>c1"},
		{"tipada, ### y solo espacios", typed(text("###   ")), nil, "<p>###</p>"},
		{"tipada", typed(text("### Notas"), text("c2")), nil, sub("Notas") + "<p>c2</p>"},
		{"tipada, lo que unió el parser", typed(text("### Notas c2")), nil, sub("Notas c2")},
		{"tipada, texto de un --filter con salto", typed(text("### Notas\nc2")), nil, sub("Notas") + "<p>c2</p>"},
		{"tipada, un encabezado de verdad sigue", typed(heading), nil, `<h3 id="notas">Notas</h3>`},
		{"tipada, cinco #", typed(text("##### x")), nil, "<p>##### x</p>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderer.RenderElementToHTML(tt.grid, tt.vars, renderer.NewDefaultRenderContext())
			want := `<div class="grid" data-columns="1"><div class="grid-column">` + tt.want + `</div></div>`
			if got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
}

var gridSubtitleHeadingID = regexp.MustCompile(`<h[1-6] id="[^"]*"`)

// El caso del issue #562 en un documento entero: los subtítulos de las
// columnas no son encabezados, así que el único id es el del "## Notas" de
// afuera, el TOC tiene sus mismas entradas y el vínculo llega a él.
func TestDocumentHTMLGridColumnSubtitleIsNotAHeading(t *testing.T) {
	src := "# Uno\n\n[a](#notas)\n\n::: grid\n::: column\n### Notas\n\nc1\n:::\n::: column typed\n### Notas\n\nc2\n:::\n:::\n\n## Notas\n\nfuera\n"
	doc, diags := parser.New(util.NewNoop()).ParseDocument(src, "grid.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("parse error: %v", d)
		}
	}
	html := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{TOC: true, TOCDepth: 3}, renderer.NewDefaultRenderContext())
	if n := strings.Count(html, `<p class="grid-column-subtitle"><strong>Notas</strong></p>`); n != 2 {
		t.Errorf("want 2 column subtitles, got %d", n)
	}
	if strings.Contains(html, "### Notas") {
		t.Error(`a column subtitle still shows its "###"`)
	}
	if ids := gridSubtitleHeadingID.FindAllString(html, -1); len(ids) != 2 || !strings.Contains(html, `<h2 id="notas">Notas</h2>`) {
		t.Errorf("want only the section and the outer ## Notas as headings with an id, got %v", ids)
	}
	if strings.Contains(html, `href="#notas-2"`) || strings.Count(html, `href="#notas"`) < 2 {
		t.Errorf("the TOC and the link must reach the outer ## Notas only:\n%s", html)
	}
}
