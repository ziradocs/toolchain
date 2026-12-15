// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

// El DOCX sigue la tipografía del tema: interlineado, fuente, tamaño y peso
// de cada título, tamaño del cuerpo, márgenes, idioma, fuente del
// encabezado y el pie, índice por niveles y fuentes descritas o incrustadas.
// Las pruebas leen el XML del paquete; los valores esperados salen de las
// reglas del CSS de core (el PDF), anotadas junto a cada uno.

const tipografiaSource = `---
title: "Informe de tipografía"
author: "Ana"
---

# Primera sección

Texto con **negrita** y *cursiva*.

## Segundo nivel

### Tercer nivel

#### Cuarto nivel

` + "```go\npackage main\n```" + `

::: details Más detalles
Contenido del detalle.
:::

# Segunda sección

Fin.
`

func parseTipografia(t *testing.T, src string) *ast.AST {
	t.Helper()
	doc, diags := parser.New(util.NewNoop()).ParseDocument(src, "tipografia.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("parse: %v", d)
		}
	}
	return doc
}

// tipografiaHeaderFooter es el encabezado y el pie de las pruebas (el
// pipeline los arma del front matter y los pasa en las opciones).
func tipografiaHeaderFooter() *ast.HeaderFooterConfig {
	return &ast.HeaderFooterConfig{
		Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "Encabezado"}},
		Footer: &ast.FooterConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "Pie"}, PageNumbers: &ast.PageNumbersConfig{Enabled: true}},
	}
}

// docxPackage genera el DOCX y devuelve todas sus partes en bytes y el
// logger, para revisar los avisos.
func docxPackage(t *testing.T, doc *ast.AST, opts GeneratorOptions) (map[string][]byte, *testLogger) {
	t.Helper()
	opts.Format = "docx"
	path := filepath.Join(t.TempDir(), "out.docx")
	logger := newTestLogger()
	if err := New(logger).Generate(doc, path, opts); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	parts := map[string][]byte{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[f.Name] = b
	}
	return parts, logger
}

// compactXML quita los espacios entre etiquetas.
func compactXML(b []byte) string {
	return regexp.MustCompile(`>\s+<`).ReplaceAllString(string(b), "><")
}

// styleXML es el w:style de styles.xml con ese id.
func styleXML(t *testing.T, styles, id string) string {
	t.Helper()
	i := strings.Index(styles, `w:styleId="`+id+`"`)
	if i < 0 {
		t.Fatalf("styles.xml has no style %s", id)
	}
	j := strings.Index(styles[i:], "</w:style>")
	return styles[i : i+j]
}

// paragraphWith es el w:p de document.xml que contiene text.
func paragraphWith(t *testing.T, doc, text string) string {
	t.Helper()
	i := strings.Index(doc, ">"+text+"<")
	if i < 0 {
		t.Fatalf("document.xml has no run with text %q", text)
	}
	start := max(strings.LastIndex(doc[:i], "<w:p>"), strings.LastIndex(doc[:i], "<w:p "))
	end := strings.Index(doc[i:], "</w:p>")
	return doc[start : i+end]
}

type wantStyle struct {
	id    string
	font  string
	size  int
	bold  bool
	color string
}

func checkStyle(t *testing.T, styles string, w wantStyle) {
	t.Helper()
	st := styleXML(t, styles, w.id)
	if w.font != "" && !strings.Contains(st, `<w:rFonts w:ascii="`+w.font+`" w:hAnsi="`+w.font+`">`) {
		t.Errorf("%s: want font %q:\n%s", w.id, w.font, st)
	}
	if w.size > 0 && !strings.Contains(st, `<w:sz w:val="`+strconv.Itoa(w.size)+`">`) {
		t.Errorf("%s: want size %d half-points:\n%s", w.id, w.size, st)
	}
	if bold := strings.Contains(st, `<w:b w:val="true">`); bold != w.bold {
		t.Errorf("%s: bold = %v, want %v:\n%s", w.id, bold, w.bold, st)
	}
	if w.color != "" && !strings.Contains(st, `<w:color w:val="`+w.color+`">`) {
		t.Errorf("%s: want color %s:\n%s", w.id, w.color, st)
	}
}

// runAttr es el primer grupo de re en el primer run con text.
func runAttr(t *testing.T, doc, text, re string) string {
	t.Helper()
	for _, r := range docxRunRe.FindAllString(doc, -1) {
		if strings.Contains(r, ">"+text+"<") {
			m := regexp.MustCompile(re).FindStringSubmatch(r)
			if m == nil {
				return ""
			}
			return m[1]
		}
	}
	t.Fatalf("no run with text %q", text)
	return ""
}

// spacingLineOf es el w:line y w:lineRule del w:spacing de un párrafo.
func spacingLineOf(p string) string {
	m := regexp.MustCompile(`<w:spacing[^>]*w:line="(\d+)" w:lineRule="(\w+)"`).FindStringSubmatch(p)
	if m == nil {
		return ""
	}
	return m[1] + " " + m[2]
}

