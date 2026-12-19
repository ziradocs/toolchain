// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer/chromium"
	"go.ziradocs.com/core/v2/util"
)

// TestResolvePDFOptions_Nil covers the "document has no opinion" case: a nil
// PageConfig must resolve to exactly chromium.DefaultPDFOptions(), untouched.
func TestResolvePDFOptions_Nil(t *testing.T) {
	logger := newTestLogger()

	got := resolvePDFOptions(nil, "", nil, logger)
	want := chromium.DefaultPDFOptions()

	if got != want {
		t.Errorf("resolvePDFOptions(nil) = %+v, want %+v (DefaultPDFOptions untouched)", got, want)
	}
	if len(logger.warns) != 0 {
		t.Errorf("expected no warnings for a nil PageConfig, got: %v", logger.warns)
	}
}

// TestResolvePDFOptions_Size covers a recognized paper size overriding only
// the paper dimensions — margins/landscape/scale must stay at their
// DefaultPDFOptions() values.
func TestResolvePDFOptions_Size(t *testing.T) {
	logger := newTestLogger()

	got := resolvePDFOptions(&ast.PageConfig{Size: "Letter"}, "", nil, logger)

	if got.PaperWidth != 8.5 || got.PaperHeight != 11 {
		t.Errorf("PaperWidth/PaperHeight = %v/%v, want 8.5/11 for Letter", got.PaperWidth, got.PaperHeight)
	}
	def := chromium.DefaultPDFOptions()
	if got.MarginTop != def.MarginTop || got.MarginBottom != def.MarginBottom {
		t.Errorf("margins should stay at the default when only size is declared, got %+v", got)
	}
	if len(logger.warns) != 0 {
		t.Errorf("expected no warnings for a recognized size, got: %v", logger.warns)
	}
}

// TestResolvePDFOptions_UnknownSizeWarnsAndKeepsDefault covers the
// documented fallback: an unrecognized page.size (already conserved
// verbatim and warned about once at parse time, FRONT006) must not fail
// PDF generation — it falls back to the default (A4) with its own warning.
func TestResolvePDFOptions_UnknownSizeWarnsAndKeepsDefault(t *testing.T) {
	logger := newTestLogger()

	got := resolvePDFOptions(&ast.PageConfig{Size: "Carta"}, "", nil, logger)
	def := chromium.DefaultPDFOptions()

	if got.PaperWidth != def.PaperWidth || got.PaperHeight != def.PaperHeight {
		t.Errorf("expected the default A4 dimensions for an unrecognized size, got %+v", got)
	}
	if len(logger.warns) != 1 {
		t.Fatalf("expected exactly 1 warning for an unrecognized page.size, got: %v", logger.warns)
	}
}

// TestResolvePDFOptions_MarginsAllSides covers a fully-declared per-side
// margins map overriding every side.
func TestResolvePDFOptions_MarginsAllSides(t *testing.T) {
	logger := newTestLogger()

	got := resolvePDFOptions(&ast.PageConfig{
		Margins: &ast.PageMargins{Top: "1in", Right: "2in", Bottom: "3in", Left: "4in"},
	}, "", nil, logger)

	if got.MarginTop != 1 || got.MarginRight != 2 || got.MarginBottom != 3 || got.MarginLeft != 4 {
		t.Errorf("margins = %+v, want top=1 right=2 bottom=3 left=4", got)
	}
	if len(logger.warns) != 0 {
		t.Errorf("expected no warnings for well-formed margins, got: %v", logger.warns)
	}
}

