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
		// Los dos convertidos abren un frontmatter que se traga la fórmula
		// (y que el parser rechaza: Invalid YAML). El primero se queda.
		"before and after a formula": {"***\n\n$$\nx\n$$\n\n___\n", "***\n\n$$\nx\n$$\n\n---\n"},
		// El "***" corta el párrafo en los dos dialectos y el último "$$"
		// abre una fórmula; un "---" pegado al párrafo no lo corta en una
		// presentación, y ahí la fórmula desaparecería. Se queda.
		"$$ after a paragraph": {"Texto\n$$\nx\n***\n$$\n", "Texto\n$$\nx\n***\n$$\n"},
		"$$ glued to text":     {"Texto\n$$\nx\n\n***\n", "Texto\n$$\nx\n\n---\n"},
		"no formula":           {"# S\n\n* * *\n\nmas\n", "# S\n\n---\n\nmas\n"},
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
		// Un documento lee aquí dos fórmulas, con el "***" y el "- - -"
		// adentro; una presentación, un párrafo y otra fórmula. Convertir
		// cualquiera de los dos cambia dónde termina una de las fórmulas en
		// un dialecto: se quedan los dos (antes se convertían, y la segunda
		// fórmula del documento quedaba cortada).
		"below a # glued to a paragraph": {
			"# S\n\nGRÁFICO: x\n\nTexto.\n# T\n$$\n***\n$$\n\n$$\nx\n- - -\ny\n$$\n\nfin\n",
			"# S\n\nGRÁFICO: x\n\nTexto.\n# T\n$$\n***\n$$\n\n$$\nx\n- - -\ny\n$$\n\nfin\n",
		},
		"below a tag": {
			"\n# S\n\n<<chart: bar>>\n$$\n***\n$$\n\n$$\nx\n- - -\ny\n$$\n\nfin\n",
			"\n# S\n\n<<chart: bar>>\n$$\n***\n$$\n\n$$\nx\n- - -\ny\n$$\n\nfin\n",
		},
		// El primer "***" es de una posible fórmula: convertido, la termina
		// antes y el "$$" que la cerraba abre otra. Se queda. El segundo no es
		// de ninguna y se convierte.
		"the moved formula is cut too": {
			"Texto.\n# T\n$$\nx\n***\n$$\nMás texto.\n***\n\n$$\ny\n$$\n",
			"Texto.\n# T\n$$\nx\n***\n$$\nMás texto.\n---\n\n$$\ny\n$$\n",
		},
		// Un "***" que pasa a "---" cierra el ":::note": en la salida el
		// "$$" abriría una fórmula que en la entrada es texto del bloque. Se
		// queda (antes se convertía y la fórmula nueva se marcaba).
		"a formula below a :::note that a conversion ends": {
			":::note\nnota\n***\n$$\nx\n***\n$$\n",
			":::note\nnota\n***\n$$\nx\n***\n$$\n",
		},
		// El "***" es de la posible fórmula $$: convertido, la termina antes.
		"a moved ~~~math is marked": {
			"Texto.\n# T\n$$\n***\n~~~math\nx\n***\n~~~\n",
			"Texto.\n# T\n$$\n***\n~~~math\nx\n***\n~~~\n",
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
		// El "***" de la primera línea, convertido, abre un frontmatter que
		// cierra el "---": el "$$" de abajo, que en la entrada sigue a un
		// "---" pegado a un párrafo (una posible fórmula), abriría una fórmula
		// segura. Se queda.
		"front matter closed by a ---": {
			"***\ntexto\n---\n$$\nx\n***\n$$\n",
			"***\ntexto\n---\n$$\nx\n***\n$$\n",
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
			"***\r\ntexto\r\n---\r\n$$\r\nx\r\n***\r\n$$\r\n",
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

// Lo que SeparatorsRule convierte no cambia qué líneas son de una fórmula,
// en ninguno de los dos dialectos: la línea que lo haría se queda como se
// escribió (casos de la sonda de la revisión de #579).
func TestSeparatorsRule_Apply_KeepsWhichLinesAreFormulas(t *testing.T) {
	rule := &SeparatorsRule{}
	for name, tc := range map[string]struct{ input, want string }{
		// f02199: el "* * *" convertido cerraba el "::::" sin cerrar, y el
		// "$$", que en la entrada es texto del bloque, abría una fórmula sin
		// cierre que se tragaba lo de abajo (build 0, fmt 1). El "- - -" de
		// abajo sigue en el bloque y no es de ninguna fórmula: se convierte.
		"f02199": {
			"# A\n::::\n* * *\n\n$$\nTexto.\n- - -\n1. x\n",
			"# A\n::::\n* * *\n\n$$\nTexto.\n---\n1. x\n",
		},
		// g0542: el "***" convertido terminaba antes la posible fórmula, y el
		// "$$" que la cerraba abría otra que llegaba hasta el "y $$" de abajo
		// y se tragaba "b".
		"g0542": {
			"Texto.\n# H\n$$\na\n***\n$$\nb\ny $$\n\nfin\n",
			"Texto.\n# H\n$$\na\n***\n$$\nb\ny $$\n\nfin\n",
		},
		// Un "***" que no mueve ninguna fórmula se convierte como siempre.
		"control": {
			":::note\nnota\n:::\n\n***\n\n$$\nx\n$$\n",
			":::note\nnota\n:::\n\n---\n\n$$\nx\n$$\n",
		},
	} {
		for _, crlf := range []bool{false, true} {
			input, want := tc.input, tc.want
			if crlf {
				input, want = strings.ReplaceAll(input, "\n", "\r\n"), strings.ReplaceAll(want, "\n", "\r\n")
				want = strings.ReplaceAll(want, "---\r\n", "---\n")
			}
			got, err := rule.Apply(input)
			if err != nil {
				t.Fatalf("%s: Apply() error = %v", name, err)
			}
			if got != want {
				t.Errorf("%s (crlf=%v): Apply() =\n%q\nwant\n%q", name, crlf, got, want)
			}
		}
	}
}
