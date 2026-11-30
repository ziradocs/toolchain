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
// numerada cuya etiqueta da un id que ya usa el visor de slides o una
// biblioteca que carga (template.ViewerID: el contador, un botón del menú,
// una lámina, el marcador #arrowhead de un diagrama de mermaid…). El deck no
// le pone ese id al objeto, para que el visor y el diagrama sigan
// funcionando, así que un \ref a la etiqueta no llega a él.
type ViewerIDRule struct{}

var _ linter.Rule = ViewerIDRule{}

// discardedLabel es una etiqueta numerada cuyo id el deck no dibuja.
type discardedLabel struct {
	label, id, used, kind string
	pos                   diagnostics.Position
}

// discardedLabels recorre el deck y devuelve, en orden, las etiquetas
// numeradas cuyo id es uno del visor.
func discardedLabels(doc *ast.AST) []discardedLabel {
	var out []discardedLabel
	use := template.LibraryUseOf(doc)
	check := func(label string, number int, kind string, pos diagnostics.Position) {
		if label == "" || number <= 0 {
			return
		}
		id := xref.AnchorID(label)
		if id == "" {
			return
		}
		if used, reserved := template.ViewerID(id, use); reserved {
			out = append(out, discardedLabel{label: label, id: id, used: used, kind: kind, pos: pos})
		}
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
	return out
}

// Check avisa en cada etiqueta así.
func (ViewerIDRule) Check(node ast.Node) []diagnostics.Diagnostic {
	doc, ok := node.(*ast.AST)
	if !ok {
		return nil
	}
	var diags []diagnostics.Diagnostic
	for _, d := range discardedLabels(doc) {
		what := fmt.Sprintf("the id %q", d.used)
		if d.used != d.id {
			what = fmt.Sprintf("an id of the form %s", d.used)
		}
		diags = append(diags, diagnostics.NewWarning(fmt.Sprintf(
			`Label %q gives the id %q, which the slide viewer or a library it loads (Mermaid, MathJax) already uses (%s); the deck draws the %s without that id so the viewer and its diagrams keep working, and a \ref{%s} does not reach it; change the label:`,
			d.label, d.id, what, d.kind, d.label), d.pos, "linter").WithRuleID("ANCHOR005"))
	}
	return diags
}

// DropDiscardedRepeats quita los avisos de id repetido (ANCHOR001 y
// ANCHOR002, de core) que caen en una etiqueta que el deck dibuja sin id. La
// regla de core no sabe qué ids usa el visor: con next-slide-btn y
// Next Slide Btn decía que el HTML repetía el id y que el \ref llegaba a la
// primera ecuación, y ninguna de las dos lleva id. La regla de core pone esos
// avisos en la etiqueta (la posición del elemento), así que se reconocen por
// la posición. Hay que llamarla sobre lo que da el linter, antes de llevar las
// posiciones a los archivos de un @include.
func DropDiscardedRepeats(doc *ast.AST, diags []diagnostics.Diagnostic) []diagnostics.Diagnostic {
	discarded := map[diagnostics.Position]bool{}
	for _, d := range discardedLabels(doc) {
		discarded[d.pos] = true
	}
	if len(discarded) == 0 {
		return diags
	}
	out := diags[:0:0]
	for _, d := range diags {
		if (d.RuleID == "ANCHOR001" || d.RuleID == "ANCHOR002") && discarded[d.Position] {
			continue
		}
		out = append(out, d)
	}
	return out
}
