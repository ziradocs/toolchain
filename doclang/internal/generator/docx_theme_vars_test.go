// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/doclang/v2/themes/document"
)

var embeddedDOCXThemes = []string{"professional", "academic", "technical", "page-view"}

// Huellas (sha256 de fmt.Sprintf("%#v", DOCXStyle)) de los 4 temas embebidos,
// calculadas con el rediseño del DOCX (avisos y citas en bloque, regla bajo
// el encabezado de tabla, paleta de professional) y recalculadas al agregar
// TitleBold (true en los cuatro) y TableBottomRule ("" en los cuatro): el
// golden del document.xml no cambió. Recalculadas otra vez cuando el DOCX
// tomó la tipografía y los márgenes del tema (docx_typography.go) y al
// agregar TOCBreakAfter (true en los cuatro: ninguno define
// --doclang-toc-break-after) y PageSize (A4 en los cuatro), y al agregar
// H1Rule (la regla bajo h1; vacía en page-view, que la quita con none).
var embeddedStyleFingerprints = map[string]string{
	"professional": "1f744026e199b8c44cd7582ce0d6dc15d510dc90cde9b20fc7326e9a4d41579f",
	"academic":     "6d15fdd317b1ad938ee7713d78e4295840f666e204edaefb59ea044f7f28fad0",
	"technical":    "3eb11ca060b70bb28290956767d4b9dd3f9c2763ea10e61025fc65e35c15b0e1",
	"page-view":    "d36713594c38a40fc7211ba0bf07d2f7ca12f766f2c0024ff5778accf16b2dc5",
}

func styleFingerprint(s DOCXStyle) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%#v", s))))
}

// Los 4 temas embebidos no cambian sin querer: el estilo coincide con la
// huella fija y el document.xml con el golden (testdata/docx_theme_<tema>.xml,
// regenerado con el rediseño del DOCX tras revisar su diff, y otra vez cuando
// los avisos y las citas pasaron a ancho fijo: el único cambio fue
// w:tblLayout fixed en las cinco cajas; la tabla de datos de la muestra
// sigue en autoajuste), y cuando el DOCX tomó la tipografía y los márgenes
// del tema: la caja de texto (9412 twips en professional, 9054 en los otros
// tres), el tamaño de los títulos y del cuerpo de professional (10.5pt) y el
// interlineado mínimo de títulos y código; y cuando el encabezado y el pie
// quedaron dentro del margen de la hoja (w:header y w:footer a 576 twips en
// academic, technical y page-view); y cuando el h1 de sección tomó la
// regla bajo h1 del tema (un w:pBdr con w:bottom y un w:between igual en
// professional, academic y technical; page-view no la lleva), y cuando el bloque de código tomó
// aire arriba y abajo (w:top y w:bottom del color del fondo, con w:space, en
// los cuatro), y cuando tomó el marcador con su lenguaje (_Code1_go en su
// primera línea, en los cuatro), y cuando una tabla corta pasó a ir en una
// hoja, y una lista corta también (w:keepNext en las filas y los elementos de
// la muestra, menos los últimos). Con o sin las variables del tema en las
// opciones (el pipeline las pasa siempre).
func TestDOCXEmbeddedThemes_Unchanged(t *testing.T) {
	for _, name := range embeddedDOCXThemes {
		theme := document.GetTheme(name)
		opts := GeneratorOptions{Theme: name, ThemeVariables: theme.Variables, ThemeExternal: theme.IsExternal}

		if got := styleFingerprint(resolveDOCXStyle(name, opts, newTestLogger())); got != embeddedStyleFingerprints[name] {
			t.Errorf("%s: style fingerprint %s, want %s", name, got, embeddedStyleFingerprints[name])
		}

		golden, err := os.ReadFile(filepath.Join("testdata", "docx_theme_"+name+".xml"))
		if err != nil {
			t.Fatal(err)
		}
		for label, o := range map[string]GeneratorOptions{"theme only": {Theme: name}, "with variables": opts} {
			if got := buildDOCXXML(t, docxThemeSample(), o); got != string(golden) {
				t.Errorf("%s (%s): document.xml differs from the golden", name, label)
			}
		}
	}
}