// TestDOCXTypography_BuiltinTheme: professional (cuerpo a 10.5pt al
// imprimir, interlineado 1.55, títulos a 1.9/1.42/1.16/1em, Segoe UI en
// cuerpo y títulos, márgenes de 20mm 22mm sin relleno).
func TestDOCXTypography_BuiltinTheme(t *testing.T) {
	parts, _ := docxPackage(t, parseTipografia(t, tipografiaSource), GeneratorOptions{Theme: "professional", HeaderFooter: tipografiaHeaderFooter()})
	styles := compactXML(parts["word/styles.xml"])
	doc := compactXML(parts["word/document.xml"])

	// docDefaults: tamaño del cuerpo (10.5pt = 21 medios puntos), su fuente
	// y el interlineado (1.55 × 10.5pt = 16.275pt = 326 twips, como mínimo).
	// Sin lang: ni DefaultLang no declara idioma (#620).
	defaults := styles[strings.Index(styles, "<w:docDefaults>"):strings.Index(styles, "</w:docDefaults>")]
	for _, want := range []string{
		`<w:rFonts w:ascii="Segoe UI" w:hAnsi="Segoe UI">`,
		`<w:sz w:val="21">`,
		`w:line="326" w:lineRule="atLeast"`,
	} {
		if !strings.Contains(defaults, want) {
			t.Errorf("docDefaults missing %s:\n%s", want, defaults)
		}
	}
	if strings.Contains(styles, "<w:lang") {
		t.Errorf("a document without lang: declares a language:\n%s", defaults)
	}

	// Estilos de título: 1.9em = 19.95pt (40), 1.42em = 14.91pt (30),
	// 1.16em = 12.18pt (24), 1em = 10.5pt (21); el título a 2.5em = 26.25pt
	// (53). Pesos del CSS: 700 en título y h1, 600 en h2 a h4 (negrita).
	for _, w := range []wantStyle{
		{id: "Title", font: "Segoe UI", size: 53, bold: true, color: "111827"},
		{id: "Heading1", font: "Segoe UI", size: 40, bold: true, color: "111827"},
		{id: "Heading2", font: "Segoe UI", size: 30, bold: true, color: "111827"},
		{id: "Heading3", font: "Segoe UI", size: 24, bold: true, color: "1F2937"},
		{id: "Heading4", font: "Segoe UI", size: 21, bold: true, color: "374151"},
		{id: "Heading6", font: "Segoe UI", size: 21, bold: true},
		{id: "Normal", font: "Segoe UI"},
		{id: "Header", font: "Segoe UI"},
		{id: "Footer", font: "Segoe UI"},
	} {
		checkStyle(t, styles, w)
	}

	// Los runs de los títulos: tamaño e interlineado de su nivel (1.2 a
	// 1.35 veces su tamaño, como mínimo).
	for _, c := range []struct {
		text, size, line string
	}{
		{"Informe de tipografía", "53", "610 atLeast"}, // 26.5pt × 1.15
		{"Primera sección", "40", "480 atLeast"},       // 20pt × 1.2
		{"Segundo nivel", "30", "375 atLeast"},         // 15pt × 1.25
		{"Tercer nivel", "24", "312 atLeast"},          // 12pt × 1.3
		{"Cuarto nivel", "21", "284 atLeast"},          // 10.5pt × 1.35
	} {
		if got := runAttr(t, doc, c.text, `<w:sz w:val="(\d+)"`); got != c.size {
			t.Errorf("%q: run size %s, want %s", c.text, got, c.size)
		}
		if got := runAttr(t, doc, c.text, `<w:rFonts w:ascii="([^"]+)"`); got != "Segoe UI" {
			t.Errorf("%q: run font %q, want Segoe UI", c.text, got)
		}
		if got := spacingLineOf(paragraphWith(t, doc, c.text)); got != c.line {
			t.Errorf("%q: line spacing %q, want %q", c.text, got, c.line)
		}
	}

	// Márgenes: 20mm arriba y abajo (1134 twips) y 22mm a los lados (1247),
	// los de --doclang-print-page-margin; professional no tiene relleno.
	if !strings.Contains(doc, `<w:pgMar w:top="1134" w:right="1247" w:bottom="1134" w:left="1247"`) {
		t.Errorf("want theme page margins, got %v", regexp.MustCompile(`<w:pgMar[^>]*>`).FindString(doc))
	}

	// El encabezado y el pie en la fuente del cuerpo.
	for _, name := range []string{"word/header1.xml", "word/footer1.xml"} {
		if !strings.Contains(string(parts[name]), `w:ascii="Segoe UI"`) {
			var names []string
			for n := range parts {
				names = append(names, n)
			}
			t.Errorf("%s: runs without the theme font (parts %v):\n%s", name, names, parts[name])
		}
	}

	// details: neutro, barra y texto en el color del texto, sin fondo.
	details := doc[strings.LastIndex(doc[:strings.Index(doc, ">Más detalles<")], "<w:tbl>"):strings.Index(doc, ">Contenido del detalle.<")]
	if !strings.Contains(details, `<w:left w:val="single" w:sz="18" w:color="1F2937">`) {
		t.Errorf("details: want the bar in the text color:\n%s", details)
	}
	if strings.Contains(details, "<w:shd") {
		t.Errorf("details: want no background:\n%s", details)
	}
	if got := runAttr(t, doc, "Contenido del detalle.", `<w:color w:val="([0-9A-F]+)"`); got != "1F2937" {
		t.Errorf("details text color %s, want 1F2937", got)
	}

	// Código: 1.5 veces el tamaño del código, como mínimo.
	code := paragraphWith(t, doc, "package main")
	codeSize, _ := strconv.Atoi(runAttr(t, doc, "package main", `<w:sz w:val="(\d+)"`))
	if want := strconv.Itoa(docxLineTwips(cssCodeLineHeight, float64(codeSize)/2)) + " atLeast"; spacingLineOf(code) != want {
		t.Errorf("code line spacing %q, want %q", spacingLineOf(code), want)
	}

	// Tabla de fuentes: las del documento, descritas; sin el Calibri fijo de
	// docxgo.
	fonts := string(parts["word/fontTable.xml"])
	if strings.Contains(fonts, "Calibri") {
		t.Errorf("fontTable.xml still lists Calibri:\n%s", fonts)
	}
	for _, want := range []string{
		`<w:font w:name="Segoe UI">`, `<w:altName w:val="Roboto"/>`, `<w:family w:val="swiss"/>`,
		`<w:font w:name="Consolas">`, `<w:family w:val="modern"/>`, `<w:pitch w:val="fixed"/>`,
	} {
		if !strings.Contains(fonts, want) {
			t.Errorf("fontTable.xml missing %s:\n%s", want, fonts)
		}
	}
	// Sin --embed-fonts no hay fuentes incrustadas.
	for name := range parts {
		if strings.HasPrefix(name, "word/fonts/") || name == "word/_rels/fontTable.xml.rels" {
			t.Errorf("unexpected part %s without EmbedFonts", name)
		}
	}
	if bytes.Contains(parts["word/settings.xml"], []byte("embedTrueTypeFonts")) {
		t.Errorf("settings.xml has embedTrueTypeFonts without EmbedFonts")
	}
}

