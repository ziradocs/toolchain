// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/renderer/chromium"
	"go.ziradocs.com/core/v2/util"
)

func TestOrientImage(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 2, 3))
	copy(img.Pix, []uint8{1, 2, 3, 4, 5, 6})
	for o, want := range map[int]string{
		1: "2x3 123456", 2: "2x3 214365", 3: "2x3 654321", 4: "2x3 563412",
		5: "3x2 135246", 6: "3x2 531642", 7: "3x2 642531", 8: "3x2 246135",
	} {
		out := orientImage(img, o)
		b := out.Bounds()
		got := strconv.Itoa(b.Dx()) + "x" + strconv.Itoa(b.Dy()) + " "
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				r, _, _, _ := out.At(x, y).RGBA()
				got += strconv.Itoa(int(r >> 8))
			}
		}
		if got != want {
			t.Errorf("orientation %d = %s, want %s", o, got, want)
		}
	}
}

// exifBlock es un EXIF con solo la orientación.
func exifBlock(order binary.AppendByteOrder, orientation int) []byte {
	b := []byte("MM")
	if order.String() == "LittleEndian" {
		b = []byte("II")
	}
	b = order.AppendUint16(b, 42)
	b = order.AppendUint32(b, 8)
	b = order.AppendUint16(b, 1)
	b = order.AppendUint16(b, 0x0112)
	b = order.AppendUint16(b, 3)
	b = order.AppendUint32(b, 1)
	b = order.AppendUint16(b, uint16(orientation))
	return append(b, 0, 0, 0, 0, 0, 0)
}

// orientedJPEG es una imagen con esa orientación EXIF.
func orientedJPEG(t *testing.T, img image.Image, order binary.AppendByteOrder, orientation int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	exif := append([]byte("Exif\x00\x00"), exifBlock(order, orientation)...)
	out := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(exif)+2))
	return append(append(out, exif...), buf.Bytes()[2:]...)
}

func orientedPNG(t *testing.T, img image.Image, orientation int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	const ihdr = 8 + 25
	data := buf.Bytes()
	exif := exifBlock(binary.LittleEndian, orientation)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(exif)))
	chunk = append(append(chunk, "eXIf"...), exif...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	return append(append(bytes.Clone(data[:ihdr]), chunk...), data[ihdr:]...)
}

func TestImageOrientation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for o := 1; o <= 8; o++ {
		for name, data := range map[string][]byte{
			"jpeg II": orientedJPEG(t, img, binary.LittleEndian, o), "jpeg MM": orientedJPEG(t, img, binary.BigEndian, o), "png": orientedPNG(t, img, o),
		} {
			if got := imageOrientation(data); got != o {
				t.Errorf("%s: orientation %d, want %d", name, got, o)
			}
			// Un archivo cortado en cualquier punto no truena.
			for n := range data {
				imageOrientation(data[:n])
			}
		}
	}
	for _, o := range []int{0, 9, 65535} {
		if got := imageOrientation(orientedJPEG(t, img, binary.BigEndian, o)); got != 1 {
			t.Errorf("orientation %d read as %d", o, got)
		}
	}
}

func TestSizedSVG(t *testing.T) {
	const doctype = `<?xml version="1.0" encoding="iso-8859-1"?><!DOCTYPE svg PUBLIC "a" "b" [ <!ENTITY ns "http://www.w3.org/2000/svg"> ]>`
	for in, want := range map[string]string{
		`<svg viewBox="0 0 30 10"><g/></svg>`:                                   `<svg width="30" height="10" viewBox="0 0 30 10"><g/></svg>`,
		`<svg width="60px" height='20' id="a>b"/>`:                              `<svg width="60" height="20" viewBox="0 0 60 20" id="a>b"/>`,
		"<svg\n width=\"100%\" viewBox=\"5,5 30,10\" data-width=\"7\"></svg>":   "<svg width=\"30\" height=\"10\" viewBox=\"5 5 30 10\" data-width=\"7\"></svg>",
		doctype + `<svg xmlns="&ns;" width="3" height="1"><width a="1"/></svg>`: doctype + `<svg width="3" height="1" viewBox="0 0 3 1" xmlns="&ns;"><width a="1"/></svg>`,
	} {
		out, w, h, err := sizedSVG([]byte(in))
		if err != nil || strings.Join(strings.Fields(string(out)), " ") != want || math.Abs(w/h-3) > 1e-9 {
			t.Errorf("%s\n = %s (%v x %v, %v)\nwant %s", in, out, w, h, err, want)
		}
	}
	for _, in := range []string{``, `<svg viewBox="0 0 30 10"><g>`, `<svg viewBox="0 0 30 10"`, `<html/>`} {
		if out, _, _, err := sizedSVG([]byte(in)); err == nil {
			t.Errorf("%q accepted as %s", in, out)
		}
	}
}

