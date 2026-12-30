// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

const houseFull = `{
  "header": {
    "logo": {"source": "logo.png", "alt": "Faro Norte", "height": "10mm", "position": "left"},
    "text": {"left": "", "center": "", "right": "{{title}}"},
    "border": {"enabled": true, "color": "#C8571B", "width": "2px", "style": "solid", "position": "bottom"}
  },
  "footer": {
    "text": {"center": "Faro Norte"},
    "notice": "Aviso de la casa",
    "page_numbers": {"enabled": true, "format": "Página {{current}} de {{total}}", "position": "right"},
    "border": {"enabled": true}
  }
}`

func parseHouse(t *testing.T, src string) *HouseStyle {
	t.Helper()
	style, err := ParseHouseStyle([]byte(src))
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return style
}

func TestParseHouseStyle(t *testing.T) {
	style := parseHouse(t, houseFull)
	if style.Header.Logo.Height != "10mm" || style.Header.Text.Right != "{{title}}" || !style.Header.Border.Enabled ||
		style.Footer.Notice != "Aviso de la casa" || style.Footer.PageNumbers.Position != "right" {
		t.Errorf("read %+v %+v", style.Header, style.Footer)
	}
	for _, src := range []string{
		`{}`, `{"header":{}}`, "\uFEFF" + `{"footer":{"notice":""}}`,
		`{"header":{"border":{"enabled":true,"width":"thin","style":"double","color":"rgb(1,2,3)","position":"both"}}}`,
	} {
		parseHouse(t, src)
	}
	if got := parseHouse(t, `{"footer":{"notice":"uno\ndos\u0007"}}`).Footer.Notice; got != "uno dos" {
		t.Errorf("control characters: %q", got)
	}

	for src, want := range map[string]string{
		``:                                 "invalid JSON",
		`{`:                                "invalid JSON",
		"{\n\"header\": {,}}":              "line 2",
		`{} {}`:                            "invalid JSON",
		`[]`:                               "the file: expected an object, got an array",
		`null`:                             "the file: expected an object, got null",
		`{"logo":{}}`:                      `unknown key "logo"`,
		`{"Header":{}}`:                    `unknown key "Header"`,
		`{"header":{"enabled":true}}`:      `unknown key "header.enabled"`,
		`{"header":{"notice":"x"}}`:        `unknown key "header.notice"`,
		`{"header":{},"header":{}}`:        `key "header" is repeated`,
		`{"header":null}`:                  "header: expected an object, got null",
		`{"header":{"text":"x"}}`:          "header.text: expected an object, got a string",
		`{"header":{"text":{"left":1}}}`:   "header.text.left: expected a string, got a number",
		`{"footer":{"notice":["x"]}}`:      "footer.notice: expected a string, got an array",
		`{"footer":{"page_numbers":true}}`: "footer.page_numbers: expected an object",
		`{"footer":{"page_numbers":{"enabled":"yes"}}}`:                 "footer.page_numbers.enabled: expected true or false",
		`{"footer":{"page_numbers":{"enabled":true,"position":"top"}}}`: "footer.page_numbers.position",
		`{"footer":{"page_numbers":{"style":"bold"}}}`:                  `unknown key "footer.page_numbers.style"`,
		`{"header":{"logo":{}}}`:                                        "header.logo.source",
		`{"header":{"logo":{"source":"a.png","height":"grande"}}}`:      "header.logo.height",
		`{"header":{"logo":{"source":"a.png","position":"arriba"}}}`:    "header.logo.position",
		`{"header":{"border":{"color":"azulito"}}}`:                     "header.border.color",
		`{"header":{"border":{"width":"mucho"}}}`:                       "header.border.width",
		`{"header":{"border":{"style":"ondas"}}}`:                       "header.border.style",
		`{"footer":{"border":{"position":"left"}}}`:                     "footer.border.position",
		"{\"header\":{\"text\":{\"left\":\"\xff\"}}}":                   "UTF-8",
	} {
		if _, err := ParseHouseStyle([]byte(src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", src, err, want)
		}
	}
}

func TestReadHouseStyle(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := ReadHouseStyle(write("ok.json", houseFull)); err != nil {
		t.Error(err)
	}
	for path, want := range map[string]string{
		filepath.Join(dir, "falta.json"): "cannot read",
		dir:                              "not a regular file",
		write("enorme.json", strings.Repeat(" ", 64*1024)+houseFull): "too large",
		write("mal.json", `{"x":1}`):                                 "mal.json",
	} {
		if _, err := ReadHouseStyle(path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", path, err, want)
		}
	}
}

// houseSummary es lo que se ve de una sección: logo, textos, número y aviso.
func houseSummary(c blockChrome) string {
	var out []string
	zones := func(t *ast.HeaderFooterText) string {
		if t == nil {
			return "||"
		}
		return strings.ReplaceAll(t.Left+"|"+t.Center+"|"+t.Right, houseTitleVar, "title")
	}
	border := func(b *ast.BorderConfig) string {
		if b == nil {
			return ""
		}
		return " border=" + b.Color
	}
	if h := c.Header; h != nil && h.Enabled {
		s := "H "
		if h.Logo != nil {
			s += h.Logo.Source + " "
		}
		out = append(out, s+zones(h.Text)+border(h.Border))
	}
	if f := c.Footer; f != nil && f.Enabled {
		s := "F " + zones(f.Text)
		if n := f.PageNumbers; n != nil && n.Enabled {
			s += " #" + firstNonBlank(n.Position, "right")
		}
		out = append(out, s+border(f.Border))
	}
	if c.notice != "" {
		out = append(out, "N "+c.notice)
	}
	return strings.Join(out, " / ")
}

func TestHouseChrome_Rules(t *testing.T) {
	const (
		all        = `{"header":{"logo":{"source":"casa.png"},"text":{"left":"HL","right":"{{title}}"},"border":{"enabled":true,"color":"red"}},"footer":{"text":{"center":"FC"},"notice":"AV","page_numbers":{"enabled":true},"border":{"enabled":true,"color":"red"}}}`
		headerOnly = `{"header":{"text":{"left":"HL"}}}`
		leftTaken  = `{"footer":{"text":{"left":"FL"},"notice":"AV"}}`
		leftNumber = `{"footer":{"notice":"AV","page_numbers":{"enabled":true,"position":"left"}}}`
		legacyFull = `{"header":{"logo":{"source":"casa.png"}},"footer":{"notice":"AV"}}`
	)
	text := func(l, c, r string) *ast.HeaderFooterText {
		return &ast.HeaderFooterText{Left: l, Center: c, Right: r}
	}
	blue := &ast.BorderConfig{Enabled: true, Color: "blue"}
	for _, tt := range []struct {
		name, house string
		own         blockChrome
		legacy      bool
		want        string
	}{
		{"sin nada propio", all, blockChrome{}, false, "H casa.png HL||{{title}} border=red / F AV|FC| #right border=red"},
		{"enabled: false", all, blockChrome{Header: &ast.HeaderConfig{Text: text("x", "", "")}, Footer: &ast.FooterConfig{Text: text("x", "", ""), PageNumbers: &ast.PageNumbersConfig{Enabled: true}}}, false,
			"H casa.png || border=red / F AV|| border=red"},
		{"enabled: false sin logo ni aviso", headerOnly, blockChrome{Header: &ast.HeaderConfig{}, Footer: &ast.FooterConfig{}}, false, ""},
		{"logo propio distinto", all, blockChrome{Header: &ast.HeaderConfig{Enabled: true, Logo: &ast.LogoConfig{Source: "otro.png"}}}, false,
			"H casa.png HL||{{title}} border=red / F AV|FC| #right border=red"},
		{"logo propio y la casa sin logo", headerOnly, blockChrome{Header: &ast.HeaderConfig{Enabled: true, Logo: &ast.LogoConfig{Source: "otro.png"}}}, false,
			"H otro.png HL||"},
		{"un texto propio gana por los tres", all, blockChrome{Header: &ast.HeaderConfig{Enabled: true, Text: text("", "", "DR")}}, false,
			"H casa.png ||DR border=red / F AV|FC| #right border=red"},
		{"textos propios en blanco", all, blockChrome{Header: &ast.HeaderConfig{Enabled: true, Text: text(" ", "", "")}}, false,
			"H casa.png HL||{{title}} border=red / F AV|FC| #right border=red"},
		{"borde propio", all, blockChrome{Header: &ast.HeaderConfig{Enabled: true, Border: blue}, Footer: &ast.FooterConfig{Enabled: true, Border: blue}}, false,
			"H casa.png HL||{{title}} border=blue / F AV|FC| #right border=blue"},
		{"numeración propia apagada", all, blockChrome{Footer: &ast.FooterConfig{Enabled: true, PageNumbers: &ast.PageNumbersConfig{}}}, false,
			"H casa.png HL||{{title}} border=red / F AV|FC| border=red"},
		{"texto propio a la izquierda del pie", all, blockChrome{Footer: &ast.FooterConfig{Enabled: true, Text: text("DL", "", "")}}, false,
			"H casa.png HL||{{title}} border=red / F DL|| #right border=red / N AV"},
		{"número propio a la izquierda", all, blockChrome{Footer: &ast.FooterConfig{Enabled: true, PageNumbers: &ast.PageNumbersConfig{Enabled: true, Position: "left"}}}, false,
			"H casa.png HL||{{title}} border=red / F |FC| #left border=red / N AV"},
		{"izquierda ocupada por la casa", leftTaken, blockChrome{}, false, "F FL|| / N AV"},
		{"número de la casa a la izquierda", leftNumber, blockChrome{}, false, "F || #left / N AV"},
		{"page-view conserva título y número", legacyFull, blockChrome{}, true, "H casa.png |{{title}}| / F AV|| #center"},
		{"page-view con textos de la casa", all, blockChrome{}, true, "H casa.png HL||{{title}} border=red / F AV|FC| #right border=red"},
	} {
		s := chromeSettings{legacyHeader: tt.legacy, legacyFooter: tt.legacy}
		if got := houseSummary(newHouseChrome(parseHouse(t, tt.house)).over(tt.own, s)); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.name, got, tt.want)
		}
	}
	for _, empty := range []*HouseStyle{nil, {}} {
		if newHouseChrome(empty) != nil {
			t.Error("a style without header and footer changes nothing")
		}
	}
}

