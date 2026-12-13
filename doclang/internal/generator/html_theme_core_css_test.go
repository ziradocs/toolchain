// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"strings"
	"testing"
)

// doclang anuncia en el README y en StandardVariables los pesos del título y
// de h2 a h4 y la regla de cierre de tabla; el CSS que los lee vive en core
// (document_html.go). Esta prueba ata doclang a un core que los dibuja:
// contra un core anterior a esas reglas falla, y así un binario no anuncia
// variables que su HTML ignora.
func TestHTML_ThemeWeightsAndTableBottomRuleReachCoreCSS(t *testing.T) {
	vars := map[string]string{
		"--doclang-text-color":        "#1f2937",
		"--doclang-h2-weight":         "400",
		"--doclang-title-weight":      "400",
		"--doclang-table-bottom-rule": "#1f2937",
	}
	src := "---\ntitle: Informe\n---\n\n# Uno\n\n## Dos\n\n| A | B |\n|---|---|\n| 1 | 2 |\n"
	page := staticHTML(t, src, GeneratorOptions{Theme: "tema-externo", ThemeVariables: vars, ThemeExternal: true})
	for _, want := range []string{
		"--doclang-table-bottom-rule: #1f2937;",
		"--doclang-h2-weight: 400;",
		"--doclang-title-weight: 400;",
		"table { box-shadow: 0 1.5px 0 var(--doclang-table-bottom-rule); }",
		"font-weight: var(--doclang-title-weight, 700);",
		"font-weight: var(--doclang-h2-weight, 600);",
		"font-weight: var(--doclang-h3-weight, 600);",
		"font-weight: var(--doclang-h4-weight, 600);",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("el HTML no trae %q", want)
		}
	}
}
