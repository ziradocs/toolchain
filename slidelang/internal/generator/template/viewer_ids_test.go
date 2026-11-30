// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

import "testing"

// allLibraries es un deck con diagramas de mermaid (con un flowchart de
// nodos a y login) y con matemáticas.
var allLibraries = LibraryUse{Mermaid: true, MathJax: true, FlowchartNodes: []string{"a", "login"}}

func TestViewerIDsComeFromTheTemplate(t *testing.T) {
	for _, id := range []string{
		// Fijos del visor.
		"slidelang-current-slide", "slidelang-total-slides", "slidelang-metadata", "next-slide-btn", "prev-slide-btn", "floating-menu", "advanced-menu", "help-btn", "timer-btn", "progress-slider",
		// Formas de la plantilla y de los scripts.
		"slidelang-slide-3", "slidelang-element-math-1-0", "slidelang-element-math-1-2-c0-1", "code-block-2",
		"mermaid-legacy-slidelang-slide-1-0", "mermaid-diagram-slidelang-element-mermaid-2-0", "slidelang-slide-1-map-0",
		// De mermaid y MathJax.
		"arrowhead", "sequencenumber", "database", "edge12", "actor3", "task4", "flowchart-a-3", "flowchart-login-12", "node-7", "ctxt-selection0",
	} {
		if _, ok := ViewerID(id, allLibraries); !ok {
			t.Errorf("%q is not a viewer id", id)
		}
	}
	for _, id := range []string{
		"fig-a", "eq-einstein", "heading-intro", "slidelang", "slide-1", "tab-datos",
		// Un prefijo solo coincide con la forma que el visor arma: "code
		// block ejemplo" y "Mermaid diagram flujo" no chocan con nada.
		"code-block-ejemplo", "code-block-", "mermaid-diagram-flujo", "mermaid-legacy-x", "slidelang-slide-x", "slidelang-slide-1-x",
		"slidelang-element-math-1", "slidelang-element-math-a-b", "edge", "edge-case", "task-uno", "flowchart-a", "arrowhead-2",
		// MathJax escribe sus ids con mayúsculas o con ":".
		"mjx-styles", "mjx-eqn-1",
	} {
		if got, ok := ViewerID(id, allLibraries); ok {
			t.Errorf("%q is taken for a viewer id (%q)", id, got)
		}
	}
}

// Los ids de una biblioteca solo cuentan si el deck la usa: sin diagramas de
// mermaid, database o edge1 no chocan con nada; sin matemáticas, tampoco el
// menú de MathJax; y flowchart-<nodo>-<n> solo para los nodos de sus
// flowcharts. Los del visor cuentan siempre.
func TestLibraryIDsOnlyWhenTheDeckUsesTheLibrary(t *testing.T) {
	for _, tc := range []struct {
		id   string
		use  LibraryUse
		want bool
	}{
		{"database", LibraryUse{}, false},
		{"database", LibraryUse{Mermaid: true}, true},
		{"edge1", LibraryUse{MathJax: true}, false},
		{"edge1", LibraryUse{Mermaid: true}, true},
		{"ctxt-selection0", LibraryUse{Mermaid: true}, false},
		{"ctxt-selection0", LibraryUse{MathJax: true}, true},
		{"flowchart-login-1", LibraryUse{Mermaid: true}, false},
		{"flowchart-login-1", LibraryUse{Mermaid: true, FlowchartNodes: []string{"inicio"}}, false},
		{"flowchart-login-1", LibraryUse{Mermaid: true, FlowchartNodes: []string{"login"}}, true},
		{"flowchart-login", LibraryUse{Mermaid: true, FlowchartNodes: []string{"login"}}, false},
		{"next-slide-btn", LibraryUse{}, true},
		{"slidelang-slide-2", LibraryUse{}, true},
	} {
		if _, got := ViewerID(tc.id, tc.use); got != tc.want {
			t.Errorf("ViewerID(%q, %+v) = %v, want %v", tc.id, tc.use, got, tc.want)
		}
	}
}
