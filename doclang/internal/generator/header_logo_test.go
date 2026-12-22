// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

func TestBlockChromes_Precedence(t *testing.T) {
	text := func(s string) *ast.HeaderConfig {
		return &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: s}}
	}
	footer := &ast.FooterConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "pie"}}
	hf := &ast.HeaderFooterConfig{
		Header: text("global"), Footer: footer,
		LayoutDefaults: map[string]*ast.LayoutHeaderFooterConfig{"title": {Header: &ast.HeaderConfig{Enabled: false, Height: "2cm"}}},
	}
	doc := &ast.AST{ContentBlocks: []ast.ContentBlock{
		{BlockType: "title"},
		{BlockType: "content"},
		{BlockType: "title", HeaderFooterOverride: &ast.ContentBlockHeaderFooterOverride{Header: text("propio")}},
		{BlockType: "content"},
	}}
	got := blockChromes(doc, hf)
	want := []blockChrome{
		{Header: &ast.HeaderConfig{}, Footer: footer},
		{Header: text("global"), Footer: footer},
		{Header: text("propio"), Footer: footer},
		{Header: text("global"), Footer: footer},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blockChromes = %+v", got)
	}
	variants, of := chromeVariants(got)
	if len(variants) != 3 || !reflect.DeepEqual(of, []int{0, 1, 2, 1}) {
		t.Errorf("chromeVariants: %d variants, of = %v", len(variants), of)
	}
	if got := blockChromes(nil, nil); !reflect.DeepEqual(got, []blockChrome{{}}) {
		t.Errorf("no document and no config = %+v, want one empty chrome", got)
	}
}

// TestChromeVariants_IgnoresWhatIsNotDrawn: dos secciones que solo difieren
// en campos que ni PDF ni DOCX dibujan llevan el mismo encabezado; si no, el
// documento ganaría una hoja por un cambio que no se ve.
func TestChromeVariants_IgnoresWhatIsNotDrawn(t *testing.T) {
	doc := &ast.AST{ContentBlocks: []ast.ContentBlock{{BlockType: "title"}, {BlockType: "content"}}}
	hf := &ast.HeaderFooterConfig{
		Header: &ast.HeaderConfig{Enabled: true},
		Footer: &ast.FooterConfig{Enabled: true, PageNumbers: &ast.PageNumbersConfig{Enabled: true}},
		LayoutDefaults: map[string]*ast.LayoutHeaderFooterConfig{"title": {
			Header: &ast.HeaderConfig{Enabled: true, Height: "3cm", Background: "#fff", Text: &ast.HeaderFooterText{}, Logo: &ast.LogoConfig{Alt: "sin source"}},
			Footer: &ast.FooterConfig{Enabled: true, PageNumbers: &ast.PageNumbersConfig{Enabled: true, StartFrom: 4, ExcludeTitleSlides: true}},
		}},
	}
	if variants, of := chromeVariants(blockChromes(doc, hf)); len(variants) != 1 {
		t.Errorf("got %d variants (%v), want 1", len(variants), of)
	}
}

func TestHeaderLogoSize(t *testing.T) {
	const mm = 1 / 25.4
	for _, tt := range []struct {
		height       string
		aspect       float64
		wantW, wantH float64
		warn         bool
	}{
		{"", 3, 30 * mm, 10 * mm, false},
		{"2cm", 1, 20 * mm, 20 * mm, false},
		{"48px", 2, 1, 0.5, false},
		{"2rem", 1, 1.0 / 3, 1.0 / 3, false},
		{"{{alto}}", 1, 12 * mm, 12 * mm, false},
		{"300px", 0.5, 12.5 * mm, 25 * mm, false}, // tope de alto
		{"20mm", 40, 1.6, 0.04, false},            // tope de ancho: 1/4 de 6.4in
		{"50%", 1, 10 * mm, 10 * mm, true},
		{"-3cm", 1, 10 * mm, 10 * mm, true},
		{"0", 1, 10 * mm, 10 * mm, true},
		{"1in;} body{color:red}", 1, 10 * mm, 10 * mm, true},
	} {
		logger := newTestLogger()
		w, h := headerLogoSize(&ast.LogoConfig{Height: tt.height}, map[string]interface{}{"alto": "12mm"}, tt.aspect, 6.4, logger)
		if math.Abs(w-tt.wantW) > 1e-6 || math.Abs(h-tt.wantH) > 1e-6 {
			t.Errorf("height %q aspect %v = %.4f x %.4f, want %.4f x %.4f", tt.height, tt.aspect, w, h, tt.wantW, tt.wantH)
		}
		if (len(logger.warns) > 0) != tt.warn {
			t.Errorf("height %q: warnings %v", tt.height, logger.warns)
		}
	}
}