// logoRed y logoBlue son los dos colores de los logos que se miden: azul en
// el tercio izquierdo y rojo en el resto.
var logoRed, logoBlue = color.RGBA{220, 0, 0, 255}, color.RGBA{0, 0, 220, 255}

// pdfLogoBox imprime la primera hoja a 100 ppp y da la caja, en mm, de lo
// azul y de lo rojo.
func pdfLogoBox(t *testing.T, pdf string) (blue, red [4]float64) {
	t.Helper()
	pdftoppm, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("needs pdftoppm")
	}
	base := filepath.Join(t.TempDir(), "p")
	if err := exec.Command(pdftoppm, "-png", "-r", "100", "-singlefile", pdf, base).Run(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(base + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	blue, red = [4]float64{math.Inf(1), math.Inf(1)}, [4]float64{math.Inf(1), math.Inf(1)}
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			box := &red
			switch {
			case g>>8 > 60 || (r>>8 > 60 && b>>8 > 60) || (r>>8 < 180 && b>>8 < 180):
				continue
			case b > r:
				box = &blue
			}
			mm := func(px int) float64 { return float64(px) / 100 * 25.4 }
			box[0], box[1] = min(box[0], mm(x)), min(box[1], mm(y))
			box[2], box[3] = max(box[2], mm(x+1)), max(box[3], mm(y+1))
		}
	}
	return blue, red
}

// pdfWordBox da la caja, en mm, de una palabra de la primera hoja.
func pdfWordBox(t *testing.T, pdf, word string) (box [4]float64) {
	t.Helper()
	out, err := exec.Command("pdftotext", "-bbox", "-l", "1", pdf, "-").Output()
	if err != nil {
		t.Skipf("needs pdftotext: %v", err)
	}
	m := regexp.MustCompile(`xMin="([\d.]+)" yMin="([\d.]+)" xMax="([\d.]+)" yMax="([\d.]+)">` + regexp.QuoteMeta(word) + `<`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no %q in the page", word)
	}
	for i := range box {
		v, _ := strconv.ParseFloat(string(m[i+1]), 64)
		box[i] = v / 72 * 25.4
	}
	return box
}

// checkLogoBox: el azul en el primer tercio de una caja de w x h mm y el
// rojo en lo demás.
func checkLogoBox(t *testing.T, name string, blue, red [4]float64, w, h float64) {
	t.Helper()
	const tolerance = 0.8 // mm, unos 3 px a 100 ppp
	off := func(a, b float64) bool { return math.IsInf(a, 0) || math.Abs(a-b) > tolerance }
	if off(red[2]-blue[0], w) || off(blue[2]-blue[0], w/3) || off(red[0], blue[2]) || off(red[3]-red[1], h) || off(blue[3]-blue[1], h) {
		t.Errorf("%s: blue %.1f, red %.1f (mm), want %.1f x %.1f", name, blue, red, w, h)
	}
}

func twoColorLogo(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(logoRed), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, w/3, h), image.NewUniform(logoBlue), image.Point{}, draw.Src)
	return img
}

// oddLogos son logos de 3:1 cuya proporción no se saca de sus píxeles o que
// Chromium no escala por su cuenta.
func oddLogos(t *testing.T, root string) []string {
	t.Helper()
	// Guardado de lado: la orientación 6 pide girarlo un cuarto a la derecha.
	sideways := orientImage(twoColorLogo(300, 100), 8)
	const shapes = `<rect width="300" height="100" fill="#dc0000"/><rect width="100" height="100" fill="#0000dc"/></svg>`
	var names []string
	for name, data := range map[string][]byte{
		"exif6.jpg":          orientedJPEG(t, sideways, binary.BigEndian, 6),
		"exif6.png":          orientedPNG(t, sideways, 6),
		"sin-viewbox.svg":    []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="300" height="100">` + shapes),
		"sin-medidas.svg":    []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 100">` + shapes),
		"ancho-relativo.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100">` + shapes),
		"alto-relativo.svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 300 100">` + shapes),
		"solo-ancho.svg":     []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100%" viewBox="0 0 300 100">` + shapes),
	} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