func externalThemeVars() map[string]string {
	return map[string]string{
		"--doclang-font-main":            "'Palatino Linotype', Georgia, serif",
		"--doclang-code-font":            "\"Fira Code\", monospace",
		"--doclang-h1-color":             "#aa0011",
		"--doclang-h2-color":             "#080",
		"--doclang-h3-color":             "#112233",
		"--doclang-h4-color":             "#445566",
		"--doclang-text-color":           "#223344",
		"--doclang-text-light":           "#778899",
		"--doclang-link-color":           "#0044cc",
		"--doclang-code-bg":              "#101820",
		"--doclang-code-color":           "#e0e0e0",
		"--doclang-code-inline-color":    "#7a1f5a",
		"--doclang-table-header-bg":      "#7a1fa2",
		"--doclang-table-header-color":   "#fefefe",
		"--doclang-table-border":         "#abcdef",
		"--doclang-table-stripe-bg":      "#f1e9f7",
		"--doclang-alert-info-color":     "#123abc",
		"--doclang-alert-warning-border": "#b45309",
		"--doclang-alert-danger-border":  "#d00d00",
		"--doclang-alert-success-border": "#0b8b0b",
		"--doclang-alert-tip-border":     "#6a5acd",
	}
}

func TestDOCXExternalTheme_UsesThemeVariables(t *testing.T) {
	s := styleFromThemeVariables(externalThemeVars(), newTestLogger())
	pro := GetStyleForTheme("professional", newTestLogger())

	checks := map[string][2]string{
		"FontFamily":       {s.FontFamily, "Palatino Linotype"},
		"CodeFontFamily":   {s.CodeFontFamily, "Fira Code"},
		"H1Color":          {s.H1Color, "AA0011"},
		"H2Color":          {s.H2Color, "008800"},
		"H3Color":          {s.H3Color, "112233"},
		"H4Color":          {s.H4Color, "445566"},
		"TextColor":        {s.TextColor, "223344"},
		"TextLightColor":   {s.TextLightColor, "778899"},
		"LinkColor":        {s.LinkColor, "0044CC"},
		"CodeBlockBg":      {s.CodeBlockBg, "101820"},
		"CodeBlockColor":   {s.CodeBlockColor, "E0E0E0"},
		"CodeInlineColor":  {s.CodeInlineColor, "7A1F5A"},
		"TableHeaderBg":    {s.TableHeaderBg, "7A1FA2"},
		"TableHeaderColor": {s.TableHeaderColor, "FEFEFE"},
		"TableBorderColor": {s.TableBorderColor, "ABCDEF"},
		"TableStripeBg":    {s.TableStripeBg, "F1E9F7"},
		// Sin --doclang-table-header-rule, la regla es el borde del tema.
		"TableHeaderRule": {s.TableHeaderRule, "ABCDEF"},
		// --doclang-alert-info-color es el texto del aviso (y su etiqueta);
		// el borde de los demás, su barra.
		"CalloutInfo.Ink":    {s.CalloutInfo.Ink, "123ABC"},
		"CalloutInfo.Label":  {s.CalloutInfo.Label, "123ABC"},
		"CalloutWarning.Bar": {s.CalloutWarning.Bar, "B45309"},
		"CalloutDanger.Bar":  {s.CalloutDanger.Bar, "D00D00"},
		"CalloutSuccess.Bar": {s.CalloutSuccess.Bar, "0B8B0B"},
		"CalloutTip.Bar":     {s.CalloutTip.Bar, "6A5ACD"},
	}
	for field, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", field, c[0], c[1])
		}
	}

	// Lo que el tema no define viene de professional.
	if s.H1Size != pro.H1Size || s.H1SpaceBefore != pro.H1SpaceBefore || !s.H1Bold ||
		s.FontSizeBase != pro.FontSizeBase || s.FontSizeCode != pro.FontSizeCode ||
		s.TextSpaceAfter != pro.TextSpaceAfter || s.ListIndent != pro.ListIndent ||
		s.TitleSize != pro.TitleSize {
		t.Errorf("sizes/spacing/bold should come from professional: %+v", s)
	}
	// professional no alterna filas; el tema define su fila alterna y la
	// conserva.
	if pro.TableStripeEnabled || !s.TableStripeEnabled {
		t.Errorf("stripe enabled: professional %v, theme %v; want false, true", pro.TableStripeEnabled, s.TableStripeEnabled)
	}
	if got := styleFromThemeVariables(map[string]string{}, newTestLogger()); got != pro {
		t.Errorf("a theme with no variables should equal professional")
	}
}

