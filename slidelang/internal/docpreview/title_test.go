// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package docpreview

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// El título de la vista previa del playground sigue la cadena del MCP de
// doclang: `title:` declarado, primer `#` con sus variables, y si no, "".
// Antes pasaba el `title:` tal cual, así que `title: "   "` dejaba el
// <title> en blanco y un documento sin `title:` no tomaba su `#`.
func TestTitleFollowsTheMCPChain(t *testing.T) {
	for src, want := range map[string]string{
		"---\ntitle: \"Declarado\"\n---\n\n# Informe\n":                     "Declarado",
		"---\ntitle: \"   \"\n---\n\n# Informe\n":                           "Informe",
		"---\ntitle: \"   \"\n---\n\nTexto.\n":                              "",
		"Texto.\n":                                                          "",
		"# Sin frontmatter\n":                                               "Sin frontmatter",
		"---\nvariables:\n  p: \"Atlas\\nNorte\"\n---\n\n# Informe {{p}}\n": "Informe Atlas Norte",
		"---\nvariables:\n  p: \"Atlas\"\n---\n\n# Usa `{{p}}` y {{p}}\n":   "Usa `{{p}}` y Atlas",
	} {
		doc, _, err := Parse(util.NewNoop(), src)
		if err != nil {
			t.Fatal(err)
		}
		if got := Title(doc); got != want {
			t.Errorf("%q: Title = %q, want %q", src, got, want)
		}
	}
}

// Con ese título, `title: "   "` sin `#` sale con <title>Document</title>,
// como en el MCP. Con un core que todavía toma el `title:` en blanco cuando
// el título viene vacío (antes de #593), la prueba se salta.
func TestHTMLBlankTitleFallsBackToDocument(t *testing.T) {
	probe := &ast.AST{FrontMatter: &ast.FrontMatterNode{Title: "   "}}
	if strings.Contains(renderer.GenerateDocumentHTML(probe, renderer.DocumentHTMLOptions{}, renderer.NewDefaultRenderContext()), "<title>   </title>") {
		t.Skip("this core writes a blank title: into the <title>")
	}
	doc, _, err := Parse(util.NewNoop(), "---\ntitle: \"   \"\n---\n\nTexto.\n")
	if err != nil {
		t.Fatal(err)
	}
	if html := HTML(doc, renderer.DocumentHTMLOptions{Title: Title(doc)}); !strings.Contains(html, "<title>Document</title>") {
		t.Errorf("want <title>Document</title>")
	}
}