// TestZoneWidths recorre las combinaciones de textos y lugar del logo: las
// zonas caben en el total, ninguna usada queda en cero, el logo cabe en la
// suya y, con algo al centro, los lados miden igual.
func TestZoneWidths(t *testing.T) {
	const total, logoW = 6.0, 1.6
	for m := 0; m < 8; m++ {
		text := [3]bool{m&1 != 0, m&2 != 0, m&4 != 0}
		for zone := 0; zone < 3; zone++ {
			for _, lw := range []float64{0, logoW} {
				w := zoneWidths(total, text, zone, lw)
				if sum := w[0] + w[1] + w[2]; sum > total+1e-9 {
					t.Errorf("text %v logo %d/%v: widths %v exceed the total", text, zone, lw, w)
				}
				for z := range w {
					used := text[z] || (lw > 0 && z == zone)
					if used != (w[z] > 0) {
						t.Errorf("text %v logo %d/%v: zone %d used=%v width=%v", text, zone, lw, z, used, w[z])
					}
				}
				if lw > 0 && w[zone] < lw-1e-9 {
					t.Errorf("text %v logo %d: zone width %v does not fit the logo", text, zone, w[zone])
				}
				if w[1] > 0 && w[0] > 0 && w[2] > 0 && math.Abs(w[0]-w[2]) > 1e-9 {
					t.Errorf("text %v logo %d/%v: center is off, sides %v and %v", text, zone, lw, w[0], w[2])
				}
			}
		}
	}
}

func TestWrapLines(t *testing.T) {
	if s, n := wrapLines("corto", 20, 6); s != "corto" || n != 1 {
		t.Errorf("short text = %q, %d", s, n)
	}
	if s, n := wrapLines(strings.Repeat("palabra ", 500), 20, 6); n != 6 || !strings.HasSuffix(s, "…") || textEm(s) > 6*20+2 {
		t.Errorf("long text = %d lines, %.0f em: %q", n, textEm(s), s)
	}
	if s, n := wrapLines(strings.Repeat("x", 5000), 20, 3); n != 3 || !strings.HasSuffix(s, "…") || len(s) > 200 {
		t.Errorf("long word = %d lines, %d bytes", n, len(s))
	}
	if s, _ := wrapLines("a\n\tb  c", 20, 6); s != "a b c" {
		t.Errorf("white space = %q", s)
	}
}