// TestDOCXTOC_LevelsHierarchyAndBreak: el índice lista los niveles del
// índice del PDF (toc.depth, 3 por defecto: h4 no entra), un párrafo por
// entrada con el estilo de su nivel, y lleva un salto de página antes de la
// primera sección.
func TestDOCXTOC_LevelsHierarchyAndBreak(t *testing.T) {
	for _, c := range []struct {
		depth  int
		levels string
		h4     bool
	}{
		{0, "1-3", false}, // sin fijar: 3, como el pipeline
		{3, "1-3", false},
		{2, "1-2", false},
		{4, "1-4", true},
	} {
		parts, _ := docxPackage(t, parseTipografia(t, tipografiaSource), GeneratorOptions{Theme: "professional", TOC: true, TOCDepth: c.depth})
		doc := compactXML(parts["word/document.xml"])
		styles := compactXML(parts["word/styles.xml"])

		if !strings.Contains(doc, `TOC \o &#34;`+c.levels+`&#34;`) {
			t.Errorf("depth %d: want TOC field levels %s", c.depth, c.levels)
		}
		begin := strings.Index(doc, `w:fldCharType="begin"`)
		end := strings.Index(doc, `w:fldCharType="end"`)
		if begin < 0 || end < begin {
			t.Fatalf("depth %d: no TOC field", c.depth)
		}
		toc := doc[strings.LastIndex(doc[:begin], "<w:p>") : end+strings.Index(doc[end:], "</w:p>")]

		type entry struct{ style, text string }
		want := []entry{{"TOC1", "Primera sección"}}
		if c.depth != 2 {
			want = append(want, entry{"TOC2", "Segundo nivel"}, entry{"TOC3", "Tercer nivel"})
		} else {
			want = append(want, entry{"TOC2", "Segundo nivel"})
		}
		if c.h4 {
			want = append(want, entry{"TOC4", "Cuarto nivel"})
		}
		want = append(want, entry{"TOC1", "Segunda sección"})
		var got []entry
		for _, m := range regexp.MustCompile(`<w:pStyle w:val="(TOC\d)"/>.*?<w:t>([^<]*)</w:t>`).FindAllStringSubmatch(toc, -1) {
			got = append(got, entry{m[1], m[2]})
		}
		if len(got) != len(want) {
			t.Fatalf("depth %d: TOC entries %v, want %v", c.depth, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("depth %d: entry %d = %v, want %v", c.depth, i, got[i], want[i])
			}
		}
		// Primer nivel en negrita, los demás no.
		if !regexp.MustCompile(`<w:pStyle w:val="TOC1"/>.*?<w:b/>.*?>Primera sección<`).MatchString(toc) {
			t.Errorf("depth %d: first-level TOC entry not bold", c.depth)
		}
		if strings.Contains(paragraphWith(t, toc, "Segundo nivel"), "<w:b/>") {
			t.Errorf("depth %d: second-level TOC entry is bold", c.depth)
		}
		if strings.Count(toc, `w:fldCharType="begin"`) != 1 || strings.Count(toc, `w:fldCharType="separate"`) != 1 {
			t.Errorf("depth %d: TOC field must open once", c.depth)
		}
		if !strings.Contains(toc, `w:dirty="true"`) {
			t.Errorf("depth %d: TOC field must stay dirty by default", c.depth)
		}

		// Sangría por nivel: 1.3em del cuerpo (10.5pt) por nivel.
		if !strings.Contains(styleXML(t, styles, "TOC2"), `<w:ind w:left="273">`) ||
			!strings.Contains(styleXML(t, styles, "TOC3"), `<w:ind w:left="546">`) {
			t.Errorf("depth %d: want TOC2/TOC3 indentation 273/546 twips", c.depth)
		}
		if strings.Contains(styleXML(t, styles, "TOC1"), "<w:ind") {
			t.Errorf("depth %d: TOC1 must not be indented", c.depth)
		}

		// Salto de página entre el índice y la primera sección.
		heading := strings.Index(doc, `<w:pStyle w:val="Heading1">`)
		if heading < end {
			t.Fatalf("depth %d: no Heading1 after the TOC", c.depth)
		}
		afterTOC := doc[end:heading]
		if !strings.Contains(afterTOC, `<w:br w:type="page">`) {
			t.Errorf("depth %d: want a page break after the TOC", c.depth)
		}
	}
}