// TestPDF_LogoKeepsItsBox (Chromium real): el logo ocupa en la hoja la caja
// que se le reservó, derecho y sin deformarse, sea como sea que declare su
// tamaño.
func TestPDF_LogoKeepsItsBox(t *testing.T) {
	root := t.TempDir()
	for _, name := range oddLogos(t, root) {
		hf := logoConfig(name)
		hf.Header.Logo.Height, hf.Header.Text.Left = "12mm", "Rev. 3 texto junto"
		_, data := pdfPagesText(t, parseInline(t, coverSource), GeneratorOptions{AssetRoot: root, SourceDir: root, HeaderFooter: hf, FailOnUnavailable: true})
		pdf := filepath.Join(t.TempDir(), "l.pdf")
		if err := os.WriteFile(pdf, data, 0o644); err != nil {
			t.Fatal(err)
		}
		blue, red := pdfLogoBox(t, pdf)
		checkLogoBox(t, name, blue, red, 36, 12)
		if x := pdfWordBox(t, pdf, "Rev."); x[0] < red[2]+1 {
			t.Errorf("%s: the text starts at %.1f mm, under a logo that ends at %.1f", name, x[0], red[2])
		}
	}
}

// TestDOCX_LogoKeepsItsBox: en DOCX, que Word no gira, la imagen entra ya
// derecha y con la misma proporción.
func TestDOCX_LogoKeepsItsBox(t *testing.T) {
	root := t.TempDir()
	for _, name := range oddLogos(t, root) {
		if strings.HasSuffix(name, ".svg") && testing.Short() {
			continue
		}
		hf := logoConfig(name)
		hf.Header.Logo.Height = "12mm"
		out := filepath.Join(t.TempDir(), "out.docx")
		doc := parseInline(t, coverSource)
		doc.FrontMatter.HeaderFooter = hf // de aquí sale si hace falta Chromium
		err := New(newTestLogger()).Generate(doc, out, GeneratorOptions{
			Format: "docx", AssetRoot: root, SourceDir: root, HeaderFooter: hf, FailOnUnavailable: true, ChromiumPath: os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH"),
		})
		if err != nil {
			if strings.Contains(err.Error(), "hromium") {
				t.Logf("%s: no Chromium: %v", name, err)
				continue
			}
			t.Fatalf("%s: %v", name, err)
		}
		m := regexp.MustCompile(`<wp:extent cx="(\d+)" cy="(\d+)"`).FindStringSubmatch(sectionHeaders(t, readZip(t, out), "header")[0])
		if m == nil {
			t.Errorf("%s: no logo in the header", name)
			continue
		}
		cx, _ := strconv.ParseFloat(m[1], 64)
		cy, _ := strconv.ParseFloat(m[2], 64)
		if math.Abs(cx/cy-3) > 0.01 {
			t.Errorf("%s: %s x %s EMU, want 3:1", name, m[1], m[2])
		}
		for part, data := range docxMediaFiles(t, out) {
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("%s: %v", part, err)
			}
			b := img.Bounds()
			if ratio := float64(b.Dx()) / float64(b.Dy()); math.Abs(ratio-3) > 0.05 {
				t.Errorf("%s: %s is %v", name, part, b)
			}
			r1, _, b1, _ := img.At(b.Dx()/6, b.Dy()/2).RGBA()
			r2, _, b2, _ := img.At(b.Dx()*5/6, b.Dy()/2).RGBA()
			if b1 < r1 || r2 < b2 {
				t.Errorf("%s: %s is not upright", name, part)
			}
		}
	}
}

