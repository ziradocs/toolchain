// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

func TestLibraryUseOf(t *testing.T) {
	parse := func(src string) LibraryUse {
		t.Helper()
		doc, _ := parser.New(util.NewNoop()).Parse(src, "deck.slidelang")
		return LibraryUseOf(doc)
	}
	front := "---\ntitle: D\nmode: flex\n---\n\n# Uno\n\nTexto.\n\n"
	if use := parse(front); use.Mermaid || use.MathJax || len(use.FlowchartNodes) != 0 {
		t.Errorf("a deck with no diagram and no math: %+v", use)
	}
	if use := parse(front + "```mermaid\nsequenceDiagram\n  A->>B: hola\n```\n"); !use.Mermaid || len(use.FlowchartNodes) != 0 {
		t.Errorf("a sequence diagram: %+v", use)
	}
	use := parse(front + "```mermaid\nflowchart LR\n  login[Entrar] -->|ok| panel((Panel))\n  panel -- sale --> fin{Fin}\n  subgraph grupo [Grupo]\n    a & b --> c\n  end\n  classDef rojo fill:#f00\n  class a rojo\n```\n")
	if got := strings.Join(use.FlowchartNodes, " "); got != "a b c fin login panel" {
		t.Errorf("flowchart nodes = %q, want \"a b c fin login panel\"", got)
	}
	if use := parse(front + "<<math>>\nx = 1\n<<end>>\n"); !use.MathJax || use.Mermaid {
		t.Errorf("an equation: %+v", use)
	}
	if use := parse(front + "Inline \\(x^2\\) en un párrafo.\n"); !use.MathJax {
		t.Errorf("inline \\(…\\), which MathJax draws in any text: %+v", use)
	}
	if got := strings.Join(flowchartNodeIDs("graph TD; x-->y"), " "); got != "x y" {
		t.Errorf("one-line graph: %q", got)
	}
}
