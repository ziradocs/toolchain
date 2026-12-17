// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"fmt"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
)

func TestGenerateDocumentHTML_LocalizesTOC(t *testing.T) {
	tests := []struct {
		name, lang, contextLang string
		title, sidebar, toggle  string
		labelLang               string
	}{
		{"missing language", "", "", "Tabla de Contenidos", "Contenidos", "Mostrar u ocultar el índice", ""},
		{"unsupported language", "ja-JP", "", "Tabla de Contenidos", "Contenidos", "Mostrar u ocultar el índice", "es"},
		{"Spanish", "es-MX", "", "Tabla de Contenidos", "Contenidos", "Mostrar u ocultar el índice", ""},
		{"English", "en", "", "Table of Contents", "Contents", "Toggle contents panel", ""},
		{"Portuguese", "pt-BR", "", "Sumário", "Sumário", "Mostrar ou ocultar o sumário", ""},
		{"French", "fr-CA", "", "Table des matières", "Sommaire", "Afficher ou masquer le sommaire", ""},
		{"German", "DE-CH", "", "Inhaltsverzeichnis", "Inhalt", "Inhaltsverzeichnis ein- oder ausblenden", ""},
		{"Italian", "it", "", "Indice", "Indice", "Mostra o nascondi l’indice", ""},
		{"Catalan", "ca", "", "Índex", "Índex", "Mostra o amaga l’índex", ""},
		{"Dutch", "nl", "", "Inhoudsopgave", "Inhoud", "Inhoudsopgave tonen of verbergen", ""},
		{"explicit context wins", "fr", " EN_GB ", "Table of Contents", "Contents", "Toggle contents panel", "en"},
		{"explicit context without frontmatter", "", "en", "Table of Contents", "Contents", "Toggle contents panel", "en"},
		{"unsupported explicit context wins", "en", "ja-JP", "Tabla de Contenidos", "Contenidos", "Mostrar u ocultar el índice", "es"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := &ast.AST{
				ContentBlocks: []ast.ContentBlock{{BlockType: "content", Title: "Author & title"}},
			}
			if tt.lang != "" {
				doc.FrontMatter = &ast.FrontMatterNode{Lang: tt.lang}
			}
			ctx := &renderer.RenderContext{Lang: tt.contextLang}
			static := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{TOC: true}, ctx)
			interactive := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{TOC: true, InteractiveViewer: true}, ctx)
			langAttr := ""
			if tt.labelLang != "" {
				langAttr = fmt.Sprintf(` lang="%s"`, tt.labelLang)
			}

			for _, want := range []string{
				fmt.Sprintf("<div class=\"toc\">\n    <h2%s>%s</h2>", langAttr, tt.title),
				`>Author &amp; title</a>`,
			} {
				if !strings.Contains(static, want) {
					t.Errorf("static TOC missing %q", want)
				}
			}
			for _, want := range []string{
				fmt.Sprintf(`<h2 class="sidebar-title"><span id="doclang-TOC-title"%s>%s</span></h2>`, langAttr, tt.sidebar),
				`id="sidebar-toc" aria-labelledby="doclang-TOC-title">`,
				fmt.Sprintf(`id="sidebar-toggle" aria-label="%s"%s>`, tt.toggle, langAttr),
				`<span class="toc-text">Author &amp; title</span>`,
			} {
				if !strings.Contains(interactive, want) {
					t.Errorf("interactive TOC missing %q", want)
				}
			}
			if strings.Contains(static, `id="sidebar-toc"`) || strings.Contains(interactive, `<div class="toc">`) {
				t.Error("static and interactive TOCs must be rendered separately")
			}
			rootLang := tt.lang
			if rootLang == "" {
				rootLang = "es"
			}
			if !strings.Contains(static, fmt.Sprintf(`<html lang="%s"`, rootLang)) ||
				!strings.Contains(interactive, fmt.Sprintf(`<html lang="%s"`, rootLang)) {
				t.Errorf("HTML did not preserve document language %q", rootLang)
			}
			if ctx.Lang != tt.contextLang {
				t.Errorf("rendering changed the caller's context language to %q", ctx.Lang)
			}
		})
	}
}

func TestGenerateDocumentHTML_OmitsDisabledTOC(t *testing.T) {
	doc := &ast.AST{FrontMatter: &ast.FrontMatterNode{Lang: "de"}}
	for _, viewer := range []bool{false, true} {
		html := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{InteractiveViewer: viewer}, nil)
		if strings.Contains(html, `<div class="toc">`) || strings.Contains(html, `id="sidebar-toc"`) || strings.Contains(html, `id="sidebar-toggle"`) {
			t.Errorf("TOC rendered when disabled (interactive viewer: %t)", viewer)
		}
	}
}

func TestGenerateDocumentHTML_TOCLabelIDDoesNotCollideWithDocumentAnchors(t *testing.T) {
	tests := []struct {
		name, source, authorAnchor string
	}{
		{"section title", "# doclang-TOC-title\n", `<h1 id="doclang-toc-title">doclang-TOC-title</h1>`},
		{"subsection title", "# Section\n\n## doclang-TOC-title\n", `<h2 id="doclang-toc-title">doclang-TOC-title</h2>`},
		{
			"declared subsection ID",
			"---\nmode: strict\n---\n\nSECTION \"Section\"\n\nSECTION \"Author subsection\"\n  level: 2\n  id: doclang-TOC-title\n",
			`<h2 id="doclang-toc-title">Author subsection</h2>`,
		},
		{
			"cross-reference label",
			"# Section\n\n<<math>>\nx = 1\nlabel: \"doclang-TOC-title\"\n<<end>>\n",
			`id="doclang-toc-title"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, diags := parser.New(util.NewNoop()).ParseDocument(tt.source, "test.doclang")
			if doc == nil {
				t.Fatalf("ParseDocument: %v", diags)
			}
			doc, err := xref.Transform(doc)
			if err != nil {
				t.Fatalf("xref.Transform: %v", err)
			}
			html := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{TOC: true, TOCDepth: 2, InteractiveViewer: true}, nil)
			if !strings.Contains(html, tt.authorAnchor) {
				t.Errorf("missing author anchor %q", tt.authorAnchor)
			}
			if strings.Count(html, `id="doclang-TOC-title"`) != 1 ||
				!strings.Contains(html, `<span id="doclang-TOC-title">Contenidos</span>`) {
				t.Error("the sidebar title must have its own ID, outside the heading IDs tracked by the viewer")
			}
		})
	}
}