// tipografiaExterna es un tema externo propio de estas pruebas: títulos en
// una serif distinta de la sans del cuerpo, h2 y título sin negrita,
// interlineado 1.6 sobre 11pt y márgenes de 18mm con 5mm de relleno.
func tipografiaExterna() map[string]string {
	return map[string]string{
		"--doclang-font-main":         "'Prueba Sans', Arial, sans-serif",
		"--doclang-font-heading":      "'Prueba Serif', Georgia, serif",
		"--doclang-code-font":         "'Prueba Mono', monospace",
		"--doclang-print-font-size":   "11pt",
		"--doclang-line-height":       "1.6",
		"--doclang-title-size":        "2.2em",
		"--doclang-title-weight":      "400",
		"--doclang-h1-size":           "2em",
		"--doclang-h2-size":           "1.5em",
		"--doclang-h2-weight":         "400",
		"--doclang-h3-size":           "1.25em",
		"--doclang-h4-size":           "1.1em",
		"--doclang-h4-weight":         "bold",
		"--doclang-print-page-margin": "18mm",
		"--doclang-print-padding":     "5mm",
		"--doclang-h1-color":          "#14213d",
		"--doclang-text-color":        "#222222",
	}
}

func TestDOCXTypography_ExternalThemeSerifHeadings(t *testing.T) {
	src := strings.Replace(tipografiaSource, "author: \"Ana\"\n", "author: \"Ana\"\nlang: en-GB\n", 1)
	parts, _ := docxPackage(t, parseTipografia(t, src), externalOpts(tipografiaExterna()))
	styles := compactXML(parts["word/styles.xml"])
	doc := compactXML(parts["word/document.xml"])

	// 11pt × 1.6 = 17.6pt = 352 twips; tamaño 22; idioma declarado.
	defaults := styles[strings.Index(styles, "<w:docDefaults>"):strings.Index(styles, "</w:docDefaults>")]
	for _, want := range []string{
		`<w:rFonts w:ascii="Prueba Sans" w:hAnsi="Prueba Sans">`,
		`<w:sz w:val="22">`,
		`<w:lang w:val="en-GB" w:eastAsia="en-GB" w:bidi="en-GB">`,
		`w:line="352" w:lineRule="atLeast"`,
	} {
		if !strings.Contains(defaults, want) {
			t.Errorf("docDefaults missing %s:\n%s", want, defaults)
		}
	}

	// Títulos en la serif: 2.2em = 24.2pt (48), 2em = 22pt (44), 1.5em =
	// 16.5pt (33), 1.25em = 13.75pt (28), 1.1em = 12.1pt (24). Peso 400 en
	// título y h2; h1 hereda 700 del CSS, h3 600 y h4 bold.
	for _, w := range []wantStyle{
		{id: "Title", font: "Prueba Serif", size: 48, bold: false, color: "14213D"},
		// Heading1 lo comparte el título elevado: negrita solo si ambos.
		{id: "Heading1", font: "Prueba Serif", size: 44, bold: false, color: "14213D"},
		{id: "Heading2", font: "Prueba Serif", size: 33, bold: false},
		{id: "Heading3", font: "Prueba Serif", size: 28, bold: true},
		{id: "Heading4", font: "Prueba Serif", size: 24, bold: true},
		{id: "Normal", font: "Prueba Sans"},
	} {
		checkStyle(t, styles, w)
	}
	for _, c := range []struct {
		text string
		bold bool
	}{
		{"Informe de tipografía", false},
		{"Primera sección", true},
		{"Segundo nivel", false},
		{"Tercer nivel", true},
	} {
		if got := runAttr(t, doc, c.text, `<w:rFonts w:ascii="([^"]+)"`); got != "Prueba Serif" {
			t.Errorf("%q: run font %q, want Prueba Serif", c.text, got)
		}
		if got := docxRunBold(t, doc, c.text); got != c.bold {
			t.Errorf("%q: bold %v, want %v", c.text, got, c.bold)
		}
	}
	if got := runAttr(t, doc, "Fin.", `<w:rFonts w:ascii="([^"]+)"`); got != "Prueba Sans" {
		t.Errorf("body run font %q, want Prueba Sans", got)
	}

	// 18mm = 1020.47 twips arriba y abajo; a los lados 18mm + 5mm = 23mm =
	// 1304 twips.
	if !strings.Contains(doc, `<w:pgMar w:top="1020" w:right="1304" w:bottom="1020" w:left="1304"`) {
		t.Errorf("want theme page margins, got %v", regexp.MustCompile(`<w:pgMar[^>]*>`).FindString(doc))
	}

	// Sin archivos, cada fuente se describe con su pila.
	fonts := compactXML(parts["word/fontTable.xml"])
	for _, want := range []string{
		`<w:font w:name="Prueba Sans"><w:altName w:val="Arial"/><w:charset w:val="00"/><w:family w:val="swiss"/><w:pitch w:val="variable"/></w:font>`,
		`<w:font w:name="Prueba Serif"><w:altName w:val="Georgia"/><w:charset w:val="00"/><w:family w:val="roman"/><w:pitch w:val="variable"/></w:font>`,
		`<w:font w:name="Prueba Mono"><w:charset w:val="00"/><w:family w:val="modern"/><w:pitch w:val="fixed"/></w:font>`,
	} {
		if !strings.Contains(fonts, want) {
			t.Errorf("fontTable.xml missing %s:\n%s", want, fonts)
		}
	}
}

