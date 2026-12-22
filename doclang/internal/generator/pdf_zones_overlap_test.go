// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"context"
	"encoding/base64"
	"html"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/renderer/chromium"
	"go.ziradocs.com/core/v2/util"
)

type textBox struct {
	text           string
	x0, y0, x1, y1 float64 // pt
	// joint es el ancho que pdftotext le puede dar al U+200B del final, que
	// no se ve: el tramo siguiente de la palabra empieza ahí.
	joint float64
}

// pdfTextBoxes da las cajas de texto de la primera hoja.
func pdfTextBoxes(t *testing.T, pdf string) []textBox {
	t.Helper()
	out, err := exec.Command("pdftotext", "-bbox", "-l", "1", pdf, "-").Output()
	if err != nil {
		t.Skipf("needs pdftotext: %v", err)
	}
	var boxes []textBox
	for _, m := range regexp.MustCompile(`xMin="([-\d.]+)" yMin="([-\d.]+)" xMax="([-\d.]+)" yMax="([-\d.]+)">([^<]*)<`).FindAllStringSubmatch(string(out), -1) {
		if strings.Trim(m[5], "\u200b") == "" {
			continue // un U+200B suelto: no se ve
		}
		var v [4]float64
		for i := range v {
			v[i], _ = strconv.ParseFloat(m[i+1], 64)
		}
		boxes = append(boxes, textBox{strings.Trim(html.UnescapeString(m[5]), "\u200b"), v[0], v[1], v[2], v[3], 0})
		if b := &boxes[len(boxes)-1]; strings.HasSuffix(m[5], "\u200b") {
			b.joint = (b.x1-b.x0)/float64(utf8.RuneCountInString(m[5])) + 0.5
		}
	}
	return boxes
}

// checkTextBoxes: ningún texto encima de otro, ni del cuerpo ni del logo, ni
// fuera de la hoja; y están todas las letras.
func checkTextBoxes(t *testing.T, name string, boxes []textBox, page renderer.PDFOptions, want string) {
	t.Helper()
	const slack = 1.5 // pt: el alto de una caja es el de la fuente, no el del renglón
	letters := map[rune]int{}
	for i, a := range boxes {
		if a.x0 < 0 || a.x1 > page.PaperWidth*72 || a.y0 < 0 || a.y1 > page.PaperHeight*72 {
			t.Errorf("%s: %q is off the page: %.0f", name, a.text, []float64{a.x0, a.y0, a.x1, a.y1})
		}
		for _, r := range a.text {
			letters[r]++
		}
		for _, b := range boxes[i+1:] {
			if a.y0 == b.y0 && b.x0 >= a.x1-a.joint {
				continue
			}
			if min(a.x1, b.x1)-max(a.x0, b.x0) > slack && min(a.y1, b.y1)-max(a.y0, b.y0) > slack*2 {
				t.Errorf("%s: %q at %.0f is over %q at %.0f", name, a.text, []float64{a.x0, a.y0, a.x1, a.y1}, b.text, []float64{b.x0, b.y0, b.x1, b.y1})
			}
		}
	}
	for _, r := range want {
		if n := strings.Count(want, string(r)); r != ' ' && letters[r] < n {
			t.Errorf("%s: %d of %q, want %d", name, letters[r], r, n)
			break
		}
	}
}

const (
	longURL  = "https://intranet.example.com/documentos/calidad/procedimientos/2026/version-final"
	longCode = "PROC_CALIDAD_RECEPCION_MATERIALES_PLANTA_NORTE_V12_FINAL"
)

