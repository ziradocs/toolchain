// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package enhancement

import (
	"strings"
	"testing"
)

// Issue #557: tres o más líneas de una fórmula que empiezan con "|" y tienen
// dos pipes ("|a| = 1"), o que son "clave: valor" o van separadas por
// tabuladores, se reescribían como una tabla Markdown con su separador dentro
// de la fórmula. Pasaba en las tres formas de fórmula en bloque de flex: $$,
// ~~~math y <<math>> con una línea vacía adentro (hasta la línea vacía, la
// etiqueta ya era un bloque especial). La regla deja la fórmula como está.
func TestTablesRule_Apply_LeavesFormulasAsWritten(t *testing.T) {
	rule := NewTablesRule()
	rows := "|a| = 1\n|b| = 2\n|c| = 3\n"
	formula := "$$\n" + rows + "$$\n"
	for name, input := range map[string]string{
		"issue #557":                                 "# S\n\n" + formula,
		"a line above the rows":                      "# S\n\n$$\n|x-y| \\le 1\n" + rows + "$$\n",
		"key: value lines":                           "# S\n\n$$\na: 1\nb: 2\nc: 3\n$$\n",
		"tab-separated lines":                        "# S\n\n$$\na\t&\tb\nc\t&\td\ne\t&\tf\n$$\n",
		"rows on the opening line":                   "# S\n\n$$ |a| = 1\n|b| = 2\n|c| = 3\n|d| = 4\n$$\n",
		"rows on the closing line":                   "# S\n\n$$\n|a| = 1\n|b| = 2\n|c| = 3 $$\n",
		"a blank line inside":                        "# S\n\n$$\nx\n\n" + rows + "$$\n",
		"not closed":                                 "# S\n\n$$\n" + rows,
		"CRLF":                                       "# S\r\n\r\n$$\r\n|a| = 1\r\n|b| = 2\r\n|c| = 3\r\n$$\r\n",
		"indented":                                   "# S\n\n  $$\n  |a| = 1\n  |b| = 2\n  |c| = 3\n  $$\n",
		"three one-line formulas":                    "# S\n\n$$ a: 1 $$\n$$ b: 2 $$\n$$ c: 3 $$\n",
		"tilde fence":                                "# S\n\n~~~math\n" + rows + "~~~\n",
		"long tilde fence":                           "# S\n\n~~~~math\n" + rows + "~~~\n~~~~\n",
		"angle block with a blank line":              "# S\n\n<<math>>\nx\n\n" + rows + "<<end>>\n",
		"angle block with a caption":                 "# S\n\n<<math>>\ncaption: Valor absoluto\n\n" + rows + "<<end>>\n",
		"angle block after a paragraph":              "# S\n\nTexto\n<<math>>\nx\n\n" + rows + "<<end>>\n",
		"a list after the formula":                   "# S\n\n" + formula + "\nNombre: Ana\nEdad: 30\nCiudad: Lima\n",
		"presentation with frontmatter":              "---\ntitle: T\n---\n\n# S\n\n" + formula,
		"second slide":                               "# S\n\nUno.\n\n---\n\n# T\n\n" + formula,
		"right after a heading":                      "# S\n\n## T\n" + formula,
		"right after a list item":                    "# S\n\n- uno\n" + formula,
		"right after a lazy list line":               "# S\n\n- uno\nsigue\n" + formula,
		"right after a quote":                        "# S\n\n> cita\n" + formula,
		"right after a table row":                    "# S\n\n| A | B |\n" + formula,
		"right after an image":                       "# S\n\n![a](b.png)\n" + formula,
		"right after a closed fence":                 "# S\n\n```\ncode\n```\n" + formula,
		"right after a closed note":                  "# S\n\n:::note\nx\n:::\n" + formula,
		"right after a closed formula":               "# S\n\n$$x$$\n" + formula,
		"right after a one-line note":                "# S\n\n:::note hola :::\n" + formula,
		"after a grid whose chart ends at its :::":   "# S\n\n::: grid\n::: column\nTexto.\n:::\n::: column\n<<chart>>\ntype: bar\n<<end>>\n:::\n:::\n\n## Dos\n\n" + formula,
		"after a note whose mermaid ends at its :::": "# S\n\n:::note\n<<mermaid>>\ngraph TD\n<<end>>\n:::\n\n## Dos\n\n" + formula,
		"after a note whose formula ends at its :::": "# S\n\n:::note\n<<math>>\nx\n<<end>>\n:::\n\n" + formula,
		"in a later slide after a grid":              "# S\n\n::: grid\n::: column\n<<chart>>\ntype: bar\n<<end>>\n:::\n:::\n\n---\n\n# T\n\n" + formula,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := rule.Apply(input)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if got != input {
				t.Errorf("Apply() rewrote a formula:\n%s\n---\n%s", input, got)
			}
		})
	}
}