// houseDOCX construye doc con la casa y da sus partes y los avisos.
func houseDOCX(t *testing.T, doc *ast.AST, house string, opts GeneratorOptions) (map[string]string, []string) {
	t.Helper()
	if opts.AssetRoot == "" {
		opts.AssetRoot, _ = headerLogoFixture(t)
	}
	opts.Format, opts.SourceDir = "docx", opts.AssetRoot
	if house != "" {
		opts.HouseStyle = parseHouse(t, house)
	}
	logger := newTestLogger()
	out := filepath.Join(t.TempDir(), "out.docx")
	if err := New(logger).Generate(doc, out, opts); err != nil {
		t.Fatal(err)
	}
	parts := readZip(t, out)
	for name, data := range parts {
		if !strings.HasSuffix(name, ".xml") {
			continue
		}
		for d := xml.NewDecoder(strings.NewReader(data)); ; {
			if _, err := d.Token(); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
	return parts, logger.warns
}

var (
	xmlTextRe = regexp.MustCompile(`<w:t(?: [^>]*)?>([^<]*)</w:t>|<w:instrText[^>]*>([^<]*)</w:instrText>`)
	xmlRowRe  = regexp.MustCompile(`(?s)<w:tr[ >].*?</w:tr>`)
	xmlCellRe = regexp.MustCompile(`(?s)<w:tc[ >].*?</w:tc>`)
)

// chromeText es el texto de un trozo de encabezado o pie, con los campos como
// [PAGE] y [NUMPAGES], sin el 1 que llevan mientras Word los calcula.
func chromeText(part string) string {
	var b strings.Builder
	for _, m := range xmlTextRe.FindAllStringSubmatch(part, -1) {
		b.WriteString(m[1])
		if f := strings.Fields(m[2]); len(f) > 0 {
			b.WriteString("[" + f[0] + "]")
		}
	}
	return strings.ReplaceAll(b.String(), "]1", "]")
}

// chromeRowCells son los textos de las celdas de la fila de un encabezado o
// un pie, y lo que va fuera de la tabla.
func chromeRowCells(t *testing.T, part string) (cells []string, rest string) {
	t.Helper()
	rows := xmlRowRe.FindAllString(part, -1)
	if len(rows) != 1 {
		t.Fatalf("%d rows, want 1: %s", len(rows), part)
	}
	for _, c := range xmlCellRe.FindAllString(rows[0], -1) {
		cells = append(cells, chromeText(c))
	}
	return cells, chromeText(strings.Replace(part, rows[0], "", 1))
}

// chromeColumns devuelve el ancho de cada columna de la fila de una parte.
func chromeColumns(part string) (cols []int, total int) {
	for _, m := range regexp.MustCompile(`<w:gridCol w:w="(\d+)"`).FindAllStringSubmatch(part, -1) {
		n, _ := strconv.Atoi(m[1])
		cols, total = append(cols, n), total+n
	}
	return cols, total
}

// chromeRowWidth es lo que debe medir esa fila: el texto del cuerpo más el
// margen de la última celda.
func chromeRowWidth(document string) int {
	attr := func(tag, name string) int {
		n, _ := strconv.Atoi(regexp.MustCompile(`<w:` + tag + ` [^>]*` + name + `="(\d+)"`).FindStringSubmatch(document)[1])
		return n
	}
	return attr("pgSz", "w:w") - attr("pgMar", "w:left") - attr("pgMar", "w:right") + docxBoxCellMargin
}

func TestDOCX_HouseStyle(t *testing.T) {
	doc := parseInline(t, coverSource)
	doc.FrontMatter.Title = "Informe & <anexos> {{author}} {{current}}"
	parts, warns := houseDOCX(t, doc, houseFull, GeneratorOptions{TOC: true, FailOnUnavailable: true})
	if len(warns) != 0 {
		t.Errorf("warnings %q", warns)
	}
	headers, footers := sectionHeaders(t, parts, "header"), sectionHeaders(t, parts, "footer")
	if len(headers) != 1 {
		t.Fatalf("%d sections, want 1", len(headers))
	}
	cells, rest := chromeRowCells(t, headers[0])
	if want := "Informe &amp; &lt;anexos&gt; {{author}} {{current}}"; len(cells) != 2 || cells[1] != want || rest != "" {
		t.Errorf("header %q %q, want %q", cells, rest, want)
	}
	if !strings.Contains(headers[0], "<w:drawing>") || !strings.Contains(headers[0], `descr="Faro Norte"`) {
		t.Error("the header has no logo")
	}
	cells, rest = chromeRowCells(t, footers[0])
	if got := strings.Join(cells, "|"); got != "Aviso de la casa|Faro Norte|Página [PAGE] de [NUMPAGES]" || rest != "" {
		t.Errorf("footer %q %q", got, rest)
	}
	// La primera celda va a ras del texto del cuerpo por su sangría; la última,
	// porque sale lo que mide su margen. Con sangría también a la derecha, Word
	// recorta en pantalla la última letra.
	for _, part := range []string{headers[0], footers[0]} {
		cells := xmlCellRe.FindAllString(part, -1)
		if first, last := cells[0], cells[len(cells)-1]; !strings.Contains(first, `<w:ind w:left="-108">`) || strings.Contains(last, "<w:ind") {
			t.Errorf("the row is not flush with the body: %s", part)
		}
		if cols, total := chromeColumns(part); total < chromeRowWidth(parts["word/document.xml"])-20 || total > chromeRowWidth(parts["word/document.xml"])+20 {
			t.Errorf("columns %v add up to %d, want %d", cols, total, chromeRowWidth(parts["word/document.xml"]))
		}
	}
	// Las líneas van en un párrafo fuera de la tabla, del ancho del texto.
	for _, tt := range []struct{ part, side, border string }{
		{headers[0], "bottom", `<w:bottom w:val="single" w:sz="12" w:color="C8571B" w:space="3"`},
		{footers[0], "top", `<w:top w:val="single" w:sz="6" w:color="CCCCCC" w:space="3"`},
	} {
		outside := xmlRowRe.ReplaceAllString(tt.part, "")
		if strings.Count(tt.part, "<w:pBdr>") != 1 || !strings.Contains(outside, tt.border) {
			t.Errorf("%s border: want %s in %s", tt.side, tt.border, outside)
		}
		if above := strings.Index(tt.part, "<w:pBdr>") < strings.Index(tt.part, "<w:tbl>"); above != (tt.side == "top") {
			t.Errorf("the %s border is on the wrong side of the row", tt.side)
		}
	}
}

// TestDOCX_HouseStyle_NumberTitle: el título en el formato del número no se lee
// como formato, y sí en el resto.
func TestDOCX_HouseStyle_NumberTitle(t *testing.T) {
	doc := parseInline(t, coverSource)
	doc.FrontMatter.Title = "Guía {{current}} de {{total}}"
	parts, _ := houseDOCX(t, doc, `{"footer":{"page_numbers":{"enabled":true,"format":"{{title}}: {{current}}"}}}`, GeneratorOptions{})
	got := strings.ReplaceAll(chromeText(sectionHeaders(t, parts, "footer")[0]), "\u200c", "")
	if got != "Guía {{current}} de {{total}}: [PAGE]" {
		t.Errorf("number %q", got)
	}
}

// pageCounterCases son las rutas que dibujan un número de página: con y sin la
// casa, con y sin texto en el pie, y con la caja de márgenes del PDF o sin ella.
var pageCounterCases = []struct{ name, house, front string }{
	{"house", `{"header":{"text":{"right":"Suma {{total}} {{current}}"}},"footer":{"text":{"left":"Pie"},"page_numbers":{"enabled":true,"format":"Página {{current}} de {{total}}, {{cliente}}"}}}`, ""},
	{"number alone", "", "header: {enabled: true, text: {right: 'Suma {{total}} {{current}}'}}\nfooter: {enabled: true, page_numbers: {enabled: true, format: 'Página {{current}} de {{total}}, {{cliente}}'}}\n"},
	{"row with a border", "", "header: {enabled: true, text: {right: 'Suma {{total}} {{current}}'}}\nfooter: {enabled: true, border: {enabled: true}, text: {left: Pie}, page_numbers: {enabled: true, format: 'Página {{current}} de {{total}}, {{cliente}}'}}\n"},
}

func pageCounterDoc(t *testing.T, front string) *ast.AST {
	t.Helper()
	return coverDoc(t, "variables: {total: '48,000', current: hoy, cliente: Ana}\n"+strings.TrimSpace(front), "Importe {{total}} {{current}}.\n")
}

// TestDOCX_PageNumberCounters: en el formato del número {{current}} y {{total}}
// son los contadores aunque el documento tenga variables con esos nombres; en
// el encabezado y en el cuerpo son las variables.
func TestDOCX_PageNumberCounters(t *testing.T) {
	for _, tt := range pageCounterCases {
		doc := pageCounterDoc(t, tt.front)
		parts, _ := houseDOCX(t, doc, tt.house, GeneratorOptions{HeaderFooter: doc.FrontMatter.HeaderFooter})
		if got := chromeText(sectionHeaders(t, parts, "footer")[0]); !strings.HasSuffix(got, "Página [PAGE] de [NUMPAGES], Ana") {
			t.Errorf("%s: footer %q", tt.name, got)
		}
		if got := chromeText(sectionHeaders(t, parts, "header")[0]); got != "Suma 48,000 hoy" {
			t.Errorf("%s: header %q", tt.name, got)
		}
		if got := chromeText(parts["word/document.xml"]); !strings.Contains(got, "Importe 48,000 hoy.") {
			t.Errorf("%s: body %q", tt.name, got)
		}
		if doc.FrontMatter.Variables["total"] != "48,000" {
			t.Errorf("%s: the variables of the document changed", tt.name)
		}
	}
}

// TestPDF_PageNumberCounters (Chromium real): lo mismo en el PDF.
func TestPDF_PageNumberCounters(t *testing.T) {
	for _, tt := range pageCounterCases {
		doc := pageCounterDoc(t, tt.front)
		opts := GeneratorOptions{HeaderFooter: doc.FrontMatter.HeaderFooter}
		if tt.house != "" {
			opts.HouseStyle = parseHouse(t, tt.house)
		}
		pages, _ := pdfPagesText(t, doc, opts)
		for _, want := range []string{"Página 1 de 1, Ana", "Suma 48,000 hoy", "Importe 48,000 hoy."} {
			if !strings.Contains(pages[0], want) {
				t.Errorf("%s: no %q in %q", tt.name, want, pages[0])
			}
		}
	}
}

func TestDOCX_HouseStyle_LogoAtRight(t *testing.T) {
	parts, _ := houseDOCX(t, parseInline(t, coverSource), `{"header":{"logo":{"source":"logo.png","position":"right"},"text":{"left":"L","right":"R"}}}`, GeneratorOptions{})
	header := sectionHeaders(t, parts, "header")[0]
	if cells, _ := chromeRowCells(t, header); strings.Join(cells, "|") != "L|R|" {
		t.Fatalf("cells %q, want the text before the logo", cells)
	}
	if !strings.Contains(xmlCellRe.FindAllString(header, -1)[2], "<w:drawing>") {
		t.Error("the logo is not in the last cell")
	}
}

// TestDOCX_HouseStyle_Sections: el logo y el aviso salen también donde el
// documento apaga su encabezado, y lo propio de cada sección se respeta.
func TestDOCX_HouseStyle_Sections(t *testing.T) {
	hf := &ast.HeaderFooterConfig{
		Header:         &ast.HeaderConfig{Enabled: true, Logo: &ast.LogoConfig{Source: "logo.jpg", Alt: "del documento"}, Text: &ast.HeaderFooterText{Left: "Global {{title}}"}},
		LayoutDefaults: map[string]*ast.LayoutHeaderFooterConfig{"title": {Header: &ast.HeaderConfig{}, Footer: &ast.FooterConfig{}}},
	}
	doc := parseInline(t, coverSource)
	last := len(doc.ContentBlocks) - 1
	doc.ContentBlocks[last].HeaderFooterOverride = &ast.ContentBlockHeaderFooterOverride{
		Header: &ast.HeaderConfig{Enabled: true, Logo: &ast.LogoConfig{Source: "logo.jpg", Alt: "del documento"}, Text: &ast.HeaderFooterText{Center: "De la sección"}},
		Footer: &ast.FooterConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "Propio"}},
	}
	parts, _ := houseDOCX(t, doc, houseFull, GeneratorOptions{HeaderFooter: hf, TOC: true, PageBreaks: true})
	headers, footers := sectionHeaders(t, parts, "header"), sectionHeaders(t, parts, "footer")
	if len(headers) != 3 {
		t.Fatalf("%d sections, want 3", len(headers))
	}
	for i, h := range headers {
		if !strings.Contains(h, `descr="Faro Norte"`) || strings.Contains(h, "del documento") {
			t.Errorf("section %d: wrong logo", i)
		}
		if !strings.Contains(footers[i], "Aviso de la casa") {
			t.Errorf("section %d: no notice", i)
		}
	}
	if got := chromeText(headers[0]); got != "" {
		t.Errorf("a disabled header has the text %q", got)
	}
	if got := chromeText(footers[0]); got != "Aviso de la casa" {
		t.Errorf("a disabled footer has %q", got)
	}
	if got := chromeText(headers[1]); got != "Global "+doc.FrontMatter.Title {
		t.Errorf("the document's text: %q", got)
	}
	if got := chromeText(headers[2]); got != "De la sección" {
		t.Errorf("the section's text: %q", got)
	}
	// Con la izquierda ocupada el aviso va debajo de la fila.
	if cells, rest := chromeRowCells(t, footers[2]); strings.Join(cells, "|") != "Propio|Página [PAGE] de [NUMPAGES]" || rest != "Aviso de la casa" {
		t.Errorf("footer %q, below %q", cells, rest)
	}
}

