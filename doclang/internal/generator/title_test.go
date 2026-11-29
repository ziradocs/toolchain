// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/parser"
)

func TestDocumentTitle(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	withBlocks := func(fm *ast.FrontMatterNode, blocks ...ast.ContentBlock) *ast.AST {
		doc := ast.NewAST(pos)
		doc.FrontMatter = fm
		doc.ContentBlocks = blocks
		return doc
	}
	headless := *ast.NewContentBlock(pos, "content")
	h1 := *ast.NewContentBlock(pos, "title")
	h1.Heading = "Del H1"
	withHeading := func(heading string) ast.ContentBlock {
		b := *ast.NewContentBlock(pos, "title")
		b.Heading = heading
		return b
	}
	vars := func(fm *ast.FrontMatterNode) *ast.FrontMatterNode {
		fm.Variables = map[string]interface{}{"proyecto": "Atlas", "multi": "a\nb", "vacia": ""}
		return fm
	}

	cases := []struct {
		name string
		doc  *ast.AST
		path string
		want string
	}{
		{"frontmatter gana", withBlocks(&ast.FrontMatterNode{Title: "Del FM"}, h1), "a/b.md", "Del FM"},
		{"primer h1 tras preámbulo", withBlocks(nil, headless, h1), "a/b.md", "Del H1"},
		// Issue #553: un frontmatter sin title: sigue la misma regla que sin
		// frontmatter. Antes devolvía "" y el <title> decía "Document".
		{"frontmatter sin title: el primer h1", withBlocks(&ast.FrontMatterNode{Mode: "flex"}, h1), "a/b.md", "Del H1"},
		{"frontmatter sin title: el h1 tras preámbulo", withBlocks(&ast.FrontMatterNode{Author: "Equipo"}, headless, h1), "a/b.md", "Del H1"},
		{"frontmatter sin title ni h1: nombre del archivo", withBlocks(&ast.FrontMatterNode{Author: "Equipo"}, headless), "a/b.md", "b"},
		{"frontmatter sin title ni h1 ni archivo: vacío", withBlocks(&ast.FrontMatterNode{Author: "Equipo"}, headless), "", ""},
		{"sin h1: nombre del archivo", withBlocks(nil, headless), "docs/arquitectura.backend.md", "arquitectura.backend"},
		{"sin h1 ni archivo: vacío", withBlocks(nil, headless), "", ""},
		{"nil", nil, "x.md", ""},
		// Un title: de puros espacios no declara título: cae al h1 y después
		// al nombre del archivo.
		{"title de puros espacios: el h1", withBlocks(&ast.FrontMatterNode{Title: "  \t "}, h1), "a/b.md", "Del H1"},
		{"title de puros espacios sin h1: nombre del archivo", withBlocks(&ast.FrontMatterNode{Title: "   "}, headless), "a/b.md", "b"},
		// Las {{variables}} del primer # se sustituyen como en el cuerpo:
		// fuera de los code spans y con los saltos de un valor como espacio.
		{"h1 con variables", withBlocks(vars(&ast.FrontMatterNode{Author: "Equipo"}), withHeading("Informe {{proyecto}}")), "a/b.md", "Informe Atlas"},
		{"h1 con {{author}}", withBlocks(&ast.FrontMatterNode{Author: "Equipo"}, withHeading("De {{author}}")), "a/b.md", "De Equipo"},
		{"h1 con variable en un code span", withBlocks(vars(&ast.FrontMatterNode{}), withHeading("Uso de `{{proyecto}}` en {{proyecto}}")), "a/b.md", "Uso de `{{proyecto}}` en Atlas"},
		{"h1 con variable de varias líneas", withBlocks(vars(&ast.FrontMatterNode{}), withHeading("X {{multi}}")), "a/b.md", "X a b"},
		{"h1 sin frontmatter: variables literales", withBlocks(nil, withHeading("Informe {{proyecto}}")), "a/b.md", "Informe {{proyecto}}"},
		{"h1 que queda vacío: nombre del archivo", withBlocks(vars(&ast.FrontMatterNode{}), withHeading("{{vacia}}")), "a/b.md", "b"},
		// El title: con variables no cambia: va tal cual, como en main.
		{"title con variables: tal cual", withBlocks(vars(&ast.FrontMatterNode{Title: "Informe {{proyecto}}"}), h1), "a/b.md", "Informe {{proyecto}}"},
	}
	for _, tc := range cases {
		if got := DocumentTitle(tc.doc, tc.path); got != tc.want {
			t.Errorf("%s: want %q, got %q", tc.name, tc.want, got)
		}
	}
}

// La vista previa del MCP (sin ruta de archivo) sigue la misma regla: con un
// frontmatter sin title: toma el primer `#`. Antes decía "Document".
func TestRenderHTMLPreview_FrontMatterWithoutTitle(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"frontmatter sin title, con #", "---\nauthor: Equipo\n---\n\nIntro.\n\n# Setup\n\nTexto.\n", "<title>Setup</title>"},
		{"sin frontmatter, con #", "Intro.\n\n# Setup\n\nTexto.\n", "<title>Setup</title>"},
		// Sin título ni `#` ni archivo no hay de dónde sacarlo: el renderer
		// de core pone "Document".
		{"sin title ni #", "---\nauthor: Equipo\n---\n\nTexto.\n", "<title>Document</title>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, _ := parser.New(newTestLogger()).ParseDocument(tc.src, "")
			if page := New(newTestLogger()).RenderHTMLPreview(doc, ""); !strings.Contains(page, tc.want) {
				t.Errorf("preview has no %s", tc.want)
			}
		})
	}
}
