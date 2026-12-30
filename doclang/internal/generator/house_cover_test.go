// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/a11y"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/renderer/chromium"
	"go.ziradocs.com/core/v2/util"
)

const houseCover = `{"cover": {
  "eyebrow": "{{tipo}}",
  "subtitle": "{{subtitulo}}",
  "fields": [
    {"label": "Cliente", "value": "{{cliente}}"},
    {"label": "Versión", "value": "Versión {{version}}"},
    {"label": "Emite", "value": "Faro Norte"},
    {"label": "Fecha", "value": "{{date}}"}
  ],
  "summary": "{{resumen}}",
  "border": {"enabled": true, "color": "#112233", "width": "2px"}
}}`

// coverDoc arma un documento con front matter y cuerpo.
func coverDoc(t *testing.T, front, body string) *ast.AST {
	t.Helper()
	return parseInline(t, "---\nmode: flex\n"+front+"\n---\n\n"+body)
}

func TestParseHouseStyle_Cover(t *testing.T) {
	c := parseHouse(t, houseCover).Cover
	if c == nil || c.Eyebrow != "{{tipo}}" || len(c.Fields) != 4 || c.Fields[0] != (HouseCoverField{"Cliente", "{{cliente}}"}) || !c.Border.Enabled {
		t.Fatalf("read %+v", c)
	}
	row := `{"label":"a","value":"b"}`
	for _, src := range []string{
		`{"cover":{}}`, `{"cover":{"fields":[]}}`, `{"cover":{"eyebrow":"","border":{"enabled":false}}}`,
		`{"cover":{"page":"own"}}`, `{"cover":{"page":" Auto "}}`,
		`{"cover":{"summary":"llaves { sueltas } y }{ {{{cliente}}}"}}`,
		`{"cover":{"fields":[` + strings.Repeat(row+",", 19) + row + `]}}`,
	} {
		parseHouse(t, src)
	}
	if got := parseHouse(t, `{"cover":{"fields":[{"label":"a\nb","value":"c\u0007"}]}}`).Cover.Fields[0]; got != (HouseCoverField{"a b", "c"}) {
		t.Errorf("control characters: %q", got)
	}
	for src, want := range map[string]string{
		`{"cover":[]}`:                                     "cover: expected an object, got an array",
		`{"cover":null}`:                                   "cover: expected an object, got null",
		`{"cover":{"page":"propia"}}`:                      `cover.page: "propia" is not valid (expected own, auto)`,
		`{"cover":{"page":true}}`:                          "cover.page: expected a string, got true or false",
		`{"cover":{"title":"x"}}`:                          `unknown key "cover.title"`,
		`{"cover":{"eyebrow":1}}`:                          "cover.eyebrow: expected a string, got a number",
		`{"cover":{"eyebrow":"a","eyebrow":"b"}}`:          `key "cover.eyebrow" is repeated`,
		`{"cover":{"fields":{}}}`:                          "cover.fields: expected an array, got an object",
		`{"cover":{"fields":["x"]}}`:                       "cover.fields[0]: expected an object, got a string",
		`{"cover":{"fields":[` + row + `,{"valor":"x"}]}}`: `unknown key "cover.fields[1].valor"`,
		`{"cover":{"fields":[` + row + `,{"label":"a","label":"b","value":"c"}]}}`: `key "cover.fields[1].label" is repeated`,
		`{"cover":{"fields":[{"label":"a","value":true}]}}`:                        "cover.fields[0].value: expected a string",
		`{"cover":{"fields":[{"value":"b"}]}}`:                                     "cover.fields[0].label: a field needs a label",
		`{"cover":{"fields":[{"label":" \u200b","value":"b"}]}}`:                   "cover.fields[0].label",
		`{"cover":{"fields":[` + row + `,{"label":"a"}]}}`:                         "cover.fields[1].value: a field needs a value",
		`{"cover":{"fields":[` + strings.Repeat(row+",", 20) + row + `]}}`:         "cover.fields: 21 fields, the limit is 20",
		`{"cover":{"eyebrow":"{{ tipo }}"}}`:                                       `cover.eyebrow: "{{ tipo }}" is not a variable`,
		`{"cover":{"summary":"De {{cliente} para {{tipo}}"}}`:                      `cover.summary: "{{cliente}" is not a variable`,
		`{"cover":{"subtitle":"{{cliente}} {{"}}`:                                  `cover.subtitle: "{{" is not a variable`,
		`{"cover":{"fields":[{"label":"{cliente}}","value":"b"}]}}`:                `cover.fields[0].label: "cliente}}" is not a variable`,
		`{"cover":{"fields":[{"label":"a","value":"{{razón}}"}]}}`:                 "cover.fields[0].value",
		`{"cover":{"border":{"position":"top"}}}`:                                  `unknown key "cover.border.position"`,
		`{"cover":{"border":{"width":"mucho"}}}`:                                   "cover.border.width",
		`{"cover":{"border":{"color":"azulito"}}}`:                                 "cover.border.color",
		`{"cover":{"border":{"style":"ondas"}}}`:                                   "cover.border.style",
	} {
		if _, err := ParseHouseStyle([]byte(src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", src, err, want)
		}
	}
}

// coverSummary es lo que lleva una portada.
func coverSummary(c *drawnCover) string {
	if c == nil {
		return "none"
	}
	out := []string{c.eyebrow, c.subtitle}
	for _, r := range c.rows {
		out = append(out, r.Label+"="+r.Value)
	}
	return strings.Join(append(out, c.summary, strings.Join(c.meta, "/")), "|")
}

func TestPlanCover_Texts(t *testing.T) {
	const fixed = "Emite=Faro Norte"
	for name, tt := range map[string]struct{ front, want string }{
		"nothing":            {"title: Informe", "none"},
		"built-ins":          {"title: Informe\nauthor: Ana\ndate: hoy\ntheme: professional", "none"},
		"built-ins declared": {"variables: {title: a, author: b, date: c, theme: d}", "none"},
		"not used":           {"variables: {otra: a}", "none"},
		"blank":              {"variables: {cliente: \"  \", tipo: \"\\u200b\", version: }", "none"},
		"list and map":       {"variables: {cliente: [a, b], tipo: {a: b}}", "none"},
		"one":                {"author: Ana\ndate: hoy\nvariables: {cliente: Uno}", "||Cliente=Uno|" + fixed + "|Fecha=hoy||Ana"},
		"no date":            {"author: Ana\nvariables: {tipo: Acta, cliente: [a]}", "Acta||" + fixed + "||Ana"},
		"types": {"variables: {cliente: 1000000, version: 1.5, tipo: true, subtitulo: 2027-01-12}",
			"true|2027-01-12|Cliente=1000000|Versión=Versión 1.5|" + fixed + "||"},
		"plain": {"variables: {cliente: \"**A** & <b>\\\"B\\\"</b> {{tipo}} {{\", resumen: \"uno\\n\\n  dos\\tt\"}",
			"||Cliente=**A** & <b>\"B\"</b> {{tipo}} {{|" + fixed + "|uno dos t|"},
	} {
		if got := coverSummary(planCover(parseHouse(t, houseCover), coverDoc(t, tt.front, "Texto.\n"), false)); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tt.want)
		}
	}

	// Un documento sin front matter no lleva portada, tampoco con --title.
	doc := parseInline(t, "# Uno\n\nTexto.\n")
	if planCover(parseHouse(t, houseCover), doc, false) != nil {
		t.Error("a document without front matter has a cover")
	}
	given := coverDoc(t, "author: Ana\nvariables: {cliente: Uno}", "Texto.\n")
	for name, src := range map[string]string{
		"no cover":         `{}`,
		"empty":            `{"cover":{}}`,
		"border only":      `{"cover":{"border":{"enabled":true}}}`,
		"fixed only":       `{"cover":{"eyebrow":"Propuesta"}}`,
		"nothing to draw":  `{"cover":{"eyebrow":"{{cliente}} {{falta}}"}}`,
		"only the builtin": `{"cover":{"eyebrow":"{{author}}"}}`,
	} {
		if got := planCover(parseHouse(t, src), given, false); got != nil {
			t.Errorf("%s: got %s", name, coverSummary(got))
		}
	}
	// Sin title: ni encabezado, {{title}} cuenta como sin valor.
	if got := coverSummary(planCover(parseHouse(t, `{"cover":{"eyebrow":"{{title}}","subtitle":"{{cliente}}","fields":[{"label":"Título","value":"{{title}}"}]}}`), given, false)); got != "|Uno||Ana" {
		t.Errorf("without title: got %s", got)
	}
	// {{title}} es el título de la salida, y una etiqueta también lleva variables.
	got := planCover(parseHouse(t, `{"cover":{"eyebrow":"{{title}}: {{cliente}}","fields":[{"label":"{{falta}}","value":"x"},{"label":"De {{author}}","value":"y"}]}}`), coverDoc(t, "title: Título **de** la salida\nauthor: Ana\nvariables: {cliente: Uno}", "Texto.\n"), false)
	if want := "Título de la salida: Uno||De Ana=y||"; coverSummary(got) != want {
		t.Errorf("got %s, want %s", coverSummary(got), want)
	}
}

