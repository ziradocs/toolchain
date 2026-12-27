// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Una tarea dentro de una lista de viñetas o de números sale con su casilla.
// En una presentación sigue como texto.
func TestTaskInsidePoints(t *testing.T) {
	const list = "- a\n  - [ ] b **c**\n\n1. [x] d\n"
	doc, _ := parser.New(util.NewNoop()).ParseDocument("# T\n\n"+list, "x.md")
	html := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{Title: "T"}, nil)
	for _, want := range []string{
		`<ul><li>a<ul><li class="task"><input type="checkbox"  disabled> b <strong>c</strong></li></ul></li></ul>`,
		`<ol><li class="task"><input type="checkbox" checked disabled> d</li></ol>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("falta %s", want)
		}
	}
	deck, _ := parser.New(util.NewNoop()).Parse("---\ntitle: T\n---\n\n# T\n\n"+list, "x.slidelang")
	var out string
	for _, block := range deck.ContentBlocks {
		for _, el := range block.Elements {
			out += renderer.RenderElementToHTML(el, nil, nil)
		}
	}
	if want := `<ul><li>a<ul><li>[ ] b <strong>c</strong></li></ul></li></ul>`; !strings.Contains(out, want) {
		t.Errorf("presentación: %s", out)
	}
}
