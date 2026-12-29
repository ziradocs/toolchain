// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package renderer

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

func decodeChartPNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	return img
}

// chartPNGDiff es la fracción de px de lienzo en los que big, promediada en
// bloques de scale x scale, se aparta de small.
func chartPNGDiff(small, big image.Image, scale int) float64 {
	b := small.Bounds()
	different := 0
	for y := range b.Dy() {
		for x := range b.Dx() {
			var sum [3]uint32
			for dy := range scale {
				for dx := range scale {
					r, g, bl, _ := big.At(x*scale+dx, y*scale+dy).RGBA()
					sum[0], sum[1], sum[2] = sum[0]+r>>8, sum[1]+g>>8, sum[2]+bl>>8
				}
			}
			r, g, bl, _ := small.At(x, y).RGBA()
			n := float64(scale * scale)
			if math.Abs(float64(sum[0])/n-float64(r>>8)) > 48 ||
				math.Abs(float64(sum[1])/n-float64(g>>8)) > 48 ||
				math.Abs(float64(sum[2])/n-float64(bl>>8)) > 48 {
				different++
			}
		}
	}
	return float64(different) / float64(b.Dx()*b.Dy())
}

// TestRenderPNGAtScale: la imagen agrandada es la misma gráfica que la de
// tamaño normal (mismo acomodo, mismos colores, misma letra), con más px.
func TestRenderPNGAtScale(t *testing.T) {
	months := [][]interface{}{{"Enero", 120.0, 80.0}, {"Febrero", 150.0, 95.0}, {"Marzo", 170.0, 110.0}}
	for name, elem := range map[string]*ast.ChartElement{
		"barras":            {ChartType: "bar", Series: []string{"Ingresos", "Costos & <otros>"}, Data: months},
		"barras negativas":  {ChartType: "bar", Series: []string{"S"}, Data: [][]interface{}{{"A", -5.0}, {"B", 8.0}}},
		"líneas":            {ChartType: "line", Series: []string{"México", "Perú"}, Data: months},
		"línea con hueco":   {ChartType: "line", Series: []string{"S"}, Data: [][]interface{}{{"A", 5.0}, {"B", nil}, {"C", 7.0}, {"D", 6.0}}},
		"pastel":            {ChartType: "pie", Data: [][]interface{}{{"Norte", 42.0}, {"Sur", 27.0}, {"Centro", 18.0}, {"Mínima", 0.05}}},
		"más de la mitad":   {ChartType: "pie", Data: [][]interface{}{{"Norte", 90.0}, {"Sur", 10.0}}},
		"una rebanada":      {ChartType: "pie", Data: [][]interface{}{{"Todo", 42.0}}},
		"dona":              {ChartType: "doughnut", Data: [][]interface{}{{"Norte", 42.0}, {"Sur", 27.0}}},
		"etiquetas giradas": {ChartType: "line", Series: []string{"S"}, Data: manyCategories(14, 1)},
		"en cero":           {ChartType: "pie", Data: [][]interface{}{{"Nada", 0.0}}},
		"título":            {ChartType: "bar", Title: "Ventas\n2026", Series: []string{"S"}, Data: [][]interface{}{{"A", 5.0}}},
	} {
		t.Run(name, func(t *testing.T) {
			const width, height, scale = 800, 500, 3
			small, ok, err := RenderChartNativePNG(elem, width, height)
			if !ok || err != nil {
				t.Fatalf("RenderChartNativePNG: ok=%v err=%v", ok, err)
			}
			big, ok, err := NewNativeChartFetcher().RenderPNGAtScale(elem, width, height, scale)
			if !ok || err != nil {
				t.Fatalf("RenderPNGAtScale: ok=%v err=%v", ok, err)
			}
			bigImg := decodeChartPNG(t, big)
			if b := bigImg.Bounds(); b.Dx() != width*scale || b.Dy() != height*scale {
				t.Fatalf("PNG is %dx%d, want %dx%d", b.Dx(), b.Dy(), width*scale, height*scale)
			}
			if diff := chartPNGDiff(decodeChartPNG(t, small), bigImg, scale); diff > 0.001 {
				t.Errorf("%.3f%% of the canvas differs from the 1x chart", diff*100)
			}
		})
	}
}

func TestRenderPNGAtScale_ThemeColors(t *testing.T) {
	f := NewNativeChartFetcher()
	f.SetCategoricalColors([]string{"rgba(255, 0, 0, 0.5)"})
	f.SetChartThemeColors(ChartThemeColors{Surface: "#0000ff"})
	elem := &ast.ChartElement{ChartType: "bar", Series: []string{"S"}, Data: [][]interface{}{{"A", 5.0}}}
	data, ok, err := f.RenderPNGAtScale(elem, 600, 375, 2)
	if !ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	img := decodeChartPNG(t, data)
	if r, g, b, _ := img.At(2, 2).RGBA(); r != 0 || g != 0 || b>>8 != 255 {
		t.Errorf("surface = %d,%d,%d, want blue", r>>8, g>>8, b>>8)
	}
	if r, _, b, _ := img.At(600, 500).RGBA(); r>>8 < 120 || r>>8 > 135 || b>>8 < 120 || b>>8 > 135 {
		t.Errorf("bar = r%d b%d, want half red over blue", r>>8, b>>8)
	}
}

func TestRenderPNGAtScale_Rejects(t *testing.T) {
	bar := &ast.ChartElement{ChartType: "bar", Series: []string{"S"}, Data: [][]interface{}{{"A", 5.0}}}
	f := NewNativeChartFetcher()
	for _, scale := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if _, _, err := f.RenderPNGAtScale(bar, 600, 375, scale); err == nil {
			t.Errorf("scale %g must fail", scale)
		}
	}
	if _, ok, err := f.RenderPNGAtScale(&ast.ChartElement{ChartType: "radar"}, 600, 375, 2); ok || err != nil {
		t.Errorf("radar: ok=%v err=%v, want no native rendering", ok, err)
	}
	if _, ok, err := f.RenderPNGAtScale(&ast.ChartElement{ChartType: "bar"}, 600, 375, 2); !ok || err == nil {
		t.Errorf("no data: ok=%v err=%v, want an error", ok, err)
	}
	for _, svg := range []string{
		`<svg><rect x="1"/></svg>`,
		`<svg><path d="C 1 2 3 4 5 6" style="fill:red"/></svg>`,
		`<svg><path d="M 1" style="fill:red"/></svg>`,
		`<svg><path d="M 1 1" stroke-dasharray="4, 2" style="stroke-width:1;stroke:red;fill:none"/></svg>`,
		`<svg><text x="1" y="1" style="fill:red;font-size:16px" transform="scale(2)">a</text></svg>`,
		`<svg><circle cx="1" cy="" r="2" style="fill:red"/></svg>`,
		`<svg><path`,
	} {
		if _, err := rasterizeChartSVG([]byte(svg), 10, 10, 1, 1); err == nil {
			t.Errorf("%s must fail", strings.TrimSpace(svg))
		}
	}
}
