// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package base_test

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/internal/normalize/normalizer"
	"go.ziradocs.com/core/v2/internal/normalize/normalizer/base"
)

// Renglones de las fuentes al azar: lo que abre y cierra una fórmula, lo que
// las reglas reescriben y lo que cambia dónde lee el parser una fórmula
// (párrafos, encabezados, etiquetas, bloques ":::", listas, cercas).
var formulaProbeLines = []string{
	"", "", "", "", "Texto.", "más texto", "# T", "## X", "### Y", "####### z",
	"---", "***", "***", "___", "* * *", "- - -", " *** ",
	"$$", "$$", "$$", "$$", "$$ x $$", "$$x", "x $$", "x", "y", "$$$$", "x $$  ",
	"<<math>>", "<<end>>", "~~~math", "~~~", "~~~~",
	"<<chart: bar>>", "<<map>>", "<<mermaid>>", "```", "```mermaid", "graph TD",
	":::note", ":::", "::: grid", "::: column", "::::code-group", "::::",
	"- a", "* b", "1. a", "2. b", "> q", "| a | b |", "<!-- c -->",
	"GRÁFICO: x", "Graph: G", "a<sub>2</sub>", "![i](img.png)", "@note",
}

// Renglones que alguna regla reescribe.
var rewrittenProbeLines = []string{
	"## B", "## D", "- a", "GRÁFICO: x", "Graph: G", "a<sub>2</sub>", "![i](img.png)", "***", "- - -", "Texto.", "### Y", "# T",
}

// formulaProbeSource arma una fuente al azar: a veces con front matter (con o
// sin math-source-v1), a veces con un separador en la primera línea, a veces
// con CRLF.
func formulaProbeSource(r *rand.Rand) (string, bool) {
	var lines []string
	mathSource := false
	switch r.Intn(5) {
	case 0:
		lines = append(lines, "---", "title: T", "---", "")
	case 1:
		lines = append(lines, "---", "title: T", "ast_capabilities: [math-source-v1]", "---", "")
		mathSource = true
	}
	if r.Intn(6) == 0 {
		lines = append(lines, []string{"***", "___", "* * *", "- - -", "---"}[r.Intn(5)])
	}
	pick := func(from []string) string { return from[r.Intn(len(from))] }
	for n := 4 + r.Intn(26); n > 0; n-- {
		lines = append(lines, pick(formulaProbeLines))
		if r.Intn(40) == 0 {
			// Una línea que una regla reescribe justo arriba de un "$$" y,
			// debajo, una que corta el párrafo: en la salida la fórmula
			// puede abrir en otra línea que en la entrada.
			lines = append(lines, pick(rewrittenProbeLines), pick(rewrittenProbeLines), "$$",
				pick([]string{"- a", "## C", "> q", "| a | b |", "1. a", "<<chart: bar>>", "# T", ":::note"}),
				pick([]string{"$$ y", "$$", "<<math>>", "~~~math"}))
			for k := r.Intn(3); k >= 0; k-- {
				lines = append(lines, pick(rewrittenProbeLines))
			}
			lines = append(lines, pick([]string{"z $$", "<<end>>", "~~~"}))
		}
	}
	eol := "\n"
	if r.Intn(10) == 0 {
		eol = "\r\n"
	}
	return strings.Join(lines, eol), mathSource
}

// isSeparator es SeparatorsRule.isMarkdownSeparator.
func isSeparator(line string) bool {
	if len(line) < 3 || (line[0] != '-' && line[0] != '*' && line[0] != '_') {
		return false
	}
	count := 0
	for _, c := range line {
		if c == rune(line[0]) {
			count++
		} else if c != ' ' {
			return false
		}
	}
	return count >= 3
}