// TestResolvePDFOptions_MarginsPartialSideKeepsDefaultForOthers covers the
// trap called out in the plan: cdproto's margin fields are float64 WITHOUT
// omitempty, so an "unset = 0" internal representation would turn an
// undeclared side into a real zero-margin instruction. An undeclared side
// (empty string, the per-side map's shape for "not declared") must instead
// keep chromium.DefaultPDFOptions()'s 0.4in, not become 0.
func TestResolvePDFOptions_MarginsPartialSideKeepsDefaultForOthers(t *testing.T) {
	logger := newTestLogger()
	def := chromium.DefaultPDFOptions()

	got := resolvePDFOptions(&ast.PageConfig{
		Margins: &ast.PageMargins{Top: "1in"},
	}, "", nil, logger)

	if got.MarginTop != 1 {
		t.Errorf("MarginTop = %v, want 1 (declared)", got.MarginTop)
	}
	if got.MarginRight != def.MarginRight || got.MarginBottom != def.MarginBottom || got.MarginLeft != def.MarginLeft {
		t.Errorf("undeclared sides should keep the 0.4in default, not become 0, got %+v", got)
	}
}

// TestResolvePDFOptions_UnrecognizedMarginUnitWarnsAndKeepsDefault mirrors
// TestResolvePDFOptions_UnknownSizeWarnsAndKeepsDefault for a margin side.
func TestResolvePDFOptions_UnrecognizedMarginUnitWarnsAndKeepsDefault(t *testing.T) {
	logger := newTestLogger()
	def := chromium.DefaultPDFOptions()

	got := resolvePDFOptions(&ast.PageConfig{
		Margins: &ast.PageMargins{Top: "5furlongs"},
	}, "", nil, logger)

	if got.MarginTop != def.MarginTop {
		t.Errorf("MarginTop = %v, want the 0.4in default for an unrecognized unit", got.MarginTop)
	}
	if len(logger.warns) != 1 {
		t.Fatalf("expected exactly 1 warning for an unrecognized margin unit, got: %v", logger.warns)
	}
}

// TestResolvePDFOptions_PreservesHeaderFooterAndScaleFields covers the other
// trap called out in the plan: resolvePDFOptions must start from
// chromium.DefaultPDFOptions() and only ever override PaperWidth/
// PaperHeight/Margin* — never reset DisplayHeaderFooter/HeaderTemplate/
// FooterTemplate/Scale, which pdf.go sets separately after this call.
func TestResolvePDFOptions_PreservesScaleField(t *testing.T) {
	logger := newTestLogger()

	got := resolvePDFOptions(&ast.PageConfig{Size: "A4", Margins: &ast.PageMargins{Top: "1in"}}, "", nil, logger)
	def := chromium.DefaultPDFOptions()

	if got.Scale != def.Scale {
		t.Errorf("Scale = %v, want the untouched default %v", got.Scale, def.Scale)
	}
}

// Los márgenes del tema (--doclang-print-page-margin) siguen el atajo margin
// de CSS: de una a cuatro longitudes.
func TestResolvePDFOptions_ThemeMarginShorthand(t *testing.T) {
	const mm = 1 / 25.4
	cases := []struct {
		raw  string
		want [4]float64 // arriba, derecha, abajo, izquierda
	}{
		{"20mm", [4]float64{20 * mm, 20 * mm, 20 * mm, 20 * mm}},
		{"20mm 24mm", [4]float64{20 * mm, 24 * mm, 20 * mm, 24 * mm}},
		{"1in 0.5in 2in", [4]float64{1, 0.5, 2, 0.5}},
		{"20mm 22mm 18mm 24mm", [4]float64{20 * mm, 22 * mm, 18 * mm, 24 * mm}},
		{"0 1in", [4]float64{0, 1, 0, 1}},
	}
	for _, c := range cases {
		logger := newTestLogger()
		got := resolvePDFOptions(nil, "", map[string]string{"--doclang-print-page-margin": c.raw}, logger)
		sides := [4]float64{got.MarginTop, got.MarginRight, got.MarginBottom, got.MarginLeft}
		for i := range sides {
			if !near(sides[i], c.want[i]) {
				t.Errorf("%q: márgenes %v, want %v", c.raw, sides, c.want)
				break
			}
		}
		if len(logger.warns) != 0 {
			t.Errorf("%q: avisos inesperados %v", c.raw, logger.warns)
		}
	}
}