// brandColors es un tema con esos colores de marca y otro de vínculo. Uno vacío
// no está.
func brandColors(toc, rule, heading string) map[string]string {
	vars := map[string]string{"--doclang-accent-color": "#1b5e86", "--doclang-link-color": "#0b5cad"}
	for name, c := range map[string]string{"toc-accent": toc, "h1-border-color": rule, "h1-color": heading} {
		if c != "" {
			vars["--doclang-"+name] = c
		}
	}
	return vars
}

func TestCoverColors(t *testing.T) {
	for name, tt := range map[string]struct {
		vars        map[string]string
		paper, text string
		want        [2]string
	}{
		"no theme": {nil, "FFFFFF", "000000", [2]string{"000000", "F0F0F0"}},
		"stripe":   {map[string]string{"--doclang-accent-color": "#1b5e86", "--doclang-table-stripe-bg": "#f2f5f7"}, "FFFFFF", "22303A", [2]string{"1B5E86", "F2F5F7"}},
		// El acento de la marca antes que el de los vínculos; si no se lee, el
		// de los títulos, y sin él, el de los vínculos.
		"brand":      {brandColors("#b34a12", "#a04010", "#143a52"), "FFFFFF", "000000", [2]string{"B34A12", "F0F0F0"}},
		"rule":       {brandColors("#ffd400", "#a04010", "#143a52"), "FFFFFF", "000000", [2]string{"A04010", "F0F0F0"}},
		"headings":   {brandColors("#ffd400", "#ffd400", "#143a52"), "FFFFFF", "000000", [2]string{"143A52", "F0F0F0"}},
		"no h1":      {brandColors("#ffd400", "#ffd400", ""), "FFFFFF", "000000", [2]string{"1B5E86", "F0F0F0"}},
		"only links": {map[string]string{"--doclang-link-color": "#0b5cad"}, "FFFFFF", "000000", [2]string{"0B5CAD", "F0F0F0"}},
		// 3.9:1 alcanza para un título grande, no para este texto.
		"large text only": {brandColors("#d2601a", "#a04010", "#143a52"), "FFFFFF", "000000", [2]string{"A04010", "F0F0F0"}},
		// Ni un acento que no se lee ni el azul oscuro del encabezado de tabla.
		"skips": {map[string]string{"--doclang-accent-color": "#ffee00", "--doclang-toc-accent": "#b34a12", "--doclang-table-stripe-bg": "#ffffff", "--doclang-table-header-bg": "#143a52"},
			"FFFFFF", "000000", [2]string{"B34A12", "F0F0F0"}},
		"dark paper": {map[string]string{"--doclang-accent-color": "#1b5e86", "--doclang-table-stripe-bg": "#ffffff"}, "101010", "FFFFFF", [2]string{"FFFFFF", "1E1E1E"}},
	} {
		if a, b := coverColors(tt.vars, tt.paper, tt.text); [2]string{a, b} != tt.want {
			t.Errorf("%s: got %s %s, want %v", name, a, b, tt.want)
		}
	}
}

