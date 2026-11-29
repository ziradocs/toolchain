// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package frontmatter

import "testing"

// Issue #571: BackticksCleanupRule quitaba el "```" con que termina una
// fórmula cuando lo siguen un "---", unas líneas y otro "---" y "```", como si
// envolviera un frontmatter. El "```" es de la fórmula.
func TestBackticksCleanupRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	rule := &BackticksCleanupRule{}
	for name, tc := range map[string]struct{ input, want string }{
		"``` in $$": {"# S\n\n$$\nx\n```\n---\na: b\n---\n```\n\nmas\n", "# S\n\n$$\nx\n```\n---\na: b\n---\n```\n\nmas\n"},
		"outside, as before": {"```yaml\n---\ntitle: T\n---\n```\n\n$$\nx\n$$\n",
			"---\ntitle: T\n---\n\n$$\nx\n$$\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := rule.Apply(tc.input)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if got != tc.want {
				t.Errorf("Apply(%q) =\n%q\nwant\n%q", tc.input, got, tc.want)
			}
		})
	}
}
