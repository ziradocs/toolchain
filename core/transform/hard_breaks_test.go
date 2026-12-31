// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package transform

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// hard-breaks-v1 dice que el <br> de un párrafo es un salto: quitarla con <br>
// presentes lo dejaría escrito en la lámina. Sin ninguno ya no protege nada.
func TestHardBreaksCannotBeLost(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	build := func(content string, declared bool) *ast.AST {
		doc := ast.NewAST(pos)
		doc.ContentBlocks = []ast.ContentBlock{*ast.NewContentBlock(pos, "content")}
		doc.ContentBlocks[0].Elements = []ast.Element{ast.NewTextElement(pos, content)}
		if declared {
			doc.Capabilities = []string{ast.HardBreaksCapability}
			doc.SchemaVersion = ast.HardBreaksSchemaVersion
		}
		return doc
	}
	for _, tc := range []struct {
		name          string
		before, after *ast.AST
		lost          bool
	}{
		{"quitada con <br>", build("a<br>b", true), build("a<br>b", false), true},
		{"quitada sin <br>", build("a<br>b", true), build("a b", false), false},
		{"conservada", build("a<br>b", true), build("c<br>d", true), false},
		{"nunca declarada", build("a<br>b", false), build("a<br>b", false), false},
	} {
		if got := hardBreaksLost(tc.before, tc.after); got != tc.lost {
			t.Errorf("%s: hardBreaksLost = %v", tc.name, got)
		}
		_, err := RunBuiltins(tc.before, []Transform{func(*ast.AST) (*ast.AST, error) { return tc.after, nil }})
		if lost := err != nil && strings.Contains(err.Error(), ast.HardBreaksCapability); lost != tc.lost {
			t.Errorf("%s: RunBuiltins = %v", tc.name, err)
		}
	}
}