// cssUnescape lee una cadena CSS como lo hace un navegador (css-syntax-3,
// "consume a string token") y dice dónde termina.
func cssUnescape(t *testing.T, css string) (value, rest string) {
	t.Helper()
	if css == "" || css[0] != '"' {
		t.Fatalf("not a string: %q", css)
	}
	var b strings.Builder
	for i := 1; i < len(css); {
		switch c := css[i]; c {
		case '"':
			return b.String(), css[i+1:]
		case '\n', '\r', '\f':
			t.Fatalf("raw line break in %q", css)
		case '\\':
			j := i + 1
			for j < len(css) && j < i+7 && strings.IndexByte("0123456789abcdefABCDEF", css[j]) >= 0 {
				j++
			}
			n, err := strconv.ParseInt(css[i+1:j], 16, 32)
			if err != nil {
				t.Fatalf("escape without digits in %q", css)
			}
			b.WriteRune(rune(n))
			if j < len(css) && css[j] == ' ' {
				j++
			}
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	t.Fatalf("unterminated string: %q", css)
	return "", ""
}

// hostileTexts son textos de encabezado que intentan salirse de la cadena
// CSS, de la regla o de la hoja de estilos.
var hostileTexts = []string{
	`comilla " y ' simple`,
	`barra \ final \`,
	`\22 ; } body { display: none } /*`,
	`"; } } @page { margin: 0 } body { display: none } .x { content: "`,
	"dos\nrenglones\r\ny\ftabulador\t.",
	`</style><script>document.body.innerHTML="ROTO"</script>`,
	`<!-- --> <![CDATA[ ]]>`,
	`{llaves} {{sin_definir}} }}`,
	`url(javascript:alert(1)) */ @import "x";`,
	"acentos áéíñ ¿? — “comillas” 漢字 🙂",
	`&lt;b&gt; &amp; &#34;`,
	"\\\n",
	`50% $1 #id`,
	"cero\u200bancho\u2028separador",
}

func TestCSSString_RoundTrip(t *testing.T) {
	safe := regexp.MustCompile(`^"[A-Za-z0-9 .,:;/+=\-_()\\]*"$`)
	inputs := append([]string{""}, hostileTexts...)
	for r := rune(1); r < 0x180; r++ {
		inputs = append(inputs, string(r), "a"+string(r)+"f0", string(r)+" ")
	}
	for _, in := range inputs {
		css := cssString(in)
		if !safe.MatchString(css) {
			t.Errorf("%q has raw characters: %s", in, css)
		}
		if got, rest := cssUnescape(t, css); got != in || rest != "" {
			t.Errorf("%q reads back as %q (rest %q)", in, got, rest)
		}
	}
	if got, _ := cssUnescape(t, cssString("a\x00b\xffc")); got != "a\ufffdb\ufffdc" || !utf8.ValidString(got) {
		t.Errorf("NUL and invalid UTF-8 = %q", got)
	}
}

// TestPDFMarginBoxesCSS_HostileText: ningún texto del autor (zona, formato
// de la numeración, título) mete en la hoja una regla, una llave ni una
// etiqueta que no sean las nuestras.
func TestPDFMarginBoxesCSS_HostileText(t *testing.T) {
	strip := regexp.MustCompile(`"[^"]*"`)
	css := func(s string) string {
		vars := map[string]interface{}{"v": s}
		text := &ast.HeaderFooterText{Left: s, Center: "{{v}}", Right: s}
		page := pdfPageChrome{
			header: pdfHeaderZones(&ast.HeaderConfig{Enabled: true, Text: text, Logo: &ast.LogoConfig{Position: s}}, &pdfHeaderLogo{src: "data:image/png;base64,AA+/=", w: 1, h: 0.4}, s, vars),
			footer: pdfFooterZones(&ast.FooterConfig{Enabled: true, Text: text, PageNumbers: &ast.PageNumbersConfig{Enabled: true, Format: s + "{{current}}" + s, Style: s, Position: s}}, vars),
		}
		legacy := pdfPageChrome{header: pdfHeaderZones(nil, nil, s, vars), footer: pdfFooterZones(nil, vars)}
		return pdfMarginBoxesCSS([]pdfPageChrome{page, legacy}, renderer.DefaultPDFOptions(), "", newTestLogger())
	}
	for _, s := range hostileTexts {
		out := css(s)
		if strings.ContainsAny(out, "<>'") {
			t.Errorf("%q leaks markup into the stylesheet", s)
		}
		rest := strip.ReplaceAllString(out, "S")
		if n := strings.Count(rest, "{"); n != 14 || strings.Count(rest, "}") != 14 {
			t.Errorf("%q changes the rules: %d opening braces, want 14 (2 pages of 6 boxes)", s, n)
		}
		if strings.ContainsAny(rest, `"\`) || strings.Contains(rest, "script") || strings.Contains(rest, "display") {
			t.Errorf("%q gets out of the string:\n%s", s, rest)
		}
	}
}

// TestPDFMarginBoxesCSS_RemoteLogo: el logo remoto se pide también al cargar
// la página, porque una caja de margen lo pide al imprimir y ya no llega.
// Comprobado con la CLI contra una imagen https; en una prueba no se puede,
// Chromium no pide nada a 127.0.0.1 desde about:blank.
func TestPDFMarginBoxesCSS_RemoteLogo(t *testing.T) {
	css := func(src string) string {
		p := pdfPageChrome{header: pdfZones{logo: &pdfHeaderLogo{src: src, w: 1, h: 0.4}}}
		return pdfMarginBoxesCSS([]pdfPageChrome{p}, renderer.DefaultPDFOptions(), "", newTestLogger())
	}
	if got := css("https://example.com/l.png"); !strings.HasPrefix(got, "html::after") || strings.Count(got, `url("https://example.com/l.png")`) != 2 {
		t.Errorf("remote logo is not requested on load:\n%s", got)
	}
	if got := css("data:image/png;base64,AA=="); strings.Contains(got, "html::after") {
		t.Error("a data: logo needs no early request")
	}
}

// TestPDFMarginForChrome_HostileColor: el color del texto va sin comillas en
// las cajas de margen, así que de un tema solo pasa lo que es un color.
func TestPDFMarginForChrome_HostileColor(t *testing.T) {
	for _, c := range []string{"#000; } body { display: none", "#000}", "#000</style>", `"x"`, "url(x)", "#000 /*", `\22 `, "var(--x)", "#000,red", "expression(1)"} {
		vars := map[string]string{"--doclang-print-margin-bg": "#ffffff", "--doclang-text-color": c}
		if _, got := pdfMarginForChrome(vars, vars); got != "" {
			t.Errorf("%q reaches the CSS as %q", c, got)
		}
	}
	vars := map[string]string{"--doclang-print-margin-bg": "#ffffff", "--doclang-text-color": "#111111"}
	if _, got := pdfMarginForChrome(vars, vars); got != "#111111" {
		t.Errorf("a plain color = %q", got)
	}
}

func TestPDFNumberContent(t *testing.T) {
	for format, want := range map[string]string{
		"{{current}} / {{total}}":         `counter(page) " / " counter(pages)`,
		"Página {{current}} de {{total}}": `"P\e1 gina " counter(page) " de " counter(pages)`,
		"sin marcadores":                  `"sin marcadores"`,
		`"}{{current}}`:                   `"\22 \7d " counter(page)`,
		"{{total}}{{total}}":              `counter(pages) counter(pages)`,
	} {
		if got := pdfNumberContent(format); got != want {
			t.Errorf("%q = %s, want %s", format, got, want)
		}
	}
}

// headerLogoFixture deja en un directorio los logos de las pruebas y, afuera
// de él, uno que no se debe leer.
func headerLogoFixture(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root, outside = filepath.Join(base, "raiz"), filepath.Join(base, "fuera.png")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 300, 100)), nil); err != nil {
		t.Fatal(err)
	}
	png := pngOfSize(t, 300, 100)
	for path, data := range map[string][]byte{
		filepath.Join(root, "logo.png"):     png,
		filepath.Join(root, "logo.jpg"):     jpg.Bytes(),
		filepath.Join(root, "logo.svg"):     []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 30 10"><rect width="30" height="10"/></svg>`),
		filepath.Join(root, "roto.png"):     []byte("esto no es una imagen"),
		filepath.Join(root, "truncado.png"): png[:20],
		filepath.Join(root, "vacio.png"):    nil,
		filepath.Join(root, "secreto.txt"):  []byte("no es imagen"),
		outside:                             png,
	} {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "enlace.png")); err != nil {
		t.Logf("no symlink: %v", err)
	}
	return root, outside
}

