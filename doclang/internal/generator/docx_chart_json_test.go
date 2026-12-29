// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"archive/zip"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

var docxExtent = regexp.MustCompile(`<wp:extent cx="(\d+)" cy="(\d+)"`)

// docxRedPixels cuenta, en cada PNG de word/media, los píxeles del rojo puro
// con el que estas pruebas pintan las series.
func docxRedPixels(t *testing.T, path string) []int {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	var out []int
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "word/media/") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		red := 0
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				if r, g, b, _ := img.At(x, y).RGBA(); r>>8 > 240 && g>>8 < 15 && b>>8 < 15 {
					red++
				}
			}
		}
		out = append(out, red)
	}
	return out
}

// TestDOCX_JSONChartKeepsItsData (Chromium real): una gráfica escrita como
// config JSON de Chart.js se dibuja con sus datos, en la forma ```chart y en
// <<chart: bar>>. Antes el DOCX armaba la config desde Data/Series, vacíos en
// modo JSON, y la imagen solo llevaba los ejes.
func TestDOCX_JSONChartKeepsItsData(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	const data = `"data":{"labels":["Q1","Q2"],"datasets":[{"label":"V","data":[3,5],"backgroundColor":"#ff0000"}]}`
	cases := []struct {
		name, body, descr string
	}{
		{"fence", "```chart\n{\"type\":\"bar\"," + data + "}\n```\n", "Gráfica: bar"},
		{"tag without type", "<<chart: bar>>\n{" + data + "}\n<</chart>>\n", "Gráfica: bar"},
		{"type and title from the JSON", "```chart\n{\"type\":\"pie\"," + data + ",\"options\":{\"plugins\":{\"title\":{\"display\":true,\"text\":[\"Ventas\",\"2026\"]}}}}\n```\n", "Ventas 2026"},
		{"type from the JSON", "```chart\n{\"type\":\"pie\"," + data + "}\n```\n", "Gráfica: pie"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := parseInline(t, "---\ntitle: Chart\nlang: es\nmode: flex\n---\n\n# Chart\n\n"+tc.body)
			out := filepath.Join(t.TempDir(), "out.docx")
			gen := NewDOCXGenerator(newTestLogger(), t.TempDir())
			if err := gen.Generate(doc, out, GeneratorOptions{Format: "docx", ChromiumPath: os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH")}); err != nil {
				t.Fatal(err)
			}
			if gen.chromiumRenderer == nil {
				t.Skip("no Chromium")
			}
			red := docxRedPixels(t, out)
			if len(red) != 1 || red[0] < 10000 {
				t.Errorf("red pixels per image = %v, want one image with the series drawn", red)
			}
			if got := docxDescrs(t, out, "word/document.xml"); len(got) != 1 || got[0] != tc.descr {
				t.Errorf("descr = %q, want [%s]", got, tc.descr)
			}
		})
	}
}