func externalOpts(vars map[string]string) GeneratorOptions {
	return GeneratorOptions{Theme: "mi-tema-externo", ThemeVariables: vars, ThemeExternal: true}
}

func TestDOCXExternalTheme_XMLContainsThemeValues(t *testing.T) {
	xml := buildDOCXXML(t, docxThemeSample(), externalOpts(externalThemeVars()))

	for _, want := range []string{
		`w:ascii="Palatino Linotype"`,
		`w:ascii="Fira Code"`,
		`w:fill="7A1FA2"`,  // encabezado de tabla
		`w:color="ABCDEF"`, // borde de tabla
		`w:fill="F1E9F7"`,  // fila alterna
		`w:fill="101820"`,  // fondo de código
		`0044CC`,           // enlace
		`AA0011`,           // h1
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("DOCX XML missing %q", want)
		}
	}
	if strings.Contains(xml, "Segoe UI") {
		t.Errorf("external font should replace Segoe UI")
	}
}

// Los bloques especiales de un tema externo usan las variables de alerta, en
// el document.xml real: el texto de info en sus runs y el borde de los demás
// en su barra (el borde izquierdo de la tabla del aviso, como el borde del
// aviso en el HTML; antes era el color del título). Los de un embebido
// conservan los suyos.
func TestDOCXExternalTheme_SpecialBlocksUseAlertVariables(t *testing.T) {
	xml := buildDOCXXML(t, docxThemeSample(), externalOpts(externalThemeVars()))
	if !strings.Contains(xml, `w:val="123ABC"`) {
		t.Errorf("info text color 123ABC missing from document.xml")
	}
	for _, c := range []string{"B45309", "D00D00", "0B8B0B", "6A5ACD"} {
		if !strings.Contains(xml, `<w:left w:val="single" w:sz="18" w:color="`+c+`">`) {
			t.Errorf("special block bar %s missing from document.xml", c)
		}
	}
	// Los colores fijos de antes ya no salen en un tema externo.
	for _, c := range []string{"1F77B4", "FF9800", "F44336", "4CAF50", "9C27B0"} {
		if strings.Contains(xml, c) {
			t.Errorf("hardcoded block color %s still used by an external theme", c)
		}
	}
	// academic sigue con los colores de siempre en la barra (FF9800 es el
	// warning) y professional con los suyos.
	emb := buildDOCXXML(t, docxThemeSample(), GeneratorOptions{Theme: "academic"})
	if !strings.Contains(emb, `w:color="FF9800"`) || strings.Contains(emb, "B45309") {
		t.Errorf("academic special blocks changed")
	}
	pro := buildDOCXXML(t, docxThemeSample(), GeneratorOptions{Theme: "professional"})
	if !strings.Contains(pro, `w:color="B7791F"`) || strings.Contains(pro, "FF9800") {
		t.Errorf("professional special blocks do not use its palette")
	}
}