// Una racha de filas de tabla que sigue, sin línea vacía, en una fórmula de
// una línea se convierte sin la fórmula: la tabla termina antes de ella. Con
// menos de tres filas antes de la fórmula no hay tabla, y la pasada termina
// ahí como antes. Antes la fórmula era una fila más de la tabla.
func TestTablesRule_Apply_RunStopsBeforeAFormula(t *testing.T) {
	rule := NewTablesRule()
	for _, tc := range []struct{ input, want string }{
		{"# S\n\n| x | y\n| x | y\n| x | y\n$$ |a| = 1 $$\n",
			"# S\n\n| x | y |\n|---|---|\n| x | y |\n| x | y |\n\n$$ |a| = 1 $$\n"},
		{"# S\n\n| x | y\n| x | y\n$$ |a| = 1 $$\n| z | w\n\nNombre: Ana\nEdad: 30\nCiudad: Lima\n",
			"# S\n\n| x | y\n| x | y\n$$ |a| = 1 $$\n| z | w\n\nNombre: Ana\nEdad: 30\nCiudad: Lima\n"},
	} {
		got, err := rule.Apply(tc.input)
		if err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		if got != tc.want {
			t.Errorf("Apply(%q) =\n%q\nwant\n%q", tc.input, got, tc.want)
		}
	}
}

// Donde el parser no lee una fórmula, la regla convierte como antes: un "$$"
// o un "~~~math" pegado a un párrafo es texto del párrafo, el cuerpo de un
// ":::" no lee fórmulas, un ~~~math sin cierre no es fórmula y "$$" dentro de
// una cerca de código tampoco. Y fuera de una fórmula, antes de ella, después
// de que cierra o después de un "---" que termina un $$ sin cerrar, convierte
// como siempre.
func TestTablesRule_Apply_ConvertsWhereThereIsNoFormula(t *testing.T) {
	rule := NewTablesRule()
	list := "Nombre: Ana\nEdad: 30\nCiudad: Lima\n"
	table := "| Nombre | Ana |\n|---|---|\n| Edad | 30 |\n| Ciudad | Lima |\n\n"
	rows := "|a| = 1\n|b| = 2\n|c| = 3\n"
	rowsTable := "| a | = 1 |\n|---|---|\n| b | = 2 |\n| c | = 3 |\n\n"
	for name, tc := range map[string]struct{ input, want string }{
		"$$ after a paragraph line":  {"# S\n\nTexto\n$$\n" + rows + "$$\n", "# S\n\nTexto\n$$\n" + rowsTable + "$$\n"},
		"$$ after a key: value line": {"# S\n\nNota: x\n$$\n" + rows + "$$\n", "# S\n\nNota: x\n$$\n" + rowsTable + "$$\n"},
		"~~~math after a paragraph":  {"# S\n\nTexto\n~~~math\n" + rows + "~~~\n", "# S\n\nTexto\n~~~math\n" + rowsTable + "~~~\n"},
		"$$ in a note":               {"# S\n\n:::note\n$$\n" + rows + "$$\n:::\n", "# S\n\n:::note\n$$\n" + rowsTable + "$$\n:::\n"},
		"$$ in a note after a blank": {"# S\n\n:::note\nx\n\n$$\n" + rows + "$$\n:::\n", "# S\n\n:::note\nx\n\n$$\n" + rowsTable + "$$\n:::\n"},
		"before a formula":           {"# S\n\n" + list + "\n$$\n|a| = 1\n$$\n", "# S\n\n" + table + "\n$$\n|a| = 1\n$$\n"},
		"after a closed formula":     {"# S\n\n$$\nx\n$$\n\n" + list, "# S\n\n$$\nx\n$$\n\n" + table},
		"after a one-line formula":   {"# S\n\n$$ x $$\n" + list, "# S\n\n$$ x $$\n" + table},
		"after --- ends a formula":   {"# S\n\n$$\nx\n---\n" + list, "# S\n\n$$\nx\n---\n" + table},
		"after an angle block":       {"# S\n\n<<math>>\nx\n<<end>>\n\n" + list, "# S\n\n<<math>>\nx\n<<end>>\n\n" + table},
		"after an unclosed ~~~math":  {"# S\n\n~~~math\n" + list, "# S\n\n~~~math\n" + table},
		"after $$ inside a fence":    {"# S\n\n```\n$$\n```\n\n" + list, "# S\n\n```\n$$\n```\n\n" + table},
		"after a closed tilde fence": {"# S\n\n~~~math\nx\n~~~\n\n" + list, "# S\n\n~~~math\nx\n~~~\n\n" + table},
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

// En una fuente con math-source-v1, la regla deja la fórmula como la lee el
// parser literal, también donde los dos cierres difieren (#566).
func TestTablesRule_Apply_FollowsLiteralMath(t *testing.T) {
	rule := NewTablesRule()
	fm := "---\nast_capabilities:\n  - math-source-v1\n---\n# Action Items\n"
	for name, body := range map[string]string{
		"one-line formula with trailing spaces": "$$ x $$  \nk0: 1\nk1: 2\nk2: 3\n$$\n",
		"closing line with trailing spaces":     "$$\nk0: 1\nk1: 2\nk2: 3 $$  \n\nTexto.\na: 1\nb: 2\nc: 3\n$$\n",
		"CRLF":                                  "CRLF",
	} {
		t.Run(name, func(t *testing.T) {
			input := fm + body
			if body == "CRLF" {
				// Con CRLF, el frontmatter cierra en "---\r" (#566).
				input = strings.ReplaceAll(fm+"$$ x $$  \nk0: 1\nk1: 2\nk2: 3\n$$\n", "\n", "\r\n")
			}
			got, err := rule.Apply(input)
			if err != nil {
				t.Fatalf("Apply() error = %v", err)
			}
			if got != input {
				t.Errorf("Apply() rewrote a literal formula:\n%s\n---\n%s", input, got)
			}
		})
	}
}
