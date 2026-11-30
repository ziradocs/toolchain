// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package lintrules

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
)

// Una etiqueta con el id de un elemento del visor (exacto, o con el prefijo
// de uno que el visor arma con un número) se avisa en la etiqueta; una
// etiqueta común, o una sin número, no.
func TestViewerIDRule(t *testing.T) {
	src := "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\nTexto.\n\n" +
		"<<math>>\nx = 1\nlabel: \"slidelang-current-slide\"\n<<end>>\n\n" +
		"<<math>>\ny = 2\nlabel: \"Next slide btn\"\n<<end>>\n\n" +
		"<<math>>\nz = 3\nlabel: \"slidelang-slide-1\"\n<<end>>\n\n" +
		"<<math>>\nw = 4\nlabel: \"eq:bien\"\n<<end>>\n\n" +
		"<<math>>\nv = 5\nlabel: \"code block ejemplo\"\n<<end>>\n\n" +
		"<<math>>\nu = 6\nlabel: \"Mermaid diagram flujo\"\n<<end>>\n\n" +
		"<<math>>\nt = 7\nlabel: \"arrowhead\"\n<<end>>\n\n" +
		"```mermaid\nsequenceDiagram\n  A->>B: hola\n```\n"
	doc, diags := parser.New(util.NewNoop()).Parse(src, "deck.slidelang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("parse error: %v", d)
		}
	}
	doc, err := xref.Transform(doc)
	if err != nil {
		t.Fatal(err)
	}
	got := ViewerIDRule{}.Check(doc)
	var lines []int
	for _, d := range got {
		if d.RuleID != "ANCHOR005" {
			t.Errorf("rule %q, want ANCHOR005", d.RuleID)
		}
		lines = append(lines, d.Position.Line)
	}
	// "code block ejemplo" y "Mermaid diagram flujo" no tienen la forma de
	// code-block-<n> ni de mermaid-diagram-<id del visor>: no avisan.
	if len(got) != 4 || lines[0] != 10 || lines[1] != 15 || lines[2] != 20 || lines[3] != 40 {
		t.Fatalf("got %d warnings on lines %v, want 4 on lines 10, 15, 20 and 40: %v", len(got), lines, got)
	}
	for i, frag := range []string{`(the id "slidelang-current-slide")`, `(the id "next-slide-btn")`, `(an id of the form slidelang-slide-<n>)`, `(the id "arrowhead")`} {
		if !strings.Contains(got[i].Message, frag) {
			t.Errorf("message %q lacks %q", got[i].Message, frag)
		}
		if !strings.Contains(got[i].Message, "draws the equation without that id so the viewer and its diagrams keep working") {
			t.Errorf("message %q does not say the deck drops the id", got[i].Message)
		}
	}
}

// Sin diagramas de mermaid, una etiqueta que da un id de mermaid no choca con
// nada: no avisa. Una del visor sí.
func TestViewerIDRuleLibraryIDsNeedTheLibrary(t *testing.T) {
	src := "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\nTexto.\n\n" +
		"<<math>>\nx = 1\nlabel: \"arrowhead\"\n<<end>>\n\n" +
		"<<math>>\ny = 2\nlabel: \"edge1\"\n<<end>>\n\n" +
		"<<math>>\nz = 3\nlabel: \"next-slide-btn\"\n<<end>>\n"
	doc, _ := parser.New(util.NewNoop()).Parse(src, "deck.slidelang")
	doc, err := xref.Transform(doc)
	if err != nil {
		t.Fatal(err)
	}
	got := ViewerIDRule{}.Check(doc)
	if len(got) != 1 || !strings.Contains(got[0].Message, `"next-slide-btn"`) {
		t.Fatalf("got %v, want only the next-slide-btn warning", got)
	}
}
