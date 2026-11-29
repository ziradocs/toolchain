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

// Revisión de #579. Donde no se sabe si el parser lee una fórmula (debajo de
// un "# " pegado a un párrafo, o de una etiqueta), la regla convierte como
// antes, y un "***" que pasa a "---" termina ahí la fórmula en el texto que
// deja: el "$$" que la cerraba en la entrada abre otra en la salida. La regla
// leía hasta dónde llegaba esa fórmula en la entrada, no la marcaba y se
// saltaba ese "$$": marcaba la fórmula siguiente como estaba escrita, dejaba
// su "- - -" sin convertir, y en la salida el último "$$" abría una fórmula que
// se tragaba "fin". Ahora la fórmula del "$$" movido tampoco se marca, como la
// primera, y la regla convierte como antes (casos sk6 y sk8 del revisor).
func TestSeparatorsRule_Apply_FormulaMovedByAConversionAbove(t *testing.T) {
	rule := &SeparatorsRule{}
	for name, tc := range map[string]struct{ input, want string }{
		"below a # glued to a paragraph": {
			"# S\n\nGRÁFICO: x\n\nTexto.\n# T\n$$\n***\n$$\n\n$$\nx\n- - -\ny\n$$\n\nfin\n",
			"# S\n\nGRÁFICO: x\n\nTexto.\n# T\n$$\n---\n$$\n\n$$\nx\n---\ny\n$$\n\nfin\n",
		},
		"below a tag": {
			"\n# S\n\n<<chart: bar>>\n$$\n***\n$$\n\n$$\nx\n- - -\ny\n$$\n\nfin\n",
			"\n# S\n\n<<chart: bar>>\n$$\n---\n$$\n\n$$\nx\n---\ny\n$$\n\nfin\n",
		},
		// En la salida, el "$$" de "Más texto." abre una fórmula hasta el
		// último "$$" si el "***" de abajo se queda; convertido, la termina
		// antes. Las dos lecturas se sostienen; la regla toma la de antes.
		"the moved formula is cut too": {
			"Texto.\n# T\n$$\nx\n***\n$$\nMás texto.\n***\n\n$$\ny\n$$\n",
			"Texto.\n# T\n$$\nx\n---\n$$\nMás texto.\n---\n\n$$\ny\n$$\n",
		},
		// Un "***" que pasa a "---" cierra el ":::note": en la salida el
		// "$$" abre una fórmula, que no viene de una posible fórmula de la
		// entrada, y se marca.
		"a formula below a :::note that a conversion ends": {
			":::note\nnota\n***\n$$\nx\n***\n$$\n",
			":::note\nnota\n---\n$$\nx\n***\n$$\n",
		},
		// Un "---" no termina un ~~~math: la fórmula movida se marca.
		"a moved ~~~math is marked": {
			"Texto.\n# T\n$$\n***\n~~~math\nx\n***\n~~~\n",
			"Texto.\n# T\n$$\n---\n~~~math\nx\n***\n~~~\n",
		},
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

// Revisión de #579. Un "***" en la primera línea pasa a "---" y abre un
// frontmatter que la entrada no tiene; la marca se quedaba con el de la
// entrada. Ahora, si el frontmatter de la salida es otro, la regla vuelve a
// leer las marcas con ese: la fórmula que abre debajo de su cierre se queda
// como se escribió. Si la salida no tiene un "---" que lo cierre, no hay
// frontmatter, como en la entrada, y la fórmula también se queda.
func TestSeparatorsRule_Apply_SeparatorOnTheFirstLine(t *testing.T) {
	rule := &SeparatorsRule{}
	for name, tc := range map[string]struct{ input, want string }{
		"front matter closed by a ---": {
			"***\ntexto\n---\n$$\nx\n***\n$$\n",
			"---\ntexto\n---\n$$\nx\n***\n$$\n",
		},
		"front matter closed by a converted ***": {
			"***\ntexto\n___\n$$\nx\n***\n$$\n",
			"---\ntexto\n---\n$$\nx\n***\n$$\n",
		},
		"no front matter": {
			"***\n\n$$\na\n___\n$$\n",
			"---\n\n$$\na\n___\n$$\n",
		},
		"CRLF": {
			"***\r\ntexto\r\n---\r\n$$\r\nx\r\n***\r\n$$\r\n",
			"---\ntexto\r\n---\r\n$$\r\nx\r\n***\r\n$$\r\n",
		},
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
