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
		"<<math>>\nw = 4\nlabel: \"eq:bien\"\n<<end>>\n"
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
	if len(got) != 3 || lines[0] != 10 || lines[1] != 15 || lines[2] != 20 {
		t.Fatalf("got %d warnings on lines %v, want 3 on lines 10, 15 and 20: %v", len(got), lines, got)
	}
	for i, frag := range []string{`the slide viewer's own id "slidelang-current-slide"`, `the slide viewer's own id "next-slide-btn"`, `builds with the prefix "slidelang-slide-"`} {
		if !strings.Contains(got[i].Message, frag) {
			t.Errorf("message %q lacks %q", got[i].Message, frag)
		}
		if !strings.Contains(got[i].Message, "draws the equation without that id") {
			t.Errorf("message %q does not say the deck drops the id", got[i].Message)
		}
	}
}
