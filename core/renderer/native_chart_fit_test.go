// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package renderer

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/go-analyze/charts"

	"go.ziradocs.com/core/v2/ast"
)

// manyCategories son n categorías de nombre largo con series valores de 10 a 20.
func manyCategories(n, series int) [][]interface{} {
	data := make([][]interface{}, n)
	for i := range data {
		data[i] = []interface{}{fmt.Sprintf("Categoría %d", i)}
		for range series {
			data[i] = append(data[i], float64(10+i%11))
		}
	}
	return data
}

var svgText = regexp.MustCompile(`<text x="(-?\d+)" y="(-?\d+)"[^>]*?(transform="rotate\(90\.00[^"]*")?>([^<]*)</text>`)

// nativeCategoryTexts dibuja elem y devuelve las etiquetas de categoría que
// salieron, si van giradas y la distancia mínima entre dos.
func nativeCategoryTexts(t *testing.T, elem *ast.ChartElement, width, height int) (texts []string, rotated bool, gap int) {
	t.Helper()
	svg, ok, err := drawNativeChart(elem, width, height, charts.ChartOutputSVG, nil, ChartThemeColors{})
	if !ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	p := charts.NewPainter(charts.PainterOptions{OutputFormat: charts.ChartOutputPNG, Width: 10, Height: 10})
	end := -1
	gap = width
	for _, m := range svgText.FindAllStringSubmatch(string(svg), -1) {
		if !strings.HasPrefix(m[4], "C") {
			continue
		}
		var x int
		_, _ = fmt.Sscan(m[1], &x)
		w := 16
		if m[3] == "" {
			w = p.MeasureText(m[4], 0, charts.FontStyle{FontSize: 12, FontColor: charts.ColorBlack}).Width()
		} else {
			rotated = true
		}
		if end >= 0 {
			gap = min(gap, x-end)
		}
		end = x + w
		texts = append(texts, m[4])
	}
	return texts, rotated, gap
}

// TestNativeCategoryLabels: las etiquetas nunca se enciman, y salen todas
// mientras quepan de pie. La librería se saltaba siete de doce meses y
// encimaba los dos últimos.
func TestNativeCategoryLabels(t *testing.T) {
	short := func(n int) [][]interface{} {
		data := manyCategories(n, 1)
		for i := range data {
			data[i][0] = fmt.Sprintf("C%d", i)
		}
		return data
	}
	for _, chartType := range []string{"bar", "line"} {
		for _, tc := range []struct {
			name    string
			data    [][]interface{}
			all     bool
			rotated bool
		}{
			{"pocas", manyCategories(4, 1), true, false},
			{"doce", manyCategories(12, 1), true, true},
			{"dieciocho", manyCategories(18, 1), true, true},
			{"sesenta", manyCategories(60, 1), false, true},
			{"trescientas", manyCategories(300, 1), false, true},
			{"cortas", short(12), true, false},
			{"muchas cortas", short(40), false, false},
			{"una", manyCategories(1, 1), true, false},
			{"dos", manyCategories(2, 1), true, false},
		} {
			t.Run(chartType+"/"+tc.name, func(t *testing.T) {
				texts, rotated, gap := nativeCategoryTexts(t, &ast.ChartElement{ChartType: chartType, Series: []string{"S"}, Data: tc.data}, 800, 500)
				if (len(texts) == len(tc.data)) != tc.all || len(texts) == 0 {
					t.Errorf("%d of %d labels, want all = %v", len(texts), len(tc.data), tc.all)
				}
				if rotated != tc.rotated {
					t.Errorf("rotated = %v, want %v", rotated, tc.rotated)
				}
				if gap < 1 {
					t.Errorf("two labels overlap by %d px", -gap)
				}
			})
		}
	}
}

func TestNativeCategoryLabels_Truncates(t *testing.T) {
	data := manyCategories(5, 1)
	data[1][0] = "C" + strings.Repeat("é", 200)
	texts, _, _ := nativeCategoryTexts(t, &ast.ChartElement{ChartType: "bar", Series: []string{"S"}, Data: data}, 800, 500)
	if len(texts) != 5 || !strings.HasSuffix(texts[1], "é…") || len([]rune(texts[1])) > 50 {
		t.Errorf("labels = %q, want the second one cut", texts)
	}
	if !slices.Contains(texts, "Categoría 4") {
		t.Errorf("labels = %q: the short ones must stay whole", texts)
	}
}