// Un valor que no se entiende se avisa una vez y quedan los márgenes por
// defecto, los cuatro.
func TestResolvePDFOptions_InvalidThemeMarginWarnsAndKeepsDefault(t *testing.T) {
	def := chromium.DefaultPDFOptions()
	for _, raw := range []string{"", "auto", "20mm 5furlongs", "1in 1in 1in 1in 1in", "-5mm", "20"} {
		logger := newTestLogger()
		got := resolvePDFOptions(nil, "", map[string]string{"--doclang-print-page-margin": raw}, logger)
		if got != def {
			t.Errorf("%q: %+v, want los márgenes por defecto", raw, got)
		}
		if len(logger.warns) != 1 {
			t.Errorf("%q: want un aviso, hubo %v", raw, logger.warns)
		}
	}
}

// Un cero vale sin unidad (0, 0.0) y con ella (0mm, 0in), como en CSS.
func TestResolvePDFOptions_ThemeMarginZeroForms(t *testing.T) {
	for _, raw := range []string{"0", "0.0", "0mm", "0 0.0 0mm 0in"} {
		logger := newTestLogger()
		got := resolvePDFOptions(nil, "", map[string]string{"--doclang-print-page-margin": raw}, logger)
		if got.MarginTop != 0 || got.MarginRight != 0 || got.MarginBottom != 0 || got.MarginLeft != 0 || len(logger.warns) != 0 {
			t.Errorf("%q: %+v, avisos %v; want márgenes en cero sin aviso", raw, got, logger.warns)
		}
	}
}

// Un margen del tema que deja el papel resuelto sin área de contenido
// (izquierda más derecha, o arriba más abajo, igual o mayor que el papel) se
// avisa y se ignora. El papel es el del front matter si lo declara. Al
// front matter no se le aplica esta regla.
func TestResolvePDFOptions_ThemeMarginWithoutContentArea(t *testing.T) {
	def := chromium.DefaultPDFOptions()
	cases := []struct {
		raw  string
		page *ast.PageConfig
	}{
		{"0.5in 4.25in", nil},                           // 8.5in de ancho: A4 mide 8.27in
		{"150mm 10mm", nil},                             // 300mm de alto: A4 mide 297mm
		{"1in 4.25in", &ast.PageConfig{Size: "Letter"}}, // 8.5in, justo el ancho de Letter
	}
	for _, c := range cases {
		logger := newTestLogger()
		got := resolvePDFOptions(c.page, "", map[string]string{"--doclang-print-page-margin": c.raw}, logger)
		want := def
		if c.page != nil {
			want.PaperWidth, want.PaperHeight = got.PaperWidth, got.PaperHeight
		}
		if got != want || len(logger.warns) != 1 {
			t.Errorf("%q: %+v, avisos %v; want los márgenes por defecto y un aviso", c.raw, got, logger.warns)
		}
	}
	// Casi todo el papel, pero con área: se aplica.
	got := resolvePDFOptions(nil, "", map[string]string{"--doclang-print-page-margin": "1in 4in"}, newTestLogger())
	if !near(got.MarginLeft, 4) || !near(got.MarginRight, 4) {
		t.Errorf("1in 4in: izquierda %v, derecha %v; want 4 y 4", got.MarginLeft, got.MarginRight)
	}
	// page.margins del front matter no pasa por esta regla.
	got = resolvePDFOptions(&ast.PageConfig{Margins: &ast.PageMargins{Left: "5in", Right: "5in"}}, "", nil, newTestLogger())
	if !near(got.MarginLeft, 5) || !near(got.MarginRight, 5) {
		t.Errorf("front matter 5in y 5in: %v y %v, no debe cambiar", got.MarginLeft, got.MarginRight)
	}
}

