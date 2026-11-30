// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

var blankTitleNonce = regexp.MustCompile(`nonce-[^']*'|nonce="[^"]*"`)

// Un `title:` de puros espacios cuenta como no declarado: sin Title en las
// opciones (la vista previa del MCP de doclang), el documento sale igual que
// sin `title:`, con <title>Document</title> y el encabezado y el pie de la
// vista de página vacíos. Antes el <title> quedaba en blanco.
func TestGenerateDocumentHTML_BlankFrontMatterTitleIsNotDeclared(t *testing.T) {
	render := func(fm string, opts renderer.DocumentHTMLOptions) string {
		t.Helper()
		doc, _ := parser.New(util.NewNoop()).ParseDocument("---\n"+fm+"lang: es\n---\n\nTexto.\n", "")
		return blankTitleNonce.ReplaceAllString(renderer.GenerateDocumentHTML(doc, opts, renderer.NewDefaultRenderContext()), "")
	}
	for name, opts := range map[string]renderer.DocumentHTMLOptions{
		"flujo":           {},
		"vista de página": {ShowHeaders: true, ShowFooters: true},
	} {
		t.Run(name, func(t *testing.T) {
			blank, absent := render("title: \"   \"\n", opts), render("", opts)
			if !strings.Contains(blank, "<title>Document</title>") {
				t.Errorf("a blank title: leaves the <title> without the fallback")
			}
			if blank != absent {
				t.Errorf("a blank title: renders differently from no title:")
			}
			if declared := render("title: \"Informe\"\n", opts); !strings.Contains(declared, "<title>Informe</title>") {
				t.Errorf("a declared title: is lost")
			}
		})
	}
}