// barsChart es una gráfica de barras con valores de top/2 a top.
func barsChart(categories, series int, top float64) *ast.ChartElement {
	elem := &ast.ChartElement{ChartType: "bar"}
	for j := range series {
		elem.Series = append(elem.Series, fmt.Sprintf("S%d", j))
	}
	for i := range categories {
		row := []interface{}{fmt.Sprintf("C%d", i)}
		for j := range series {
			row = append(row, top*(0.5+float64((i+j)%6)/10))
		}
		elem.Data = append(elem.Data, row)
	}
	return elem
}

// TestNativeBars: una gráfica de barras tiene todas sus barras, de al menos 1
// px del lienzo en que se dibuja, sin importar el tamaño ni los valores; si no
// caben ni en el lienzo más grande, ver TestNativeBars_Solid. La librería las perdía sin error cuando sus márgenes no cabían.
func TestNativeBars(t *testing.T) {
	for _, width := range []int{400, 800} {
		for _, top := range []float64{1, 950, -950, 11200, 95000, 1e100} {
			for _, series := range []int{1, 2, 3, 4, 5, 8, 9, 12} {
				for _, categories := range []int{1, 2, 6, 10, 14, 22, 31, 36, 110, 365} {
					if categories*series > 370 {
						continue // lentas, y nada nuevo
					}
					elem := barsChart(categories, series, top)
					times := nativeCanvasTimes(elem, width)
					canvas := int(math.Round(float64(width) * times))
					svg, ok, err := drawNativeChart(elem, canvas, canvas*5/8, charts.ChartOutputSVG, nil, ChartThemeColors{})
					if !ok || err != nil {
						t.Fatalf("ok=%v err=%v", ok, err)
					}
					bars, thinnest := 0, canvas
					for _, m := range svgRect.FindAllStringSubmatch(string(svg), -1) {
						var left, right int
						_, _ = fmt.Sscan(m[1], &left)
						_, _ = fmt.Sscan(m[2], &right)
						if left > 0 || right < canvas { // el fondo no
							bars++
							thinnest = min(thinnest, right-left)
						}
					}
					// Más el cuadro de cada serie en la leyenda.
					if want := series*categories + series; bars != want || times < 2 && thinnest < 1 {
						t.Errorf("%d px, %d x %d up to %g: %d bars and legend icons, want %d; the thinnest is %d px", width, categories, series, top, bars, want, thinnest)
					}
					if times < 1.5 && thinnest < nativeMinBarWidth {
						t.Errorf("%d px, %d x %d up to %g: bars of %d px", width, categories, series, top, thinnest)
					}
				}
			}
		}
	}
}

// TestNativeBars_Solid: por muchas que sean, las barras conservan su color. Al
// reducir el lienzo sin tope quedaban de una fracción de px, casi
// transparentes. La imagen no tiene px transparentes.
func TestNativeBars_Solid(t *testing.T) {
	for _, tc := range []struct{ categories, scale int }{{110, 1}, {200, 1}, {365, 1}, {1000, 1}, {5000, 1}, {365, 3}} {
		categories, scale := tc.categories, tc.scale
		data, ok, err := NewNativeChartFetcher().RenderPNGAtScale(barsChart(categories, 1, 950), 800, 600, float64(scale))
		if !ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		solid := 0
		want := charts.GetDefaultTheme().GetSeriesColor(0)
		for y := range 600 * scale {
			for x := range 800 * scale {
				r, g, b, a := img.At(x, y).RGBA()
				if a != 0xffff {
					t.Fatalf("%d categories: transparent px at %d,%d", categories, x, y)
				}
				if uint8(r>>8) == want.R && uint8(g>>8) == want.G && uint8(b>>8) == want.B {
					solid++
				}
			}
		}
		if solid < 60000*scale*scale {
			t.Errorf("%d categories at %dx: only %d px have the color of the series", categories, scale, solid)
		}
	}
}

