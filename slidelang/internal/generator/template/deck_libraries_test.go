// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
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
	for content, want := range map[string]string{
		"graph TD; x-->y": "x y",
		// Un id con "-" suelto, que mermaid dibuja como flowchart-login-page-0.
		"flowchart LR\n  login-page --> panel\n  panel-.->login-page\n  a==>b --x c <--> d": "login-page panel panel login-page a b c d",
		// Comentarios, una directiva y un front matter antes del encabezado.
		"%% comentario\n%%{init: {'theme': 'dark'}}%%\nflowchart LR\n  login --> panel": "login panel",
		"---\ntitle: Flujo\n---\nflowchart LR\n  login --> panel":                       "login panel",
		"sequenceDiagram\n  A->>B: hola":                                                "",
	} {
		if got := strings.Join(flowchartNodeIDs(content), " "); got != want {
			t.Errorf("flowchartNodeIDs(%q) = %q, want %q", content, got, want)
		}
	}
}

// testdata/flowchart_nodes.json son flowcharts al azar con los ids de nodo
// que da el build de mermaid que carga la plantilla al dibujarlos (los
// flowchart-<nodo>-<n> del SVG, en Chromium). flowchartNodeIDs tiene que dar
// los mismos: ni uno de menos, que dejaría a una etiqueta chocar con un nodo,
// ni uno de más.
func TestFlowchartNodeIDsMatchMermaid(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "flowchart_nodes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Diagram string   `json:"diagram"`
		Nodes   []string `json:"nodes"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		seen := map[string]bool{}
		var got []string
		for _, id := range flowchartNodeIDs(c.Diagram) {
			if !seen[id] {
				seen[id] = true
				got = append(got, id)
			}
		}
		sort.Strings(got)
		if strings.Join(got, " ") != strings.Join(c.Nodes, " ") {
			t.Errorf("flowchartNodeIDs = %v, mermaid draws %v, for\n%s", got, c.Nodes, c.Diagram)
		}
	}
}