func logoConfig(source string) *ast.HeaderFooterConfig {
	return &ast.HeaderFooterConfig{Header: &ast.HeaderConfig{
		Enabled: true,
		Text:    &ast.HeaderFooterText{Left: "{{title}}"},
		Logo:    &ast.LogoConfig{Source: source, Alt: `Logo de "Ejemplo"`},
	}}
}

// TestHeaderLogo_Unavailable: un logo que falta, está fuera de la raíz, es
// remoto o está dañado no detiene el build ni sale en el archivo; se avisa, y
// con FailOnUnavailable es la lista del error, una vez aunque lo lleven
// varios encabezados.
func TestHeaderLogo_Unavailable(t *testing.T) {
	root, outside := headerLogoFixture(t)
	const src = "---\ntitle: L\nlang: es\nmode: flex\n---\n\n# L\n\nUno.\n\n# Dos\n\nTexto.\n"
	for _, format := range []string{"docx", "pdf"} {
		if format == "pdf" && testing.Short() {
			continue
		}
		for _, logo := range []string{
			"falta.png", "../fuera.png", outside, "enlace.png", "roto.png", "truncado.png", "vacio.png", "secreto.txt", ".",
			"http://127.0.0.1:9/logo.png", "//127.0.0.1:9/logo.png", "file://" + outside, "javascript:alert(1)", "data:text/html,<b>x</b>", "%zz",
		} {
			hf := logoConfig(logo)
			// Un segundo encabezado con el mismo logo.
			hf.LayoutDefaults = map[string]*ast.LayoutHeaderFooterConfig{"title": {Header: &ast.HeaderConfig{Enabled: true, Logo: hf.Header.Logo}}}
			for _, fail := range []bool{false, true} {
				if !fail && format == "pdf" && logo != "roto.png" {
					continue // el PDF que sí se imprime, con uno basta
				}
				logger := newTestLogger()
				out := filepath.Join(t.TempDir(), "out."+format)
				err := New(logger).Generate(parseInline(t, src), out, GeneratorOptions{Format: format, AssetRoot: root, SourceDir: root, HeaderFooter: hf, FailOnUnavailable: fail})
				if err != nil && strings.Contains(err.Error(), "failed to initialize chromium") {
					t.Skipf("no Chromium: %v", err)
				}
				if len(logger.warns) == 0 {
					t.Errorf("%s %q: no warning", format, logo)
				}
				if !fail {
					if err != nil {
						t.Errorf("%s %q: %v", format, logo, err)
					}
					if format == "docx" {
						if media := docxMediaFiles(t, out); len(media) > 0 {
							t.Errorf("%s %q embedded %d images", format, logo, len(media))
						}
					}
					continue
				}
				var ue *UnavailableError
				if !errors.As(err, &ue) || !reflect.DeepEqual(ue.Items, []UnavailableContent{{Kind: "image", Detail: logo}}) {
					t.Errorf("%s %q with FailOnUnavailable: %v", format, logo, err)
				}
			}
		}
	}
}