func TestDOCX_HouseStyle_Notice(t *testing.T) {
	for _, tt := range []struct{ name, footer, row, below string }{
		{"solo", `"notice":"Aviso"`, "", "Aviso"},
		{"con número a la derecha", `"notice":"Aviso","page_numbers":{"enabled":true}`, "Aviso|[PAGE] / [NUMPAGES]", ""},
		{"con número a la izquierda", `"notice":"Aviso","page_numbers":{"enabled":true,"position":"left"}`, "", "[PAGE] / [NUMPAGES]Aviso"},
		{"con texto a la izquierda", `"notice":"Aviso","text":{"left":"L","right":"R"}`, "L|R", "Aviso"},
		{"texto y número en la misma zona", `"text":{"left":"L","right":"R"},"page_numbers":{"enabled":true}`, "L|R [PAGE] / [NUMPAGES]", ""},
	} {
		parts, _ := houseDOCX(t, parseInline(t, coverSource), `{"footer":{`+tt.footer+`}}`, GeneratorOptions{})
		footer := sectionHeaders(t, parts, "footer")[0]
		row, below := "", chromeText(footer)
		if tt.row != "" {
			var cells []string
			cells, below = chromeRowCells(t, footer)
			row = strings.Join(cells, "|")
		}
		if row != tt.row || below != tt.below {
			t.Errorf("%s: row %q, below %q; want %q, %q", tt.name, row, below, tt.row, tt.below)
		}
		if strings.Contains(footer, "<w:pBdr>") {
			t.Errorf("%s: a border nobody asked for", tt.name)
		}
	}
	// Un texto izquierdo largo no quita el aviso, que va debajo.
	long := strings.TrimSpace(strings.Repeat("Texto largo ", 12))
	parts, _ := houseDOCX(t, parseInline(t, coverSource), `{"footer":{"notice":"Aviso","page_numbers":{"enabled":true}}}`, GeneratorOptions{
		HeaderFooter: &ast.HeaderFooterConfig{Footer: &ast.FooterConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: long}}},
	})
	if cells, rest := chromeRowCells(t, sectionHeaders(t, parts, "footer")[0]); cells[0] != long || len(cells) != 2 || rest != "Aviso" {
		t.Errorf("long left text: %q, below %q", cells, rest)
	}
	// Un aviso largo junto al número se queda con lo que el número no usa, y
	// la fila mide lo que el texto del cuerpo en cada papel, más el margen de
	// la última celda.
	for _, size := range []string{"A4", "Letter"} {
		parts, _ = houseDOCX(t, parseInline(t, coverSource), `{"footer":{"notice":"`+long+`","page_numbers":{"enabled":true}}}`, GeneratorOptions{Page: &ast.PageConfig{Size: size}})
		cols, total := chromeColumns(sectionHeaders(t, parts, "footer")[0])
		want := chromeRowWidth(parts["word/document.xml"])
		if len(cols) != 2 || cols[0] < 3*cols[1] || total < want-20 || total > want+20 {
			t.Errorf("%s: columns %v, want %d in total and most of it for the notice", size, cols, want)
		}
	}
	// Un aviso que no cabe se recorta y se dice.
	parts, warns := houseDOCX(t, parseInline(t, coverSource), `{"footer":{"notice":"`+strings.Repeat("palabra ", 200)+`"}}`, GeneratorOptions{})
	if got := chromeText(sectionHeaders(t, parts, "footer")[0]); !strings.HasSuffix(got, "…") || len(warns) != 1 || !strings.Contains(warns[0], "was cut") {
		t.Errorf("long notice: %q %q", got, warns)
	}
}