// coverCases son los cuerpos y opciones que ponen a prueba los saltos y el
// título. pages son las hojas del PDF y docx las del DOCX (el índice de Word
// siempre va en la suya); cover y body, lo que lleva la portada y la hoja que
// sigue.
var coverCases = []struct {
	name, front, body string
	opts              GeneratorOptions
	pages, docx       int
	cover, body2      string
}{
	{"plain", "title: Informe", "# Uno\n\nTexto.\n", GeneratorOptions{}, 2, 2, "Informe", "Uno"},
	{"hoisted", "title: Informe", "# Informe\n\nTexto.\n\n# Dos\n\nMás.\n", GeneratorOptions{}, 2, 2, "Informe", "Texto."},
	{"hoisted and empty", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{}, 2, 2, "Informe", "Dos"},
	{"hoisted, empty and page breaks", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n\n# Tres\n\nFin.\n", GeneratorOptions{PageBreaks: true}, 3, 3, "Informe", "Dos"},
	{"two empty sections and page breaks", "title: Informe", "# Informe\n\n# <!-- nada -->\n\n# Dos\n\nMás.\n", GeneratorOptions{PageBreaks: true}, 2, 2, "Informe", "Dos"},
	{"only a comment", "title: Informe", "# Informe\n\n<!-- nada -->\n\n# Dos\n\nMás.\n", GeneratorOptions{PageBreaks: true}, 2, 2, "Informe", "Dos"},
	{"content before", "title: Informe", "Antes.\n\n# Informe\n\nTexto.\n", GeneratorOptions{}, 2, 2, "Informe", "Antes."},
	{"no title", "lang: es", "# Informe\n\nTexto.\n", GeneratorOptions{}, 2, 2, "Informe", "Texto."},
	{"no title, content before", "lang: es", "Antes.\n\n# Informe\n\nTexto.\n", GeneratorOptions{}, 2, 2, "Informe", "Antes."},
	{"no body", "title: Informe", "", GeneratorOptions{}, 1, 1, "Informe", ""},
	{"no body, index", "title: Informe", "", GeneratorOptions{TOC: true}, 1, 1, "Informe", ""},
	{"only the title", "title: Informe", "# Informe\n", GeneratorOptions{PageBreaks: true}, 1, 1, "Informe", ""},
	{"index", "title: Informe", "# Uno\n\nTexto.\n", GeneratorOptions{TOC: true}, 2, 3, "Informe", "Contenido"},
	{"index and page breaks", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{TOC: true, PageBreaks: true}, 3, 3, "Informe", "Contenido"},
	{"index with its own page", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{TOC: true, PageBreaks: true, ThemeVariables: map[string]string{"--doclang-toc-break-after": "page"}}, 3, 3, "Informe", "Contenido"},
	{"index without a page", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{TOC: true, PageBreaks: true, ThemeVariables: map[string]string{"--doclang-toc-break-after": "auto"}}, 3, 3, "Informe", "Contenido"},
	{"numbering", "title: Informe", "# Uno\n\nTexto.\n\n# Dos\n\nMás.\n", GeneratorOptions{Numbering: true}, 2, 2, "Informe", "1. Uno"},
	{"other header", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{HeaderFooter: coverHeaders}, 2, 2, "Informe", "Dos"},
	{"other header and page breaks", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{HeaderFooter: coverHeaders, PageBreaks: true}, 2, 2, "Informe", "Dos"},
	{"other header after the index", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{HeaderFooter: coverHeaders, TOC: true}, 3, 3, "Informe", "Contenido"},
	{"other header after the index with its own page", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{HeaderFooter: coverHeaders, TOC: true, ThemeVariables: map[string]string{"--doclang-toc-break-after": "page"}}, 3, 3, "Informe", "Contenido"},
	{"other header after content", "title: Informe", "# Informe\n\nTexto.\n\n# Dos\n\nMás.\n", GeneratorOptions{HeaderFooter: coverHeaders}, 3, 3, "Informe", "Texto."},
	// page: auto con índice es lo mismo; sin él, el contenido va debajo.
	{"auto, index", "title: Informe", "# Uno\n\nTexto.\n", GeneratorOptions{TOC: true, HouseStyle: autoCover}, 2, 3, "Informe", "Contenido"},
	{"auto, index, hoisted and page breaks", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{TOC: true, PageBreaks: true, HouseStyle: autoCover}, 3, 3, "Informe", "Contenido"},
	{"auto", "title: Informe", "# Uno\n\nTexto.\n", GeneratorOptions{HouseStyle: autoCover}, 1, 1, "Informe", "Uno"},
	{"auto, hoisted", "title: Informe", "# Informe\n\nTexto.\n\n# Dos\n\nMás.\n", GeneratorOptions{HouseStyle: autoCover}, 1, 1, "Informe", "Texto."},
	{"auto, empty index", "title: Informe", "Texto.\n", GeneratorOptions{TOC: true, HouseStyle: autoCover}, 2, 2, "Informe", "Texto."},
	// El índice de Word lista el ## y el del PDF no, pero la portada va igual.
	{"auto, index without #", "title: Informe", "Texto.\n\n## Sub\n\nMás.\n", GeneratorOptions{TOC: true, HouseStyle: autoCover}, 2, 3, "Informe", "Texto."},
	{"auto, page breaks", "title: Informe", "# Uno\n\nTexto.\n\n# Dos\n\nMás.\n", GeneratorOptions{PageBreaks: true, HouseStyle: autoCover}, 2, 2, "Informe", "Uno"},
	{"auto, hoisted, empty and page breaks", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n\n# Tres\n\nFin.\n", GeneratorOptions{PageBreaks: true, HouseStyle: autoCover}, 2, 2, "Informe", "Dos"},
	{"auto, no body", "title: Informe", "", GeneratorOptions{HouseStyle: autoCover}, 1, 1, "Informe", ""},
	{"auto, only the title", "title: Informe", "# Informe\n", GeneratorOptions{PageBreaks: true, HouseStyle: autoCover}, 1, 1, "Informe", ""},
	{"auto, other header", "title: Informe", "# Informe\n\n# Dos\n\nMás.\n", GeneratorOptions{HeaderFooter: coverHeaders, PageBreaks: true, HouseStyle: autoCover}, 2, 2, "Informe", "Dos"},
	{"auto, other header after content", "title: Informe", "# Informe\n\nTexto.\n\n# Dos\n\nMás.\n", GeneratorOptions{HeaderFooter: coverHeaders, HouseStyle: autoCover}, 2, 2, "Informe", "Texto."},
	{"small paper", "title: Informe", "# Uno\n\nTexto.\n", GeneratorOptions{Page: &ast.PageConfig{Size: "A5"}}, 2, 2, "Informe", "Uno"},
	{"letter", "title: Informe", "# Uno\n\nTexto.\n", GeneratorOptions{Page: &ast.PageConfig{Size: "Letter"}}, 2, 2, "Informe", "Uno"},
}

var autoCover = coverStyle(strings.Replace(houseCover, `"cover": {`, `"cover": {"page": "auto",`, 1))

func coverStyle(src string) *HouseStyle {
	style, err := ParseHouseStyle([]byte(src))
	if err != nil {
		panic(err)
	}
	return style
}

var coverHeaders = &ast.HeaderFooterConfig{
	Header:         &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "EncabezadoDoc"}},
	LayoutDefaults: map[string]*ast.LayoutHeaderFooterConfig{"title": {Header: &ast.HeaderConfig{}}},
}

