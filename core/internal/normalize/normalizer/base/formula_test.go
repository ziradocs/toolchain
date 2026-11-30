// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package base

import (
	"reflect"
	"strings"
	"testing"
)

// FormulaLines marca de la línea que abre una fórmula a la que la cierra,
// con el cierre de MathParser en cada forma, y solo donde la fórmula empieza
// un elemento.
func TestFormulaLines(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines string
		want  string // una x por línea de fórmula, un punto por las demás
	}{
		{"closed $$", "a\n\n$$\nx\n$$\nb", "..xxx."},
		{"one-line $$", "$$x$$\nb", "x."},
		{"$$$$ opens a block", "$$$$\nx\ny $$\nb", "xxx."},
		{"content on both lines", "$$ x\ny\nz $$\nb", "xxx."},
		{"blank line inside", "$$\n\nx\n$$\nb", "xxxx."},
		{"--- ends it", "$$\nx\n---\ny", "xx.."},
		{"not closed", "$$\nx\ny", "xxx"},
		{"indented", "  $$\n  x\n  $$", "xxx"},
		{"one-line formulas in a row", "$$a$$\n$$b$$\n$$\nc\n$$", "xxxxx"},
		{"after a paragraph line", "a\n$$\nx\n$$", "...."},
		{"after a paragraph, then a blank", "a\n$$\nx\n$$\n\n$$\ny\n$$", ".....xxx"},
		{"after a numbered line in a paragraph", "a\n2. b\n$$\nx\n$$", "....."},
		{"after a list that starts at 1 in a paragraph", "a\n1. b\n$$\nx\n$$", "..xxx"},
		{"after a quote line in a paragraph", "a\n> b\n$$\nx\n$$", "....."},
		{"after a quote", "> b\n$$\nx\n$$", ".xxx"},
		{"after a lazy line of a quote", "> b\nc\n$$\nx\n$$", "....."},
		{"after a heading", "## a\n$$\nx\n$$", ".xxx"},
		{"after # in a paragraph", "a\n# b\n$$\nx\n$$", "....."},
		{"after a table row", "| a | b\n$$\nx\n$$", ".xxx"},
		{"after a one-pipe line", "| a\n$$\nx\n$$", "...."},
		{"after a plain line below a table", "| a | b\nc\n$$\nx\n$$", "....."},
		{"after a list item", "- a\n$$\nx\n$$", ".xxx"},
		{"after a lazy list line", "- a\nb\n$$\nx\n$$", "..xxx"},
		{"after an HTML comment below a list item", "- a\n<!-- c -->\n$$\nx\n$$", "....."},
		// Un "$$" pegado a una etiqueta puede abrir una fórmula o no, según
		// dónde termine la etiqueta: no se marca, y su cierre no abre otra.
		{"a $$ glued to a tag, then its close", "<<map>>\n$$\nx\n\n$$\ny", "......"},
		{"a $$ after --- in a paragraph, then its close", "a\n---\n$$\nx\n\n$$\ny", "......."},
		{"a $$ after # in a paragraph, then its close", "a\n# b\n$$\nx\n\n$$\ny", "......."},
		{"inside a code fence", "```\n$$\nx\n```\ny", "....."},
		{"after a code fence", "```\ny\n```\n$$\nx\n$$", "...xxx"},
		{"in a tag body", "<<chart>>\n$$\nx\n\ny", "....."},
		{"in a note", ":::note\n$$\nx\n$$\n:::", "....."},
		{"in a nested note", ":::note\n:::tip\nx\n:::\n\n$$\nx\n$$\n:::", "........."},
		{"after a note", ":::note\nx\n:::\n$$\nx\n$$", "...xxx"},
		{"after a one-line note", ":::note x :::\n$$\nx\n$$", ".xxx"},
		{"before start", "$$\nx\n$$", "..."},
		{"after a grid with closed columns", "::: grid\n::: column\na\n:::\n::: column\nb\n:::\n:::\n\n$$\nx\n$$", ".........xxx"},
		{"after a grid with open columns", "::: grid\n::: column\na\n::: column\nb\n:::\n\n$$\nx\n$$", ".......xxx"},
		{"after a grid, glued to its close", "::: grid\n::: column\na\n:::\n$$\nx\n$$", "....xxx"},
		{"in a grid column", "::: grid\n::: column\na\n\n$$\nx\n$$\n:::\n:::", "..........."},
		{"in the second open column", "::: grid\n::: column\na\n::: column\n\n$$\nx\n$$\n:::", ".........."},
		{"tilde fence", "~~~math\nx\n~~~\ny", "xxx."},
		{"longer tilde close", "~~~math\nx\n~~~~\ny", "xxx."},
		{"short tilde close", "~~~~math\nx\n~~~\n~~~~\ny", "xxxx."},
		{"tilde fence not closed", "~~~math\nx\ny", "..."},
		{"tilde with another info string", "~~~mathematica\nx\n~~~", "..."},
		{"tilde fence spans ---", "~~~math\nx\n---\n~~~", "xxxx"},
		{"tilde fence after a paragraph", "a\n~~~math\nx\n~~~", "...."},
		{"angle block", "<<math>>\nx\n\ny\n<<end>>\nz", "xxxxx."},
		{"angle block after a paragraph", "a\n<<math>>\nx\n<<end>>", ".xxx"},
		{"angle block ends at ---", "<<math>>\nx\n---\nz", "xx.."},
		// Un ":::" pegado al "<<end>>" de una etiqueta cierra su bloque aunque
		// la región de la etiqueta siga hasta la línea vacía (#566).
		{"after a note whose chart ends at its :::", ":::note\n<<chart>>\nx\n<<end>>\n:::\n\n$$\ny\n$$", "......xxx"},
		{"after a grid whose mermaid ends at its :::", "::: grid\n::: column\n<<mermaid>>\nx\n<<end>>\n:::\n:::\n\n$$\ny\n$$", "........xxx"},
		{"after a note whose formula ends at its :::", ":::note\n<<math>>\nx\n<<end>>\n:::\n\n$$\ny\n$$", "......xxx"},
		{"a ::: in a fence in a note does not close it", ":::note\n```\n:::\n```\n\n$$\nx\n$$\n:::", "........."},
		{"after a note closed by ---", ":::note\nx\n---\n$$\ny\n$$", "...xxx"},
		{"a grid column goes on after ---", "::: grid\n::: column\nx\n---\n$$\ny\n$$", "......."},
		{"a note after a chart opens a block", "<<chart>>\nx\n<<end>>\n:::note\n\n$$\ny\n$$\n:::", "........."},
		{"after #1 in a paragraph", "#1 en ventas\n$$\nx\n$$", "...."},
		{"after a #tag", "#etiqueta\n$$\nx\n$$", "...."},
		{"after ## glued to a paragraph", "a\n##Resumen\n$$\nx\n$$", "....."},
		{"after ## with a space in a paragraph", "a\n## Resumen\n$$\nx\n$$", "..xxx"},
		{"after ### in a paragraph", "a\n### Resumen\n$$\nx\n$$", "..xxx"},
		{"after bold italic text", "***Nota:*** x\n$$\nx\n$$", "...."},
		{"after underscored text", "___Importante___ x\n$$\nx\n$$", "...."},
		{"after a thematic break", "* * *\n$$\nx\n$$", ".xxx"},
		{"after a three-digit number", "100. x\n$$\nx\n$$", "...."},
		// Un documento lee "####### siete" como encabezado de nivel 6; una
		// presentación, como texto. La regla no sabe el dialecto.
		{"after seven #", "####### siete\n$$\nx\n$$", "...."},
		{"after a list that starts at 01 in a paragraph", "a\n01. b\n$$\nx\n$$", "..xxx"},
		// Un "```" de una fórmula es de la fórmula: no abre una cerca, y la
		// siguiente fórmula se marca. Y el "```" de afuera abre la cerca que
		// el parser abre: la fórmula de adentro no se marca (#571).
		{"a ``` in a formula opens no fence", "$$\n```\n$$\n\n$$\nx\n$$", "xxx.xxx"},
		{"the fence after a formula with ```", "$$\n```\n$$\n```\n$$\nx\n$$\n```", "xxx....."},
		// Una etiqueta de una fórmula tampoco abre la región de una etiqueta:
		// lo que sigue a la fórmula es un párrafo, y el "$$" pegado a él, texto.
		{"a tag in a formula opens no tag region", "$$\n<<mermaid>>\n$$\na\n$$\nx\n$$", "xxx...."},
		{"a formula right after one with a tag", "$$\n<<mermaid>>\n$$\n$$\nx\n$$", "xxxxxx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(tc.lines, "\n")
			start := 0
			if tc.name == "before start" {
				start = len(lines)
			}
			got := FormulaLines(lines, start, false)
			want := make([]bool, len(lines))
			for i := range want {
				want[i] = tc.want[i] == 'x'
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("FormulaLines(%q) = %v, want %v", tc.lines, got, want)
			}
		})
	}
}

