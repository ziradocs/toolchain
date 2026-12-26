// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package chromium

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

const tallSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="300" height="1800" viewBox="0 0 300 1800"><rect width="300" height="1800" fill="#ccc"/></svg>`

// tallMermaid entrega siempre un diagrama más alto que la hoja.
type tallMermaid struct{ renderer.MermaidFetcher }

func (tallMermaid) FetchInline(context.Context, string) (string, error) { return tallSVG, nil }

var pdfPagePattern = regexp.MustCompile(`/Type\s*/Page\b`)

// Una figura más alta que la hoja queda en una sola, con su título o su pie
// y con el encabezado que la precede. Se cuentan hojas del PDF: si algo se
// separara o la figura se partiera, habría más de una.
func TestPrintedFigure_StaysWithTitleAndHeading(t *testing.T) {
	r := newTestChromiumRenderer(t)
	var tallPNG bytes.Buffer
	if err := png.Encode(&tallPNG, image.NewGray(image.Rect(0, 0, 300, 1800))); err != nil {
		t.Fatal(err)
	}
	assets := t.TempDir()
	if err := os.WriteFile(filepath.Join(assets, "alta.png"), tallPNG.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("Un pie de figura largo que ocupa varios renglones. ", 6)
	figures := map[string]ast.Element{
		"mermaid": &ast.MermaidElement{Content: "graph TD", Title: "De la solicitud al alta"},
		"imagen": &ast.ImageElement{
			Source: "alta.png", Alt: "Alta", Caption: long,
		},
		"imagen sin figure": ast.NewRawHTMLTextElement(ast.BaseNode{}.Position,
			`<img src="data:image/png;base64,`+base64.StdEncoding.EncodeToString(tallPNG.Bytes())+`" alt="Alta">`),
	}
	html := func(s string) ast.Element { return ast.NewRawHTMLTextElement(ast.BaseNode{}.Position, s) }
	h2 := html("<h2>Un subtítulo de la sección</h2>")
	h3 := html("<h3>Tres</h3>")
	// Encabezados tan grandes como los de los temas academic y technical.
	large := map[string]string{"--doclang-print-padding": "0", "--doclang-font-size-base": "11pt", "--doclang-line-height": "1.8",
		"--doclang-h1-size": "2.2em", "--doclang-h2-size": "1.8em", "--doclang-h3-size": "1.4em"}
	for name, figure := range figures {
		for _, tc := range []struct {
			name  string
			block ast.ContentBlock
			theme map[string]string
		}{
			{"sola", ast.ContentBlock{Elements: []ast.Element{figure}}, nil},
			{"tras h1", ast.ContentBlock{Title: "Evolución mensual de las ventas y de los costos por región durante el tercer trimestre de 2026, comparada con el mismo periodo del año anterior", Elements: []ast.Element{figure}}, nil},
			{"tras h1 y h2", ast.ContentBlock{Title: "Ventas por región", Elements: []ast.Element{h2, figure}}, nil},
			{"tras h1, h2 y h3 grandes", ast.ContentBlock{Title: "Evolución mensual de las ventas y de los costos por región durante el tercer trimestre de 2026", Elements: []ast.Element{html("<h2>Detalle por canal de distribución y por tipo de cliente durante el tercer trimestre de 2026</h2>"), h3, figure}}, large},
		} {
			t.Run(name+" "+tc.name, func(t *testing.T) {
				theme := tc.theme
				if theme == nil {
					theme = map[string]string{"--doclang-print-padding": "0"} // como los temas de doclang
				}
				doc := &ast.AST{ContentBlocks: []ast.ContentBlock{tc.block}}
				page := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{MermaidMode: "offline-inline",
					ThemeVariables: theme},
					&renderer.RenderContext{MermaidMode: "offline-inline", MermaidFetcher: tallMermaid{},
						ImageMode: "offline-inline", AssetRoot: assets, Ctx: context.Background()})
				if !strings.Contains(page, `<img src="data:image/png`) && !strings.Contains(page, tallSVG) {
					t.Fatal("la figura no está en el HTML")
				}
				out := filepath.Join(t.TempDir(), "out.pdf")
				if err := r.RenderHTMLToPDF(context.Background(), page, out, DefaultPDFOptions()); err != nil {
					t.Fatal(err)
				}
				pdf, err := os.ReadFile(out)
				if err != nil {
					t.Fatal(err)
				}
				if n := len(pdfPagePattern.FindAll(pdf, -1)); n != 1 {
					t.Errorf("hojas = %d, want 1", n)
				}
			})
		}
	}
}