// TestDOCX_JSONChartFitsThePage (Chromium real): el alto que declara el autor
// no saca la gráfica de la página, y una config que Chart.js no acepta deja el
// marcador en vez de una imagen vacía.
func TestDOCX_JSONChartFitsThePage(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	tall := ast.NewChartElement(diagnostics.NewPosition(1, 1), "bar")
	tall.IsJSONMode, tall.Width, tall.Height = true, 400, 2000
	tall.RawJSON = []byte(`{"data":{"labels":["A"],"datasets":[{"data":[1],"backgroundColor":"#ff0000"}]},"options":{"maintainAspectRatio":false}}`)
	broken := ast.NewChartElement(diagnostics.NewPosition(2, 1), "bar")
	broken.IsJSONMode = true
	broken.RawJSON = []byte(`{"type":"nope","data":{"datasets":[{"data":[1]}]}}`)
	list := ast.NewChartElement(diagnostics.NewPosition(3, 1), "bar")
	list.IsJSONMode = true
	list.RawJSON = []byte(`[1, 2]`)
	null := ast.NewChartElement(diagnostics.NewPosition(4, 1), "bar")
	null.IsJSONMode = true
	null.RawJSON = []byte(`null`)

	gen := NewDOCXGenerator(newTestLogger(), t.TempDir())
	out := filepath.Join(t.TempDir(), "out.docx")
	if err := gen.Generate(astWithElements(tall, broken, list, null), out, GeneratorOptions{Format: "docx", ChromiumPath: os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH")}); err != nil {
		t.Fatal(err)
	}
	if gen.chromiumRenderer == nil {
		t.Skip("no Chromium")
	}
	xml := docxDocumentXML(t, out)
	extents := docxExtent.FindAllStringSubmatch(xml, -1)
	if len(extents) != 1 {
		t.Fatalf("got %d images, want only the valid chart", len(extents))
	}
	cx, _ := strconv.Atoi(extents[0][1])
	cy, _ := strconv.Atoi(extents[0][2])
	if maxH := int(gen.contentHeightIn * 914400); cy > maxH || cy < 4*cx {
		t.Errorf("chart is %dx%d EMU, want its 1:5 ratio within %d EMU of height", cx, cy, maxH)
	}
	if got := strings.Count(docxVisibleText(xml), docxUnavailableNote(docxUnavailableChart, "")); got != 3 {
		t.Errorf("got %d placeholders, want 3 (unknown type, array and null)", got)
	}
}

// TestDOCX_JSONChartKeepsItsDeclaredSize (Chromium real): una gráfica JSON
// declarada chica no se agranda al ancho de la página, y una sin tamaño lo
// llena, como en el PDF.
func TestDOCX_JSONChartKeepsItsDeclaredSize(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	chart := func(w, h int) *ast.ChartElement {
		c := ast.NewChartElement(diagnostics.NewPosition(1, 1), "bar")
		c.IsJSONMode, c.Width, c.Height = true, w, h
		c.RawJSON = []byte(`{"data":{"labels":["A"],"datasets":[{"data":[1]}]}}`)
		return c
	}
	gen := NewDOCXGenerator(newTestLogger(), t.TempDir())
	out := filepath.Join(t.TempDir(), "out.docx")
	if err := gen.Generate(astWithElements(chart(288, 288), chart(0, 0)), out, GeneratorOptions{Format: "docx", ChromiumPath: os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH")}); err != nil {
		t.Fatal(err)
	}
	if gen.chromiumRenderer == nil {
		t.Skip("no Chromium")
	}
	extents := docxExtent.FindAllStringSubmatch(docxDocumentXML(t, out), -1)
	if len(extents) != 2 {
		t.Fatalf("got %d images, want 2", len(extents))
	}
	// 288 px CSS a 96 por pulgada son 3"; Chart.js dibuja a 2:1.
	if extents[0][1] != "2743200" || extents[0][2] != "1371600" {
		t.Errorf("288 px chart is %s x %s EMU, want 2743200 x 1371600", extents[0][1], extents[0][2])
	}
	if cx, _ := strconv.Atoi(extents[1][1]); cx < 6*914400 {
		t.Errorf("chart without a size is %d EMU wide, want the text width", cx)
	}
}

// TestChartOptionsTitle_JSON: el título del texto alternativo sale del JSON,
// también si es un número o varios renglones.
func TestChartOptionsTitle_JSON(t *testing.T) {
	for text, want := range map[string]string{`"Ventas"`: "Ventas", `2026`: "2026", `["Ventas", "2026"]`: "Ventas 2026", `null`: ""} {
		c := ast.NewChartElement(diagnostics.NewPosition(1, 1), "bar")
		c.IsJSONMode = true
		c.RawJSON = []byte(`{"options":{"plugins":{"title":{"text":` + text + `}}}}`)
		if got := chartOptionsTitle(c); got != want {
			t.Errorf("title %s = %q, want %q", text, got, want)
		}
	}
}

func TestDOCXChartScale(t *testing.T) {
	for _, tc := range []struct{ w, h int }{{1, 1}, {300, 200}, {800, 600}, {600, 2400}} {
		if got := docxChartScale(tc.w, tc.h); got != docxChartPixelRatio {
			t.Errorf("docxChartScale(%d, %d) = %g, want %d", tc.w, tc.h, got, docxChartPixelRatio)
		}
	}
	for _, tc := range []struct{ w, h int }{{20000, 100}, {20000, 20000}, {100, 1000000}} {
		s := docxChartScale(tc.w, tc.h)
		w, h := s*float64(tc.w), s*float64(tc.h)
		if s <= 0 || max(w, h) > docxJSONChartMaxSidePx+1 || w*h > docxJSONChartMaxPixels+1 {
			t.Errorf("docxChartScale(%d, %d) = %g gives a %.0fx%.0f image", tc.w, tc.h, s, w, h)
		}
	}
}
