// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package xref

import (
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

// Un \ref dentro de código se queda como se escribió y no cuenta: ni se
// resuelve ni hace fallar el build si su label no existe. En un code span de
// la línea, con cualquier largo de backticks, y en una cerca de código de un
// campo de varias líneas. Fuera de código, un \ref se resuelve como siempre.
func TestRewriteRefs_CodeIsLiteral(t *testing.T) {
	table := Table{"fig:a": {Kind: KindFigure, Number: 1, AnchorID: "fig-a"}}
	labels := Labels("es")
	for _, tc := range []struct{ in, want string }{
		{"usa `\\ref{...}` y \\ref{fig:a}", "usa `\\ref{...}` y [Figura 1](#fig-a)"},
		{"``\\ref{nope}``", "``\\ref{nope}``"},
		{"\\`\\ref{fig:a}`", "\\`[Figura 1](#fig-a)`"},
		{"texto\n```\n\\ref{nope}\n```\n\\ref{fig:a}", "texto\n```\n\\ref{nope}\n```\n[Figura 1](#fig-a)"},
		{"~~~\n\\ref{nope}\n~~~", "~~~\n\\ref{nope}\n~~~"},
		{"sin cerrar `\\ref{fig:a}", "sin cerrar `[Figura 1](#fig-a)"},
	} {
		unresolved := map[string]bool{}
		if got := rewriteRefs(tc.in, table, labels, unresolved); got != tc.want || len(unresolved) != 0 {
			t.Errorf("rewriteRefs(%q) = %q %v, want %q", tc.in, got, unresolved, tc.want)
		}
	}
}

// En un documento entero: el \ref{...} de un code span no es un \ref sin
// resolver, así que el transform no falla (antes fallaba).
func TestResolveRefs_RefInCodeSpanDoesNotFail(t *testing.T) {
	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, ast.NewTextElement(pos(), "addressable by `\\ref{...}`."))
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)
	if _, err := Transform(doc); err != nil {
		t.Fatalf("Transform: %v", err)
	}
}
