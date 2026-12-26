// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

var (
	docxHeading1Pattern = regexp.MustCompile(`(?s)<w:pStyle w:val="Heading1">.*?</w:p>`)
	docxRunTextPattern  = regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>`)
	mdHeadingPattern    = regexp.MustCompile(`(?m)^##? (.+)$`)
	mdTOCPattern        = regexp.MustCompile(`(?m)^- \[([^\]]+)\]`)
)

// El índice y el cuerpo del DOCX y del Markdown dan a cada sección el mismo
// número que el HTML (renderer.NumberedSections): el primer encabezado es la
// sección 1 si el front matter declara otro título, y no lleva número si es
// el título del documento.
func TestSectionNumbers_SameInDOCXAndMarkdown(t *testing.T) {
	for _, tc := range []struct {
		name, title string
		want        []string
	}{
		{"otro título", "Two Sections", []string{"1. Executive Summary", "2. Introduction", "3. Conclusion"}},
		{"el mismo título", "Executive  **Summary**", []string{"Executive Summary", "1. Introduction", "2. Conclusion"}},
		{"sin título", "", []string{"Executive Summary", "1. Introduction", "2. Conclusion"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			build := func() *ast.AST {
				doc := astWithTwoSections()
				doc.FrontMatter.Title = tc.title
				return doc
			}
			xml := buildDOCXXML(t, build(), GeneratorOptions{TOC: true, Numbering: true})
			var headings []string
			for _, p := range docxHeading1Pattern.FindAllString(xml, -1) {
				text := ""
				for _, m := range docxRunTextPattern.FindAllStringSubmatch(p, -1) {
					text += m[1]
				}
				headings = append(headings, text)
			}
			if !reflect.DeepEqual(headings, tc.want) {
				t.Errorf("DOCX, cuerpo = %q, want %q", headings, tc.want)
			}
			for _, want := range tc.want {
				if n := strings.Count(xml, "<w:t>"+want+"</w:t>"); n != 2 {
					t.Errorf("DOCX: %q sale %d veces, want 2 (índice y cuerpo)", want, n)
				}
			}

			output := filepath.Join(t.TempDir(), "out.md")
			if err := NewMarkdownGenerator(newTestLogger()).Generate(build(), output, GeneratorOptions{TOC: true, Numbering: true}); err != nil {
				t.Fatal(err)
			}
			md, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			var body, toc []string
			for _, m := range mdHeadingPattern.FindAllStringSubmatch(string(md), -1) {
				if m[1] != tc.title && m[1] != "Tabla de Contenidos" {
					body = append(body, m[1])
				}
			}
			for _, m := range mdTOCPattern.FindAllStringSubmatch(string(md), -1) {
				toc = append(toc, m[1])
			}
			if !reflect.DeepEqual(body, tc.want) || !reflect.DeepEqual(toc, tc.want) {
				t.Errorf("Markdown: cuerpo %q, índice %q, want %q", body, toc, tc.want)
			}
		})
	}
}

// El título de una gráfica va en el DOCX como leyenda, en la misma hoja que
// su imagen, y no dentro del PNG.
func TestDOCXChart_TitleIsCaption(t *testing.T) {
	build := func(title string) (xml string, png []byte) {
		doc := astWithTwoSections()
		doc.ContentBlocks[1].Elements = append(doc.ContentBlocks[1].Elements, &ast.ChartElement{
			ChartType: "bar", Title: title, Series: []string{"Norte"},
			Data: [][]interface{}{{"Julio", 12.0}, {"Agosto", 13.5}},
		})
		output := filepath.Join(t.TempDir(), "out.docx")
		if err := New(newTestLogger()).Generate(doc, output, GeneratorOptions{Format: "docx"}); err != nil {
			t.Fatal(err)
		}
		media := docxMediaFiles(t, output)
		if len(media) != 1 {
			t.Fatalf("imágenes = %d, want 1", len(media))
		}
		for _, data := range media {
			png = data
		}
		return docxDocumentXML(t, output), png
	}
	xml, png := build("Ventas por región")
	bareXML, barePNG := build("")
	if string(png) != string(barePNG) {
		t.Error("el PNG cambia con el título: sigue dibujado dentro")
	}
	if n := strings.Count(xml, "<w:t>Ventas por región</w:t>"); n != 1 {
		t.Errorf("leyendas = %d, want 1", n)
	}
	if a, b := strings.Count(xml, "<w:keepNext"), strings.Count(bareXML, "<w:keepNext"); a != b+1 {
		t.Errorf("keepNext = %d con título y %d sin él: la imagen no queda con su leyenda", a, b)
	}
}
