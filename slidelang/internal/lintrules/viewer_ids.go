// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package lintrules tiene las reglas del linter que dependen de cómo dibuja
// un deck el generador de slides, así que no pueden vivir en core.
package lintrules

import (
	"fmt"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/linter"
	"go.ziradocs.com/core/v2/xref"
	"go.ziradocs.com/slidelang/v2/internal/generator/template"
)

// ViewerIDRule (ANCHOR005) avisa de una figura, una tabla o una ecuación
// numerada cuya etiqueta da un id que el visor de slides usa para sí mismo
// (template.ViewerID: el contador, un botón del menú, una lámina…). El deck
// no le pone ese id al objeto, para que el visor siga funcionando, así que
// un \ref a la etiqueta no llega a él.
type ViewerIDRule struct{}

var _ linter.Rule = ViewerIDRule{}

// Check recorre el deck y avisa en cada etiqueta así.
func (ViewerIDRule) Check(node ast.Node) []diagnostics.Diagnostic {
	doc, ok := node.(*ast.AST)
	if !ok {
		return nil
	}
	var diags []diagnostics.Diagnostic
	check := func(label string, number int, kind string, pos diagnostics.Position) {
		if label == "" || number <= 0 {
			return
		}
		id := xref.AnchorID(label)
		used, reserved := template.ViewerID(id)
		if id == "" || !reserved {
			return
		}
		what := fmt.Sprintf("the slide viewer's own id %q", used)
		if used != id {
			what = fmt.Sprintf("an id the slide viewer builds with the prefix %q", used)
		}
		diags = append(diags, diagnostics.NewWarning(fmt.Sprintf(
			`Label %q gives the id %q, which is %s; the deck draws the %s without that id so the viewer keeps working, and a \ref{%s} does not reach it; change the label:`,
			label, id, what, kind, label), pos, "linter").WithRuleID("ANCHOR005"))
	}
	_ = ast.Walk(doc, func(n ast.Node) error {
		switch e := n.(type) {
		case *ast.ImageElement:
			check(e.Label, e.Number, "figure", e.Position)
		case *ast.TableElement:
			check(e.Label, e.Number, "table", e.Position)
		case *ast.MathElement:
			check(e.Label, e.Number, "equation", e.Position)
		}
		return nil
	})
	return diags
}