// coverCaseOptions son las opciones de un caso, con la portada en su propia
// hoja si no dice otra cosa.
func coverCaseOptions(opts GeneratorOptions) GeneratorOptions {
	opts.TitleBlock = true
	if opts.HouseStyle == nil {
		opts.HouseStyle = coverStyle(houseCover)
	}
	return opts
}

func coverCaseDoc(t *testing.T, front, body string) *ast.AST {
	return coverDoc(t, front+"\nauthor: Ana\ndate: hoy\nvariables: {tipo: Acta, cliente: Valle Alto}", body)
}

// checkCoverPages revisa las hojas de un caso: cuántas son, que ninguna quede
// en blanco y que la portada lleve lo suyo y nada del cuerpo.
func checkCoverPages(t *testing.T, name string, pages []string, want int, cover, body string, opts GeneratorOptions) {
	t.Helper()
	if len(pages) != want {
		t.Errorf("%s: %d pages, want %d: %q", name, len(pages), want, pages)
		return
	}
	for i, p := range pages {
		if strings.TrimSpace(strings.ReplaceAll(p, "EncabezadoDoc", "")) == "" {
			t.Errorf("%s: page %d is blank", name, i+1)
		}
	}
	for _, w := range []string{cover, "Valle Alto", "Faro Norte", "Ana"} {
		if !strings.Contains(pages[0], w) {
			t.Errorf("%s: the cover lacks %q: %q", name, w, pages[0])
		}
	}
	ownPage := opts.HouseStyle == nil || opts.TOC
	if ownPage && (strings.Contains(pages[0], "Texto.") || strings.Contains(pages[0], "Más.")) || strings.Contains(pages[0], "EncabezadoDoc") || strings.Contains(pages[0], "{{") {
		t.Errorf("%s: the cover has more than its own: %q", name, pages[0])
	}
	if !ownPage && len(pages) == 1 && body != "" {
		// El contenido va debajo de la ficha.
		if _, below, _ := strings.Cut(pages[0], "Fecha"); !strings.Contains(below, body) {
			t.Errorf("%s: %q is not below the cover: %q", name, body, pages[0])
		}
		return
	}
	if ownPage && body != "" && !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(pages[1], "EncabezadoDoc")), body) && !strings.Contains(strings.ToLower(pages[1]), "conteni") {
		t.Errorf("%s: page 2 starts with %q, want %q", name, pages[1], body)
	}
	if opts.HeaderFooter != nil && !strings.Contains(pages[len(pages)-1], "EncabezadoDoc") {
		t.Errorf("%s: the last page lacks its header", name)
	}
}

// TestPDF_Cover_Pages (Chromium real). Los casos sin encabezado se imprimen
// con un solo Chromium; los demás pasan por Generate, que abre el suyo.
func TestPDF_Cover_Pages(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	pdftotext, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("needs pdftotext")
	}
	r, err := chromium.NewChromiumRenderer(context.Background(), os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH"), false, &renderer.ChromiumLoggerAdapter{Logger: util.NewNoop()})
	if err != nil {
		t.Skipf("no Chromium: %v", err)
	}
	defer r.Close()
	out := filepath.Join(t.TempDir(), "out.pdf")
	for _, tt := range coverCases {
		doc, opts := coverCaseDoc(t, tt.front, tt.body), coverCaseOptions(tt.opts)
		var pages []string
		if opts.HeaderFooter != nil {
			pages, _ = pdfPagesText(t, doc, opts)
		} else {
			page := resolvePDFOptions(opts.Page, "", opts.ThemeVariables, util.NewNoop())
			if err := r.RenderHTMLToPDF(context.Background(), coverStyleHTML(t, doc, opts, page), out, page); err != nil {
				t.Fatal(err)
			}
			text, err := exec.Command(pdftotext, "-layout", out, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			pages = strings.Split(strings.TrimSuffix(string(text), "\f"), "\f")
		}
		checkCoverPages(t, tt.name, pages, tt.pages, tt.cover, tt.body2, tt.opts)
	}
}

// coverCaseDOCX da las partes del DOCX de un caso.
func coverCaseDOCX(t *testing.T, doc *ast.AST, opts GeneratorOptions) map[string]string {
	t.Helper()
	opts = coverCaseOptions(opts)
	opts.Format = "docx"
	out := filepath.Join(t.TempDir(), "out.docx")
	if err := New(newTestLogger()).Generate(doc, out, opts); err != nil {
		t.Fatal(err)
	}
	return readZip(t, out)
}

// TestDOCX_Cover_Breaks: el DOCX empieza hoja tantas veces como hojas debe
// tener. LibreOffice no dibuja la hoja de un salto al final; Word sí.
func TestDOCX_Cover_Breaks(t *testing.T) {
	for _, tt := range coverCases {
		parts := coverCaseDOCX(t, coverCaseDoc(t, tt.front, tt.body), tt.opts)
		document := parts["word/document.xml"]
		n := strings.Count(document, `<w:br w:type="page"`) + strings.Count(document, "<w:pageBreakBefore") + strings.Count(document, "<w:sectPr") - 1
		if n != tt.docx-1 {
			t.Errorf("%s: %d page breaks, want %d", tt.name, n, tt.docx-1)
		}
		if !regexp.MustCompile(`</w:p>\s*<w:sectPr`).MatchString(document) {
			t.Errorf("%s: the document must end with a paragraph", tt.name)
		}
	}
}

// TestDOCX_Cover_Pages cuenta las hojas con LibreOffice, si está.
func TestDOCX_Cover_Pages(t *testing.T) {
	soffice, err := exec.LookPath("soffice")
	if err != nil || testing.Short() {
		t.Skip("needs LibreOffice")
	}
	pdftotext, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("needs pdftotext")
	}
	dir := t.TempDir()
	args := []string{"--headless", "-env:UserInstallation=file://" + filepath.ToSlash(filepath.Join(dir, "lo")), "--convert-to", "pdf", "--outdir", dir}
	for i, tt := range coverCases {
		opts := coverCaseOptions(tt.opts)
		opts.Format = "docx"
		out := filepath.Join(dir, fmt.Sprintf("caso%d.docx", i))
		if err := New(newTestLogger()).Generate(coverCaseDoc(t, tt.front, tt.body), out, opts); err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		args = append(args, out)
	}
	if out, err := exec.Command(soffice, args...).CombinedOutput(); err != nil {
		t.Fatalf("LibreOffice: %v %s", err, out)
	}
	for i, tt := range coverCases {
		text, err := exec.Command(pdftotext, "-layout", filepath.Join(dir, fmt.Sprintf("caso%d.pdf", i)), "-").Output()
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		pages := strings.Split(strings.TrimSuffix(string(text), "\f"), "\f")
		checkCoverPages(t, tt.name, pages, tt.docx, tt.cover, tt.body2, tt.opts)
	}
}