// TestHouseStyle_MissingLogo: sin el logo de la casa el build sigue, también
// con FailOnUnavailable, con aviso y con el logo del documento si declara uno;
// una imagen del documento lo detiene igual.
func TestHouseStyle_MissingLogo(t *testing.T) {
	root, outside := headerLogoFixture(t)
	for _, format := range []string{"docx", "pdf"} {
		if format == "pdf" && testing.Short() {
			continue
		}
		for _, logo := range []string{"falta.png", outside, "roto.png", "https://127.0.0.1:9/logo.png", "falta.svg"} {
			for _, image := range []bool{false, true} {
				src := coverSource
				if image {
					src += "\n![x](no-esta.png)\n"
				}
				opts := GeneratorOptions{
					Format: format, AssetRoot: root, SourceDir: root, FailOnUnavailable: true, ChromiumPath: os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH"),
					HouseStyle:   parseHouse(t, strings.Replace(houseFull, "logo.png", logo, 1)),
					HeaderFooter: logoConfig("logo.png"),
				}
				logger := newTestLogger()
				out := filepath.Join(t.TempDir(), "out."+format)
				err := New(logger).Generate(parseInline(t, src), out, opts)
				if err != nil && strings.Contains(err.Error(), "hromium") {
					t.Skipf("no Chromium: %v", err)
				}
				if image {
					if err == nil || !strings.Contains(err.Error(), "no-esta.png") || strings.Contains(err.Error(), logo) {
						t.Errorf("%s %s: error %v, want only the document's image", format, logo, err)
					}
					continue
				}
				if err != nil {
					t.Errorf("%s %s: %v", format, logo, err)
					continue
				}
				if !strings.Contains(strings.Join(logger.warns, "\n"), "--house-style: the header logo") {
					t.Errorf("%s %s: no warning in %q", format, logo, logger.warns)
				}
				if format == "docx" {
					if h := sectionHeaders(t, readZip(t, out), "header")[0]; !strings.Contains(h, "<w:drawing>") || strings.Contains(h, "Faro Norte") {
						t.Errorf("%s: the document's logo is not in the header", logo)
					}
				}
			}
		}
	}
}

// TestHouseStyle_MissingSharedLogo: si el documento pide el mismo logo que la
// organización y falta, FailOnUnavailable detiene el build por el del documento.
func TestHouseStyle_MissingSharedLogo(t *testing.T) {
	root, _ := headerLogoFixture(t)
	for _, format := range []string{"docx", "pdf"} {
		if format == "pdf" && testing.Short() {
			continue
		}
		t.Run(format, func(t *testing.T) {
			house := parseHouse(t, strings.Replace(houseFull, "logo.png", "falta.png", 1))
			own := logoConfig("falta.png")
			own.Header.Logo.Height = house.Header.Logo.Height
			opts := GeneratorOptions{
				Format: format, AssetRoot: root, SourceDir: root, FailOnUnavailable: true, ChromiumPath: os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH"),
				HouseStyle: house, HeaderFooter: own,
			}
			err := New(newTestLogger()).Generate(parseInline(t, coverSource), filepath.Join(t.TempDir(), "out."+format), opts)
			if err != nil && strings.Contains(err.Error(), "hromium") {
				t.Skipf("no Chromium: %v", err)
			}
			if err == nil || !strings.Contains(err.Error(), "falta.png") {
				t.Errorf("error %v, want the document's logo", err)
			}
		})
	}
}

// TestHouseStyle_LogoFallback: qué logo, texto y línea quedan en cada sección
// si el de la organización no se puede usar.
func TestHouseStyle_LogoFallback(t *testing.T) {
	const house = `{"header":{"logo":{"source":"casa.png"},"border":{"enabled":true}}}`
	own := func(source string) *ast.HeaderConfig {
		return &ast.HeaderConfig{Enabled: true, Logo: &ast.LogoConfig{Source: source, Position: "right"}}
	}
	for _, tt := range []struct {
		name, source string
		global       *ast.HeaderConfig
		section      *ast.HeaderConfig
		want         []string // logo y línea de la primera sección y de la última
		loads        string
		every        bool // section va en todas y no solo en la última
	}{
		{"la casa sirve", "casa.png", own("doc.png"), nil, []string{"casa.png line", "casa.png line"}, "casa.png", false},
		{"cae al del documento", "falta.png", own("doc.png"), nil, []string{"doc.png line", "doc.png line"}, "falta.png doc.png", false},
		{"source vacío", "{{nada}}", own("doc.png"), nil, []string{"doc.png line", "doc.png line"}, "doc.png", false},
		{"cada sección, el suyo", "falta.png", own("doc.png"), own("otro.png"), []string{"doc.png line", "otro.png line"}, "falta.png doc.png otro.png", false},
		{"encabezado apagado", "falta.png", &ast.HeaderConfig{Logo: &ast.LogoConfig{Source: "doc.png"}}, nil, []string{"-", "-"}, "falta.png", false},
		{"tampoco el del documento", "falta.png", own("falta2.png"), nil, []string{"-", "-"}, "falta.png falta2.png", false},
		{"el mismo archivo que el del documento", "falta.png", own("falta.png"), nil, []string{"-", "-"}, "falta.png falta.png", false},
		{"sin logo propio ni textos", "falta.png", nil, nil, []string{"-", "-"}, "falta.png", false},
		{"sin logo propio, con textos", "falta.png", &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "L"}}, nil, []string{"- line", "- line"}, "falta.png", false},
		{"el global no se dibuja", "falta.png", own("doc.png"), own("otro.png"), []string{"otro.png line", "otro.png line"}, "falta.png otro.png", true},
	} {
		doc := parseInline(t, coverSource)
		for i := range doc.ContentBlocks {
			if tt.section != nil && (tt.every || i == len(doc.ContentBlocks)-1) {
				doc.ContentBlocks[i].HeaderFooterOverride = &ast.ContentBlockHeaderFooterOverride{Header: tt.section}
			}
		}
		var loads []string
		s := chromeSettings{variables: map[string]interface{}{"nada": ""}, house: newHouseChrome(parseHouse(t, strings.Replace(house, "casa.png", tt.source, 1)))}
		plans, of := planChromes(doc, &ast.HeaderFooterConfig{Header: tt.global}, s, func(l *ast.LogoConfig) *string {
			loads = append(loads, l.Source)
			if strings.HasPrefix(l.Source, "falta") {
				return nil
			}
			return &l.Source
		})
		for i, want := range map[int]string{0: tt.want[0], len(of) - 1: tt.want[1]} {
			p, got := plans[of[i]], "-"
			if p.logo != nil {
				if got = *p.logo; got != p.Header.Logo.Source {
					t.Errorf("%s: draws %s with the settings of %s", tt.name, got, p.Header.Logo.Source)
				}
			}
			if p.headerRule.drawn() {
				got += " line"
			}
			if got != want {
				t.Errorf("%s: section %d has %q, want %q", tt.name, i, got, want)
			}
		}
		if got := strings.Join(loads, " "); got != tt.loads {
			t.Errorf("%s: loads %q, want %q", tt.name, got, tt.loads)
		}
	}
}

