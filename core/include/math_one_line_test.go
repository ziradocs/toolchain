// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package include

import (
	"strings"
	"testing"
)

// Un archivo incluido que termina en una fórmula de una línea con texto
// después ("$$E = mc^2$$.") no deja nada abierto: la fórmula cierra en su
// último "$$" (elements.SplitDollarLine), para el parser y para gate. Hasta
// v2.63.0 el parser la leía como un bloque $$ sin cierre que se tragaba el
// @include de abajo, que quedaba como código.
func TestExpand_OneLineFormulaWithTextAfterLeavesNothingOpen(t *testing.T) {
	for _, open := range []string{"$$E = mc^2$$.\n", "$$E = mc^2$$, donde\n", "$$ a $$ y texto\n"} {
		root := "# A\n\n@include open.md\n\n@include after.md\n\nFin.\n"
		files := map[string]string{"/base/open.md": open, "/base/after.md": "AFTER"}
		res, err := ExpandWithOptions(root, "/base", memFS(files), ExpandOptions{KeepIncludesInCode: true})
		if err != nil {
			t.Fatalf("%q: %v", open, err)
		}
		if len(res.OpenAtEnd) != 0 || len(res.KeptInCode) != 0 || !strings.Contains(res.Text, "AFTER") {
			t.Errorf("%q: OpenAtEnd %+v, KeptInCode %v, text %q", open, res.OpenAtEnd, res.KeptInCode, res.Text)
		}
	}
}