// fakeFontLocator da los archivos de fuente de las pruebas (las fuentes Go,
// BSD) por familia.
type fakeFontLocator map[string][]docxFontFile

func (f fakeFontLocator) Locate(_ context.Context, family string) ([]docxFontFile, error) {
	return f[family], nil
}

func writeFont(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDOCXEmbedFonts(t *testing.T) {
	dir := t.TempDir()
	regular := writeFont(t, dir, "regular.ttf", goregular.TTF)
	bold := writeFont(t, dir, "bold.ttf", gobold.TTF)
	italic := writeFont(t, dir, "italic.ttf", goitalic.TTF)
	mono := writeFont(t, dir, "mono.ttf", gomono.TTF)
	locator := fakeFontLocator{
		"Prueba Sans": {
			{path: regular, weight: 80},
			{path: bold, weight: 200},
			{path: italic, weight: 80, slant: 100},
		},
		// La serif solo tiene la regular y una seminegrita: la negrita de
		// los títulos falta (Word la simula) y se avisa.
		"Prueba Serif": {
			{path: regular, weight: 80},
			{path: bold, weight: 180},
		},
		// La mono es variable: no se incrusta.
		"Prueba Mono": {
			{path: mono, weight: 80, variable: true},
		},
	}
	opts := externalOpts(tipografiaExterna())
	opts.EmbedFonts = true
	opts.fontLocator = locator
	parts, logger := docxPackage(t, parseTipografia(t, tipografiaSource), opts)

	fonts := compactXML(parts["word/fontTable.xml"])
	font := func(name string) string {
		i := strings.Index(fonts, `<w:font w:name="`+name+`">`)
		if i < 0 {
			t.Fatalf("fontTable.xml has no %s:\n%s", name, fonts)
		}
		return fonts[i : i+strings.Index(fonts[i:], "</w:font>")]
	}

	// El cuerpo usa regular, negrita (**negrita**) e cursiva (*cursiva*),
	// no negrita cursiva.
	sans := font("Prueba Sans")
	for _, el := range []string{"embedRegular", "embedBold", "embedItalic"} {
		if !strings.Contains(sans, "<w:"+el+" ") {
			t.Errorf("Prueba Sans: missing w:%s:\n%s", el, sans)
		}
	}
	if strings.Contains(sans, "embedBoldItalic") {
		t.Errorf("Prueba Sans: bold italic is not used and must not be embedded")
	}
	// Con archivo, la descripción sale de él: panose y w:sig.
	if !strings.Contains(sans, "<w:panose1 ") || !strings.Contains(sans, "<w:sig ") {
		t.Errorf("Prueba Sans: want panose and sig from the font file:\n%s", sans)
	}
	serif := font("Prueba Serif")
	if !strings.Contains(serif, "<w:embedRegular ") || strings.Contains(serif, "<w:embedBold ") {
		t.Errorf("Prueba Serif: want only the regular face embedded:\n%s", serif)
	}
	if strings.Contains(font("Prueba Mono"), "<w:embed") {
		t.Errorf("Prueba Mono: a variable font must not be embedded")
	}
	warns := strings.Join(logger.warns, "\n")
	if !strings.Contains(warns, `"Prueba Serif" has no installed bold face`) {
		t.Errorf("want a warning for the missing serif bold, got:\n%s", warns)
	}
	if !strings.Contains(warns, `"Prueba Mono" is installed only as a variable font`) {
		t.Errorf("want a warning for the variable mono, got:\n%s", warns)
	}

	// Cada w:embed* apunta por su relación a una parte que, sin la
	// ofuscación, es el archivo de fuente.
	rels := string(parts["word/_rels/fontTable.xml.rels"])
	original := map[string][]byte{}
	embeds := regexp.MustCompile(`<w:font w:name="([^"]+)">|<w:(embed\w+) r:id="(rId\d+)" w:fontKey="(\{[0-9A-F-]+\})"/>`).FindAllStringSubmatch(fonts, -1)
	var current string
	n := 0
	for _, m := range embeds {
		if m[1] != "" {
			current = m[1]
			continue
		}
		element, id, key := m[2], m[3], m[4]
		switch {
		case current == "Prueba Sans" && element == "embedRegular", current == "Prueba Serif" && element == "embedRegular":
			original[id] = goregular.TTF
		case current == "Prueba Sans" && element == "embedBold":
			original[id] = gobold.TTF
		case current == "Prueba Sans" && element == "embedItalic":
			original[id] = goitalic.TTF
		default:
			t.Fatalf("unexpected %s for %s", element, current)
		}
		rm := regexp.MustCompile(`<Relationship Id="` + id + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/font" Target="(fonts/font\d+\.odttf)"/>`).FindStringSubmatch(rels)
		if rm == nil {
			t.Fatalf("no font relationship %s:\n%s", id, rels)
		}
		data, ok := parts["word/"+rm[1]]
		if !ok {
			t.Fatalf("missing part word/%s", rm[1])
		}
		if bytes.Equal(data[:32], original[id][:32]) {
			t.Errorf("%s: the first 32 bytes are not obfuscated", rm[1])
		}
		plain, err := obfuscateFont(data, key)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(plain, original[id]) {
			t.Errorf("%s does not de-obfuscate to the original font", rm[1])
		}
		n++
	}
	if n != 4 {
		t.Errorf("want 4 embedded faces, got %d", n)
	}

	// Tipo de contenido, ajuste de Word y la relación de la tabla de fuentes
	// con el documento.
	if !strings.Contains(string(parts["[Content_Types].xml"]), `<Default Extension="odttf" ContentType="application/vnd.openxmlformats-officedocument.obfuscatedFont"/>`) {
		t.Errorf("[Content_Types].xml has no odttf default:\n%s", parts["[Content_Types].xml"])
	}
	settings := compactXML(parts["word/settings.xml"])
	if !regexp.MustCompile(`<w:zoom[^>]*>(</w:zoom>)?<w:embedTrueTypeFonts/>`).MatchString(settings) {
		t.Errorf("settings.xml: want w:embedTrueTypeFonts right after w:zoom:\n%s", settings)
	}
	if !strings.Contains(string(parts["word/_rels/document.xml.rels"]), `Target="fontTable.xml"`) {
		t.Errorf("document.xml.rels does not reference fontTable.xml")
	}
}

// TestDOCXEmbedFonts_Deterministic: el mismo build da las mismas fuentes
// (la clave sale del archivo).
func TestDOCXEmbedFonts_Deterministic(t *testing.T) {
	dir := t.TempDir()
	locator := fakeFontLocator{"Prueba Sans": {{path: writeFont(t, dir, "r.ttf", goregular.TTF), weight: 80}}}
	opts := externalOpts(tipografiaExterna())
	opts.EmbedFonts = true
	opts.fontLocator = locator
	a, _ := docxPackage(t, parseTipografia(t, "# Uno\n\nTexto.\n"), opts)
	b, _ := docxPackage(t, parseTipografia(t, "# Uno\n\nTexto.\n"), opts)
	if !bytes.Equal(a["word/fontTable.xml"], b["word/fontTable.xml"]) || !bytes.Equal(a["word/fonts/font1.odttf"], b["word/fonts/font1.odttf"]) {
		t.Errorf("embedded fonts differ between identical builds")
	}
}

func TestObfuscateFont(t *testing.T) {
	key := "{00112233-4455-6677-8899-AABBCCDDEEFF}"
	data := make([]byte, 40)
	got, err := obfuscateFont(data, key)
	if err != nil {
		t.Fatal(err)
	}
	// ECMA-376 §17.8.1: los bytes del GUID del último al primero, dos veces.
	want := []byte{0xFF, 0xEE, 0xDD, 0xCC, 0xBB, 0xAA, 0x99, 0x88, 0x77, 0x66, 0x55, 0x44, 0x33, 0x22, 0x11, 0x00}
	if !bytes.Equal(got[:16], want) || !bytes.Equal(got[16:32], want) || !bytes.Equal(got[32:], make([]byte, 8)) {
		t.Errorf("obfuscated = % X", got)
	}
	if _, err := obfuscateFont(data, "{nope}"); err == nil {
		t.Errorf("want an error for an invalid key")
	}
}

// sfntWithTag cambia la etiqueta de la tabla from por to en una copia de
// una fuente.
func sfntWithTag(t *testing.T, font []byte, from, to string) []byte {
	t.Helper()
	out := bytes.Clone(font)
	n := int(binary.BigEndian.Uint16(out[4:6]))
	for i := 0; i < n; i++ {
		if string(out[12+16*i:16+16*i]) == from {
			copy(out[12+16*i:], to)
			return out
		}
	}
	t.Fatalf("no table %q", from)
	return nil
}

func TestReadSFNT(t *testing.T) {
	if _, err := readSFNT(goregular.TTF); err != nil {
		t.Fatalf("Go Regular: %v", err)
	}
	otto := bytes.Clone(goregular.TTF)
	copy(otto, "OTTO")
	restricted := bytes.Clone(goregular.TTF)
	n := int(binary.BigEndian.Uint16(restricted[4:6]))
	for i := 0; i < n; i++ {
		rec := restricted[12+16*i:]
		if string(rec[:4]) == "OS/2" {
			off := binary.BigEndian.Uint32(rec[8:12])
			binary.BigEndian.PutUint16(restricted[off+8:], 0x0002)
		}
	}
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"cff":        {otto, "CFF"},
		"variable":   {sfntWithTag(t, goregular.TTF, "name", "fvar"), "variable font"},
		"restricted": {restricted, "does not allow embedding"},
		"short":      {[]byte("abc"), "not a font"},
	} {
		if _, err := readSFNT(c.data); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestPickFace(t *testing.T) {
	files := []docxFontFile{
		{path: "light.ttf", weight: 50},
		{path: "regular.ttf", weight: 80},
		{path: "medium.ttf", weight: 100},
		{path: "semibold.ttf", weight: 180},
		{path: "bold.ttf", weight: 200},
		{path: "italic.ttf", weight: 80, slant: 100},
		{path: "var.ttf", weight: 200, slant: 100, variable: true},
	}
	for face, want := range map[docxFace]string{faceRegular: "regular.ttf", faceBold: "bold.ttf", faceItalic: "italic.ttf", faceBoldItalic: ""} {
		got, ok := pickFace(files, face)
		if want == "" {
			if ok {
				t.Errorf("%s: got %s, want none", docxFaceNames[face], got.path)
			}
			continue
		}
		if !ok || got.path != want {
			t.Errorf("%s: got %s, want %s", docxFaceNames[face], got.path, want)
		}
	}
}

// TestFontconfigLocator corre fc-list de verdad: encuentra las caras de una
// familia instalada cualquiera.
func TestFontconfigLocator(t *testing.T) {
	if _, err := exec.LookPath("fc-list"); err != nil {
		t.Skip("fc-list not installed")
	}
	out, err := exec.Command("fc-list", "--format", "%{family[0]}\n", ":fontformat=TrueType").Output()
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		t.Skip("no TrueType fonts installed")
	}
	family := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if !themeFontNameRe.MatchString(family) {
		t.Skipf("first installed family %q is not a plain font name", family)
	}
	files, err := fontconfigLocator{}.Locate(context.Background(), family)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("fc-list lists %q but the locator found no file", family)
	}
	for _, f := range files {
		if _, err := os.Stat(f.path); err != nil {
			t.Errorf("%s: %v", f.path, err)
		}
	}
	if got, _ := (fontconfigLocator{}).Locate(context.Background(), "Familia Que No Existe 123"); len(got) != 0 {
		t.Errorf("unknown family: got %v", got)
	}
}

// TestDOCXTypographyDefaultsMatchCore: los respaldos de docx_typography.go
// son los del CSS de core.
func TestDOCXTypographyDefaultsMatchCore(t *testing.T) {
	doc, _ := parser.New(util.NewNoop()).ParseDocument("---\ntitle: T\n---\n\n# T\n\nText.\n", "t.doclang")
	html := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{
		Title: "T", InteractiveViewer: true, TOC: true,
		MermaidMode: "offline-inline", ChartMode: "offline-inline", PlantUMLMode: "offline-inline",
		MapMode: "offline-inline", MathMode: "offline-inline",
	}, renderer.NewDefaultRenderContext())
	compact := strings.Join(strings.Fields(html), " ")
	for _, want := range []string{
		"var(--doclang-print-font-size, " + cssDefaultPrintFontSize + ")",
		"var(--doclang-line-height, " + cssDefaultLineHeight + ")",
		"var(--doclang-title-size, " + cssDefaultTitleSize + ")",
		"var(--doclang-title-weight, " + cssDefaultTitleWeight + ")",
		"var(--doclang-h1-size, " + cssDefaultH1Size + ")",
		"var(--doclang-h2-size, " + cssDefaultH2Size + ")",
		"var(--doclang-h3-size, " + cssDefaultH3Size + ")",
		"var(--doclang-h4-size, " + cssDefaultH4Size + ")",
		"var(--doclang-h1-weight, " + cssDefaultH1Weight + ")",
		"var(--doclang-h2-weight, " + cssDefaultH2Weight + ")",
		"var(--doclang-h3-weight, " + cssDefaultH3Weight + ")",
		"var(--doclang-h4-weight, " + cssDefaultH4Weight + ")",
		"var(--doclang-print-padding, " + cssDefaultPrintPadding + ")",
		"var(--doclang-font-main, " + cssDefaultBodyFontStack + ")",
		"var(--doclang-code-font, " + cssDefaultCodeFontStack + ")",
	} {
		if !strings.Contains(compact, want) {
			t.Errorf("core CSS has no %q", want)
		}
	}
}

