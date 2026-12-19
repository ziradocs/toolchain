// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"fmt"
	"image/png"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

func TestDOCXPageSize(t *testing.T) {
	doc := parseDocLang(t, "# Report\n\nContent.\n")
	for _, tc := range []struct {
		name string
		page *ast.PageConfig
		want domain.PageSize
	}{
		{"default", nil, domain.PageSizeA4},
		{"margins-only", &ast.PageConfig{Margins: &ast.PageMargins{Left: "2in"}}, domain.PageSizeA4},
		{"invalid", &ast.PageConfig{Size: "unknown"}, domain.PageSizeA4},
		{"a4", &ast.PageConfig{Size: "A4"}, domain.PageSizeA4},
		{"letter", &ast.PageConfig{Size: " LeTtEr "}, domain.PageSizeLetter},
		{"legal", &ast.PageConfig{Size: "Legal"}, domain.PageSizeLegal},
		{"a3", &ast.PageConfig{Size: "A3"}, domain.PageSizeA3},
		{"a5", &ast.PageConfig{Size: "A5"}, domain.PageSize{Width: 8391, Height: 11906}},
		{"tabloid", &ast.PageConfig{Size: "Tabloid"}, domain.PageSize{Width: 15840, Height: 24480}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts, _ := docxPackage(t, doc, GeneratorOptions{Page: tc.page})
			want := fmt.Sprintf(`<w:pgSz w:w="%d" w:h="%d">`, tc.want.Width, tc.want.Height)
			if !strings.Contains(string(parts["word/document.xml"]), want) {
				t.Errorf("document.xml missing %s", want)
			}
		})
	}
}

func TestDOCXLetterUsesPaperWidthForMarginsAndTable(t *testing.T) {
	const source = "# Report\n\n| Area | Result |\n| --- | --- |\n| Receiving | Ready |\n"
	opts := externalOpts(map[string]string{
		"--doclang-print-page-margin": "0.5in",
		"--doclang-print-padding":     "0 10%",
	})
	opts.Page = &ast.PageConfig{Size: "Letter", Margins: &ast.PageMargins{Left: "2in"}}
	doc, _ := generateDocxFromSource(t, source, opts)

	// El 10 % de la hoja Carta menos los dos márgenes de 720 es 1080 twips.
	// El margen del front matter se usa en PDF.
	const side = 720 + 1080
	for _, name := range []string{"left", "right"} {
		want := fmt.Sprintf(`w:%s="%d"`, name, side)
		if !strings.Contains(doc, want) {
			t.Errorf("document.xml missing %s", want)
		}
	}
	tables := docxDataTables(doc)
	if len(tables) != 1 {
		t.Fatalf("got %d data tables, want one", len(tables))
	}
	if got, want := sumInts(tables[0].grid), domain.PageSizeLetter.Width-2*side; got != want {
		t.Errorf("table width = %d twips, want %d", got, want)
	}
}

func TestThemeDOCXMarginsPreserveContentAreaOnLetter(t *testing.T) {
	for _, raw := range []string{
		"5.55in 0.5in 5.55in", // cabe en A4, pero excede el alto de Carta
		"5.4999in 0.5in",      // al redondear los márgenes se pierde toda la altura
	} {
		t.Run(raw, func(t *testing.T) {
			vars := map[string]string{
				"--doclang-print-page-margin": raw,
				"--doclang-print-padding":     "0",
			}
			const fallback = 576 // 0.4in
			if got, want := themeDOCXMargins(vars, 11, domain.PageSizeLetter, util.NewNoop()), [4]int{fallback, fallback, fallback, fallback}; got != want {
				t.Errorf("Letter margins = %v, want %v", got, want)
			}
		})
	}
}

func TestDOCXLetterWatermarkUsesPaperSize(t *testing.T) {
	doc := parseDocLang(t, "# Report\n\nContent.\n")
	parts, _ := docxPackage(t, doc, GeneratorOptions{
		Page:      &ast.PageConfig{Size: "Letter"},
		Watermark: &ast.WatermarkConfig{Enabled: true, Text: "Draft"},
	})
	// En el documento de prueba solo la marca de agua usa un PNG.
	for name, data := range parts {
		if !strings.HasPrefix(name, "word/media/") || !strings.HasSuffix(name, ".png") {
			continue
		}
		img, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		// Carta (8.5 × 11 in) rasterizada a 150 DPI.
		if img.Width != 1275 || img.Height != 1650 {
			t.Errorf("Letter watermark = %d×%d px, want 1275×1650", img.Width, img.Height)
		}
		return
	}
	t.Fatal("no watermark PNG in the DOCX package")
}

// TestDOCXDefaultPageSize: page.size reconocido > DefaultPageSize
// (--default-page-size) > A4, en el w:pgSz del DOCX.
func TestDOCXDefaultPageSize(t *testing.T) {
	doc := parseDocLang(t, "# Report\n\nContent.\n")
	for _, tc := range []struct {
		name        string
		page        *ast.PageConfig
		defaultSize string
		want        domain.PageSize
	}{
		{"nil, Letter", nil, "Letter", domain.PageSizeLetter},
		{"nil, A4", nil, "A4", domain.PageSizeA4},
		{"margins only, Letter", &ast.PageConfig{Margins: &ast.PageMargins{Left: "2in"}}, "Letter", domain.PageSizeLetter},
		{"A4 wins over Letter", &ast.PageConfig{Size: "A4"}, "Letter", domain.PageSizeA4},
		{"Legal wins over Letter", &ast.PageConfig{Size: "Legal"}, "Letter", domain.PageSizeLegal},
		{"Letter wins over A4", &ast.PageConfig{Size: "Letter"}, "A4", domain.PageSizeLetter},
		{"unrecognized, Letter", &ast.PageConfig{Size: "unknown"}, "Letter", domain.PageSizeLetter},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts, _ := docxPackage(t, doc, GeneratorOptions{Page: tc.page, DefaultPageSize: tc.defaultSize})
			want := fmt.Sprintf(`<w:pgSz w:w="%d" w:h="%d">`, tc.want.Width, tc.want.Height)
			if !strings.Contains(string(parts["word/document.xml"]), want) {
				t.Errorf("document.xml missing %s", want)
			}
		})
	}
}
