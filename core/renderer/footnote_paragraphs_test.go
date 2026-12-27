// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// Los párrafos de una nota no quedan pegados: en el HTML del documento cada
// uno va en su <p>, y en contentHTML los separa <br><br>.
func TestDocumentFootnoteParagraphs(t *testing.T) {
	doc := ast.NewAST(diagnostics.Position{})
	block := ast.NewContentBlock(diagnostics.Position{}, "content")
	note := ast.NewTextElement(diagnostics.Position{}, "[^1]: Uno.\n\n**Dos** <b>.")
	block.Elements = []ast.Element{note}
	doc.ContentBlocks = []ast.ContentBlock{*block}

	for _, opts := range []DocumentHTMLOptions{{}, {ShowHeaders: true}} {
		html := GenerateDocumentHTML(doc, opts, nil)
		if want := "<p>[^1]: Uno.</p><p><strong>Dos</strong> &lt;b&gt;.</p>"; !strings.Contains(html, want) {
			t.Errorf("falta %s", want)
		}
	}
	PopulateInlineHTML(doc, nil)
	if want := "[^1]: Uno.<br><br><strong>Dos</strong> &lt;b&gt;."; note.ContentHTML != want {
		t.Errorf("contentHTML = %q, quiero %q", note.ContentHTML, want)
	}
}

// Las imágenes inline de una nota pasan por el mismo filtro que las del
// cuerpo: sin red, una remota no llega al HTML.
func TestFootnoteParagraphImages(t *testing.T) {
	doc := ast.NewAST(diagnostics.Position{})
	block := ast.NewContentBlock(diagnostics.Position{}, "content")
	block.Elements = []ast.Element{ast.NewTextElement(diagnostics.Position{}, "[^1]: Uno.\n\nDos ![a](https://x.mx/a.png).")}
	doc.ContentBlocks = []ast.ContentBlock{*block}
	html := GenerateDocumentHTML(doc, DocumentHTMLOptions{}, &RenderContext{ImageMode: "offline-inline"})
	if strings.Contains(html, "x.mx") {
		t.Error("la imagen remota de una nota quedó en el HTML")
	}
}
