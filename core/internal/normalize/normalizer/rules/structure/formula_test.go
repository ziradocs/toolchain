// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package structure

import (
	"strings"
	"testing"
)

// Issue #571: SeparatorsRule convertía en "---" un "***", "___", "* * *" o
// "- - -" de una fórmula, y la fórmula terminaba ahí: el "$$" de cierre abría
// otra, vacía, y en una fórmula sin cerrar la línea desaparecía.
func TestSeparatorsRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	rule := &SeparatorsRule{}
	for name, input := range map[string]string{
		"*** in $$":                "# S\n\nTexto.\n\n$$\nx\n***\n$$\n",
		"___ in $$":                "# S\n\n$$\nx\n___\n$$\n",
		"* * * in $$":              "# S\n\n$$\nx\n* * *\n$$\n",
		"- - - in $$":              "# S\n\n$$\nx\n- - -\n$$\n",
		"*** at the end, unclosed": "# S\n\nTexto.\n\n$$\nx\n***\n",
		"*** in ~~~math":           "# S\n\n~~~math\nx\n***\n~~~\n",
		"*** in <<math>>":          "# S\n\n<<math>>\nx\n\n***\n<<end>>\n",
		"CRLF":                     "# S\r\n\r\n$$\r\nx\r\n***\r\n$$\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := rule.Apply(input)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if got != input {
				t.Errorf("Apply() rewrote a formula:\n%q\n---\n%q", input, got)
			}
		})
	}
}

// Fuera de una fórmula, y donde el parser no lee una (un "$$" pegado a un
// párrafo es texto del párrafo), la regla convierte como antes.
func TestSeparatorsRule_Apply_ConvertsOutsideFormulas(t *testing.T) {
	rule := &SeparatorsRule{}
	for name, tc := range map[string]struct{ input, want string }{
		"before and after a formula": {"***\n\n$$\nx\n$$\n\n___\n", "---\n\n$$\nx\n$$\n\n---\n"},
		"$$ after a paragraph":       {"Texto\n$$\nx\n***\n$$\n", "Texto\n$$\nx\n---\n$$\n"},
		"no formula":                 {"# S\n\n* * *\n\nmas\n", "# S\n\n---\n\nmas\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := rule.Apply(tc.input)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if got != tc.want {
				t.Errorf("Apply() =\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

// Issue #571: MarkdownSlideStructureRule metía un "---" antes de cada "## ",
// también antes del de una fórmula, y la partía en dos. Los "## " de la
// fórmula siguen contando para decidir si la regla corre, como antes.
func TestMarkdownSlideStructureRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	rule := NewMarkdownSlideStructureRule()
	input := "# S\n\n## A\n\nuno\ndos\ntres\ncuatro\n\n$$\nq\n## B\n$$\n\n## C\n\ncinco\n"
	want := "# S\n\n## A\n\nuno\ndos\ntres\ncuatro\n\n$$\nq\n## B\n$$\n\n---\n\n## C\n\ncinco\n"
	got, err := rule.Apply(input)
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if got != want {
		t.Errorf("Apply() =\n%q\nwant\n%q", got, want)
	}
	if !strings.Contains(got, "$$\nq\n## B\n$$") {
		t.Errorf("Apply() split the formula:\n%s", got)
	}
}