// TestDOCX_HouseStyle_EmptyPart: Word no admite un encabezado o un pie sin
// párrafos.
func TestDOCX_HouseStyle_EmptyPart(t *testing.T) {
	for _, house := range []string{`{"header":{}}`, `{"footer":{}}`, `{"header":{},"footer":{}}`, `{"header":{"logo":{"source":"falta.png"},"border":{"enabled":true}}}`} {
		for _, enabled := range []bool{false, true} {
			hf := &ast.HeaderFooterConfig{Header: &ast.HeaderConfig{Enabled: enabled}, Footer: &ast.FooterConfig{Enabled: enabled}}
			for _, hf := range []*ast.HeaderFooterConfig{nil, hf} {
				parts, _ := houseDOCX(t, parseInline(t, coverSource), house, GeneratorOptions{HeaderFooter: hf})
				for name, part := range parts {
					if (strings.HasPrefix(name, "word/header") || strings.HasPrefix(name, "word/footer")) && (!strings.Contains(part, "<w:p>") || strings.Contains(part, "<w:pBdr>")) {
						t.Errorf("%s with %+v: %s is %s", house, hf, name, part)
					}
				}
			}
		}
	}
}

func TestHasSVGImages_HouseLogo(t *testing.T) {
	house := func(logo string) *houseChrome {
		return newHouseChrome(parseHouse(t, `{"header":{"logo":{"source":"`+logo+`"}}}`))
	}
	doc := parseInline(t, coverSource)
	doc.FrontMatter.HeaderFooter = logoConfig("logo.svg")
	doc.FrontMatter.HeaderFooter.Header.Enabled = false
	if !hasSVGImages(doc, house("logo.svg")) {
		t.Error("the house logo is drawn even with a disabled header")
	}
	doc.FrontMatter.HeaderFooter.Header.Enabled = true
	if !hasSVGImages(doc, house("logo.png")) {
		t.Error("the document's logo is drawn if the house logo can't be used")
	}
	if !hasSVGImages(doc, newHouseChrome(parseHouse(t, `{"header":{"text":{"left":"x"}}}`))) {
		t.Error("without a house logo the document's is drawn")
	}
	doc = parseInline(t, "Un párrafo.\n")
	if !hasSVGImages(doc, house("logo.svg")) {
		t.Error("a document without sections has the house header too")
	}
}

func TestDOCX_HouseStyle_SVGLogo(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	root, _ := headerLogoFixture(t)
	parts, warns := houseDOCX(t, parseInline(t, "Un párrafo.\n"), `{"header":{"logo":{"source":"logo.svg"}}}`, GeneratorOptions{AssetRoot: root, ChromiumPath: os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH")})
	if all := strings.Join(warns, "\n"); strings.Contains(all, "hromium") {
		t.Skipf("no Chromium: %s", all)
	} else if all != "" {
		t.Errorf("warnings %s", all)
	}
	if h := sectionHeaders(t, parts, "header")[0]; !strings.Contains(h, "<w:drawing>") {
		t.Error("the SVG logo is not in the header")
	}
}

// TestDOCX_ChromeBorder: border: sin la opción. Va en el párrafo de arriba o
// de abajo, y el aire de la regla de los títulos del cuerpo no cambia aunque
// la línea sea igual.
func TestDOCX_ChromeBorder(t *testing.T) {
	border := func(position string) *ast.BorderConfig {
		return &ast.BorderConfig{Enabled: true, Color: "#cbd5e1", Width: "1px", Position: position}
	}
	for position, want := range map[string][2][2]int{ // arriba y abajo, en encabezado y pie
		"": {{0, 1}, {1, 0}}, "top": {{1, 0}, {1, 0}}, "bottom": {{0, 1}, {0, 1}}, "both": {{1, 1}, {1, 1}},
	} {
		for _, logo := range []bool{false, true} {
			hf := &ast.HeaderFooterConfig{
				Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "I", Right: "D"}, Border: border(position)},
				Footer: &ast.FooterConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "Pie"}, PageNumbers: &ast.PageNumbersConfig{Enabled: logo}, Border: border(position)},
			}
			if logo {
				hf.Header.Logo = &ast.LogoConfig{Source: "logo.png"}
			}
			parts, warns := houseDOCX(t, parseInline(t, coverSource), "", GeneratorOptions{HeaderFooter: hf})
			if len(warns) > 0 {
				t.Errorf("warnings %q", warns)
			}
			for i, kind := range []string{"header", "footer"} {
				part := sectionHeaders(t, parts, kind)[0]
				got := [2]int{
					strings.Count(part, `<w:top w:val="single" w:sz="6" w:color="CBD5E1" w:space="3"`),
					strings.Count(part, `<w:bottom w:val="single" w:sz="6" w:color="CBD5E1" w:space="3"`),
				}
				if got != want[i] {
					t.Errorf("position %q, logo %v: %s has %v, want %v", position, logo, kind, got, want[i])
				}
			}
		}
	}

	// El grosor de una doble es en CSS el del conjunto y en Word el de cada trazo.
	double := &ast.HeaderFooterConfig{Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "I"}, Border: &ast.BorderConfig{Enabled: true, Width: "6px", Style: "double"}}}
	parts, _ := houseDOCX(t, parseInline(t, coverSource), "", GeneratorOptions{HeaderFooter: double})
	if h := sectionHeaders(t, parts, "header")[0]; !strings.Contains(h, `<w:bottom w:val="double" w:sz="12"`) {
		t.Errorf("double line of 6px: %s", h)
	}

	body := regexp.MustCompile(`(?s)<w:pBdr>.*?</w:pBdr>`)
	without, _ := houseDOCX(t, parseInline(t, coverSource), "", GeneratorOptions{})
	rule := body.FindString(without["word/document.xml"])
	m := regexp.MustCompile(`w:val="single" w:sz="(\d+)" w:color="(\w+)"`).FindStringSubmatch(rule)
	if m == nil {
		t.Skipf("the headings have no rule: %q", rule)
	}
	eighths, _ := strconv.Atoi(m[1])
	hf := &ast.HeaderFooterConfig{Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "I"}, Border: &ast.BorderConfig{Enabled: true, Color: "#" + m[2], Width: fmt.Sprintf("%gpt", float64(eighths)/8)}}}
	with, _ := houseDOCX(t, parseInline(t, coverSource), "", GeneratorOptions{HeaderFooter: hf})
	if h := sectionHeaders(t, with, "header")[0]; !strings.Contains(h, m[0]) {
		t.Errorf("the header line is not like the heading's %s: %s", m[0], h)
	}
	if got := body.FindString(with["word/document.xml"]); got != rule {
		t.Errorf("the heading rule changed from %s to %s", rule, got)
	}
}