// Un tema oscuro (texto claro sobre fondo oscuro) no se puede pintar en papel
// blanco: sus colores de texto se descartan y queda professional.
func TestDOCXExternalTheme_DarkThemeStaysReadable(t *testing.T) {
	dark := map[string]string{
		"--doclang-page-bg":            "#1e1e1e",
		"--doclang-text-color":         "#e0e0e0",
		"--doclang-text-light":         "#cccccc",
		"--doclang-h1-color":           "#ffffff",
		"--doclang-h2-color":           "#f0f0f0",
		"--doclang-h3-color":           "#eeeeee",
		"--doclang-h4-color":           "#dddddd",
		"--doclang-link-color":         "#9cdcfe",
		"--doclang-code-inline-color":  "#ce9178",
		"--doclang-table-header-color": "#ffffff",
		"--doclang-table-header-bg":    "#ffffff",
		"--doclang-code-color":         "#101010",
		"--doclang-code-bg":            "#202020",
	}
	pro := GetStyleForTheme("professional", newTestLogger())
	s := styleFromThemeVariables(dark, newTestLogger())
	if s != pro {
		t.Fatalf("dark theme should fall back to professional.\n got: %+v\nwant: %+v", s, pro)
	}
	xml := buildDOCXXML(t, docxThemeSample(), externalOpts(dark))
	for _, bad := range []string{"E0E0E0", "FFFFFF", "F0F0F0", "9CDCFE", "CE9178"} {
		// FFFFFF solo es legítimo como color de encabezado de tabla de professional (sobre 5A67D8).
		if bad == "FFFFFF" {
			continue
		}
		if strings.Contains(xml, `w:val="`+bad+`"`) {
			t.Errorf("light text color %s reached the document", bad)
		}
	}
	for _, c := range []string{pro.TextColor, pro.H1Color, pro.LinkColor} {
		if !strings.Contains(xml, `w:val="`+c+`"`) {
			t.Errorf("professional color %s missing from document", c)
		}
	}
}

// Los títulos de los bloques especiales se pintan sobre papel blanco: los
// colores de alerta de un tema oscuro (claros) se descartan.
func TestDOCXExternalTheme_DarkAlertColorsDropped(t *testing.T) {
	dark := map[string]string{
		"--doclang-page-bg":              "#1a202c",
		"--doclang-text-color":           "#e2e8f0",
		"--doclang-alert-info-color":     "#90cdf4",
		"--doclang-alert-warning-border": "#f6e05e",
		"--doclang-alert-danger-border":  "#fc8181",
		"--doclang-alert-success-border": "#68d391",
		"--doclang-alert-tip-border":     "#d6bcfa",
	}
	pro := GetStyleForTheme("professional", newTestLogger())
	s := styleFromThemeVariables(dark, newTestLogger())
	if s != pro {
		t.Fatalf("dark theme should fall back to professional.\n got: %+v\nwant: %+v", s, pro)
	}
	xml := buildDOCXXML(t, docxThemeSample(), externalOpts(dark))
	for _, bad := range []string{"90CDF4", "F6E05E", "FC8181", "68D391", "D6BCFA", "E2E8F0"} {
		if strings.Contains(xml, bad) {
			t.Errorf("light color %s reached the document", bad)
		}
	}
	for _, c := range []DOCXCallout{pro.CalloutInfo, pro.CalloutWarning, pro.CalloutDanger, pro.CalloutSuccess, pro.CalloutTip} {
		if !strings.Contains(xml, `w:val="`+c.Label+`"`) || !strings.Contains(xml, `w:color="`+c.Bar+`"`) {
			t.Errorf("professional block colors %+v missing", c)
		}
	}
}

