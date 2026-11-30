// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

import "testing"

func TestViewerIDsComeFromTheTemplate(t *testing.T) {
	for _, id := range []string{"slidelang-current-slide", "slidelang-total-slides", "slidelang-metadata", "next-slide-btn", "prev-slide-btn", "floating-menu", "advanced-menu", "help-btn", "timer-btn", "progress-slider", "slidelang-slide-3", "slidelang-element-math-1-0", "mermaid-legacy-slidelang-slide-1-0", "code-block-2"} {
		if _, ok := ViewerID(id); !ok {
			t.Errorf("%q is not a viewer id", id)
		}
	}
	for _, id := range []string{"fig-a", "eq-einstein", "heading-intro", "slidelang", "slide-1", "tab-datos"} {
		if got, ok := ViewerID(id); ok {
			t.Errorf("%q is taken for a viewer id (%q)", id, got)
		}
	}
}