func readZip(t *testing.T, path string) map[string]string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	parts := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[f.Name] = string(b)
	}
	return parts
}

// sectionHeaders da, por sección de Word y en orden, el XML de su
// encabezado; "" si no tiene referencia.
func sectionHeaders(t *testing.T, parts map[string]string, kind string) []string {
	t.Helper()
	rels := map[string]string{}
	rel := regexp.MustCompile(`<Relationship [^>]*>`)
	attr := func(tag, name string) string {
		m := regexp.MustCompile(name + `="([^"]*)"`).FindStringSubmatch(tag)
		if m == nil {
			return ""
		}
		return m[1]
	}
	for _, r := range rel.FindAllString(parts["word/_rels/document.xml.rels"], -1) {
		rels[attr(r, "Id")] = attr(r, "Target")
	}
	var out []string
	for _, s := range regexp.MustCompile(`(?s)<w:sectPr.*?</w:sectPr>`).FindAllString(parts["word/document.xml"], -1) {
		m := regexp.MustCompile(`<w:` + kind + `Reference [^>]*>`).FindString(s)
		if m == "" {
			out = append(out, "")
			continue
		}
		out = append(out, parts["word/"+rels[attr(m, "r:id")]])
	}
	return out
}

const coverSource = "---\ntitle: Informe\nlang: es\nmode: flex\n---\n\n# Informe\n\nPortada.\n\n# Uno\n\nTexto uno.\n\n# Dos\n\nTexto dos.\n"

func coverConfig(logo string) *ast.HeaderFooterConfig {
	hf := logoConfig(logo)
	hf.Footer = &ast.FooterConfig{Enabled: true, PageNumbers: &ast.PageNumbersConfig{Enabled: true, Format: "Hoja {{current}} de {{total}}"}}
	hf.LayoutDefaults = map[string]*ast.LayoutHeaderFooterConfig{"title": {Header: &ast.HeaderConfig{}, Footer: &ast.FooterConfig{}}}
	return hf
}