// TestPDF_ZonesDoNotOverlap (Chromium real): una palabra más ancha que su
// zona se parte dentro de ella, en el encabezado y en el pie, sin logo, con
// uno local y con uno remoto, y con fuentes de distinto ancho.
func TestPDF_ZonesDoNotOverlap(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	r, err := chromium.NewChromiumRenderer(context.Background(), os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH"), false, &renderer.ChromiumLoggerAdapter{Logger: util.NewNoop()})
	if err != nil {
		t.Skipf("no Chromium: %v", err)
	}
	defer r.Close()
	var img bytes.Buffer
	if err := png.Encode(&img, twoColorLogo(300, 100)); err != nil {
		t.Fatal(err)
	}
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img.Bytes())
	const mm = 1 / 25.4
	logos := map[string]*pdfHeaderLogo{
		"no logo": nil, "logo": {src: src, w: 36 * mm, h: 12 * mm}, "remote logo": {src: src, w: 36 * mm, h: 9 * mm, remote: true},
	}
	wide, wideM := strings.Repeat("W", 45), strings.Repeat("M", 45)
	texts := map[string][3]string{
		"empty":  {},
		"url":    {longURL, "", "Confidencial"},
		"codes":  {longCode, "", longCode},
		"center": {"Rev", longURL, "Confidencial"},
		"both":   {"", longURL, longCode},
		"quotes": {`C:\ruta\"cita"\` + strings.Repeat("abcdefghij", 12), "", strings.Repeat("0123456789", 12)},
		"wide":   {wide, "", wideM},
		"mixed":  {"Rev. 3 " + wide, "Manual", "Planta " + wideM + " Norte"},
	}
	for _, font := range []string{"Arial", "DejaVu Sans", "monospace"} {
		for logoName, logo := range logos {
			for textName, text := range texts {
				for zone := 0; zone < 3; zone++ {
					if logo == nil && zone > 0 {
						continue
					}
					name := strings.Join([]string{font, logoName, strconv.Itoa(zone), textName}, " ")
					opts := renderer.DefaultPDFOptions()
					opts.PaperWidth, opts.PaperHeight = 148*mm, 210*mm
					page := pdfPageChrome{
						header: pdfZones{text: text, logo: logo, logoZone: zone},
						footer: pdfZones{text: [3]string{text[0], "", ""}, number: "Documento" + longCode + "{{current}}/{{total}}", numberZone: zoneRight, numberStyle: "bold"},
					}
					doc := "<html><style>:root { --doclang-font-main: " + font + "; }" + pdfMarginBoxesCSS([]pdfPageChrome{page}, opts, "", newTestLogger()) + "</style><body style=\"margin:0\">Cuerpo</body></html>"
					pdf := filepath.Join(t.TempDir(), "z.pdf")
					if err := r.RenderHTMLToPDF(context.Background(), doc, pdf, opts); err != nil {
						t.Fatal(err)
					}
					boxes := pdfTextBoxes(t, pdf)
					checkTextBoxes(t, name, boxes, opts, strings.Join(text[:], "")+text[0]+page.footer.number[:len("Documento"+longCode)])
					if logo != nil {
						blue, red := pdfLogoBox(t, pdf)
						checkLogoBox(t, name, blue, red, min(logo.w, logo.h*3)/mm, min(logo.h, logo.w/3)/mm)
						for _, b := range boxes {
							const pt = 25.4 / 72
							if b.x0*pt < red[2]-0.3 && b.x1*pt > blue[0]+0.3 && b.y0*pt < red[3]-0.8 && b.y1*pt > red[1]+0.8 {
								t.Errorf("%s: %q is over the logo", name, b.text)
							}
						}
					}
				}
			}
		}
	}
}

// TestPDF_LongWordWithoutLogo (Chromium real): un documento sin logo y con un
// solo encabezado sigue en el template de Chromium aunque una palabra no
// quepa: el texto empieza a 10 mm de la orilla, el relleno del template, y no
// en el margen de la hoja, y va sin U+200B.
func TestPDF_LongWordWithoutLogo(t *testing.T) {
	hf := &ast.HeaderFooterConfig{
		Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: longURL, Right: longCode}},
		Footer: &ast.FooterConfig{Enabled: true, PageNumbers: &ast.PageNumbersConfig{Enabled: true}},
	}
	pages, data := pdfPagesText(t, parseInline(t, coverSource), GeneratorOptions{HeaderFooter: hf, Page: &ast.PageConfig{Size: "A5", Margins: &ast.PageMargins{Left: "2cm", Right: "2cm"}}})
	pdf := filepath.Join(t.TempDir(), "s.pdf")
	if err := os.WriteFile(pdf, data, 0o644); err != nil {
		t.Fatal(err)
	}
	boxes := pdfTextBoxes(t, pdf)
	if len(boxes) == 0 || !strings.HasPrefix(boxes[0].text, "https://") || math.Abs(boxes[0].x0/72*25.4-10) > 0.5 {
		t.Errorf("the header does not start at 10 mm: %+v", boxes)
	}
	if strings.Contains(strings.Join(pages, ""), "\u200b") {
		t.Error("the header has a zero width space")
	}
}