// Con math-source-v1, el parser abre y cierra un bloque $$ como parseLiteral:
// sin recortar la línea, así que "$$ x $$  " abre un bloque de varias líneas y
// "k $$  " no lo cierra, "$$   " sí, y "$$$$" es una fórmula vacía de una línea.
// El "\r" de CRLF es del final de la línea: "k $$\r" cierra.
func TestFormulaLinesLiteral(t *testing.T) {
	for _, tc := range []struct{ name, lines, legacy, literal string }{
		{"one-line formula with trailing spaces", "$$ x $$  \na\nb\n$$", "x...", "xxxx"},
		{"closing line with trailing spaces", "$$\na\nb $$  \nc\n$$", "xxx..", "xxxxx"},
		{"bare closing line with trailing spaces", "$$\na\n$$   \nc", "xxx.", "xxx."},
		{"$$$$", "$$$$\na\nb $$\nc", "xxx.", "x..."},
		{"CRLF closing line", "$$\r\na\r\nb $$\r\nc\r\n$$\r", "xxx..", "xxx.."},
		{"CRLF one-line formula", "$$x$$\r\na\r\nb $$\r", "x..", "x.."},
		{"CRLF closing line with spaces", "$$\r\na\r\nb $$  \r\nc\r\n$$\r", "xxx..", "xxxxx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(tc.lines, "\n")
			for _, mode := range []struct {
				literal bool
				want    string
			}{{false, tc.legacy}, {true, tc.literal}} {
				got := FormulaLines(lines, 0, mode.literal)
				want := make([]bool, len(lines))
				for i := range want {
					want[i] = mode.want[i] == 'x'
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("literal=%v: FormulaLines(%q) = %v, want %v", mode.literal, tc.lines, got, want)
				}
			}
		})
	}
}