var (
	coverParagraphRe = regexp.MustCompile(`(?s)<w:p[ >].*?</w:p>`)
	coverTableRe     = regexp.MustCompile(`(?s)<w:tbl>.*?</w:tbl>`)
)

func TestDOCX_Cover(t *testing.T) {
	doc := coverDoc(t, "title: Informe\nauthor: Ana\ndate: hoy\nvariables: {tipo: Acta, subtitulo: Sub, cliente: '**V** & <A> {{tipo}}', resumen: En corto}",
		"# Informe\n\nTexto.\n\n# Dos\n\nMás.\n")
	parts, warns := houseDOCX(t, doc, houseCover, GeneratorOptions{TOC: true, Numbering: true, ThemeExternal: true, ThemeVariables: map[string]string{
		"--doclang-accent-color": "#0b5cad", "--doclang-toc-accent": "#1b5e86", "--doclang-table-stripe-bg": "#f2f5f7", "--doclang-table-border": "#cfd8de",
		// La regla de h1 mide y pinta igual que la de la portada.
		"--doclang-h1-border": "2px solid", "--doclang-h1-border-color": "#112233",
	}})
	if len(warns) != 0 {
		t.Errorf("warnings %q", warns)
	}
	document := parts["word/document.xml"]
	cover, rest, ok := strings.Cut(document, `<w:br w:type="page"`)
	if !ok {
		t.Fatal("no page break after the cover")
	}
	if got, want := chromeText(cover), "ActaInformeSubAnaCliente**V** &amp; &lt;A&gt; {{tipo}}EmiteFaro NorteFechahoyEn corto"; got != want {
		t.Errorf("cover text:\n got %s\nwant %s", got, want)
	}
	tables := coverTableRe.FindAllString(cover, -1)
	if len(tables) != 1 {
		t.Fatalf("%d tables in the cover", len(tables))
	}
	table := tables[0]
	rows := xmlRowRe.FindAllString(table, -1)
	if len(rows) != 3 || strings.Count(table, "<w:cantSplit") != 3 || strings.Contains(table, "<w:tblHeader") || !strings.Contains(table, `<w:tblLayout w:type="fixed"`) {
		t.Errorf("table: %s", table)
	}
	for _, r := range rows {
		cells := xmlCellRe.FindAllString(r, -1)
		if len(cells) != 2 || !strings.Contains(cells[0], `w:fill="F2F5F7"`) || !strings.Contains(cells[0], "<w:b") || strings.Contains(cells[1], "w:fill=") || strings.Contains(cells[1], "<w:b/>") {
			t.Errorf("cells: %q", cells)
		}
	}
	if cols, total := chromeColumns(table); len(cols) != 2 || total != chromeRowWidth(document)-docxBoxCellMargin || !strings.Contains(table, fmt.Sprintf(`<w:tblW w:type="dxa" w:w="%d">`, total)) {
		t.Errorf("columns %v, total %d", cols, total)
	}
	// Solo el título elevado lleva estilo de título: nada más entra en el
	// índice al actualizarlo.
	var styled []string
	for _, p := range coverParagraphRe.FindAllString(cover, -1) {
		if strings.Contains(p, "<w:pStyle") || strings.Contains(p, "<w:outlineLvl") {
			styled = append(styled, chromeText(p))
		}
	}
	if !reflect.DeepEqual(styled, []string{"Informe"}) {
		t.Errorf("paragraphs with a style: %q", styled)
	}
	paragraphs := coverParagraphRe.FindAllString(cover, -1)
	if p := paragraphs[0]; !strings.Contains(p, "<w:caps") || !strings.Contains(p, `w:val="1B5E86"`) || !strings.Contains(p, `w:before="1134"`) {
		t.Errorf("eyebrow: %s", p)
	}
	if n := strings.Count(cover, "<w:pBdr>"); n != 1 || !regexp.MustCompile(`<w:pBdr>\s*<w:top [^>]*w:sz="12"[^>]*112233`).MatchString(cover) {
		t.Errorf("%d rules in the cover", n)
	}
	// La de h1 conserva su aire y su línea entre dos h1 seguidos.
	if !regexp.MustCompile(`<w:bottom [^>]*112233[^>]*w:space="\d+"[^>]*></w:bottom>\s*<w:between `).MatchString(rest) {
		t.Error("the rule under h1 changed")
	}
	if strings.Contains(rest, "Informe</w:t></w:r></w:p>") && strings.Count(document, `w:val="Heading1"`) != 2 {
		t.Errorf("headings: %d", strings.Count(document, `w:val="Heading1"`))
	}
	if !strings.Contains(rest, "1. Dos") {
		t.Error("the section after the title must be the first")
	}
}