// TestChromeBorder_OpensSection: dos secciones que solo difieren en la línea
// no comparten encabezado; una apagada y ninguna, sí.
func TestChromeBorder_OpensSection(t *testing.T) {
	for enabled, want := range map[bool]int{true: 2, false: 1} {
		text := &ast.HeaderFooterText{Left: "I"}
		doc := parseInline(t, coverSource)
		doc.ContentBlocks[1].HeaderFooterOverride = &ast.ContentBlockHeaderFooterOverride{Header: &ast.HeaderConfig{Enabled: true, Text: text, Border: &ast.BorderConfig{Enabled: enabled}}}
		plans, _ := planChromes(doc, &ast.HeaderFooterConfig{Header: &ast.HeaderConfig{Enabled: true, Text: text}}, chromeSettings{}, func(*ast.LogoConfig) *docxHeaderLogo { return nil })
		if len(plans) != want {
			t.Errorf("enabled %v: %d groups, want %d", enabled, len(plans), want)
		}
	}
}

func TestReadChromeRule(t *testing.T) {
	for _, tt := range []struct {
		b    ast.BorderConfig
		want chromeRule
		bad  int
	}{
		{ast.BorderConfig{}, chromeRule{top: true, px: 1, style: "solid", color: "CCCCCC"}, 0},
		{ast.BorderConfig{Color: "rgba(0,0,0,.5)", Width: "0.75pt", Style: "Dashed", Position: "both"}, chromeRule{top: true, bottom: true, px: 1, style: "dashed", color: "808080"}, 0},
		{ast.BorderConfig{Width: "0"}, chromeRule{}, 0},
		{ast.BorderConfig{Style: "none"}, chromeRule{}, 0},
		{ast.BorderConfig{Color: "transparent"}, chromeRule{}, 0},
		{ast.BorderConfig{Width: "5in", Color: "{{marca}}"}, chromeRule{top: true, px: chromeRuleMaxPx, style: "solid", color: "FF0000"}, 0},
		{ast.BorderConfig{Color: "x;}", Width: "x", Style: "x", Position: "x"}, chromeRule{top: true, px: 1, style: "solid", color: "CCCCCC"}, 4},
	} {
		tt.b.Enabled = true
		got, problems := readChromeRule(&tt.b, true, map[string]interface{}{"marca": "red"})
		if got.px > 0.99 && got.px < 1.01 {
			got.px = 1
		}
		if got != tt.want || len(problems) != tt.bad {
			t.Errorf("%+v: %+v %q", tt.b, got, problems)
		}
	}
	if r, _ := readChromeRule(&ast.BorderConfig{}, true, nil); r.drawn() {
		t.Error("a disabled border is drawn")
	}
}

// TestDOCX_FooterRow: el número va en el renglón de los textos, y sin textos
// en su párrafo.
func TestDOCX_FooterRow(t *testing.T) {
	number := func(position string) *ast.PageNumbersConfig {
		return &ast.PageNumbersConfig{Enabled: true, Position: position, Format: "Página {{current}} de {{total}}"}
	}
	for _, tt := range []struct {
		text     ast.HeaderFooterText
		position string
		want     string
	}{
		{ast.HeaderFooterText{Left: "L"}, "", "L|Página [PAGE] de [NUMPAGES]"},
		{ast.HeaderFooterText{Right: "R"}, "left", "Página [PAGE] de [NUMPAGES]|R"},
		{ast.HeaderFooterText{Left: "L", Center: "C", Right: "R"}, "center", "L|C Página [PAGE] de [NUMPAGES]|R"},
	} {
		for _, skip := range []bool{false, true} {
			footer := &ast.FooterConfig{Enabled: true, Text: &tt.text, PageNumbers: number(tt.position)}
			parts, _ := houseDOCX(t, parseInline(t, coverSource), "", GeneratorOptions{HeaderFooter: &ast.HeaderFooterConfig{Footer: footer}, SkipFieldUpdateOnOpen: skip})
			part := sectionHeaders(t, parts, "footer")[0]
			if cells, rest := chromeRowCells(t, part); strings.Join(cells, "|") != tt.want || rest != "" {
				t.Errorf("%+v: %q %q, want %q", tt, cells, rest, tt.want)
			}
			if dirty := strings.Contains(part, "w:dirty"); dirty == skip {
				t.Errorf("SkipFieldUpdateOnOpen %v: dirty fields %v", skip, dirty)
			}
		}
	}
	parts, _ := houseDOCX(t, parseInline(t, coverSource), "", GeneratorOptions{HeaderFooter: &ast.HeaderFooterConfig{Footer: &ast.FooterConfig{Enabled: true, PageNumbers: number("center")}}})
	if part := sectionHeaders(t, parts, "footer")[0]; strings.Contains(part, "<w:tbl>") || chromeText(part) != "Página [PAGE] de [NUMPAGES]" {
		t.Errorf("a footer with only the number: %s", part)
	}
}

// TestDOCX_LongChromeText: el texto de un pie del documento sale entero, con la
// opción también el de su encabezado; los de la organización se recortan.
func TestDOCX_LongChromeText(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("palabra larga ", 60)) + " FIN"
	text := func(zone string) *ast.HeaderFooterText {
		out := &ast.HeaderFooterText{}
		*map[string]*string{"left": &out.Left, "center": &out.Center, "right": &out.Right}[zone] = long
		return out
	}
	number := &ast.PageNumbersConfig{Enabled: true}
	const notice = `{"footer":{"notice":"Aviso","page_numbers":{"enabled":true}}}`
	for _, tt := range []struct {
		name, house, kind string
		hf                *ast.HeaderFooterConfig
		whole             bool
	}{
		{"pie", "", "footer", &ast.HeaderFooterConfig{Footer: &ast.FooterConfig{Enabled: true, Text: text("left"), PageNumbers: number}}, true},
		{"pie en la zona del número", "", "footer", &ast.HeaderFooterConfig{Footer: &ast.FooterConfig{Enabled: true, Text: text("right"), PageNumbers: number}}, true},
		{"pie, con aviso debajo", notice, "footer", &ast.HeaderFooterConfig{Footer: &ast.FooterConfig{Enabled: true, Text: text("left")}}, true},
		{"pie, con aviso a la izquierda", notice, "footer", &ast.HeaderFooterConfig{Footer: &ast.FooterConfig{Enabled: true, Text: text("center")}}, true},
		{"encabezado", houseFull, "header", &ast.HeaderFooterConfig{Header: &ast.HeaderConfig{Enabled: true, Text: text("right")}}, true},
		{"pie de la organización", `{"footer":{"text":{"left":"` + long + `"},"page_numbers":{"enabled":true}}}`, "footer", nil, false},
		{"encabezado de la organización", `{"header":{"text":{"left":"` + long + `"}}}`, "header", nil, false},
		{"aviso junto a un texto del documento", `{"footer":{"notice":"` + long + `"}}`, "footer", &ast.HeaderFooterConfig{Footer: &ast.FooterConfig{Enabled: true, Text: &ast.HeaderFooterText{Right: "R"}}}, false},
	} {
		parts, warns := houseDOCX(t, parseInline(t, coverSource), tt.house, GeneratorOptions{HeaderFooter: tt.hf})
		if whole := strings.Contains(chromeText(sectionHeaders(t, parts, tt.kind)[0]), long); whole != tt.whole || (len(warns) == 0) != tt.whole {
			t.Errorf("%s: whole %v, want %v; warnings %q", tt.name, whole, tt.whole, warns)
		}
	}
}

// TestSplitZones_CutText: el lado de un texto que se recorta de todos modos
// toma lo que el otro no usa.
func TestSplitZones_CutText(t *testing.T) {
	const total = 6.5
	long := strings.Repeat("palabra ", 200)
	need := textEm("Confidencial")*zoneFontPx/96 + zonePadIn
	near := func(got, want float64) bool { return got >= want && got < want*1.1 }
	if a, b := splitZones(total, [3]string{long, "", "Confidencial"}, -1, 0); a != b || !near(total-b, need) {
		t.Errorf("right side %.2fin, want about %.2fin", total-b, need)
	}
	if a, b := splitZones(total, [3]string{"Confidencial", "", long}, -1, 0); a != b || !near(a, need) {
		t.Errorf("left side %.2fin, want about %.2fin", a, need)
	}
	if a, _ := splitZones(total, [3]string{"Confidencial", "", long}, zoneLeft, 1); !near(a, need+1) {
		t.Errorf("left side with a logo %.2fin, want about %.2fin", a, need+1)
	}
	if a, b := splitZones(total, [3]string{long, "", long}, -1, 0); a != b || a != total/2 {
		t.Errorf("two long texts: %.2fin and %.2fin", a, total-b)
	}
}