// TestNativeBars_SameImageSize: reducir la escala no cambia el tamaño de la
// imagen, ni a 1x ni agrandada.
func TestNativeBars_SameImageSize(t *testing.T) {
	elem := barsChart(31, 12, 950)
	if times := nativeCanvasTimes(elem, 801); times <= 1 {
		t.Fatalf("times = %g, want a larger canvas", times)
	}
	for _, scale := range []int{1, 3} {
		data, ok, err := RenderChartNativePNG(elem, 801, 503)
		if scale > 1 {
			data, ok, err = NewNativeChartFetcher().RenderPNGAtScale(elem, 801, 503, float64(scale))
		}
		if !ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != 801*scale || cfg.Height != 503*scale {
			t.Errorf("scale %d: image is %dx%d", scale, cfg.Width, cfg.Height)
		}
	}
}

// TestNativeCategoryLabels_InsideCanvas: ninguna etiqueta horizontal de una
// gráfica de líneas se sale por la derecha.
func TestNativeCategoryLabels_InsideCanvas(t *testing.T) {
	p := charts.NewPainter(charts.PainterOptions{OutputFormat: charts.ChartOutputPNG, Width: 10, Height: 10})
	for n := 2; n <= 370; n += 1 + n/60 {
		data := make([][]interface{}, n)
		for i := range data {
			data[i] = []interface{}{fmt.Sprintf("Q%d", i+1), float64(10 + i%7)}
		}
		svg, ok, err := drawNativeChart(&ast.ChartElement{ChartType: "line", Series: []string{"S"}, Data: data}, 800, 600, charts.ChartOutputSVG, nil, ChartThemeColors{})
		if !ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		end := 0
		for _, m := range svgText.FindAllStringSubmatch(string(svg), -1) {
			if !strings.HasPrefix(m[4], "Q") {
				continue
			}
			var x int
			_, _ = fmt.Sscan(m[1], &x)
			if x < end {
				t.Errorf("%d categories: %s overlaps the one before", n, m[4])
			}
			if end = x + p.MeasureText(m[4], 0, charts.FontStyle{FontSize: 12, FontColor: charts.ColorBlack}).Width(); end > 800 {
				t.Errorf("%d categories: %s ends at %d px of 800", n, m[4], end)
			}
		}
	}
}

// TestNativeCategoryLabels_LeaveRoom: en una gráfica chica, con leyenda de
// varios renglones, las etiquetas giradas no se quedan con el lugar de los
// datos.
func TestNativeCategoryLabels_LeaveRoom(t *testing.T) {
	for _, chartType := range []string{"bar", "line"} {
		elem := &ast.ChartElement{ChartType: chartType}
		for j := range 6 {
			elem.Series = append(elem.Series, fmt.Sprintf("Dirección de operaciones %d", j))
		}
		for i := range 7 {
			row := []interface{}{fmt.Sprintf("Departamento de Recursos %d", i)}
			for j := range 6 {
				row = append(row, float64(10+(i*3+j*5)%20))
			}
			elem.Data = append(elem.Data, row)
		}
		svg, ok, err := drawNativeChart(elem, 400, 300, charts.ChartOutputSVG, nil, ChartThemeColors{})
		if !ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		top, bottom := 300, 0
		for _, m := range svgTick.FindAllStringSubmatch(string(svg), -1) {
			var y int
			_, _ = fmt.Sscan(m[1], &y)
			top, bottom = min(top, y), max(bottom, y)
		}
		if bottom-top < 50 {
			t.Errorf("%s: the value axis is %d px tall", chartType, bottom-top)
		}
	}
}

// svgTick es una cifra del eje de valores.
var svgTick = regexp.MustCompile(`<text x="-?\d+" y="(-?\d+)"[^>]*>[\d.]+</text>`)

// svgRect es un rectángulo relleno: el fondo o una barra.
var svgRect = regexp.MustCompile(`d="M (-?\d+) -?\d+\nL (-?\d+) -?\d+\nL -?\d+ -?\d+\nL -?\d+ -?\d+\nL -?\d+ -?\d+" style="stroke:none`)
