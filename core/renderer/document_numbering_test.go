// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

func numberingDoc(fm *ast.FrontMatterNode, blocks ...ast.ContentBlock) *ast.AST {
	return &ast.AST{FrontMatter: fm, ContentBlocks: blocks}
}

func TestNumberedSections(t *testing.T) {
	first := func(h string) ast.ContentBlock { return ast.ContentBlock{BlockType: "title", Heading: h} }
	next := func(h string) ast.ContentBlock { return ast.ContentBlock{BlockType: "content", Title: h} }
	untitled := ast.ContentBlock{BlockType: "content"}
	source := func(s string) *string { return &s }

	cases := []struct {
		name string
		doc  *ast.AST
		want []bool
	}{
		{"sin front matter", numberingDoc(nil, first("Preamble"), next("A")), []bool{false, true}},
		{"front matter sin title", numberingDoc(&ast.FrontMatterNode{Author: "Ana"}, first("Informe"), next("A")), []bool{false, true}},
		{"title en blanco", numberingDoc(&ast.FrontMatterNode{Title: "  "}, first("Informe"), next("A")), []bool{false, true}},
		{"title igual", numberingDoc(&ast.FrontMatterNode{Title: "Informe"}, first("Informe"), next("A")), []bool{false, true}},
		{"title igual con énfasis y mayúsculas", numberingDoc(&ast.FrontMatterNode{Title: "Informe  anual"}, first("**informe** Anual"), next("A")), []bool{false, true}},
		{"title igual por variable", numberingDoc(&ast.FrontMatterNode{Title: "Informe"}, first("{{title}}"), next("A")), []bool{false, true}},
		{"variable en los dos", numberingDoc(&ast.FrontMatterNode{Title: "Informe {{author}}", Author: "Ana"}, first("Informe Ana"), next("A")), []bool{false, true}},
		{"title distinto", numberingDoc(&ast.FrontMatterNode{Title: "Informe"}, first("Ventas"), next("A"), next("B")), []bool{true, true, true}},
		{"title distinto, contenido antes", numberingDoc(&ast.FrontMatterNode{Title: "Informe"}, untitled, first("Ventas"), next("A")), []bool{false, true, true}},
		{"una sola sección", numberingDoc(&ast.FrontMatterNode{Title: "Informe"}, first("Ventas")), []bool{false}},
		{"solo secciones sin título aparte", numberingDoc(&ast.FrontMatterNode{Title: "Informe"}, next("A"), next("B")), []bool{true, true}},
		{"un filtro antepone una sección", numberingDoc(&ast.FrontMatterNode{Title: "Informe"}, next("Resumen"), first("Ventas"), next("A")), []bool{true, true, true}},
		{"un filtro antepone una sección al título", numberingDoc(&ast.FrontMatterNode{Title: "Informe"}, next("Resumen"), first("Informe"), next("A")), []bool{true, false, true}},
		{"--title sobre un title igual", numberingDoc(&ast.FrontMatterNode{Title: "Otra", SourceTitle: source("Informe")}, first("Informe"), next("A")), []bool{false, true}},
		{"--title sobre {{title}}", numberingDoc(&ast.FrontMatterNode{Title: "Otra", SourceTitle: source("Informe")}, first("{{title}}"), next("A")), []bool{false, true}},
		{"--title sin title en la fuente", numberingDoc(&ast.FrontMatterNode{Title: "Otra", SourceTitle: source("")}, first("Informe"), next("A")), []bool{false, true}},
		{"--title igual a la primera sección", numberingDoc(&ast.FrontMatterNode{Title: "Ventas", SourceTitle: source("Informe")}, first("Ventas"), next("A")), []bool{true, true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NumberedSections(tc.doc); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("NumberedSections() = %v, want %v", got, tc.want)
			}
		})
	}
	if NumberedSections(nil) != nil {
		t.Error("NumberedSections(nil) != nil")
	}
}

// Las cuatro superficies del HTML dan el mismo número a cada sección.
func TestGenerateDocumentHTML_FirstSectionNumberedUnderDeclaredTitle(t *testing.T) {
	doc := numberingDoc(&ast.FrontMatterNode{Title: "Informe"},
		ast.ContentBlock{BlockType: "title", Heading: "Ventas"},
		ast.ContentBlock{BlockType: "content", Title: "Costos"})
	opts := DocumentHTMLOptions{TOC: true, Numbering: true}
	pageView := opts
	pageView.ShowHeaders, pageView.ShowFooters = true, true
	viewer := opts
	viewer.InteractiveViewer = true

	body := []string{`<h1 id="ventas">1. Ventas</h1>`, `<h1 id="costos">2. Costos</h1>`}
	toc := []string{`<a href="#ventas">1. Ventas</a>`, `<a href="#costos">2. Costos</a>`}
	for name, tc := range map[string]struct {
		opts DocumentHTMLOptions
		want []string
	}{
		"corrido":   {opts, append(toc, body...)},
		"page-view": {pageView, append(toc, body...)},
		"viewer":    {viewer, body},
	} {
		html := GenerateDocumentHTML(doc, tc.opts, nil)
		for _, want := range tc.want {
			if !strings.Contains(html, want) {
				t.Errorf("%s: falta %q", name, want)
			}
		}
		if name == "viewer" {
			flat := strings.Join(strings.Fields(html), " ")
			for _, want := range []string{
				`<span class="toc-number">1.</span> <span class="toc-text">Ventas</span>`,
				`<span class="toc-number">2.</span> <span class="toc-text">Costos</span>`,
			} {
				if !strings.Contains(flat, want) {
					t.Errorf("viewer: falta %q", want)
				}
			}
		}
	}

	opts.Numbering = false
	if html := GenerateDocumentHTML(doc, opts, nil); !strings.Contains(html, `<h1 id="ventas">Ventas</h1>`) {
		t.Error("sin numeración la primera sección lleva número")
	}
}

// La sección elevada al lugar del título (--title igual a la primera
// sección) conserva su número, y la siguiente el suyo.
func TestGenerateDocumentHTML_HoistedFirstSectionKeepsNumber(t *testing.T) {
	source := "Informe"
	doc := numberingDoc(&ast.FrontMatterNode{Title: "Ventas", SourceTitle: &source},
		ast.ContentBlock{BlockType: "title", Heading: "Ventas"},
		ast.ContentBlock{BlockType: "content", Title: "Costos"})
	html := GenerateDocumentHTML(doc, DocumentHTMLOptions{Numbering: true, TitleBlock: &DocumentTitleBlock{HoistFirstSection: true}}, nil)
	for _, want := range []string{`<h1 id="ventas" class="doc-title">1. Ventas</h1>`, `<h1 id="costos">2. Costos</h1>`} {
		if !strings.Contains(html, want) {
			t.Errorf("falta %q", want)
		}
	}
}
