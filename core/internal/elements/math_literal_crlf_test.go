// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

// Con math-source-v1, un bloque $$ de una fuente CRLF se lee como su versión
// LF: el "\r" de una línea que abre o cierra el bloque es del final de la
// línea ("k: 5 $$\r" cierra, "$$x$$\r" es una fórmula de una línea, "$$\r"
// abre sin contenido), una línea con texto conserva su "\r" y una línea en
// blanco no lo conserva. Antes "k: 5 $$\r" no cerraba y el documento daba
// "literal math requires a closing delimiter" (#566).
//
// Las entradas del parser ya leen los finales de línea como LF
// (lineend.ToLF), así que a MathParser solo le llega un "\r" al final de una
// línea si es el último del archivo, sin "\n" después. Esta prueba fija lo
// que MathParser hace con él por su cuenta.
func TestMathParserLiteralCRLF(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lines    []string
		want     string
		consumed int
	}{
		{"closing line with text", []string{"$$\r", "a\r", "k: 5 $$\r", "x\r"}, "a\r\nk: 5 ", 3},
		{"bare closing line", []string{"$$\r", "a\r", "$$\r", "x\r"}, "a\r", 3},
		{"one-line formula", []string{"$$x$$\r", "y\r"}, "x", 1},
		{"text on the opening line", []string{"$$ a\r", "b $$\r"}, " a\r\nb ", 2},
		{"blank line inside", []string{"$$\r", "a\r", "\r", "  \r", "b\r", "$$\r"}, "a\r\n\n  \nb\r", 6},
		{"only spaces on the opening line", []string{"$$  \r", "x = 1\r", "$$\r"}, "  \nx = 1\r", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &ParseContext{Mode: "flex", Lines: tc.lines, MathSource: true}
			res := (&MathParser{}).Parse(ctx, 0)
			if res.Error != nil {
				t.Fatalf("Parse() error = %v", res.Error)
			}
			m, ok := res.Element.(*ast.MathElement)
			if !ok {
				t.Fatalf("Parse() element = %T, want *ast.MathElement", res.Element)
			}
			if m.Content != tc.want || res.ConsumedLines != tc.consumed {
				t.Errorf("Parse() = %q, %d lines; want %q, %d lines", m.Content, res.ConsumedLines, tc.want, tc.consumed)
			}
		})
	}
}