// TestDOCX_Cover_Title: qué título sale en la portada y si el encabezado del
// cuerpo sigue en su lugar.
func TestDOCX_Cover_Title(t *testing.T) {
	for name, tt := range map[string]struct {
		front, body string
		cover       string // [H] marca un encabezado
		body2       int    // encabezados en el cuerpo
	}{
		"declared":           {"title: Informe {{cliente}}", "# Uno\n\nTexto.\n", "Informe Uno", 1},
		"hoisted":            {"title: Informe", "# Informe\n\nTexto.\n", "[H]Informe", 0},
		"content before":     {"title: Informe", "Antes.\n\n# Informe\n\nTexto.\n", "Informe", 1},
		"first heading":      {"lang: es", "# De {{cliente}}\n\nTexto.\n", "[H]De Uno", 0},
		"heading in between": {"lang: es", "Antes.\n\n# De {{cliente}}\n\nTexto.\n", "De Uno", 1},
		"none":               {"lang: es", "Texto.\n", "", 0},
	} {
		doc := coverDoc(t, tt.front+"\nvariables: {cliente: Uno}", tt.body)
		parts, _ := houseDOCX(t, doc, `{"cover":{"summary":"FIN {{cliente}}"}}`, GeneratorOptions{Title: "nombre-del-archivo"})
		cover, rest, _ := strings.Cut(parts["word/document.xml"], "FIN Uno")
		got := chromeText(cover)
		if strings.Contains(cover, `w:val="Heading1"`) {
			got = "[H]" + got
		}
		if got != tt.cover || strings.Count(rest, `w:val="Heading1"`) != tt.body2 {
			t.Errorf("%s: cover %q, %d headings below; want %q, %d", name, got, strings.Count(rest, `w:val="Heading1"`), tt.cover, tt.body2)
		}
	}
}

// TestDOCX_Cover_SamePage: con el contenido debajo, la portada empieza sin el
// aire de arriba, el título elevado sigue siendo el encabezado con su ancla y
// número, y hay aire antes del contenido.
func TestDOCX_Cover_SamePage(t *testing.T) {
	for name, tt := range map[string]struct {
		body    string
		opts    GeneratorOptions
		top     string
		heading string
	}{
		"hoisted":  {"# Informe\n\nTexto.\n\n[Ver](#informe)\n", GeneratorOptions{}, "0", "Informe"},
		"own page": {"# Informe\n\nTexto.\n\n[Ver](#informe)\n", GeneratorOptions{TOC: true}, "1134", "Informe"},
		"heading":  {"# Uno\n\nTexto.\n\n# Dos\n\nMás.\n", GeneratorOptions{Numbering: true}, "0", "1. Uno"},
	} {
		opts := tt.opts
		opts.HouseStyle = autoCover
		document := coverCaseDOCX(t, coverCaseDoc(t, "title: Informe", tt.body), opts)["word/document.xml"]
		paragraphs := coverParagraphRe.FindAllString(document, -1)
		before := func(p string) string {
			if m := regexp.MustCompile(`w:before="(\d+)"`).FindStringSubmatch(p); m != nil {
				return m[1]
			}
			return "0"
		}
		if got := before(paragraphs[0]); got != tt.top {
			t.Errorf("%s: %s twips above the cover, want %s", name, got, tt.top)
		}
		var headings []string
		for _, p := range paragraphs {
			if strings.Contains(p, `w:val="Heading1"`) {
				headings = append(headings, chromeText(p))
				if name != "heading" && !strings.Contains(p, "<w:bookmarkStart") {
					t.Errorf("%s: the title lost its anchor", name)
				}
			}
		}
		if len(headings) == 0 || headings[0] != tt.heading {
			t.Errorf("%s: headings %q, want %q", name, headings, tt.heading)
		}
		if tt.opts.TOC {
			continue
		}
		// El párrafo que sigue a la tabla más el aire de lo primero.
		_, after, _ := strings.Cut(document, "</w:tbl>")
		next := coverParagraphRe.FindAllString(after, 2)
		a, _ := strconv.Atoi(before(next[0]))
		b, _ := strconv.Atoi(before(next[1]))
		if a+b < 500 || a+b > 640 {
			t.Errorf("%s: %d+%d twips between the cover and the content", name, a, b)
		}
	}
}

// TestDOCX_Cover_Numbering: tomar el título del primer encabezado no cambia la
// numeración de las secciones.
func TestDOCX_Cover_Numbering(t *testing.T) {
	const body = "Antes.\n\n# Informe\n\nTexto.\n\n# Dos\n\nMás.\n"
	doc := coverDoc(t, "lang: es\nvariables: {cliente: Uno}", body)
	for _, house := range []string{houseCover, `{}`} {
		parts, _ := houseDOCX(t, doc, house, GeneratorOptions{Numbering: true})
		var got []string
		for _, p := range coverParagraphRe.FindAllString(parts["word/document.xml"], -1) {
			if strings.Contains(p, `w:val="Heading1"`) {
				got = append(got, chromeText(p))
			}
		}
		if want := []string{"Informe", "1. Dos"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: headings %q, want %q", house, got, want)
		}
	}
}

// TestDOCX_Cover_SkippedSection: una sección que se salta porque su encabezado
// se elevó conserva su número. Así queda con --title Informe y title: Otro.
func TestDOCX_Cover_SkippedSection(t *testing.T) {
	doc := coverCaseDoc(t, "title: Informe", "# Informe\n\n# Dos\n\nMás.\n")
	source := "Otro"
	doc.FrontMatter.SourceTitle = &source
	document := coverCaseDOCX(t, doc, GeneratorOptions{Numbering: true})["word/document.xml"]
	var got []string
	for _, p := range coverParagraphRe.FindAllString(document, -1) {
		if strings.Contains(p, `w:val="Heading1"`) {
			got = append(got, chromeText(p))
		}
	}
	if want := []string{"1. Informe", "2. Dos"}; !reflect.DeepEqual(got, want) {
		t.Errorf("headings %q, want %q", got, want)
	}
}