// DeclaresMathSource lee ast_capabilities en lista de bloque o entre corchetes.
func TestDeclaresMathSource(t *testing.T) {
	for fm, want := range map[string]bool{
		"---\nast_capabilities:\n  - math-source-v1\n---":                               true,
		"---\nast_capabilities: [typed-headings-v1, math-source-v1]\n---":               true,
		"---\nast_capabilities:\n  - \"math-source-v1\"\n---":                           true,
		"---\nast_capabilities:\n  - typed-headings-v1\n---":                            false,
		"---\ntitle: math-source-v1\n---":                                               false,
		"---\nast_capabilities:\n  - typed-headings-v1\ntags:\n  - math-source-v1\n---": false,
	} {
		if got := DeclaresMathSource(strings.Split(fm, "\n")); got != want {
			t.Errorf("DeclaresMathSource(%q) = %v, want %v", fm, got, want)
		}
	}
}

// FormulaMarks lee math-source-v1 del frontmatter de lines o de
// SetMathSource, que el normalizador llena cuando la regla recibe solo el
// cuerpo.
func TestMathSourceFormulaMarks(t *testing.T) {
	const body = "$$ x $$  \na\n$$"
	marks := func(m *MathSource, src string) string {
		var b strings.Builder
		for _, x := range m.FormulaMarks(strings.Split(src, "\n")) {
			if x {
				b.WriteByte('x')
			} else {
				b.WriteByte('.')
			}
		}
		return b.String()
	}
	if got := marks(&MathSource{}, body); got != "x.." {
		t.Errorf("legacy: %s, want x..", got)
	}
	literal := &MathSource{}
	literal.SetMathSource(true)
	if got := marks(literal, body); got != "xxx" {
		t.Errorf("SetMathSource(true): %s, want xxx", got)
	}
	if got := marks(&MathSource{}, "---\nast_capabilities:\n  - math-source-v1\n---\n"+body); got != "....xxx" {
		t.Errorf("frontmatter: %s, want ....xxx", got)
	}
}

// RewriteOutsideFormulas no deja que lo reescrito cambie dónde empieza una
// fórmula: aquí, la línea "## B" pasaría a texto y el "$$" que la sigue
// quedaría en un párrafo.
func TestRewriteOutsideFormulas(t *testing.T) {
	lines := strings.Split("## B\n$$\n## C\n$$", "\n")
	got, modified := (&MathSource{}).RewriteOutsideFormulas(lines, func(out []string, math func(int) bool) bool {
		changed := false
		for i, l := range out {
			if strings.HasPrefix(l, "## ") && !math(i) {
				out[i] = "**" + l[3:] + "**"
				changed = true
			}
		}
		return changed
	})
	// "## B" convertido dejaría el "$$" en un párrafo y la fórmula
	// desaparecería: se queda, y "## C" es de la fórmula.
	if want := "## B\n$$\n## C\n$$"; modified || strings.Join(got, "\n") != want {
		t.Errorf("got %q (modified %v), want %q", strings.Join(got, "\n"), modified, want)
	}
	// Sin fórmula debajo, convierte como siempre.
	got, modified = (&MathSource{}).RewriteOutsideFormulas(strings.Split("## B\ntexto\n## C", "\n"), func(out []string, math func(int) bool) bool {
		changed := false
		for i, l := range out {
			if strings.HasPrefix(l, "## ") && !math(i) {
				out[i] = "**" + l[3:] + "**"
				changed = true
			}
		}
		return changed
	})
	if want := "**B**\ntexto\n**C**"; !modified || strings.Join(got, "\n") != want {
		t.Errorf("got %q (modified %v), want %q", strings.Join(got, "\n"), modified, want)
	}
	if strings.Join(lines, "\n") != "## B\n$$\n## C\n$$" {
		t.Errorf("rewrote its input: %q", lines)
	}
}