func TestSplitNotice(t *testing.T) {
	const total = 6.5
	notice := strings.Repeat("palabra ", 30)
	for _, words := range []int{8, 15, 30} {
		if a, b := splitNotice(total, [3]string{strings.Repeat("palabra ", words), "", "1 / 9"}); a != b || total-b > 0.5 {
			t.Errorf("%d words: the number takes %.2fin", words, total-b)
		}
	}
	// Con algo al centro, o con un texto largo a la derecha, como cualquier fila.
	for _, texts := range [][3]string{{notice, "Centro", "1 / 9"}, {notice, "", notice}, {strings.Repeat("palabra ", 60), "Centro", "Derecha"}, {notice, "", ""}} {
		a, b := splitNotice(total, texts)
		if wantA, wantB := splitHouseZones(total, texts, -1, 0); a != wantA || b != wantB {
			t.Errorf("%q: %.2f %.2f, want %.2f %.2f", texts, a, b, wantA, wantB)
		}
	}
}

// TestPDF_HouseStyle_Inset (Chromium real): el encabezado y el pie van a ras
// del texto del cuerpo aunque el tema le ponga relleno al imprimir.
func TestPDF_HouseStyle_Inset(t *testing.T) {
	left := func(padding string) (header, body, footer int) {
		pages, _ := pdfPagesText(t, parseInline(t, "Cuerpo del documento.\n"), GeneratorOptions{
			ThemeVariables: map[string]string{"--doclang-print-padding": padding},
			HouseStyle:     parseHouse(t, `{"header":{"text":{"left":"Encabezado"}},"footer":{"text":{"left":"Pie"}}}`),
		})
		column := func(word string) int {
			for _, line := range strings.Split(pages[0], "\n") {
				if i := strings.Index(line, word); i >= 0 {
					return i
				}
			}
			t.Fatalf("no %q in %q", word, pages[0])
			return 0
		}
		return column("Encabezado"), column("Cuerpo"), column("Pie")
	}
	for _, padding := range []string{"0", "0 1in"} {
		if h, b, f := left(padding); max(h, b, f)-min(h, b, f) > 1 {
			t.Errorf("padding %s: header at column %d, body at %d, footer at %d", padding, h, b, f)
		}
	}
}

// TestPDF_HouseStyle_MonoNotice (Chromium real): con una fuente de ancho fijo, un
// aviso que pasa apenas de un renglón cabe entre las dos líneas del pie.
func TestPDF_HouseStyle_MonoNotice(t *testing.T) {
	top := func(notice string) (y float64, lines int) {
		_, data := pdfPagesText(t, parseInline(t, "Cuerpo.\n"), GeneratorOptions{
			ThemeVariables: map[string]string{"--doclang-font-main": "monospace"},
			HouseStyle:     parseHouse(t, `{"footer":{"notice":"`+notice+`","border":{"enabled":true,"position":"both"}}}`),
		})
		out := filepath.Join(t.TempDir(), "out.pdf")
		if err := os.WriteFile(out, data, 0o644); err != nil {
			t.Fatal(err)
		}
		seen := map[float64]bool{}
		for _, b := range pdfTextBoxes(t, out) {
			if b.y0 > 600 {
				if len(seen) == 0 || b.y0 < y {
					y = b.y0
				}
				seen[b.y0] = true
			}
		}
		return y, len(seen)
	}
	long, _ := top(strings.Repeat("aviso ", 25))
	for words := 15; ; words++ {
		notice := strings.TrimSpace(strings.Repeat("aviso ", words))
		y, lines := top(notice)
		if lines == 1 {
			continue
		}
		if math.Abs(y-long) > 0.5 {
			t.Errorf("a notice of %d letters starts at %.1f, want %.1f like a longer one", len(notice), y, long)
		}
		break
	}
}

// TestPDF_HouseStyle (Chromium real).
func TestPDF_HouseStyle(t *testing.T) {
	root, _ := headerLogoFixture(t)
	doc := parseInline(t, coverSource)
	doc.FrontMatter.Title = "Informe & <b> {{author}} {{current}}"
	hf := &ast.HeaderFooterConfig{LayoutDefaults: map[string]*ast.LayoutHeaderFooterConfig{"title": {Header: &ast.HeaderConfig{}, Footer: &ast.FooterConfig{}}}}
	for _, size := range []string{"A4", "Letter"} {
		for _, logo := range []string{"logo.png", "logo.svg"} {
			pages, _ := pdfPagesText(t, doc, GeneratorOptions{
				AssetRoot: root, SourceDir: root, HeaderFooter: hf, Page: &ast.PageConfig{Size: size}, FailOnUnavailable: true,
				HouseStyle: parseHouse(t, strings.Replace(houseFull, "logo.png", logo, 1)),
			})
			if len(pages) < 2 {
				t.Fatalf("%s: %d pages, want the cover on its own", size, len(pages))
			}
			for i, p := range pages {
				if !strings.Contains(p, "Aviso de la casa") {
					t.Errorf("%s page %d: no notice: %q", size, i+1, p)
				}
			}
			if strings.Contains(pages[0], "Página 1") {
				t.Errorf("%s: a disabled footer has a number", size)
			}
			row := regexp.MustCompile(`Aviso de la casa +Faro Norte +Página 2 de \d`)
			if !strings.Contains(pages[1], doc.FrontMatter.Title) || !row.MatchString(pages[1]) {
				t.Errorf("%s page 2: %q", size, pages[1])
			}
		}
	}
	long := strings.TrimSpace(strings.Repeat("Texto largo ", 20))
	pages, _ := pdfPagesText(t, parseInline(t, "Un párrafo.\n"), GeneratorOptions{HouseStyle: parseHouse(t, `{"footer":{"text":{"left":"`+long+`"},"notice":"Aviso","page_numbers":{"enabled":true}}}`)})
	// El número va a media altura, entre los renglones del texto.
	if got := strings.Join(strings.Fields(regexp.MustCompile(`1 ?/ ?1`).ReplaceAllString(pages[0], "")), " "); strings.Count(got, "Texto largo") != 20 || !strings.Contains(got, "Aviso") {
		t.Errorf("long left text: %q", got)
	}
	// Con la izquierda ocupada el aviso va en su renglón.
	pages, _ = pdfPagesText(t, parseInline(t, "Un párrafo.\n"), GeneratorOptions{HouseStyle: parseHouse(t, `{"footer":{"text":{"left":"Izquierda"},"notice":"Aviso","page_numbers":{"enabled":true}}}`)})
	if !regexp.MustCompile(`Izquierda +1 ?/ ?1\n+ *Aviso`).MatchString(pages[0]) {
		t.Errorf("notice below: %q", pages[0])
	}
}

// TestPDFMarginBoxes_RuleAndNotice: la caja de la esquina izquierda lleva las
// líneas y el aviso, el margen crece para que quepan, y sin ellos el CSS es
// el de siempre.
func TestPDFMarginBoxes_RuleAndNotice(t *testing.T) {
	page := resolvePDFOptions(&ast.PageConfig{Size: "A4"}, "", nil, newTestLogger())
	rule := chromeRule{top: true, px: 2, style: "dashed", color: "C8571B"}
	plain := pdfZones{text: [3]string{"L"}}
	full := plain
	full.rule, full.notice = rule, `Aviso "legal" </style>`
	css := func(zones ...pdfZones) string {
		var pages []pdfPageChrome
		for _, z := range zones {
			pages = append(pages, pdfPageChrome{footer: z})
		}
		return pdfMarginBoxesCSS(pages, page, "", newTestLogger())
	}
	if got := css(plain); strings.Contains(got, "left-corner") {
		t.Errorf("a footer without lines uses the corner box: %s", got)
	}
	got := css(full)
	if !strings.Contains(got, "border-top: 0.0208in dashed #C8571B; border-bottom: 0;") || !strings.Contains(got, "Aviso") {
		t.Errorf("footer CSS: %s", got)
	}
	if strings.Contains(got, "</style>") {
		t.Error("the notice closes the <style>")
	}
	// Con relleno en el cuerpo, todo se mete lo mismo.
	inset := full
	inset.insetL, inset.insetR = 0.5, 0.5
	width := page.PaperWidth - page.MarginLeft - page.MarginRight
	if got := css(inset); !strings.Contains(got, "margin: 0 0 0 0.5000in; background: none;") || !strings.Contains(got, "width: "+cssInches(width-1)) ||
		!strings.Contains(got, cssInches(-pdfPrintedWidthIn(page)+0.5)) {
		t.Errorf("footer CSS with inset: %s", got)
	}
	// La segunda variante no hereda la línea de la primera.
	if got := css(full, plain); !strings.Contains(got, "@bottom-left-corner { content: none; }") {
		t.Errorf("the second page inherits the line: %s", got)
	}
}

