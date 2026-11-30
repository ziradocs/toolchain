// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"fmt"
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

// frontMatterCollectionKeys sale de los tipos de rawFrontMatter: qué
// colección acepta cada llave que no es texto.
func TestFrontMatterCollectionKeys(t *testing.T) {
	keys := frontMatterCollectionKeys()
	want := map[string]collectionKinds{
		"ast_capabilities": {seq: true},
		"variables":        {mapping: true}, "layout_defaults": {mapping: true}, "numbering": {mapping: true},
		"toc": {mapping: true}, "page": {mapping: true}, "watermark": {mapping: true},
		"header": {mapping: true}, "footer": {mapping: true},
	}
	for k, w := range want {
		if keys[k] != w {
			t.Errorf("%s: %+v, want %+v", k, keys[k], w)
		}
	}
	for _, k := range []string{"title", "author", "mode", "date", "theme", "lang"} {
		if _, ok := keys[k]; ok {
			t.Errorf("%s is a collection key", k)
		}
	}
}

// Una llave que acepta un texto o un mapa (watermark, page, toc, numbering,
// header, footer) y recibe una lista en línea la recibe entre comillas, como
// en main antes de #595: el documento se lee igual que con la lista escrita
// entre comillas. Sin comillas, "watermark: [Borrador]" se descartaba con
// FRONT007.
func TestFrontMatterEscapingQuotesAListForAMapKey(t *testing.T) {
	const body = "\n---\n\n# Action Items\n\n- [ ] Revisar el informe\n- [ ] Enviar el resumen\n\n## Próximos pasos\n\nTexto.\n"
	for _, key := range []string{"watermark", "page", "toc", "numbering", "header", "footer"} {
		parse := func(value string) string {
			doc, diags := New(util.NewNoop()).ParseDocument("---\ntitle: T\n"+key+": "+value+body, "d.doclang")
			var ds []string
			for _, d := range diags {
				ds = append(ds, d.RuleID+" "+d.Message)
			}
			raw := ""
			if doc != nil && doc.FrontMatter != nil {
				raw = fmt.Sprintf("%+v", doc.FrontMatter.Watermark) + fmt.Sprintf("%+v", doc.FrontMatter.Variables)
			}
			return strings.Join(ds, "; ") + " | " + raw
		}
		if got, want := parse("[Borrador]"), parse(`"[Borrador]"`); got != want {
			t.Errorf("%s: [Borrador] reads %q, \"[Borrador]\" reads %q", key, got, want)
		}
	}
}