func TestDOCX_HeaderLogo(t *testing.T) {
	root, _ := headerLogoFixture(t)
	for _, logo := range []string{"logo.png", "logo.jpg"} {
		for _, position := range []string{"", "left", "center", "right"} {
			hf := logoConfig(logo)
			hf.Header.Logo.Position, hf.Header.Logo.Height = position, "12mm"
			out := filepath.Join(t.TempDir(), "out.docx")
			logger := newTestLogger()
			err := New(logger).Generate(parseInline(t, coverSource), out, GeneratorOptions{
				Format: "docx", AssetRoot: root, SourceDir: root, HeaderFooter: hf, TOC: true, FailOnUnavailable: true,
				Watermark: &ast.WatermarkConfig{Enabled: true, Text: "BORRADOR"},
			})
			if err != nil {
				t.Fatalf("%s %s: %v", logo, position, err)
			}
			headers := sectionHeaders(t, readZip(t, out), "header")
			if len(headers) != 1 {
				t.Fatalf("%s %s: %d sections, want 1", logo, position, len(headers))
			}
			h := headers[0]
			for _, want := range []string{
				`cx="1295400" cy="432000"`, // 36 x 12 mm, con la proporción 3:1
				`descr="Logo de &#34;Ejemplo&#34;"`, `<w:t>Informe</w:t>`, `<w:pStyle w:val="Header">`,
				`<wp:inline distT="0" distB="0" distL="0" distR="0">`, `<wp:anchor`, // el logo y la marca de agua
			} {
				if !strings.Contains(h, want) && !strings.Contains(h, strings.ReplaceAll(want, "1295400", "1296000")) {
					t.Errorf("%s %q: header lacks %s", logo, position, want)
				}
			}
			at, text := strings.Index(h, "<wp:inline"), strings.Index(h, "<w:t>Informe")
			if (position == "right" || position == "center") != (at > text) {
				t.Errorf("%s %q: logo at %d, text at %d", logo, position, at, text)
			}
		}
	}
}

// TestDOCX_CoverWithoutHeader: cada cambio de encabezado abre una sección de
// Word en hoja nueva, con la geometría de la primera; la portada lleva partes
// propias y vacías (sin ellas la heredaría la que sigue, o ella de otra), la
// marca de agua va en todas y no queda un salto de página de más.
func TestDOCX_CoverWithoutHeader(t *testing.T) {
	root, _ := headerLogoFixture(t)
	out := filepath.Join(t.TempDir(), "out.docx")
	err := New(newTestLogger()).Generate(parseInline(t, coverSource), out, GeneratorOptions{
		Format: "docx", AssetRoot: root, SourceDir: root, HeaderFooter: coverConfig("logo.png"), PageBreaks: true, FailOnUnavailable: true,
		Page: &ast.PageConfig{Size: "Letter"}, Watermark: &ast.WatermarkConfig{Enabled: true, Text: "BORRADOR"},
	})
	if err != nil {
		t.Fatal(err)
	}
	parts := readZip(t, out)
	headers, footers := sectionHeaders(t, parts, "header"), sectionHeaders(t, parts, "footer")
	if len(headers) != 2 || len(footers) != 2 {
		t.Fatalf("got %d and %d sections, want 2", len(headers), len(footers))
	}
	if headers[0] == "" || strings.Contains(headers[0], "<wp:inline") || strings.Contains(headers[0], "Informe") || !strings.Contains(headers[0], "<wp:anchor") {
		t.Errorf("the cover header should only have the watermark:\n%s", headers[0])
	}
	if !strings.Contains(headers[1], "<wp:inline") || !strings.Contains(headers[1], "<wp:anchor") {
		t.Error("the second section lacks the logo or the watermark")
	}
	if footers[0] == "" || strings.Contains(footers[0], "PAGE") || !strings.Contains(footers[1], "PAGE") {
		t.Errorf("page numbers belong only after the cover:\n%s\n%s", footers[0], footers[1])
	}
	body := parts["word/document.xml"]
	if n := strings.Count(body, `<w:br w:type="page"`); n != 1 {
		t.Errorf("%d page breaks, want 1 (between the two sections that share a header)", n)
	}
	sizes := regexp.MustCompile(`<w:pgSz [^>]*>`).FindAllString(body, -1)
	margins := regexp.MustCompile(`<w:pgMar [^>]*>`).FindAllString(body, -1)
	if len(sizes) != 2 || sizes[0] != sizes[1] || !strings.Contains(sizes[0], `"12240"`) || len(margins) != 2 || margins[0] != margins[1] {
		t.Errorf("sections differ in geometry: %v %v", sizes, margins)
	}
	if strings.Contains(body, "<w:pgNumType") {
		t.Error("the page count should not restart")
	}
}

// TestDOCX_NoLogoKeepsParagraphs: sin logo, el encabezado sigue siendo un
// párrafo por zona y el documento, una sola sección.
func TestDOCX_NoLogoKeepsParagraphs(t *testing.T) {
	hf := &ast.HeaderFooterConfig{Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "a", Right: "b"}}}
	out := filepath.Join(t.TempDir(), "out.docx")
	if err := New(newTestLogger()).Generate(parseInline(t, coverSource), out, GeneratorOptions{Format: "docx", HeaderFooter: hf}); err != nil {
		t.Fatal(err)
	}
	parts := readZip(t, out)
	headers := sectionHeaders(t, parts, "header")
	if len(headers) != 1 || strings.Contains(headers[0], "<w:tbl>") || strings.Count(headers[0], "<w:p>") != 2 {
		t.Errorf("headers = %v", headers)
	}
	if footers := sectionHeaders(t, parts, "footer"); footers[0] != "" {
		t.Error("a footer nobody declared was written")
	}
}