// keptLines dice, para cada línea de out, si viene igual de in: por posición
// si la regla no agregó ni quitó líneas, y si no, por la subsecuencia común
// más larga.
func keptLines(in, out []string) []bool {
	kept := make([]bool, len(out))
	if len(in) == len(out) {
		for j := range out {
			kept[j] = in[j] == out[j]
		}
		return kept
	}
	lcs := make([][]int, len(in)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(out)+1)
	}
	for i := len(in) - 1; i >= 0; i-- {
		for j := len(out) - 1; j >= 0; j-- {
			if in[i] == out[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	for i, j := 0, 0; i < len(in) && j < len(out); {
		switch {
		case in[i] == out[j]:
			kept[j] = true
			i, j = i+1, j+1
		case lcs[i+1][j] >= lcs[i][j+1]:
			i++
		default:
			j++
		}
	}
	return kept
}

// Lo que cada regla deja como se escribió se lee en su propia salida: ninguna
// regla cambia una línea que en el texto que deja es de una fórmula, y
// SeparatorsRule convierte en "---" todo separador que en ese texto no lo es.
// La marca de la salida es la de ReferenceFormulaLines, con el front matter y
// math-source-v1 de la salida.
//
// MermaidRule, CodeGroupFormatterRule y MarkdownSlideStructureRule quedan
// fuera: cambian dónde empieza y termina un bloque (un ```mermaid pasa a
// <<mermaid>> con sus líneas sangradas, un ::::code-group a :::code-group, un
// "---" que la regla mete antes de un "## " cierra un ":::note"), y en su
// salida la marca puede ver una fórmula donde la entrada tenía el cuerpo de
// ese bloque. Pasa igual desde el primer commit de #579; aquí solo se cuentan.
func TestRulesLeaveTheFormulasOfTheirOutput(t *testing.T) {
	n := 20000
	if testing.Short() {
		n = 2000
	}
	r := rand.New(rand.NewSource(579))
	rules := normalizer.GetTransformRules(nil)
	analyzer := base.NewDocumentAnalyzer()
	violations := map[string]int{}
	blockRules := map[string]bool{
		"*enhancement.MermaidRule":              true,
		"*enhancement.CodeGroupFormatterRule":   true,
		"*structure.MarkdownSlideStructureRule": true,
	}
	known := map[string]int{}
	limitHits := base.FrontmatterPassLimitHits()
	total := 0
	for k := 0; k < n; k++ {
		src, declared := formulaProbeSource(r)
		mathSource := declared && r.Intn(2) == 0
		in := strings.Split(src, "\n")
		for _, rule := range rules {
			if s, ok := rule.(interface{ SetMathSource(bool) }); ok {
				s.SetMathSource(mathSource)
			}
			got, err := rule.Apply(src)
			if err != nil {
				continue
			}
			out := strings.Split(got, "\n")
			start := analyzer.SkipFrontmatter(out)
			marks := base.ReferenceFormulaLines(out, start, mathSource || base.DeclaresMathSource(out[:start]))
			kept := keptLines(in, out)
			name := fmt.Sprintf("%T", rule)
			separators := name == "*structure.SeparatorsRule"
			for j, line := range out {
				kind := ""
				switch {
				case marks[j] && !kept[j]:
					kind = name + " reescribió una línea de fórmula"
				case separators && !marks[j] && strings.TrimSpace(line) != "---" && isSeparator(strings.TrimSpace(line)):
					kind = name + " dejó un separador fuera de fórmula"
				}
				if kind == "" {
					continue
				}
				if blockRules[name] {
					known[name]++
					break
				}
				if violations[kind] < 3 {
					t.Errorf("%s, línea %d:\n%q\n->\n%q", kind, j, src, got)
				}
				violations[kind]++
				total++
				break
			}
		}
	}
	for kind, c := range violations {
		t.Logf("%s: %d", kind, c)
	}
	for name, c := range known {
		t.Logf("%s, fuera de la prueba: %d fuentes", name, c)
	}
	if hits := base.FrontmatterPassLimitHits() - limitHits; hits != 0 {
		t.Errorf("RewriteOutsideFormulas llegó %d veces a su tope de pasadas", hits)
	}
	t.Logf("%d fuentes, %d violaciones", n, total)
}

// La marca de FormulaLines es la de ReferenceFormulaLines en las mismas
// fuentes al azar, y también la de formulaScanner.marked cuando la regla no
// reescribe nada: lo que marked mira de una línea antes de leerla es lo que
// step decide al leerla.
func TestFormulaLinesMatchesReference(t *testing.T) {
	n := 20000
	if testing.Short() {
		n = 2000
	}
	r := rand.New(rand.NewSource(566))
	analyzer := base.NewDocumentAnalyzer()
	for k := 0; k < n; k++ {
		src, literal := formulaProbeSource(r)
		lines := strings.Split(src, "\n")
		start := analyzer.SkipFrontmatter(lines)
		want := base.ReferenceFormulaLines(lines, start, literal)
		for name, got := range map[string][]bool{
			"FormulaLines":                   base.FormulaLines(lines, start, literal),
			"marked":                         base.MarkedInOrder(lines, start, literal, false),
			"marked, como en SeparatorsRule": base.MarkedInOrder(lines, start, literal, true),
		} {
			for j := range want {
				if got[j] != want[j] {
					t.Fatalf("línea %d: %s = %v, referencia %v\n%q", j, name, got[j], want[j], src)
				}
			}
		}
	}
}
