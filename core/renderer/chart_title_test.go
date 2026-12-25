// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

func titledChart(chartType string) *ast.ChartElement {
	return &ast.ChartElement{
		ChartType: chartType, Title: "Ventas por región",
		Series: []string{"Norte"}, Data: [][]interface{}{{"Julio", 12.0}, {"Agosto", 13.5}},
	}
}

// El título de una gráfica sale una vez: en .chart-title, no dentro de la
// imagen. La que siembra TryAllChartsNative es la que se usa.
func TestRenderChartElement_TitleOutsideImage(t *testing.T) {
	for _, chartType := range []string{"bar", "line", "pie", "doughnut"} {
		t.Run(chartType, func(t *testing.T) {
			chart := titledChart(chartType)
			width, height := ChartDimensions(chart)
			bare, ok, err := RenderChartNativePNG(ChartWithoutTitle(chart), width, height)
			if !ok || err != nil {
				t.Fatalf("render sin título: ok=%v err=%v", ok, err)
			}
			titled, _, _ := RenderChartNativePNG(chart, width, height)
			if bytes.Equal(bare, titled) {
				t.Fatal("el PNG con título y sin título son iguales: la prueba no distingue")
			}

			doc := &ast.AST{ContentBlocks: []ast.ContentBlock{{Elements: []ast.Element{chart}}}}
			fetcher, native := TryAllChartsNative(doc, "png", "chromium")
			if !native {
				t.Fatal("la gráfica no es nativa")
			}
			if _, seeded := fetcher.seedCache[fetcher.chartHash(ChartWithoutTitle(chart), width, height)]; !seeded {
				t.Error("la siembra no sirve para la imagen que pide el HTML")
			}

			html := RenderElementToHTML(chart, nil, &RenderContext{ChartMode: "offline-inline", ChartFetcher: fetcher, Ctx: context.Background()})
			if n := strings.Count(html, `<div class="chart-title">Ventas por región</div>`); n != 1 {
				t.Errorf("títulos en el HTML = %d, want 1", n)
			}
			if !strings.Contains(html, base64.StdEncoding.EncodeToString(bare)) {
				t.Error("la imagen no es la de la gráfica sin título")
			}
			if chart.Title != "Ventas por región" {
				t.Error("se modificó el elemento del AST")
			}
		})
	}
}

func TestChartWithoutTitle(t *testing.T) {
	if ChartWithoutTitle(nil) != nil {
		t.Error("ChartWithoutTitle(nil) != nil")
	}
	untitled := &ast.ChartElement{ChartType: "bar"}
	if ChartWithoutTitle(untitled) != untitled {
		t.Error("una gráfica sin título no necesita copia")
	}
	chart := titledChart("bar")
	chart.Options = map[string]interface{}{"plugins": map[string]interface{}{"title": map[string]interface{}{"text": "Propio"}}}
	optionsTitle := func(e *ast.ChartElement) bool {
		_, ok := e.Options["plugins"].(map[string]interface{})["title"]
		return ok
	}
	if bare := ChartWithoutTitle(chart); bare.Title != "" || chart.Title == "" || !optionsTitle(bare) {
		t.Errorf("un título de options distinto debe quedarse: %+v", bare)
	}
	// El mismo texto en los dos lugares sale una vez, y el AST no cambia.
	chart.Options["plugins"].(map[string]interface{})["title"].(map[string]interface{})["text"] = "Ventas  por región"
	if bare := ChartWithoutTitle(chart); optionsTitle(bare) || !optionsTitle(chart) {
		t.Errorf("título de options repetido: copia %+v, original %+v", bare.Options, chart.Options)
	}
	if html := RenderElementToHTML(chart, nil, nil); strings.Count(html, "por región") != 1 {
		t.Errorf("el título sale repetido en el navegador:\n%s", html)
	}
}

// Una figura y su título no se separan entre hojas.
func TestDocumentPrintCSS_KeepsFigureWithTitle(t *testing.T) {
	html := GenerateDocumentHTML(&ast.AST{}, DocumentHTMLOptions{}, nil)
	print := html[strings.Index(html, "@media print"):]
	flat := strings.Join(strings.Fields(print), " ")
	for _, want := range []string{
		`.chart-wrapper, .mermaid-container, .plantuml-container, .map-wrapper { page-break-inside: avoid; break-inside: avoid; }`,
		`.chart-title, .mermaid-title, .plantuml-title, .map-title { page-break-after: avoid; break-after: avoid; }`,
		`.plantuml-container svg, .plantuml-container img { max-height: calc(100vh - var(--doclang-figure-reserve, 9em)); }`,
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("falta %q", want)
		}
	}
}

type stubPlantUML struct {
	PlantUMLFetcher
	svg string
}

func (s stubPlantUML) FetchDiagramInline(context.Context, string) (string, error) { return s.svg, nil }

// PlantUML pide estirar su dibujo a la caja (preserveAspectRatio="none"): se
// quita de la raíz para que reducirlo no lo deforme, y solo de la raíz.
func TestRenderPlantUMLInline_KeepsAspectRatio(t *testing.T) {
	const image = `<image preserveAspectRatio="none" width="1" height="1"/>`
	svg := `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" height="1800px" preserveAspectRatio="none" viewBox="0 0 300 1800">` + image + `</svg>`
	html := RenderElementToHTML(&ast.PlantUMLElement{Content: "A -> B"}, nil,
		&RenderContext{PlantUMLMode: "offline-inline", Fetcher: stubPlantUML{svg: svg}, Ctx: context.Background()})
	if !strings.Contains(html, `height="1800px" viewBox="0 0 300 1800">`+image) {
		t.Errorf("SVG = %s", html)
	}

	// width y height de style le ganarían a height: auto; lo demás se queda.
	svg = `<svg style="width:1600px;height:300px;background:#FFFFFF;" height="300px" preserveAspectRatio="none" viewBox="0 0 1600 300"><rect style="width:5px"/></svg>`
	html = RenderElementToHTML(&ast.PlantUMLElement{Content: "A -> B"}, nil,
		&RenderContext{PlantUMLMode: "offline-inline", Fetcher: stubPlantUML{svg: svg}, Ctx: context.Background()})
	if !strings.Contains(html, ` style="background:#FFFFFF;" height="300px" viewBox="0 0 1600 300"><rect style="width:5px"/>`) {
		t.Errorf("SVG = %s", html)
	}
}