// La fila alterna se rechaza si deja ilegible el texto o los enlaces.
func TestDOCXExternalTheme_StripeContrast(t *testing.T) {
	pro := GetStyleForTheme("professional", newTestLogger())
	run := func(text, link, stripe string) string {
		vars := map[string]string{"--doclang-text-color": text, "--doclang-table-stripe-bg": stripe}
		if link != "" {
			vars["--doclang-link-color"] = link
		}
		return styleFromThemeVariables(vars, newTestLogger()).TableStripeBg
	}
	// Sin enlace en el tema (queda el de professional) la franja se mide solo
	// contra el texto.
	if got := run("#2c3e50", "", "#eef2ff"); got != "EEF2FF" {
		t.Errorf("stripe without a themed link was rejected: %s", got)
	}
	// El texto aislado: el enlace (negro) se lee sobre la franja, el texto
	// (#767676, el más claro que acepta el filtro contra blanco) no.
	if contrastRatio(t, "000000", "eeeeee") < 4.5 || contrastRatio(t, "767676", "eeeeee") >= 4.5 {
		t.Fatalf("test colors no longer isolate the text case")
	}
	if got := run("#767676", "#000000", "#eeeeee"); got != pro.TableStripeBg {
		t.Errorf("stripe that hides the text was kept: %s", got)
	}
	// Claro: pasa para texto y enlace.
	if got := run("#000000", "#0044cc", "#f1e9f7"); got != "F1E9F7" {
		t.Errorf("light stripe rejected: %s", got)
	}
	// Oscuro: el texto no se lee.
	if got := run("#222222", "#0044cc", "#222222"); got != pro.TableStripeBg {
		t.Errorf("stripe that hides the text was kept: %s", got)
	}
	// Texto legible pero enlace no: el texto negro da >=4.5 y el enlace no.
	const stripe = "4a6fd8"
	if contrastRatio(t, "000000", stripe) < 4.5 || contrastRatio(t, "0044CC", stripe) >= 4.5 {
		t.Fatalf("test colors no longer isolate the link case")
	}
	if got := run("#000000", "#0044cc", "#"+stripe); got != pro.TableStripeBg {
		t.Errorf("stripe that hides links was kept: %s", got)
	}
}