func TestHasSVGImages_HeaderLogo(t *testing.T) {
	doc := parseInline(t, coverSource)
	doc.FrontMatter.HeaderFooter = logoConfig("logo.svg")
	if !HasSVGImages(doc) {
		t.Error("an SVG header logo needs Chromium")
	}
	doc.FrontMatter.HeaderFooter.Header.Enabled = false
	if HasSVGImages(doc) {
		t.Error("a disabled header draws no logo")
	}
}

// TestPDFGroupedHTML: cada cambio de encabezado abre un <div> con su @page,
// las marcas no quedan en el HTML y el salto de --page-breaks que caería
// junto al cambio se quita. Los bloques sin elementos, sin título o que
// terminan en una lista o una tabla no estorban.
func TestPDFGroupedHTML(t *testing.T) {
	doc := parseInline(t, "---\ntitle: T\nmode: flex\n---\n\n# T\n\n# Vacía\n\n# Lista\n\n- uno\n- dos\n\n# Tabla\n\n| a |\n|---|\n| b |\n\n# Código\n\n```\nx\n```\n")
	n := len(doc.ContentBlocks)
	if n < 5 {
		t.Fatalf("%d blocks", n)
	}
	doc.ContentBlocks[2].Title = ""
	before := make([]int, n)
	for i, b := range doc.ContentBlocks {
		before[i] = len(b.Elements)
	}
	unbalanced := 0 // las comillas de los scripts traen un "<div" suelto
	for seq := 0; seq < 81; seq++ {
		of := make([]int, n)
		changes, last, wrapped := 0, 0, 0
		for i, s := 1, seq; i < n; i, s = i+1, s/3 {
			of[i] = s % 3
		}
		for _, v := range of {
			if v != last {
				changes++
				if v != 0 {
					wrapped++
				}
			}
			last = v
		}
		html, err := pdfGroupedHTML(doc, of, nil, renderer.NewDefaultRenderContext(), func(d *ast.AST) string {
			return renderer.GenerateDocumentHTML(d, renderer.DocumentHTMLOptions{Title: "T", TOC: true, PageBreaks: true, Numbering: true}, renderer.NewDefaultRenderContext())
		})
		if err != nil {
			t.Fatalf("%v: %v", of, err)
		}
		if strings.Contains(html, "doclangpage") {
			t.Fatalf("%v: a marker was left in the HTML", of)
		}
		if got := strings.Count(html, `<div style="page: doclang-page-`); got != wrapped {
			t.Errorf("%v: %d groups, want %d", of, got, wrapped)
		}
		if got := strings.Count(html, `<div class="page-break"></div>`); got != n-1-changes {
			t.Errorf("%v: %d page breaks, want %d", of, got, n-1-changes)
		}
		d := strings.Count(html, "<div") - strings.Count(html, "</div>")
		if seq == 0 {
			unbalanced = d
		}
		if d != unbalanced {
			t.Errorf("%v: unbalanced <div>", of)
		}
	}
	for i, b := range doc.ContentBlocks {
		if len(b.Elements) != before[i] {
			t.Errorf("block %d was modified", i)
		}
	}
}

// pdfPagesText imprime el documento y da el texto de cada hoja, con
// pdftotext; sin él o sin Chromium la prueba se salta.
// ZIRADOCS_TEST_CHROMIUM_PATH fuerza un Chromium, como en core.
func pdfPagesText(t *testing.T, doc *ast.AST, opts GeneratorOptions) ([]string, []byte) {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	pdftotext, lookErr := exec.LookPath("pdftotext")
	out := filepath.Join(t.TempDir(), "out.pdf")
	opts.Format, opts.ChromiumPath = "pdf", os.Getenv("ZIRADOCS_TEST_CHROMIUM_PATH")
	if err := New(newTestLogger()).Generate(doc, out, opts); err != nil {
		if strings.Contains(err.Error(), "hromium") {
			t.Skipf("no Chromium: %v", err)
		}
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if lookErr != nil {
		t.Skip("needs pdftotext")
	}
	text, err := exec.Command(pdftotext, "-layout", out, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(text), "\f"), "\f"), data
}

