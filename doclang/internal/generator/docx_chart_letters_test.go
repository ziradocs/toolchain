// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/renderer"
)

// docxImages son las imágenes de un DOCX.
func docxImages(t *testing.T, path string) []image.Image {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	var out []image.Image
	for _, f := range r.File {
		if !strings.HasPrefix(f.Name, "word/media/") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(rc)
		if closeErr := rc.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		out = append(out, img)
	}
	return out
}

// TestDOCXChart_Canvas: una gráfica que no es JSON se dibuja en un lienzo de
// 800x500, el que deja la letra legible, y se agranda. Antes el lienzo medía
// 2400x1500 y las cifras quedaban en unos 3 puntos.
func TestDOCXChart_Canvas(t *testing.T) {
	chart := func(chartType string) *ast.ChartElement {
		c := ast.NewChartElement(diagnostics.NewPosition(1, 1), chartType)
		c.Series = []string{"S"}
		c.Data = [][]interface{}{{"A", 1.0}, {"B", 2.0}, {"C", 3.0}}
		return c
	}
	for _, chartType := range []string{"bar", "radar"} {
		t.Run(chartType, func(t *testing.T) {
			gen := NewDOCXGenerator(newTestLogger(), t.TempDir())
			out := filepath.Join(t.TempDir(), "out.docx")
			if err := gen.Generate(astWithElements(chart(chartType)), out, GeneratorOptions{Format: "docx", ChromiumPath: os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH")}); err != nil {
				t.Fatal(err)
			}
			// Con el core publicado puede faltar la captura a escala de Chart.js.
			scaled := true
			if chartType == "radar" {
				if gen.chromiumRenderer == nil {
					t.Skip("no Chromium")
				}
				_, scaled = any(gen.chromiumRenderer).(scaledChartRenderer)
			}
			ratio := 1
			if scaled {
				ratio = docxChartPixelRatio
			}
			images := docxImages(t, out)
			if len(images) != 1 {
				t.Fatalf("got %d images, want 1", len(images))
			}
			if got := images[0].Bounds(); got.Dx() != docxChartCanvasWidth*ratio || got.Dy() != docxChartCanvasHeight*ratio {
				t.Errorf("image is %dx%d, want %dx%d", got.Dx(), got.Dy(), docxChartCanvasWidth*ratio, docxChartCanvasHeight*ratio)
			}
			if share := colorfulShare(images[0]); share < 0.01 {
				t.Errorf("only %.2f%% of the image has color: the data is missing", share*100)
			}
			extent := docxExtent.FindStringSubmatch(docxDocumentXML(t, out))
			if extent == nil || extent[1] != "5943600" || extent[2] != "3714750" {
				t.Errorf("chart size on the page = %v, want 5943600 x 3714750 EMU", extent)
			}
		})
	}
}

// colorfulShare es la fracción de px con color, ni blancos ni grises: los
// datos de la gráfica.
func colorfulShare(img image.Image) float64 {
	b := img.Bounds()
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if max(r, g, bl)-min(r, g, bl) > 0x3000 {
				n++
			}
		}
	}
	return float64(n) / float64(b.Dx()*b.Dy())
}

// TestDOCXChart_ManyBars: una gráfica con muchas barras sale con ellas. En
// 800 px la librería calculaba un ancho de cero y dejaba solo los ejes.
func TestDOCXChart_ManyBars(t *testing.T) {
	if _, scaled := any(renderer.NewNativeChartFetcher()).(scaledNativeChart); !scaled {
		t.Skip("the published core does not fit the bars")
	}
	for _, size := range []struct{ categories, series int }{{12, 8}, {14, 9}, {31, 4}, {31, 12}, {110, 1}, {365, 1}} {
		c := ast.NewChartElement(diagnostics.NewPosition(1, 1), "bar")
		for s := range size.series {
			c.Series = append(c.Series, fmt.Sprintf("S%d", s))
		}
		for i := range size.categories {
			row := []interface{}{fmt.Sprintf("C%d", i)}
			for range size.series {
				row = append(row, 10.0)
			}
			c.Data = append(c.Data, row)
		}
		// Sin Chromium: g.chromiumRenderer es nil.
		data, ok, err := NewDOCXGenerator(newTestLogger(), t.TempDir()).renderNativeChart(c)
		if !ok || err != nil {
			t.Fatalf("%+v: ok=%v err=%v", size, ok, err)
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != 2400 || b.Dy() != 1500 {
			t.Errorf("%+v: image is %dx%d, want 2400x1500", size, b.Dx(), b.Dy())
		}
		if share := colorfulShare(img); share < 0.15 {
			t.Errorf("%+v: only %.2f%% of the image has color: the bars are missing", size, share*100)
		}
	}
}
