// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package enhancement

import (
	"testing"

	"go.ziradocs.com/core/v2/internal/normalize/normalizer/base"
)

type formulaCase struct{ input, want string }

func same(s string) formulaCase { return formulaCase{s, s} }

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

// Issue #571: las reglas de bloques y de líneas del normalizador reescribían
// las líneas de una fórmula que se parecen a su sintaxis. Cada una deja la
// fórmula como se escribió y, fuera de ella, reescribe como antes.

func TestCodeGroupFormatterRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	runFormulaCases(t, NewCodeGroupFormatterRule(), map[string]formulaCase{
		"::::code-group in $$":       same("# S\n\n$$\n::::code-group\n$$\n"),
		"a whole legacy group in $$": same("# S\n\n$$\n::::code-group\n:::code-item{title=\"a\"}\n```go\nx\n```\n:::\n::::\n$$\n"),
		// El "::::code-group" de la fórmula se queda, pero abre el grupo como
		// antes: el "::::" de afuera lo cierra como ":::".
		"it still opens the group": {"# S\n\n$$\n::::code-group\n$$\n::::\n", "# S\n\n$$\n::::code-group\n$$\n:::\n"},
		// La línea vacía del final no es de la fórmula sin cierre (que termina
		// en la última línea con texto), y la regla la quita como en cualquier
		// grupo sin cerrar.
		"an unclosed item in $$": {"# S\n\n$$\n::::code-group\n:::code-item{title=\"a\"}\n```go\nx\n", "# S\n\n$$\n::::code-group\n:::code-item{title=\"a\"}\n```go\nx"},
		"outside, as before": {"# S\n\n$$\nx\n$$\n\n::::code-group\n:::code-item{title=\"a\"}\n```go\nx\n```\n:::\n::::\n",
			"# S\n\n$$\nx\n$$\n\n:::code-group\n```go [a]\nx\n```\n:::\n"},
	})
}

func TestGraphicsRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	runFormulaCases(t, NewGraphicsRule("comment"), map[string]formulaCase{
		"Graph: in $$":         same("# S\n\n$$\nGraph: G\n$$\n"),
		"TABLE: in ~~~math":    same("# S\n\n~~~math\nTABLE: x\n~~~\n"),
		"outside, as before":   {"# S\n\n$$\nx\n$$\n\nGraph: G\n", "# S\n\n$$\nx\n$$\n\n<!-- Graph: G -->\n"},
		"$$ after a paragraph": {"Texto\n$$\nGraph: G\n$$\n", "Texto\n$$\n<!-- Graph: G -->\n$$\n"},
	})
}

func TestImagesRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	runFormulaCases(t, NewImagesRule(), map[string]formulaCase{
		"image in $$":        same("# S\n\n$$\n![a](x.png)\n$$\n"),
		"outside, as before": {"# S\n\n$$\nx\n$$\n\n![a](x.png)\n", "# S\n\n$$\nx\n$$\n\n![a](assets/images/x.png)\n"},
	})
}

func TestMermaidRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	runFormulaCases(t, NewMermaidRule(), map[string]formulaCase{
		"```mermaid in $$": same("# S\n\n$$\n```mermaid\ngraph TD\n```\n$$\n"),
		// El mismo bloque dos veces: el de la fórmula se queda y el de afuera
		// se convierte en su lugar.
		"the same block outside": {"# S\n\n$$\n```mermaid\ngraph TD\n```\n$$\n\n```mermaid\ngraph TD\n```\n",
			"# S\n\n$$\n```mermaid\ngraph TD\n```\n$$\n\n<<mermaid>>\n  graph TD\n<<end>>\n"},
	})
}

func TestChartJSONRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	runFormulaCases(t, NewChartJSONRule(), map[string]formulaCase{
		"chart in $$": same("# S\n\n$$\n<<chart: bar>>\n{\"a\": 1, // c\n}\n$$\n"),
		"outside, as before": {"# S\n\n<<chart: bar>>\n{\"a\": 1, // c\n}\n",
			"# S\n\n<<chart: bar>>\n{\"a\": 1}\n"},
	})
}

func TestMermaidFormatterRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	runFormulaCases(t, NewMermaidFormatterRule(), map[string]formulaCase{
		"<<mermaid>> in $$":  same("# S\n\n$$\n<<mermaid>>\ngraph TD\n$$\n"),
		"outside, as before": {"# S\n\n<<mermaid>>\ngraph TD\n\n$$\nx\n$$\n", "# S\n\n<<mermaid>>\n  graph TD\n\n$$\nx\n$$\n"},
	})
}

func TestMermaidSyntaxFixerRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	runFormulaCases(t, NewMermaidSyntaxFixerRule(), map[string]formulaCase{
		"gantt in $$": same("# S\n\n$$\n<<mermaid>>\ngantt\n    t :a1, 2024-01, 2024-02\n$$\n"),
		"outside, as before": {"# S\n\n<<mermaid>>\n  gantt\n    t :a1, 2024-01, 2024-02\n",
			"# S\n\n<<mermaid>>\n  gantt\n    t :a1, 2024-01-01, 2024-02-28\n"},
	})
}

func TestChartFormatterRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	runFormulaCases(t, NewChartFormatterRule(), map[string]formulaCase{
		"<<chart:>> in $$": same("# S\n\n$$\n<<chart: bar>>\n- a\n$$\n"),
		// Un bloque sin terminar que se pierde al abrir otro conserva sus
		// líneas de la fórmula.
		"two charts in $$":   same("# S\n\n$$\n<<chart: bar>>\n# A\n<<chart: bar>>\n- a\n$$\n"),
		"outside, as before": {"# S\n\n<<chart: bar>>\n- a\n>>\n", "# S\n\n<<chart: bar>>\n  - a\n>>\n"},
		// El bloque sigue, después de una línea vacía y una lista, en una
		// fórmula: se formatea hasta ella.
		"a block that runs on into a formula": {"# S\n\n<<chart: bar>>\n- a\n\n- b\n$$\n- c\n$$\n",
			"# S\n\n<<chart: bar>>\n  - a\n\n  - b\n$$\n- c\n$$\n"},
	})
}

func TestMapFormatterRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	runFormulaCases(t, NewMapFormatterRule(), map[string]formulaCase{
		"<<map>> in $$":      same("# S\n\n$$\n<<map>>\ntype: x\n$$\n"),
		"outside, as before": {"# S\n\n<<map>>\ntype: x\n>>\n", "# S\n\n<<map>>\n  type: x\n>>\n"},
		"a block that runs on into a formula": {"# S\n\n<<map>>\ntype: x\n\n- b\n$$\n- c\n$$\n",
			"# S\n\n<<map>>\n  type: x\n\n  - b\n$$\n- c\n$$\n"},
	})
}