// TestPDF_HeaderLogoAndCover (Chromium real): el logo está en el PDF, la
// portada va sin encabezado ni pie, la cuenta de hojas no se corre y el PDF
// sigue etiquetado.
func TestPDF_HeaderLogoAndCover(t *testing.T) {
	root, _ := headerLogoFixture(t)
	for _, tt := range []struct {
		logo, size, imageMode string
		toc                   bool
	}{{"logo.png", "A4", "", false}, {"logo.jpg", "Letter", "offline-inline", true}, {"logo.svg", "A5", "", true}} {
		pages, data := pdfPagesText(t, parseInline(t, coverSource), GeneratorOptions{
			AssetRoot: root, SourceDir: root, HeaderFooter: coverConfig(tt.logo), PageBreaks: true, TOC: tt.toc, Numbering: true, ImageMode: tt.imageMode,
			Page: &ast.PageConfig{Size: tt.size}, Watermark: &ast.WatermarkConfig{Enabled: true, Text: "BORRADOR"}, FailOnUnavailable: true,
		})
		if len(pages) != 3 {
			t.Fatalf("%s: %d pages, want 3: %q", tt.logo, len(pages), pages)
		}
		if strings.Contains(pages[0], "Hoja") || strings.Count(pages[0], "Informe") != 1+strings.Count(pages[0], "Uno") {
			t.Errorf("%s: the cover has a header or a footer: %q", tt.logo, pages[0])
		}
		for i, want := range []string{1: "Hoja 2 de 3", 2: "Hoja 3 de 3"} {
			if want != "" && (!strings.Contains(pages[i], want) || !strings.Contains(pages[i], "Informe")) {
				t.Errorf("%s: page %d lacks its header or %q: %q", tt.logo, i+1, want, pages[i])
			}
		}
		if tt.logo != "logo.svg" && !bytes.Contains(data, []byte("/Subtype /Image")) {
			t.Errorf("%s: no image in the PDF", tt.logo)
		}
		if !bytes.Contains(data, []byte("/StructTreeRoot")) {
			t.Errorf("%s: the PDF is not tagged", tt.logo)
		}
	}
}

// TestPDF_HeaderHostileText (Chromium real): un texto con comillas, barras o
// etiquetas se imprime tal cual y el cuerpo sigue ahí.
func TestPDF_HeaderHostileText(t *testing.T) {
	root, _ := headerLogoFixture(t)
	squeeze := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, hostile := range hostileTexts[:9] {
		hf := logoConfig("logo.png")
		hf.Header.Text = &ast.HeaderFooterText{Left: hostile}
		pages, _ := pdfPagesText(t, parseInline(t, coverSource), GeneratorOptions{AssetRoot: root, SourceDir: root, HeaderFooter: hf})
		got := squeeze(strings.Join(pages, ""))
		if want := squeeze(renderer.ProcessVariables(hostile, nil)); !strings.Contains(got, want) || !strings.Contains(got, "Textodos.") {
			t.Errorf("%q printed as %q", hostile, got)
		}
	}
}

// TestPDF_HeaderFooterOverride (Chromium real): header_footer_override le
// gana a layout_defaults en su sección, y la siguiente vuelve al global.
func TestPDF_HeaderFooterOverride(t *testing.T) {
	doc := parseInline(t, coverSource)
	doc.ContentBlocks[1].HeaderFooterOverride = &ast.ContentBlockHeaderFooterOverride{
		Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Center: "PROPIO"}},
	}
	hf := &ast.HeaderFooterConfig{Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "GLOBAL"}}}
	pages, _ := pdfPagesText(t, doc, GeneratorOptions{HeaderFooter: hf})
	if len(pages) != 3 {
		t.Fatalf("%d pages, want 3: %q", len(pages), pages)
	}
	for i, want := range []string{"GLOBAL", "PROPIO", "GLOBAL"} {
		if strings.Contains(pages[i], "GLOBAL") != (want == "GLOBAL") || strings.Contains(pages[i], "PROPIO") != (want == "PROPIO") {
			t.Errorf("page %d: want %s, got %q", i+1, want, pages[i])
		}
	}
}