// page.margins del front matter gana sobre el tema, lado por lado: el lado
// que el front matter no declara conserva el del tema.
func TestResolvePDFOptions_FrontMatterMarginsWinOverTheme(t *testing.T) {
	theme := map[string]string{"--doclang-print-page-margin": "1in 2in"}
	got := resolvePDFOptions(&ast.PageConfig{Margins: &ast.PageMargins{Top: "0.5in", Left: "0.25in"}}, "", theme, newTestLogger())
	if !near(got.MarginTop, 0.5) || !near(got.MarginLeft, 0.25) {
		t.Errorf("front matter: arriba %v, izquierda %v; want 0.5 y 0.25", got.MarginTop, got.MarginLeft)
	}
	if !near(got.MarginBottom, 1) || !near(got.MarginRight, 2) {
		t.Errorf("tema: abajo %v, derecha %v; want 1 y 2", got.MarginBottom, got.MarginRight)
	}
}

var pdfPageRe = regexp.MustCompile(`/Type\s*/Page[^s]`)

// Un tema externo con la variable la aplica al PDF de verdad (Chromium): con
// márgenes de 3in el mismo texto ocupa más páginas que con los de siempre.
// El front matter, con page.margins, vuelve a los de siempre.
func TestPDF_ThemePageMarginApplied(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	body := strings.Repeat("Un párrafo de relleno para llenar varias páginas del documento.\n\n", 120)
	pages := func(src string, vars map[string]string) int {
		t.Helper()
		out := filepath.Join(t.TempDir(), "out.pdf")
		opts := GeneratorOptions{Format: "pdf", ThemeVariables: vars, ThemeExternal: vars != nil}
		doc := parseDocLang(t, src)
		if doc.FrontMatter != nil {
			opts.Page = doc.FrontMatter.Page
		}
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
		return len(pdfPageRe.FindAll(data, -1))
	}
	src := "# Relleno\n\n" + body
	wide := map[string]string{"--doclang-print-page-margin": "3in"}
	plain, themed := pages(src, nil), pages(src, wide)
	if plain == 0 || themed <= plain {
		t.Errorf("páginas con los márgenes de siempre %d, con 3in del tema %d: want más con el tema", plain, themed)
	}
	fm := "---\ntitle: Relleno\npage:\n  margins: 0.4in\n---\n\n" + src
	if got := pages(fm, wide); got != plain {
		t.Errorf("page.margins del front matter no ganó sobre el tema: %d páginas, want %d", got, plain)
	}
}

// TestResolvePDFOptions_DefaultPageSize: page.size reconocido > defaultSize
// (--default-page-size) > A4 de DefaultPDFOptions. Un page.size que no se
// reconoce cae a defaultSize y avisa.
func TestResolvePDFOptions_DefaultPageSize(t *testing.T) {
	def := chromium.DefaultPDFOptions()
	a4W, a4H, _ := util.PaperSizeInches("A4")
	for _, tc := range []struct {
		name        string
		page        *ast.PageConfig
		defaultSize string
		w, h        float64
		warns       bool
	}{
		{"nil, no default", nil, "", def.PaperWidth, def.PaperHeight, false},
		{"nil, Letter", nil, "Letter", 8.5, 11, false},
		{"margins only, Letter", &ast.PageConfig{Margins: &ast.PageMargins{Top: "1in"}}, "Letter", 8.5, 11, false},
		{"A4 wins over Letter", &ast.PageConfig{Size: "A4"}, "Letter", a4W, a4H, false},
		{"Letter wins over A4", &ast.PageConfig{Size: "letter"}, "A4", 8.5, 11, false},
		{"unrecognized, Letter", &ast.PageConfig{Size: "Carta"}, "Letter", 8.5, 11, true},
		{"unrecognized, no default", &ast.PageConfig{Size: "Carta"}, "", def.PaperWidth, def.PaperHeight, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logger := newTestLogger()
			got := resolvePDFOptions(tc.page, tc.defaultSize, nil, logger)
			if got.PaperWidth != tc.w || got.PaperHeight != tc.h {
				t.Errorf("paper = %v × %v, want %v × %v", got.PaperWidth, got.PaperHeight, tc.w, tc.h)
			}
			if warned := len(logger.warns) > 0; warned != tc.warns {
				t.Errorf("warnings = %v, want warning: %v", logger.warns, tc.warns)
			}
		})
	}
}
