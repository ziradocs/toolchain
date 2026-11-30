// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// En un documento que el detector puntúa, la regla de escape del normalizador
// deja como está la lista o el mapa en línea de una llave que espera uno
// (ast_capabilities, variables: las que no son texto en rawFrontMatter), y
// escapa como siempre el valor de una llave de texto que parece una lista o un
// mapa: sin comillas, "title: [Q3]" era una lista y el build fallaba
// ("cannot unmarshal !!seq into string").
func TestFrontMatterEscapingKeepsCollectionsAndQuotesText(t *testing.T) {
	const body = "\n---\n\n# Action Items\n\n- [ ] Revisar el informe\n- [ ] Enviar el resumen\n\n## Próximos pasos\n\nTexto.\n"
	for line, check := range map[string]func(fm *ast.FrontMatterNode) bool{
		"title: [Q3]":                    func(fm *ast.FrontMatterNode) bool { return fm.Title == "[Q3]" },
		"title: [Borrador] Informe [v2]": func(fm *ast.FrontMatterNode) bool { return fm.Title == "[Borrador] Informe [v2]" },
		"title: {beta}":                  func(fm *ast.FrontMatterNode) bool { return fm.Title == "{beta}" },
		"author: [Ana, Luis]":            func(fm *ast.FrontMatterNode) bool { return fm.Author == "[Ana, Luis]" },
		"ast_capabilities: [math-source-v1]": func(fm *ast.FrontMatterNode) bool {
			return ast.SourceDeclaresCapability(fm, ast.MathSourceCapability)
		},
		"variables: {equipo: Ventas}": func(fm *ast.FrontMatterNode) bool { return fm.Variables["equipo"] == "Ventas" },
	} {
		src := "---\ntitle: T\n" + line + body
		if strings.HasPrefix(line, "title:") {
			src = "---\n" + line + body
		}
		doc, diags := New(util.NewNoop()).ParseDocument(src, "d.doclang")
		for _, d := range diags {
			if d.IsError() {
				t.Errorf("%q: %s", line, d.Message)
			}
		}
		if doc == nil || doc.FrontMatter == nil || !check(doc.FrontMatter) {
			t.Errorf("%q: front matter %+v", line, doc.FrontMatter)
		}
	}
}

// frontMatterCollectionKeys sale de los campos de rawFrontMatter.
func TestFrontMatterCollectionKeys(t *testing.T) {
	keys := frontMatterCollectionKeys()
	for _, k := range []string{"ast_capabilities", "variables", "layout_defaults", "numbering", "toc", "page", "watermark", "header", "footer"} {
		if !keys[k] {
			t.Errorf("%s is not a collection key", k)
		}
	}
	for _, k := range []string{"title", "author", "mode", "date", "theme", "lang"} {
		if keys[k] {
			t.Errorf("%s is a collection key", k)
		}
	}
}
