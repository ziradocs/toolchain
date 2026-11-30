// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

import "testing"

func TestViewerIDsComeFromTheTemplate(t *testing.T) {
	for _, id := range []string{
		// Fijos del visor.
		"slidelang-current-slide", "slidelang-total-slides", "slidelang-metadata", "next-slide-btn", "prev-slide-btn", "floating-menu", "advanced-menu", "help-btn", "timer-btn", "progress-slider",
		// Formas de la plantilla y de los scripts.
		"slidelang-slide-3", "slidelang-element-math-1-0", "slidelang-element-math-1-2-c0-1", "code-block-2",
		"mermaid-legacy-slidelang-slide-1-0", "mermaid-diagram-slidelang-element-mermaid-2-0", "slidelang-slide-1-map-0",
		// De mermaid y MathJax.
		"arrowhead", "sequencenumber", "database", "edge12", "actor3", "task4", "flowchart-a-3", "node-7", "ctxt-selection0",
	} {
		if _, ok := ViewerID(id); !ok {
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
		if got, ok := ViewerID(id); ok {
			t.Errorf("%q is taken for a viewer id (%q)", id, got)
		}
	}
}