// TestPDF_Cover_Colors: las etiquetas y el acento se leen sobre el fondo de la
// página, escriba como escriba el tema sus colores, en el HTML que se imprime.
func TestPDF_Cover_Colors(t *testing.T) {
	doc := coverCaseDoc(t, "title: Informe", "Texto.\n")
	rule := func(html, selector string) map[string]string {
		_, css, ok := strings.Cut(html, "\n"+selector+" {")
		if !ok {
			t.Fatalf("no CSS for %s", selector)
		}
		css, _, _ = strings.Cut(css, "}")
		out := map[string]string{}
		for _, d := range strings.Split(css, ";") {
			name, value, _ := strings.Cut(d, ":")
			out[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
		return out
	}
	for name, tt := range map[string]struct {
		vars   map[string]string
		page   string // el color de page-bg en hexadecimal; "" si no se puede medir
		accent string
	}{
		"hex":         {map[string]string{"page-bg": "#10141a", "text-color": "#e6e9ee", "accent-color": "#7ab8ff"}, "#10141a", "#7AB8FF"},
		"rgb":         {map[string]string{"page-bg": "rgb(16,20,26)", "text-color": "rgb(230, 233, 238)", "accent-color": "rgb(122 184 255)"}, "#10141a", "#7AB8FF"},
		"hsl":         {map[string]string{"page-bg": "hsl(216 24% 8%)", "text-color": "hsl(218, 19%, 92%)", "accent-color": "#1b5e86"}, "#10141a", "#E7EAEE"},
		"var":         {map[string]string{"page-bg": "var(--doclang-fondo)", "fondo": "rgb(16,20,26)", "text-color": "white"}, "#10141a", "#FFFFFF"},
		"translucent": {map[string]string{"page-bg": "#10141a", "text-color": "rgba(255,255,255,.9)"}, "#10141a", "#E7E8E8"},
		"brand":       {map[string]string{"text-color": "#222", "toc-accent": "#b34a12", "accent-color": "#1b5e86"}, "#ffffff", "#B34A12"},
		"light":       {map[string]string{"page-bg": "rgb(250,250,250)", "text-color": "rgb(20,20,20)", "table-stripe-bg": "rgb(235,238,242)", "accent-color": "rgb(27,94,134)"}, "#fafafa", "#1B5E86"},
		"gradient":    {map[string]string{"page-bg": "linear-gradient(#000, #111)", "text-color": "#fff"}, "", "inherit"},
	} {
		// El encabezado de tabla del tema, que la ficha no debe heredar.
		vars := map[string]string{"--doclang-table-header-bg": "#143a52", "--doclang-table-header-color": "#ffffff"}
		for k, v := range tt.vars {
			vars["--doclang-"+k] = v
		}
		html := coverHTML(t, doc, houseCover, GeneratorOptions{ThemeExternal: true, ThemeVariables: vars})
		th, eyebrow := rule(html, ".doc-cover table th"), rule(html, ".doc-cover .doc-cover-eyebrow")
		if eyebrow["color"] != tt.accent {
			t.Errorf("%s: accent %q, want %s", name, eyebrow["color"], tt.accent)
		}
		if tt.page == "" {
			if th["background"] != "none" || th["color"] != "inherit" {
				t.Errorf("%s: label %q", name, th)
			}
			continue
		}
		if !reads(eyebrow["color"], minTextContrast, tt.page) || !reads(th["color"], minTextContrast, th["background"]) {
			t.Errorf("%s: not readable: accent %s on %s, label %s on %s", name, eyebrow["color"], tt.page, th["color"], th["background"])
		}
		if ratio, ok := a11y.ContrastRatio(th["background"], tt.page); !ok || ratio > coverLabelMaxContrast {
			t.Errorf("%s: the label background %s is not a tint of the page %s", name, th["background"], tt.page)
		}
	}
}

// TestCover_None: sin datos en el documento, el archivo es el mismo byte por
// byte que sin la clave.
func TestCover_None(t *testing.T) {
	with := strings.TrimSuffix(houseFull, "}") + ", " + strings.TrimPrefix(houseCover, "{")
	for _, src := range []string{
		"---\ntitle: Informe\nauthor: Ana\ndate: hoy\nvariables: {otra: x, cliente: [a], tipo: \" \"}\n---\n\n# Informe\n\nTexto.\n\n# Dos\n\nMás.\n",
		"# Informe\n\nTexto con {{cliente}}.\n",
	} {
		for _, opts := range []GeneratorOptions{{}, {TOC: true, Numbering: true, PageBreaks: true}} {
			a, _ := houseDOCX(t, parseInline(t, src), houseFull, opts)
			b, _ := houseDOCX(t, parseInline(t, src), with, opts)
			if !reflect.DeepEqual(a, b) {
				t.Errorf("the DOCX changed: %q", src)
			}
		}
		opts := renderer.DocumentHTMLOptions{CustomCSS: "x", TOC: true}
		before := opts
		cover, err := newPDFCover(planCover(parseHouse(t, with), parseInline(t, src), false), &opts, renderer.PDFOptions{}, nil)
		if err != nil || !reflect.DeepEqual(opts, before) {
			t.Errorf("the PDF options changed: %+v, %v", opts, err)
		}
		if html, err := cover.insert("<p>x</p>"); err != nil || html != "<p>x</p>" {
			t.Errorf("the PDF changed: %q, %v", html, err)
		}
	}
}

// coverHTML es el HTML que se imprime con la portada, hecho por core.
func coverHTML(t *testing.T, doc *ast.AST, house string, opts GeneratorOptions) string {
	t.Helper()
	opts.TitleBlock, opts.HouseStyle = true, parseHouse(t, house)
	return coverStyleHTML(t, doc, opts, renderer.PDFOptions{PaperWidth: 8.27, PaperHeight: 11.69})
}

func coverStyleHTML(t *testing.T, doc *ast.AST, opts GeneratorOptions, page renderer.PDFOptions) string {
	t.Helper()
	renderOpts := pdfDocumentOptions(doc, opts, "Informe")
	cover, err := newPDFCover(planCover(opts.HouseStyle, doc, opts.Numbering), &renderOpts, page, opts.ThemeVariables)
	if err != nil {
		t.Fatal(err)
	}
	html, err := cover.insert(renderer.GenerateDocumentHTML(doc, renderOpts, nil))
	if err != nil {
		t.Fatalf("core changed the title block that the cover is written around: %v", err)
	}
	if strings.Contains(html, "doclangcover") {
		t.Error("the mark was left in the document")
	}
	return html
}

func TestPDF_Cover_HTML(t *testing.T) {
	header := func(html string) string {
		_, body, _ := strings.Cut(html, "<body")
		out := regexp.MustCompile(`(?s)<header.*?</header>\n`).FindAllString(body, -1)
		if len(out) != 1 {
			t.Fatalf("%d headers", len(out))
		}
		return out[0]
	}
	doc := coverDoc(t, "title: Informe\nauthor: Ana <b>\ndate: hoy\nvariables: {tipo: '**A** <i>', subtitulo: 'Sub & <b>', cliente: '\"V\" & <A> {{tipo}}', resumen: 'En <u>corto</u>'}",
		"# Informe\n\nTexto.\n\n# Dos\n\nMás.\n")
	html := coverHTML(t, doc, strings.Replace(houseCover, `"Cliente"`, `"Cliente <s>"`, 1), GeneratorOptions{Numbering: true})
	want := `<header class="doc-title-block doc-cover">
<p class="doc-cover-eyebrow">**A** &lt;i&gt;</p>
<h1 id="informe" class="doc-title">Informe</h1>
<p class="doc-cover-subtitle">Sub &amp; &lt;b&gt;</p>
<p class="doc-meta">Ana &lt;b&gt;</p>
<div class="doc-cover-rule"></div>
<table>
<tbody>
<tr><th scope="row">Cliente &lt;s&gt;</th><td>&#34;V&#34; &amp; &lt;A&gt; {{tipo}}</td></tr>
<tr><th scope="row">Emite</th><td>Faro Norte</td></tr>
<tr><th scope="row">Fecha</th><td>hoy</td></tr>
</tbody>
</table>
<p class="doc-meta doc-cover-summary">En &lt;u&gt;corto&lt;/u&gt;</p>
</header>
`
	if got := strings.NewReplacer("&quot;", "&#34;").Replace(header(html)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for _, w := range []string{"border-top: 0.0208in solid #112233", "break-after: page; }", "padding-top: 0.1969in"} {
		if !strings.Contains(html, w) {
			t.Errorf("the CSS lacks %q", w)
		}
	}

	// Sin índice, page: auto no corta la hoja ni agrega el aire de arriba.
	auto := strings.Replace(houseCover, `"cover": {`, `"cover": {"page": "auto",`, 1)
	inline, own := coverHTML(t, doc, auto, GeneratorOptions{}), coverHTML(t, doc, auto, GeneratorOptions{TOC: true})
	if strings.Contains(inline, "break-after: page; }") || strings.Contains(inline, "padding-top: 0.1969in") || !strings.Contains(inline, "margin: 0 0 2.6em 0; }") {
		t.Error("the CSS of page: auto without a table of contents")
	}
	if !strings.Contains(own, "break-after: page; }") || !strings.Contains(own, "padding-top: 0.1969in") || header(inline) != header(own) {
		t.Error("the CSS of page: auto with a table of contents")
	}

	// Sin título, autor ni fecha core no dibujaría el bloque; y un HTML del
	// cuerpo con el mismo marcador no se toma por él.
	doc = coverDoc(t, "variables: {cliente: Uno}", "Antes.\n\n:::html\n<header class=\"doc-title-block\">\n<p class=\"doc-meta\">x</p>\n</header>\n:::\n")
	if got := header(strings.Replace(coverHTML(t, doc, `{"cover":{"eyebrow":"{{cliente}}"}}`, GeneratorOptions{}), "Antes.", "</header>\n<!--", 1)); got != "<header class=\"doc-title-block doc-cover\">\n<p class=\"doc-cover-eyebrow\">Uno</p>\n</header>\n" {
		t.Errorf("without title: %s", got)
	}

	// Si core cambia el bloque, el build falla en vez de salir sin portada.
	c := &pdfCover{drawnCover: &drawnCover{}, mark: "m"}
	for _, html := range []string{"<body>", `<p class="doc-meta">m</p>` + "\n</header>\n", `<header class="doc-title-block">` + "\nm</header>\n"} {
		if _, err := c.insert(html); err == nil {
			t.Errorf("%q: no error", html)
		}
	}
}

// TestPDF_Cover_Long (Chromium real): valores largos, sin espacios y 20
// renglones quedan dentro de la hoja.
func TestPDF_Cover_Long(t *testing.T) {
	fields := make([]string, 20)
	for i := range fields {
		fields[i] = fmt.Sprintf(`{"label":"Etiqueta %d","value":"{{cliente}}"}`, i+1)
	}
	long := strings.Repeat("palabra ", 12) + strings.Repeat("X", 150)
	pages, data := pdfPagesText(t, coverDoc(t, "title: Informe\nvariables: {cliente: "+long+"}", "Texto.\n"), GeneratorOptions{
		TitleBlock: true, HouseStyle: parseHouse(t, `{"cover":{"fields":[`+strings.Join(fields, ",")+`]}}`),
	})
	if n := strings.Count(strings.Join(pages, ""), "Etiqueta"); n != 20 {
		t.Errorf("%d fields, want 20", n)
	}
	if last := strings.TrimSpace(pages[len(pages)-1]); last != "Texto." {
		t.Errorf("the body shares its page: %q", last)
	}
	out := filepath.Join(t.TempDir(), "out.pdf")
	if err := os.WriteFile(out, data, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, b := range pdfTextBoxes(t, out) {
		if b.x1 > 595-42 {
			t.Errorf("%q ends at %.0f, outside of the text", b.text, b.x1)
		}
	}
}
