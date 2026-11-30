// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package content

import (
	"fmt"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/internal/normalize/normalizer/base"
)

type formulaCase struct{ input, want string }

func runFormulaCases(t *testing.T, rule base.TransformRule, cases map[string]formulaCase) {
	t.Helper()
	for name, tc := range cases {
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

// Issue #571: con un "## A" antes en la lámina, HeadersRule convertía en
// "**B**" el "## B" de una fórmula. Fuera de la fórmula convierte como antes, y
// la fórmula cuenta como contenido de la lámina.
func TestHeadersRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	same := func(s string) formulaCase { return formulaCase{s, s} }
	runFormulaCases(t, NewHeadersRule(), map[string]formulaCase{
		"## in $$":               same("## A\n\n$$\nq\n## B\n$$\n"),
		"## in an unclosed $$":   same("## A\n\n$$\nq\n## B\n"),
		"## in ~~~math":          same("## A\n\n~~~math\nq\n## B\n~~~\n"),
		"## in <<math>>":         same("## A\n\n<<math>>\nq\n## B\n<<end>>\n"),
		"## on the closing line": same("## A\n\n$$\nq\n## B $$\n"),
		"after the formula":      {"## A\n\n$$\nq\n$$\n\n## C\n", "## A\n\n$$\nq\n$$\n\n**C**\n"},
		// "## B" corta el párrafo y el "$$" de abajo abre una fórmula sin
		// cierre: convertido, el "$$" quedaría en el párrafo y la fórmula
		// desaparecería. Se queda (antes se convertía).
		"$$ after a paragraph":     same("## A\n\nTexto\n$$\n## B\n$$\n"),
		"second slide":             same("## A\n\nuno\n\n---\n\n## T\n\ndos\n\n$$\n## B\n$$\n"),
		"CRLF":                     same("## A\r\n\r\n$$\r\nq\r\n## B\r\n$$\r\n"),
		"with frontmatter":         same("---\ntitle: T\n---\n\n## A\n\n$$\nq\n## B\n$$\n"),
		"no formula, as before":    {"## A\n\ntexto\n\n## B\n", "## A\n\ntexto\n\n**B**\n"},
		"formula, then a heading":  {"## A\n\n$$\nq\n## B\n$$\n## C\n", "## A\n\n$$\nq\n## B\n$$\n**C**\n"},
		"first ## in the formula":  same("$$\n## B\nq\n$$\n"),
		"formula right after a ##": same("## A\n$$\n## B\n$$\n"),
		// "## B" pasaría a "**B**" y el "$$" de la línea siguiente quedaría en
		// un párrafo: la fórmula de "## C" desaparecería. "## B" se queda, y
		// "## C" es de la fórmula (antes se convertían los dos).
		"$$ left in a paragraph": same("## A\n\ntexto\n## B\n$$\n## C\n$$\n"),
	})
}

// TitleSubtitleRule tampoco reescribe un "## " ni un "### " de una fórmula.
func TestTitleSubtitleRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	same := func(s string) formulaCase { return formulaCase{s, s} }
	runFormulaCases(t, NewTitleSubtitleRule(), map[string]formulaCase{
		"### after # in $$":   same("# S\n\nIntro.\n\n$$\n# x\n### y\n$$\n"),
		"## after # in $$":    same("$$\n# x\n\n## y\n$$\n"),
		"outside, as before":  {"# S\n\n## T\n\nIntro.\n", "# S\n\nT\n\nIntro.\n"},
		"### outside, before": {"# S\n### T\n\n$$\nx\n$$\n", "# S\n## T\n\n$$\nx\n$$\n"},
	})
}

// InlineHTMLTagsRule no reescribe las tags de una fórmula: "a<sub>2</sub>" en
// un $$ es de la fórmula.
func TestInlineHTMLTagsRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	same := func(s string) formulaCase { return formulaCase{s, s} }
	runFormulaCases(t, NewInlineHTMLTagsRule(), map[string]formulaCase{
		"<sub> in $$":             same("# S\n\n$$\na<sub>2</sub>\n$$\n"),
		"<u> in a one-line $$":    same("# S\n\n$$ <u>x</u> $$\n"),
		"<sub> in an unclosed $$": same("# S\n\n$$\na<sub>2</sub>\n"),
		"after ## in <<math>>":    same("# S\n\n<<math>>\n## x\n<sup>2</sup>\n<<end>>\n"),
		"outside, as before":      {"# S\n\n$$\nx\n$$\n\nH<sub>2</sub>O\n", "# S\n\n$$\nx\n$$\n\nH[2]{.sub}O\n"},
		"$$ after a paragraph":    {"Texto\n$$\na<sub>2</sub>\n$$\n", "Texto\n$$\na[2]{.sub}\n$$\n"},
	})
}

// Cada "## X" está pegado a un "$$" que abre una fórmula: convertido en
// "**X**", el "$$" quedaría en un párrafo y la fórmula desaparecería. Se
// quedan todos, por largo que sea la cadena (antes se convertían todos).
func TestHeadersRule_Apply_ChainOfHeadingsGluedToFormulas(t *testing.T) {
	for _, n := range []int{3, 9, 40} {
		var in strings.Builder
		in.WriteString("## A\n\ntexto\n")
		for k := 1; k <= n; k++ {
			fmt.Fprintf(&in, "## X%d\n$$\n", k)
		}
		in.WriteString("fin\n")
		got, err := NewHeadersRule().Apply(in.String())
		if err != nil {
			t.Fatal(err)
		}
		if got != in.String() {
			t.Errorf("%d links:\n%s\nwant it as written", n, got)
		}
	}
}

// Revisión de #579. Si "## B" pasa a "**B**", el "$$" de abajo queda en un
// párrafo, "- a" lo corta y "$$ y z" abre una fórmula que en la entrada no
// abre ahí, con "## D" adentro. Ninguna reescritura cambia qué líneas son de
// una fórmula: "## B" se queda, y "## D" es de la fórmula del "$$" de arriba,
// que cierra en "z $$". Con "$$ y", ese "$$" cierra la fórmula de arriba (lo
// que sigue es un párrafo), y "## D" se convierte.
func TestHeadersRule_Apply_FormulaMovedByAConversionAbove(t *testing.T) {
	same := func(s string) formulaCase { return formulaCase{s, s} }
	runFormulaCases(t, NewHeadersRule(), map[string]formulaCase{
		"moved formula": same("## A\n\ntexto\n## B\n$$\n- a\n- b\n## D\nz $$\n"),
		"closing $$ y":  {"## A\n\ntexto\n## B\n$$\n- a\n$$ y\n## D\nz $$\n", "## A\n\ntexto\n## B\n$$\n- a\n$$ y\n**D**\nz $$\n"},
		// Sin fórmula debajo, "## B" se convierte como siempre.
		"no formula below": {"## A\n\ntexto\n## B\n- a\n", "## A\n\ntexto\n**B**\n- a\n"},
	})
}