// TestDOCXTOC_PageBreaksKeepOneBreak: con PageBreaks (salto entre
// secciones) sigue habiendo un solo salto entre el índice y la primera
// sección, sin hoja en blanco.
func TestDOCXTOC_PageBreaksKeepOneBreak(t *testing.T) {
	parts, _ := docxPackage(t, parseTipografia(t, tipografiaSource), GeneratorOptions{Theme: "professional", TOC: true, PageBreaks: true})
	doc := compactXML(parts["word/document.xml"])
	end := strings.Index(doc, `w:fldCharType="end"`)
	heading := strings.Index(doc, `<w:pStyle w:val="Heading1">`)
	if end < 0 || heading < end {
		t.Fatalf("no TOC before the first Heading1")
	}
	if n := strings.Count(doc[end:heading], `<w:br w:type="page">`); n != 1 {
		t.Errorf("want one page break between the TOC and the first section, got %d", n)
	}
	// Y el salto entre secciones sigue ahí.
	second := strings.LastIndex(doc, ">Segunda sección<")
	if !strings.Contains(doc[heading:second], `<w:br w:type="page">`) {
		t.Errorf("PageBreaks: no page break between the sections")
	}
}

// TestDOCXTypography_ElevenPointRunsKeepTheirSize: docxgo no escribe el
// w:sz de un run ni de un estilo de 11pt (su tamaño por defecto). Con el
// cuerpo del tema en docDefaults a otro tamaño, ese run tomaría el del
// cuerpo; el paquete se lo devuelve.
func TestDOCXTypography_ElevenPointRunsKeepTheirSize(t *testing.T) {
	vars := tipografiaExterna()
	vars["--doclang-print-font-size"] = "12pt"
	vars["--doclang-h4-size"] = "11pt"
	parts, _ := docxPackage(t, parseTipografia(t, tipografiaSource), externalOpts(vars))
	doc := compactXML(parts["word/document.xml"])
	styles := compactXML(parts["word/styles.xml"])

	if !strings.Contains(styles[strings.Index(styles, "<w:docDefaults>"):strings.Index(styles, "</w:docDefaults>")], `<w:sz w:val="24">`) {
		t.Fatalf("docDefaults is not the 12pt body")
	}
	if got := runAttr(t, doc, "Cuarto nivel", `<w:sz w:val="(\d+)"`); got != "22" {
		t.Errorf("11pt heading run: w:sz %q, want 22", got)
	}
	if got := runAttr(t, doc, "Fin.", `<w:sz w:val="(\d+)"`); got != "24" {
		t.Errorf("body run: w:sz %q, want 24", got)
	}
	if !strings.Contains(styleXML(t, styles, "Heading4"), `<w:sz w:val="22"/>`) {
		t.Errorf("Heading4 style lost its 11pt size:\n%s", styleXML(t, styles, "Heading4"))
	}
	// Ningún run con texto queda sin tamaño.
	for _, r := range docxRunRe.FindAllString(doc, -1) {
		if strings.Contains(r, "<w:t") && !strings.Contains(r, "<w:sz ") {
			t.Errorf("run without w:sz: %s", r)
		}
	}
}