// TestPDF_RemoteLogoStaysInItsBox (Chromium real): de un logo remoto no se
// sabe la proporción antes de imprimir; uno más ancho o más alto que la caja
// reservada se reduce hasta caber en ella, en cualquier zona, y el texto
// sigue ahí. Va como data: porque la prueba no sale a la red.
func TestPDF_RemoteLogoStaysInItsBox(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	r, err := chromium.NewChromiumRenderer(context.Background(), os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH"), false, &renderer.ChromiumLoggerAdapter{Logger: util.NewNoop()})
	if err != nil {
		t.Skipf("no Chromium: %v", err)
	}
	defer r.Close()
	const mm = 1 / 25.4
	boxW, boxH := 40.0, 10.0
	for _, aspect := range []float64{12, 4, 1} {
		var img bytes.Buffer
		if err := png.Encode(&img, twoColorLogo(int(90*aspect), 90)); err != nil {
			t.Fatal(err)
		}
		_, src, _, err := headerLogoFormat(img.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		logo := &pdfHeaderLogo{src: "data:image/png;base64," + base64.StdEncoding.EncodeToString(src), w: boxW * mm, h: boxH * mm, remote: true}
		for zone, position := range []string{"left", "center", "right"} {
			page := pdfPageChrome{header: pdfZones{text: [3]string{"Uno", "Dos", "Tres"}, logo: logo, logoZone: zone}}
			opts := renderer.DefaultPDFOptions()
			html := "<html><style>" + pdfMarginBoxesCSS([]pdfPageChrome{page}, opts, "", newTestLogger()) + "</style><body>Cuerpo</body></html>"
			pdf := filepath.Join(t.TempDir(), "r.pdf")
			if err := r.RenderHTMLToPDF(context.Background(), html, pdf, opts); err != nil {
				t.Fatal(err)
			}
			w, h := boxW, boxW/aspect
			if h > boxH {
				w, h = boxH*aspect, boxH
			}
			blue, red := pdfLogoBox(t, pdf)
			name := position + " " + strconv.FormatFloat(aspect, 'f', -1, 64) + ":1"
			checkLogoBox(t, name, blue, red, w, h)
			left, center, right := pdfWordBox(t, pdf, "Uno"), pdfWordBox(t, pdf, "Dos"), pdfWordBox(t, pdf, "Tres")
			if !(left[2] < center[0] && center[2] < right[0]) || right[2] > opts.PaperWidth*25.4 {
				t.Errorf("%s: the texts overlap or are out of order: %.1f %.1f %.1f", name, left, center, right)
			}
			for _, w := range [][4]float64{left, center, right} {
				if w[0] < red[2] && w[2] > blue[0] && w[1] < red[3] && w[3] > red[1] {
					t.Errorf("%s: a text at %.1f is over the logo, %.1f to %.1f", name, w, blue, red)
				}
			}
		}
	}
}

// TestDOCX_WatermarkDrawnOnce: la marca de agua se dibuja una vez aunque el
// documento tenga muchas secciones de Word.
func TestDOCX_WatermarkDrawnOnce(t *testing.T) {
	doc := parseInline(t, coverSource)
	doc.ContentBlocks[1].HeaderFooterOverride = &ast.ContentBlockHeaderFooterOverride{Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "otro"}}}
	draws := 0
	defer func(f func(renderer.ResolvedWatermark, int, int, int) ([]byte, error)) { renderWatermarkPNG = f }(renderWatermarkPNG)
	draw := renderWatermarkPNG
	renderWatermarkPNG = func(rw renderer.ResolvedWatermark, w, h, dpi int) ([]byte, error) {
		draws++
		return draw(rw, w, h, dpi)
	}
	out := filepath.Join(t.TempDir(), "out.docx")
	if err := New(newTestLogger()).Generate(doc, out, GeneratorOptions{Format: "docx", Watermark: &ast.WatermarkConfig{Enabled: true, Text: "BORRADOR"}}); err != nil {
		t.Fatal(err)
	}
	headers := sectionHeaders(t, readZip(t, out), "header")
	if len(headers) != 3 || draws != 1 {
		t.Errorf("%d sections and %d drawings, want 3 and 1", len(headers), draws)
	}
	for i, h := range headers {
		if !strings.Contains(h, "<wp:anchor") {
			t.Errorf("section %d lacks the watermark", i)
		}
	}
}
