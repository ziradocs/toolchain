// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// fmt de un documento flex se vuelve a leer igual con las formas de cierre de
// una fórmula: "$$ $$" dos veces escribía un texto "$$" que al releerlo abría
// una fórmula. Una cerca ```math sin cierre (código para el parser) no se
// puede escribir en flex: cerrada, sería una ecuación; fmt lo dice en vez de
// escribir algo que se relee distinto.
func TestFormatDocument_FormulaClosingFormsReadBack(t *testing.T) {
	for _, src := range []string{
		"# A\n\n$$ $$\n$$ $$\n\nFin.\n",
		"# A\n\n$$\nE = mc^2\n$$.\n\nFin.\n",
		"# A\n\n$$\nE = mc^2\n$$, donde $x^2$ es\nla energía.\n",
		"# A\n\n$$x$$ ---\n\nFin.\n",
		"# A\n\n$$x$$ > q\n\nFin.\n",
		"# A\n\n$$\nE = mc^2\n$$ E = energía, m = masa.\n\nFin.\n",
	} {
		doc, _ := parser.New(util.NewNoop()).ParseDocument(src, "d.md")
		first, err := FormatDocument(doc)
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		again, _ := parser.New(util.NewNoop()).ParseDocument(first, "d.md")
		second, err := FormatDocument(again)
		if err != nil || second != first {
			t.Errorf("%q: not idempotent (%v):\n%s\n---\n%s", src, err, first, second)
		}
	}
	doc, _ := parser.New(util.NewNoop()).ParseDocument("# A\n\n```math\nx\n", "d.md")
	if _, err := FormatDocument(doc); err == nil || !strings.Contains(err.Error(), `"math"`) {
		t.Errorf("unclosed ```math: err = %v", err)
	}
}
