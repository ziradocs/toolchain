// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/renderer"
)

const optInSource = `---
title: "Informe"
---

# Informe

Texto.

## Detalle

| A | B |
|---|---|
| 1 | 2 |

### Nota

#### Aparte

Fin.
`

const bottomRule = `table { box-shadow: 0 1.5px 0 var(--doclang-table-bottom-rule); }`

// Los pesos del título y de h2 a h4 son var() con el literal de antes como
// respaldo, en la regla de la hoja principal (como --doclang-h1-weight): un
// tema que no los define dibuja igual, y funcionan también desde CSS propio.
func TestDocumentHeadingWeights_VarWithFallbackInMainSheet(t *testing.T) {
	page := layoutHTML(t, parseLayout(t, optInSource), renderer.DocumentHTMLOptions{})
	for _, want := range []string{
		"font-weight: var(--doclang-h1-weight, 700);",
		"color: var(--doclang-h2-color, #2d3748);\n            font-weight: var(--doclang-h2-weight, 600);",
		"color: var(--doclang-h3-color, #4a5568);\n            font-weight: var(--doclang-h3-weight, 600);",
		"color: var(--doclang-h4-color, #718096);\n            font-weight: var(--doclang-h4-weight, 600);",
		"font-size: var(--doclang-title-size, 2.5em);\n            font-weight: var(--doclang-title-weight, 700);",
	} {
		if n := strings.Count(page, want); n != 1 {
			t.Errorf("la hoja principal trae %d veces:\n%s", n, want)
		}
	}
	// El título del índice conserva su peso fijo.
	at := strings.Index(page, ".toc h2 {")
	if at < 0 {
		t.Fatal("no hay regla .toc h2")
	}
	toc := page[at:]
	toc = toc[:strings.Index(toc, "}")]
	if !strings.Contains(toc, "font-weight: 600;") {
		t.Errorf(".toc h2 cambió de peso:\n%s", toc)
	}
}

// La regla de cierre sale solo si el tema le da un color a
// --doclang-table-bottom-rule; sin la variable, con un valor vacío, una lista
// de sombra o un valor que el saneador rechaza, no hay regla.
func TestDocumentTableBottomRule_OnlyForAColor(t *testing.T) {
	for _, tc := range []struct {
		value string
		rule  bool
	}{
		{"#1f2937", true},
		{"#123", true},
		{"#11223380", true},
		{"navy", true},
		{" RebeccaPurple ", true},
		{"transparent", true},
		{"currentColor", true},
		{"rgb(31 41 55)", true},
		{"rgba(31, 41, 55, 0.5)", true},
		{"hsl(210 20% 30%)", true},
		{"oklch(0.4 0.05 250)", true},
		{"hwb(0 0% 0%)", true},
		{"lab(50 40 30)", true},
		{"rgb(0 0 0 / 0)", true},
		{"hsl(0, 100%, 50%)", true},
		{"var(--doclang-text-color)", true},
		{"var(--x)", true},
		{"var(--x, #333)", true},
		{"var(--x, var(--y, navy))", true},
		{"", false},
		{"   ", false},
		{"4px red", false},
		{"red inset", false},
		{"red, 0 0 9px blue", false},
		{"rgb(0 0 0) inset", false},
		{"var(--x) 4px", false},
		{"var(--x, 4px red)", false},
		{"var(--x, var(--y, red inset))", false},
		{"var(--x,)", false}, // respaldo vacío: el navegador la dibuja en currentcolor
		{"var(x)", false},
		{"hsv(0 100% 100%)", false},    // csscolorparser la lee; CSS no la tiene
		{"hsva(0 100% 100% 1)", false}, // ídem
		{"rgb(0 0 0 0)", false},        // cuatro componentes sin "/": el navegador la descarta
		{"rgb(255 0 0 1)", false},
		{"hwb(0, 0%, 0%)", false},
		{"color(srgb 1 0 0)", false},
		{"red !important", false},
		{"1f2937", false},
		{"notacolor", false},
		{"linear-gradient(red, blue)", false},
		{"red; } body { color: red", false}, // el saneador lo rechaza
		{"url(x", false},                    // el saneador lo rechaza
	} {
		vars := map[string]string{"--doclang-table-bottom-rule": tc.value}
		page := layoutHTML(t, parseLayout(t, optInSource), renderer.DocumentHTMLOptions{ThemeVariables: vars})
		want := 0
		if tc.rule {
			want = 1
		}
		if got := strings.Count(page, bottomRule); got != want {
			t.Errorf("%q: la regla sale %d veces, want %d", tc.value, got, want)
		}
	}
}

// Sin la variable no hay regla, con o sin visor.
func TestDocumentTableBottomRule_AbsentWithoutVariable(t *testing.T) {
	builtinLike := map[string]string{
		"--doclang-h1-weight":         "700",
		"--doclang-table-header-rule": "#9aa3af",
		"--doclang-table-border":      "#d9dee5",
	}
	for _, vars := range []map[string]string{nil, builtinLike} {
		for _, viewer := range []bool{false, true} {
			page := layoutHTML(t, parseLayout(t, optInSource), renderer.DocumentHTMLOptions{ThemeVariables: vars, InteractiveViewer: viewer, TOC: viewer})
			if strings.Contains(page, "box-shadow: 0 1.5px 0") {
				t.Errorf("vars=%v viewer=%v: salió la regla de cierre sin la variable", vars != nil, viewer)
			}
		}
	}
}

// La regla va después de la hoja principal y antes del CSS del visor y del
// CustomCSS; el modo oscuro del visor le da su propio color, como a la
// regla del encabezado.
func TestDocumentTableBottomRule_OrderAndDarkMode(t *testing.T) {
	const custom = "table { box-shadow: none; }"
	for _, viewer := range []bool{false, true} {
		page := layoutHTML(t, parseLayout(t, optInSource), renderer.DocumentHTMLOptions{
			ThemeVariables:    map[string]string{"--doclang-table-bottom-rule": "#1f2937"},
			InteractiveViewer: viewer, TOC: viewer, CustomCSS: custom,
		})
		at := strings.Index(page, bottomRule)
		if at < 0 {
			t.Fatalf("viewer=%v: no salió la regla", viewer)
		}
		if main := strings.Index(page, "@media screen and (max-width: 768px)"); main < 0 || main > at {
			t.Errorf("viewer=%v: la regla va antes de la hoja principal", viewer)
		}
		if c := strings.Index(page, custom); c < at {
			t.Errorf("viewer=%v: la regla va después del CustomCSS", viewer)
		}
		if !viewer {
			continue
		}
		dark := strings.Index(page, `html[data-theme="dark"] {`)
		if dark < at {
			t.Fatalf("el bloque oscuro del visor no va después de la regla")
		}
		block := page[dark:]
		block = block[:strings.Index(block, "}")]
		if !strings.Contains(block, "--doclang-table-header-rule: #6b7280;") || !strings.Contains(block, "--doclang-table-bottom-rule: #6b7280;") {
			t.Errorf("el modo oscuro no le da color a la regla de cierre:\n%s", block)
		}
	}
}
