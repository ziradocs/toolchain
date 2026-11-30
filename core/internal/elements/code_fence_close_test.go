// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

// La regla de cierre de una cerca flex es la de internal/fence: cierra una
// línea de solo el carácter de la apertura, al menos tantos como ella (una de
// cuatro dentro de una de tres la cierra; una ``` no cierra una de cuatro). Una
// de backticks sin ese cierre cierra en la primera ``` exacta, como antes, y
// el lenguaje es lo que sigue a todos los caracteres de la cerca.
func TestCodeParser_FenceCloseRule(t *testing.T) {
	for _, tc := range []struct {
		src, language, content string
		consumed               int
	}{
		{"```\na\n````\nb\n```\nfin", "", "a", 3},
		{"````js\nq\n```\nfin", "js", "q", 3},
		{"```\na\n```x\n```", "", "a\n```x", 4},
		// Una ``` suelta dentro de una de cuatro es un cierre corto: cierra
		// ahí, como antes (internal/fence, End).
		{"````python\nx = 1\n```\ny\n````\n\nTexto", "python", "x = 1", 3},
		{"````python\nx = 1\n````\n\nTexto", "python", "x = 1", 3},
		{"````md\n```js\nz\n```\n````\nfin", "md", "```js\nz\n```", 5},
		{"~~~js\nx\n~~~\nfin", "js", "x", 3},
		{"~~~~\na\n~~~\n```\nb\n~~~~\nfin", "", "a", 3},
		{"~~~~\na\n```\nb\n~~~~\nfin", "", "a\n```\nb", 5},
		{"```js\nsin cierre\n", "js", "sin cierre\n", 3},
	} {
		ctx := &ParseContext{Mode: "flex", Lines: strings.Split(tc.src, "\n")}
		res := (&CodeParser{}).Parse(ctx, 0)
		code, ok := res.Element.(*ast.CodeElement)
		if !ok || code.Language != tc.language || code.Content != tc.content || res.ConsumedLines != tc.consumed {
			t.Errorf("%q: language %q content %q consumed %d, want %q %q %d", tc.src, code.Language, code.Content, res.ConsumedLines, tc.language, tc.content, tc.consumed)
		}
	}
}

// Una cerca de tildes abre un bloque solo si cierra: sin cierre su línea es
// texto, como antes (canParseAt).
func TestCodeParser_TildeFenceNeedsItsClose(t *testing.T) {
	for src, want := range map[string]bool{
		"~~~js\nx\n~~~": true,
		"~~~js\nx":      false,
		"~~~\nx\n~~":    false,
		"~~~\nx\n```":   false,
	} {
		ctx := &ParseContext{Mode: "flex", Lines: strings.Split(src, "\n")}
		if got := canParseAt(&CodeParser{}, ctx, 0); got != want {
			t.Errorf("%q: canParseAt = %v, want %v", src, got, want)
		}
	}
}