func TestDOCXExternalTheme_ContrastThresholds(t *testing.T) {
	pro := GetStyleForTheme("professional", newTestLogger())
	cases := []struct {
		name  string
		vars  map[string]string
		field func(DOCXStyle) string
		want  string
	}{
		// 767676 sobre blanco: 4.54, pasa el mínimo de texto.
		{"text 4.5 ok", map[string]string{"--doclang-text-color": "#767676"}, func(s DOCXStyle) string { return s.TextColor }, "767676"},
		// 777777: 4.48, no llega.
		{"text 4.48 fails", map[string]string{"--doclang-text-color": "#777777"}, func(s DOCXStyle) string { return s.TextColor }, pro.TextColor},
		{"link fails", map[string]string{"--doclang-link-color": "#888888"}, func(s DOCXStyle) string { return s.LinkColor }, pro.LinkColor},
		{"inline code fails", map[string]string{"--doclang-code-inline-color": "#888888"}, func(s DOCXStyle) string { return s.CodeInlineColor }, pro.CodeInlineColor},
		// 949494: 3.03, pasa el mínimo de 3 de títulos y texto claro.
		{"h1 3.0 ok", map[string]string{"--doclang-h1-color": "#949494"}, func(s DOCXStyle) string { return s.H1Color }, "949494"},
		{"h4 fails", map[string]string{"--doclang-h4-color": "#aaaaaa"}, func(s DOCXStyle) string { return s.H4Color }, pro.H4Color},
		{"light fails", map[string]string{"--doclang-text-light": "#bbbbbb"}, func(s DOCXStyle) string { return s.TextLightColor }, pro.TextLightColor},
	}
	for _, c := range cases {
		if got := c.field(styleFromThemeVariables(c.vars, newTestLogger())); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

// Fondo y texto se resuelven juntos: si uno falla (inválido, ausente o sin
// contraste entre sí), los dos toman el valor de professional.
func TestDOCXExternalTheme_PairsFallBackTogether(t *testing.T) {
	pro := GetStyleForTheme("professional", newTestLogger())
	cases := []map[string]string{
		{"--doclang-code-bg": "#ffffff"},                                    // texto ausente
		{"--doclang-code-bg": "#ffffff", "--doclang-code-color": "red"},     // texto inválido
		{"--doclang-code-bg": "url(x)", "--doclang-code-color": "#ffffff"},  // fondo inválido
		{"--doclang-code-bg": "#ffffff", "--doclang-code-color": "#fafafa"}, // sin contraste
		{"--doclang-code-color": "#101010"},                                 // fondo ausente
	}
	for i, vars := range cases {
		s := styleFromThemeVariables(vars, newTestLogger())
		if s.CodeBlockBg != pro.CodeBlockBg || s.CodeBlockColor != pro.CodeBlockColor {
			t.Errorf("code case %d: got %s/%s, want professional %s/%s", i, s.CodeBlockBg, s.CodeBlockColor, pro.CodeBlockBg, pro.CodeBlockColor)
		}
		tv := map[string]string{}
		for k, v := range vars {
			tv[strings.Replace(k, "code-bg", "table-header-bg", 1)] = v
			tv[strings.Replace(strings.Replace(k, "code-color", "table-header-color", 1), "code-bg", "table-header-bg", 1)] = v
		}
		s = styleFromThemeVariables(tv, newTestLogger())
		if s.TableHeaderBg != pro.TableHeaderBg || s.TableHeaderColor != pro.TableHeaderColor {
			t.Errorf("table case %d: got %s/%s, want professional %s/%s", i, s.TableHeaderBg, s.TableHeaderColor, pro.TableHeaderBg, pro.TableHeaderColor)
		}
	}
	// Con ambos válidos y contrastados, se toman los del tema.
	s := styleFromThemeVariables(map[string]string{"--doclang-code-bg": "#fafafa", "--doclang-code-color": "#101010"}, newTestLogger())
	if s.CodeBlockBg != "FAFAFA" || s.CodeBlockColor != "101010" {
		t.Errorf("valid pair not applied: %s/%s", s.CodeBlockBg, s.CodeBlockColor)
	}
}

// docxXMLParts devuelve todas las partes XML de un DOCX generado.
func docxXMLParts(t *testing.T, doc *ast.AST, opts GeneratorOptions) map[string]string {
	t.Helper()
	opts.Format = "docx"
	path := filepath.Join(t.TempDir(), "out.docx")
	if err := New(newTestLogger()).Generate(doc, path, opts); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	parts := map[string]string{}
	for _, f := range r.File {
		if !strings.HasSuffix(f.Name, ".xml") && !strings.HasSuffix(f.Name, ".rels") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		parts[f.Name] = string(b)
	}
	return parts
}

var (
	xmlColorAttrRe = regexp.MustCompile(`w:(?:color|fill|val)="([^"]*)"`)
	xmlFontAttrRe  = regexp.MustCompile(`w:(?:ascii|hAnsi|cs|eastAsia)="([^"]*)"`)
)

func TestDOCXExternalTheme_HostileValuesFallBackToProfessional(t *testing.T) {
	pro := GetStyleForTheme("professional", newTestLogger())
	hostile := map[string]string{
		"--doclang-font-main":            `Arial"><w:b/>`,
		"--doclang-code-font":            "url(x)",
		"--doclang-h1-color":             "red; }",
		"--doclang-h2-color":             "url(x)",
		"--doclang-h3-color":             "rgb(1,2,3)",
		"--doclang-h4-color":             "var(--x)",
		"--doclang-text-color":           "red",
		"--doclang-text-light":           `#000"><w:i/>`,
		"--doclang-link-color":           `#000"><w:b/>`,
		"--doclang-code-inline-color":    "#12",
		"--doclang-code-bg":              "#12345",
		"--doclang-code-color":           "#12345678",
		"--doclang-table-header-bg":      "linear-gradient(135deg, #667eea 0%, #764ba2 100%)",
		"--doclang-table-header-color":   "#000",
		"--doclang-table-border":         "#ggg",
		"--doclang-table-stripe-bg":      "red; }",
		"--doclang-alert-info-color":     `#000" w:val="x`,
		"--doclang-alert-warning-border": "url(x)",
		"--doclang-alert-danger-border":  "",
		"--doclang-alert-success-border": "var(--x)",
		"--doclang-alert-tip-border":     "red; }",
		// Los nombres de superficie que el DOCX lee desde el rediseño.
		"--doclang-alert-info-bg":         "var(--x)",
		"--doclang-alert-warning-color":   "rgb(1,2,3)",
		"--doclang-alert-tip-bg":          "linear-gradient(135deg, #667eea 0%, #764ba2 100%)",
		"--doclang-callout-info-bg":       "url(x)",
		"--doclang-callout-info-color":    `#000"><w:b/>`,
		"--doclang-callout-warning-color": `#000" w:val="x`,
		"--doclang-callout-danger-border": "red; }",
		"--doclang-callout-success-bg":    "#ggg",
		"--doclang-callout-tip-border":    "var(--x)",
		"--doclang-blockquote-bg":         "#ggg",
		"--doclang-blockquote-color":      "url(x)",
		"--doclang-blockquote-border":     `#000"><w:b/>`,
		"--doclang-quote-bg":              "red; }",
		"--doclang-quote-color":           "var(--x)",
		"--doclang-quote-border":          "rgb(1,2,3)",
		"--doclang-table-header-rule":     `#000" w:val="x`,
	}
	if s := styleFromThemeVariables(hostile, newTestLogger()); s != pro {
		t.Fatalf("hostile values must fall back to professional.\n got: %+v\nwant: %+v", s, pro)
	}

	proParts := docxXMLParts(t, docxThemeSample(), GeneratorOptions{Theme: "professional"})
	parts := docxXMLParts(t, docxThemeSample(), externalOpts(hostile))
	// Referencia: un tema externo que no define ninguna variable conocida.
	blank := docxXMLParts(t, docxThemeSample(), externalOpts(map[string]string{"--doclang-unknown": "x"}))
	knownFonts := map[string]bool{}
	for _, xmlText := range proParts {
		for _, m := range xmlFontAttrRe.FindAllStringSubmatch(xmlText, -1) {
			knownFonts[m[1]] = true
		}
	}
	if _, ok := parts["word/numbering.xml"]; !ok {
		t.Fatal("sample must produce word/numbering.xml (lists)")
	}
	for name, xmlText := range parts {
		for _, bad := range []string{"red; }", "url(x)", `Arial"`, "<w:b/>Arial", "rgb(1,2,3)", "var(--x)", "linear-gradient", "#ggg", `w:val="x`} {
			if strings.Contains(xmlText, bad) {
				t.Errorf("%s: hostile value %q reached the XML", name, bad)
			}
		}
		// Todo atributo de color es hex de 6 dígitos (o "auto"/valor de enumeración de Word).
		for _, m := range xmlColorAttrRe.FindAllStringSubmatch(xmlText, -1) {
			if v := m[1]; strings.ContainsAny(v, `<>";{}()`) {
				t.Errorf("%s: suspicious attribute value %q", name, v)
			}
		}
		// Toda fuente es una de las de professional.
		for _, m := range xmlFontAttrRe.FindAllStringSubmatch(xmlText, -1) {
			if v := m[1]; !knownFonts[v] {
				t.Errorf("%s: unexpected font %q", name, v)
			}
		}
	}
	// El resultado es el mismo que sin ninguna variable (professional), parte por parte.
	for _, part := range []string{"word/document.xml", "word/numbering.xml"} {
		if parts[part] != blank[part] {
			t.Errorf("%s differs from the output of a theme with no usable variables", part)
		}
	}
}

func TestSanitizeThemeColor(t *testing.T) {
	ok := map[string]string{"#abc": "AABBCC", "#AbCdEf": "ABCDEF", " #000 ": "000000", "#FFFFFF": "FFFFFF"}
	for in, want := range ok {
		if got, valid := sanitizeThemeColor(in); !valid || got != want {
			t.Errorf("sanitizeThemeColor(%q) = %q,%v want %q", in, got, valid, want)
		}
	}
	for _, in := range []string{"", "red", "#", "#ab", "#abcd", "#abcde", "#abcdeff", "#abcdef00", "abcdef", "rgb(0,0,0)", "var(--a)", "url(x)", "#ggg", "red; }"} {
		if got, valid := sanitizeThemeColor(in); valid {
			t.Errorf("sanitizeThemeColor(%q) accepted as %q", in, got)
		}
	}
}

func TestSanitizeThemeFont(t *testing.T) {
	ok := map[string]string{
		"'Segoe UI', sans-serif":    "Segoe UI",
		`"Fira Code", monospace`:    "Fira Code",
		"Georgia":                   "Georgia",
		"'Foo, Bar', serif":         "", // coma dentro de comillas: "Foo, Bar" no es válido
		"Source-Sans 3, sans-serif": "Source-Sans 3",
	}
	for in, want := range ok {
		got, valid := sanitizeThemeFont(in)
		if want == "" {
			if valid {
				t.Errorf("sanitizeThemeFont(%q) accepted as %q", in, got)
			}
			continue
		}
		if !valid || got != want {
			t.Errorf("sanitizeThemeFont(%q) = %q,%v want %q", in, got, valid, want)
		}
	}
	// La primera familia no genérica gana.
	for in, want := range map[string]string{
		"system-ui, 'Inter', sans-serif":                        "Inter",
		"-apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto": "Segoe UI",
	} {
		if got, valid := sanitizeThemeFont(in); !valid || got != want {
			t.Errorf("sanitizeThemeFont(%q) = %q,%v want %q", in, got, valid, want)
		}
	}
	// Un nombre inválido se salta y se sigue con el siguiente; los emoji y las
	// ui-* no se usan; el stack por defecto de Tailwind v3 da Segoe UI.
	for in, want := range map[string]string{
		"'游ゴシック体', YuGothic, sans-serif": "YuGothic",
		".AppleSystemUIFont, 'Segoe UI'": "Segoe UI",
		"Arial<w:b/>, Georgia":           "Georgia",
		"ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, 'Noto Sans', sans-serif, 'Apple Color Emoji', 'Segoe UI Emoji', 'Segoe UI Symbol', 'Noto Color Emoji'": "Segoe UI",
		"ui-serif, ui-monospace, ui-rounded, 'Apple Color Emoji', 'Noto Color Emoji', Emoji, Cambria":                                                                                                                     "Cambria",
	} {
		if got, valid := sanitizeThemeFont(in); !valid || got != want {
			t.Errorf("sanitizeThemeFont(%q) = %q,%v want %q", in, got, valid, want)
		}
	}
	for _, in := range []string{"", "''", "sans-serif", "system-ui, serif", "Café", `Arial"><w:b/>`, "url(x)", "A;B", "a<b", "system-ui, A;B", "'Apple Color Emoji', 'Segoe UI Symbol'", "ui-sans-serif, ui-rounded", strings.Repeat("a", 65)} {
		if got, valid := sanitizeThemeFont(in); valid {
			t.Errorf("sanitizeThemeFont(%q) accepted as %q", in, got)
		}
	}
	if _, valid := sanitizeThemeFont(strings.Repeat("a", 64)); !valid {
		t.Errorf("64-char name should be accepted")
	}
}
