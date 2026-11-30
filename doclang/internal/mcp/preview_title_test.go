// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

// La vista previa no tiene nombre de archivo: sin `title:` ni `#`, el
// <title> es "Document". Un `title:` de puros espacios no cuenta como
// declarado, así que da lo mismo; antes dejaba el <title> en blanco. Con un
// `#` el título es ese encabezado.
func TestPreviewTool_BlankTitleFallsBack(t *testing.T) {
	probe := &ast.AST{FrontMatter: &ast.FrontMatterNode{Title: "   "}}
	if strings.Contains(renderer.GenerateDocumentHTML(probe, renderer.DocumentHTMLOptions{}, renderer.NewDefaultRenderContext()), "<title>   </title>") {
		t.Skip("this core writes a blank title: into the <title>")
	}
	session, ctx := newTestSession(t)
	for src, want := range map[string]string{
		"---\ntitle: \"   \"\n---\n\nTexto.\n":                   "<title>Document</title>",
		"---\ntitle: \"   \"\ntheme: page-view\n---\n\nTexto.\n": "<title>Document</title>",
		"Texto.\n": "<title>Document</title>",
		"---\ntitle: \"   \"\n---\n\n# Informe\n\nTexto.\n":       "<title>Informe</title>",
		"---\ntitle: \"Declarado\"\n---\n\n# Informe\n\nTexto.\n": "<title>Declarado</title>",
	} {
		res := callTool(t, session, ctx, "preview", map[string]any{"source": src})
		if res.IsError {
			t.Fatalf("%q: preview failed: %s", src, resultText(t, res))
		}
		if html := resultText(t, res); !strings.Contains(html, want) {
			t.Errorf("%q: want %s", src, want)
		}
	}
}