// TestPDFMarginBoxes_MonoFit: un texto que en una fuente de ancho fijo (0.60 em)
// ya no cabe en un renglón cuenta dos con --house-style. Sin la opción no.
func TestPDFMarginBoxes_MonoFit(t *testing.T) {
	page := resolvePDFOptions(&ast.PageConfig{Size: "A4", Margins: &ast.PageMargins{Bottom: "5mm"}}, "", nil, newTestLogger())
	margin := func(z pdfZones, house bool) string {
		z.house, z.rule = house, chromeRule{top: true, bottom: true, px: 1, style: "solid", color: "CCCCCC"}
		css := pdfMarginBoxesCSS([]pdfPageChrome{{footer: z}}, page, "", newTestLogger())
		return regexp.MustCompile(`margin-bottom: [0-9.]+in`).FindString(css)
	}
	em := (page.PaperWidth - page.MarginLeft - page.MarginRight) * 96 / pdfChromeFontPx
	tight := strings.TrimSpace(strings.Repeat("a ", 200)[:int(em/0.595)])
	for name, zones := range map[string]func(string) pdfZones{
		"notice": func(s string) pdfZones { return pdfZones{notice: s} },
		"text":   func(s string) pdfZones { return pdfZones{text: [3]string{s}} },
	} {
		two := strings.Repeat("a ", int(em/0.595)/2+15)
		if one, got := margin(zones("a"), false), margin(zones(tight), false); one != got {
			t.Fatalf("%s: the text is not at the limit: %s, %s", name, one, got)
		}
		if got, want := margin(zones(tight), true), margin(zones(two), true); got != want || got == margin(zones("a"), true) {
			t.Errorf("%s: %s, want room for two lines (%s)", name, got, want)
		}
	}
}

// TestDOCX_HouseStyle_BodyGap: el último párrafo del encabezado y el primero
// del pie llevan el aire con el cuerpo, con línea y sin ella. Sin la opción
// queda el de siempre.
func TestDOCX_HouseStyle_BodyGap(t *testing.T) {
	paragraph := regexp.MustCompile(`(?s)<w:p[ >].*?</w:p>`)
	ends := func(parts map[string]string) (header, footer string) {
		h := paragraph.FindAllString(sectionHeaders(t, parts, "header")[0], -1)
		f := paragraph.FindAllString(sectionHeaders(t, parts, "footer")[0], -1)
		return h[len(h)-1], f[0]
	}
	for name, house := range map[string]string{
		"con línea":     houseFull,
		"sin línea":     `{"header":{"logo":{"source":"logo.png"},"text":{"right":"D"}},"footer":{"text":{"left":"L"},"notice":"Aviso","page_numbers":{"enabled":true}}}`,
		"una columna":   `{"header":{"logo":{"source":"logo.png"}},"footer":{"notice":"Aviso"}}`,
		"solo número":   `{"header":{"text":{"left":"I"}},"footer":{"page_numbers":{"enabled":true}}}`,
		"solo la línea": `{"header":{"border":{"enabled":true}},"footer":{"border":{"enabled":true}}}`,
	} {
		parts, _ := houseDOCX(t, parseInline(t, coverSource), house, GeneratorOptions{})
		if h, f := ends(parts); !strings.Contains(h, `w:after="260"`) || !strings.Contains(f, `w:before="260"`) {
			t.Errorf("%s: header ends with %s, footer starts with %s", name, h, f)
		}
	}
	hf := logoConfig("logo.png")
	hf.Header.Border = &ast.BorderConfig{Enabled: true}
	hf.Footer = &ast.FooterConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "L"}, PageNumbers: &ast.PageNumbersConfig{Enabled: true}}
	parts, _ := houseDOCX(t, parseInline(t, coverSource), "", GeneratorOptions{HeaderFooter: hf})
	if h, f := ends(parts); !strings.Contains(h, `w:after="120"`) || strings.Contains(f, "w:before") {
		t.Errorf("without the option: header ends with %s, footer starts with %s", h, f)
	}
}

// TestPDFMarginBoxes_HouseSplit: el reparto de las zonas cuenta los mismos
// renglones que el recorte. Un texto que cabe dándole más ancho no se recorta.
func TestPDFMarginBoxes_HouseSplit(t *testing.T) {
	const total = 4.0
	for words := 37; words <= 42; words++ {
		z := pdfZones{text: [3]string{strings.TrimSpace(strings.Repeat("palabra ", words)), "", "1 / 9"}, house: true}
		cut := func(a float64) bool {
			for i, w := range map[int]float64{zoneLeft: a, zoneRight: total - a} {
				if _, _, cut := z.content(i, "", (w-headerGapIn/2)*96/pdfChromeFontPx*houseFit); cut != "" {
					return true
				}
			}
			return false
		}
		_, _, _, to, _, _ := z.layout(total)
		if a := to[zoneLeft]; cut(a) && !cut(a+0.1) {
			t.Errorf("%d words are cut in %.2fin and fit in %.2fin", words, a, a+0.1)
		}
	}
}

// TestPDFMarginBoxes_BodyGap: el margen crece solo lo que falta de aire con el
// cuerpo; uno que ya lo deja no cambia.
func TestPDFMarginBoxes_BodyGap(t *testing.T) {
	const gap = houseBodyGapPt / 72.0
	marginOf := func(css, edge string) float64 {
		v, err := strconv.ParseFloat(regexp.MustCompile(`margin-` + edge + `: ([0-9.]+)in`).FindStringSubmatch(css)[1], 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	line := chromeRule{px: 1, style: "solid", color: "CCCCCC"}
	header := pdfZones{logo: &pdfHeaderLogo{src: "a", w: 1, h: 25 / 25.4}, text: [3]string{2: "D"}, rule: line}
	header.rule.bottom = true
	footer := pdfZones{text: [3]string{"L"}, notice: strings.Repeat("palabra ", 40), rule: line}
	footer.rule.top = true
	for _, margin := range []string{"10mm", "60mm"} {
		page := resolvePDFOptions(&ast.PageConfig{Margins: &ast.PageMargins{Top: margin, Bottom: margin}}, "", nil, newTestLogger())
		css := func(gap float64) string {
			h, f := header, footer
			h.bodyGap, f.bodyGap = gap, gap
			return pdfMarginBoxesCSS([]pdfPageChrome{{header: h, footer: f}}, page, "", newTestLogger())
		}
		before, after := css(0), css(gap)
		if margin == "60mm" {
			if before != after {
				t.Errorf("a margin with room changed:\n%s\n%s", before, after)
			}
			continue
		}
		// Sin aire pedido, la línea queda a pdfRulePadIn del cuerpo.
		for _, edge := range []string{"top", "bottom"} {
			if got := marginOf(after, edge) - marginOf(before, edge); math.Abs(got-(gap-pdfRulePadIn)) > 0.001 {
				t.Errorf("margin-%s grew %.4fin, want %.4fin", edge, got, gap-pdfRulePadIn)
			}
		}
		// La línea del encabezado, a gap del cuerpo; la del pie, igual.
		if !strings.Contains(after, " "+cssInches(gap)+" 0; background: none; }") || !strings.Contains(after, "margin: "+cssInches(gap)+" ") {
			t.Errorf("the lines are not at %s from the body: %s", cssInches(gap), after)
		}
	}
}
