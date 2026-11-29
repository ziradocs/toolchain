// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package base

import (
	"strings"

	"go.ziradocs.com/core/v2/internal/elements"
)

// Las reglas del normalizador no tocan las líneas de una fórmula en bloque
// (#557, #571). Este archivo dice cuáles son, con la apertura y el cierre del
// parser. Vivía en la regla de tablas (rules/enhancement/tables.go), la
// primera que lo necesitó.

// SpecialBlockLines dice, para cada línea de lines, lo mismo que
// TablesRule.isInSpecialBlock(lines, i), en una sola pasada: el estado de la cerca
// antes de cada línea y, para las etiquetas <<...>>, la última línea "---" o
// <<...>> anterior y si hubo una línea vacía desde ella.
func SpecialBlockLines(lines []string) []bool {
	out := make([]bool, len(lines))
	inFence := false
	tag, blank := false, false // la última marca es una etiqueta; hubo una línea vacía después
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		// Lo de antes de la línea i: la cerca abierta o, si no, la etiqueta
		// sin una línea vacía o "---" entre ella y la línea i inclusive.
		out[i] = inFence || (tag && !blank && line != "" && line != "---")
		if inFence {
			if line == "```" {
				inFence = false
			}
		} else if strings.HasPrefix(line, "```") {
			inFence = true
		}
		switch {
		case line == "---":
			tag = false
		case strings.HasPrefix(line, "<<") && strings.HasSuffix(line, ">>"):
			tag, blank = true, false
		case line == "":
			blank = true
		}
	}
	return out
}

// FormulaLines dice, para cada línea, si es parte de una fórmula en bloque,
// de la línea que la abre a la que la cierra. Calca la apertura y el cierre
// de MathParser (core/internal/elements/math.go) en flex:
//
//   - Una línea que empieza con "$$" abre una fórmula. Si lo que sigue a ese
//     "$$" termina en "$$" (y no es solo "$$"), la fórmula es esa línea; si
//     no, sigue hasta la primera línea que termine en "$$", inclusive, o
//     hasta un "---", que no es de la fórmula, o hasta el final. Con
//     math-source-v1 (literal) el parser no recorta la línea antes de buscar
//     el "$$" de cierre (solo le quita el "\r" de CRLF), y "$$$$" es una
//     fórmula vacía de una línea (MathParser.parseLiteral); aquí es igual.
//   - "~~~math" (tres o más ~) abre una fórmula que cierra el primer fence
//     de ~, al menos tan largo, inclusive. Sin cierre no es fórmula. El
//     fence de ``` ya lo salta SpecialBlockLines.
//   - "<<math>>" abre una fórmula que sigue hasta "<<end>>", inclusive, o
//     hasta un "---", que no es de ella, o hasta el final. Puede tener líneas
//     vacías, donde SpecialBlockLines da por terminada la etiqueta.
//
// Solo es fórmula donde el parser llama a MathParser: al principio de un
// elemento. Un "$$" o un "~~~math" pegado a la línea de un párrafo es texto de
// ese párrafo (TextParser no corta ahí; "<<math>>" sí lo corta), y el cuerpo
// de un bloque ":::" no lee fórmulas (nestedContentParsers no tiene a
// MathParser). Ahí las reglas reescriben como antes: las líneas que siguen son
// texto o una tabla para el parser, no una fórmula. Donde no es seguro qué
// lee el parser, las reglas también reescriben como antes: después de un "# ",
// un "---" o un "***" pegados a un párrafo (en una presentación siguen el
// párrafo, en un documento no), después de una línea de siete "#" o más con
// texto (un documento la lee como encabezado de nivel 6, una presentación como
// texto), en una columna "::: column typed" (que sí lee
// fórmulas), después de un ":::" que no cierra su bloque y justo después de
// un "<<end>>" (lo que sigue a una etiqueta hasta la línea vacía es un bloque
// especial).
//
// Los bloques ":::" se siguen en todas las líneas menos en las de una cerca
// de código, también en las que siguen a una etiqueta <<...>>: un ":::" pegado
// al "<<end>>" de un <<chart>> cierra su bloque igual. Una fórmula no abre en
// una línea de un bloque especial (una cerca de código, o lo que sigue a una
// etiqueta <<...>> hasta la línea vacía, como en SpecialBlockLines) ni antes
// de start (el frontmatter). Un "```" o una etiqueta <<...>> dentro de una
// fórmula son de la fórmula: no abren ni cierran una cerca ni la región de
// una etiqueta (#571). Antes se seguían en todas las líneas, y después de una
// fórmula con un "```" las reglas veían abierta una cerca que el parser no
// abre, o al revés.
func FormulaLines(lines []string, start int, literal bool) []bool {
	out := make([]bool, len(lines))
	tildeAfter := longestTildeLineAfter(lines)
	para := false    // la línea anterior es de un párrafo
	unsure := false  // y corta el párrafo solo en un documento
	list := false    // la línea anterior es de una lista, que sigue en un renglón sin marca
	var open []byte  // bloques ":::" abiertos: 'g' un grid, 'c' una columna, 'o' otro
	gridEnd := false // cerró una columna: el grid sigue con otra columna o termina en ":::"
	inFence := false
	tag, blank := false, false // la última marca es una etiqueta; hubo una línea vacía después
	// advance lleva la cerca y la etiqueta de SpecialBlockLines por una línea
	// que no es de una fórmula. Las de una fórmula no abren ni cierran nada.
	advance := func(line string) {
		if inFence {
			inFence = line != "```"
		} else {
			inFence = strings.HasPrefix(line, "```")
		}
		switch {
		case line == "---":
			tag = false
		case strings.HasPrefix(line, "<<") && strings.HasSuffix(line, ">>"):
			tag, blank = true, false
		case line == "":
			blank = true
		}
	}
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		fenced := inFence
		special := inFence || (tag && !blank && line != "" && line != "---")
		advance(line)
		if i < start {
			continue
		}
		if fenced {
			para, list = false, false
			continue
		}
		if gridEnd {
			// GridParser: después de una columna cerrada, el grid sigue con
			// otra "::: column", cierra con su ":::" o ya terminó.
			switch {
			case line == "":
				continue
			case line == ":::":
				open, gridEnd = open[:len(open)-1], false
				para, list = false, false
				continue
			case containerKind(line) == 'c':
				open, gridEnd = append(open, 'c'), false
				continue
			default:
				open, gridEnd = open[:len(open)-1], false
			}
		}
		if len(open) > 0 {
			top := open[len(open)-1]
			switch {
			case line == ":::":
				open = open[:len(open)-1]
				gridEnd = top == 'c' && len(open) > 0 && open[len(open)-1] == 'g'
				para, list = false, false
			case line == "---":
				// Un ":::note" sin cerrar termina en "---" (SpecialBlockParser);
				// una columna de grid sigue.
				for len(open) > 0 && open[len(open)-1] == 'o' {
					open = open[:len(open)-1]
				}
				para, list = false, false
			case top == 'c' && containerKind(line) == 'c':
				// Otra columna: la anterior termina aquí, sin su ":::".
			case opensContainer(line):
				open = append(open, containerKind(line))
			}
			continue
		}
		if opensContainer(line) {
			open = append(open, containerKind(line))
			para, list = false, false
			continue
		}
		end := -1
		switch {
		case line == "<<math>>":
			end = closeAngleMath(lines, i)
		case para && !special && !unsure:
		case strings.HasPrefix(line, "$$"):
			end = closeDollarMath(lines, i, literal)
		case tildeMathFence(line) != "":
			if fence := tildeMathFence(line); i+1 < len(lines) && tildeAfter[i+1] >= len(fence) {
				end = closeTildeMath(lines, i, fence)
			}
		}
		if special || unsure && para && end >= i {
			// Justo después de una etiqueta <<...>>, hasta la línea vacía, no
			// se sabe si el parser lee una fórmula: depende de dónde termina
			// cada etiqueta. Tampoco después de una línea que solo en un
			// documento corta un párrafo (ver interruptsParagraph). No se
			// marca, pero si la línea abriría una fórmula, se salta hasta
			// donde cerraría, para no tomar su cierre por la apertura de otra
			// (#571).
			if end > i {
				i = end
			}
			unsure, para, list = false, false, false
			continue
		}
		unsure = false
		if end >= i {
			for j := i; j <= end; j++ {
				out[j] = true
			}
			i = end
			para, list = false, false
			continue
		}
		switch {
		case line == "":
			para, list = false, false
		case para:
			if interruptsParagraph(line) {
				para, list = false, startsListItem(line)
			} else {
				// "# ", "---", "***" o siete "#" con texto: un documento corta
				// aquí el párrafo, una presentación no.
				unsure = headingLevel(line) == 1 || line == "---" || isThematicBreak(line) ||
					strings.HasPrefix(line, "#######") && strings.TrimLeft(line, "#") != "" && strings.HasPrefix(strings.TrimLeft(line, "#"), " ")
			}
		case startsElement(line):
			list = startsListItem(line)
		case list && !elements.StartsOtherBlock(line):
			// Un renglón de la lista sin marca: sigue la lista. Una línea que
			// abre otro bloque para PointsParser (un "<!-- ... -->", por
			// ejemplo) la corta y empieza un párrafo.
		default:
			para, list = true, false
		}
	}
	return out
}

// DeclaresMathSource dice si el frontmatter (las líneas antes del cuerpo)
// declara math-source-v1 en ast_capabilities, en una lista de bloque o entre
// corchetes. Las reglas que reciben la fuente con su frontmatter lo leen de ahí.
func DeclaresMathSource(frontmatter []string) bool {
	inList := false
	for _, raw := range frontmatter {
		line := strings.TrimSpace(raw)
		key, value, isKey := strings.Cut(line, ":")
		switch {
		case inList && strings.HasPrefix(line, "-"):
			if strings.Trim(strings.TrimSpace(line[1:]), `"'`) == "math-source-v1" {
				return true
			}
		case isKey && strings.TrimSpace(key) == "ast_capabilities" && raw == strings.TrimLeft(raw, " \t"):
			value = strings.TrimSpace(value)
			inList = value == ""
			for _, c := range strings.Split(strings.Trim(value, "[]"), ",") {
				if strings.Trim(strings.TrimSpace(c), `"'`) == "math-source-v1" {
					return true
				}
			}
		case line != "" && raw == strings.TrimLeft(raw, " \t"):
			inList = false
		}
	}
	return false
}

// opensContainer dice si line abre un bloque ":::" que cierra un ":::" a
// secas: ":::note", "::: grid", ":::code-group". Un ":::tipo ... :::" en una
// sola línea ya se cerró.
func opensContainer(line string) bool {
	if !strings.HasPrefix(line, ":::") || strings.TrimSpace(line[3:]) == "" {
		return false
	}
	rest, closed := strings.CutSuffix(line[3:], ":::")
	return !closed || (rest != "" && !strings.HasSuffix(rest, " "))
}

// containerKind dice qué bloque ":::" abre line: 'g' un "::: grid", 'c' una
// "::: column" (también "::: column typed", que sí lee fórmulas: ahí las reglas
// reescriben como antes), 'o' cualquier otro, y 0 si no abre ninguno.
func containerKind(line string) byte {
	if !opensContainer(line) {
		return 0
	}
	name := strings.TrimSpace(line[3:])
	switch {
	case name == "grid" || strings.HasPrefix(name, "grid "):
		return 'g'
	case name == "column" || strings.HasPrefix(name, "column "):
		return 'c'
	}
	return 'o'
}

// interruptsParagraph dice si line corta un párrafo en los dos dialectos:
// TextParser.isOtherElementType (una etiqueta <<...>>, "## ", un bloque
// ":::", una directiva, una viñeta, una cerca de código, una imagen sola, una
// fila de tabla), un encabezado de nivel 3 a 6 con texto
// (flexSubsectionHeadingPrefix) y una lista que empieza en 1
// (isStartOfNumberedList). Un "# ", un "---" y un "***" cortan el párrafo
// solo en un documento, y las reglas no saben cuál es: los deja en el párrafo.
func interruptsParagraph(line string) bool {
	switch {
	case strings.HasPrefix(line, "<<") && strings.Contains(line, ">>"),
		strings.HasPrefix(line, "## "),
		strings.HasPrefix(line, ":::"),
		strings.HasPrefix(line, "@"),
		strings.HasPrefix(line, "- "), strings.HasPrefix(line, "* "), strings.HasPrefix(line, "+ "),
		strings.HasPrefix(line, "```"),
		elements.IsMarkdownImageLine(line),
		strings.HasPrefix(line, "|") && strings.Count(line, "|") >= 2,
		headingLevel(line) >= 3:
		return true
	}
	digits, _, ok := orderedNumber(line)
	return ok && strings.TrimLeft(digits, "0") == "1"
}

// startsElement dice si line, después de una línea vacía o de otro elemento,
// es de un elemento y no el principio de un párrafo: lo que corta un párrafo,
// un encabezado con texto ("# " a "###### "), una cita, una lista (numerada,
// de hasta dos dígitos, como PointsParser.CanParse), un "---" o un thematic
// break ("***", "___", "* * *").
func startsElement(line string) bool {
	return interruptsParagraph(line) || startsListItem(line) || headingLevel(line) > 0 ||
		strings.HasPrefix(line, ">") || line == "---" || isThematicBreak(line)
}

// startsListItem dice si line abre un renglón de una lista para
// PointsParser.CanParse: una viñeta ("- ", "* ", "+ ", que no sea un thematic
// break) o un número de uno o dos dígitos con "." o ")" y un espacio.
func startsListItem(line string) bool {
	if isThematicBreak(line) {
		return false
	}
	if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ") {
		return true
	}
	digits, _, ok := orderedNumber(line)
	return ok && len(digits) <= 2
}

// headingLevel da el nivel de un encabezado Markdown de uno a seis "#" con
// espacio o tab y texto después ("#1 en ventas", "##Resumen" y "#etiqueta"
// son texto), o 0.
func headingLevel(line string) int {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n == 0 || n > 6 || n >= len(line) || (line[n] != ' ' && line[n] != '\t') || strings.TrimSpace(line[n:]) == "" {
		return 0
	}
	return n
}

// orderedNumber es la función del mismo nombre de core/internal/elements
// (points.go): los dígitos y la marca de un renglón "12. x" o "12) x".
func orderedNumber(line string) (string, string, bool) {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(line) || (line[i] != '.' && line[i] != ')') || line[i+1] != ' ' {
		return "", "", false
	}
	return line[:i], line[i : i+1], true
}

// isThematicBreak es la función del mismo nombre de core/internal/elements
// (text.go): tres o más "*" o "_" iguales, con espacios o tabs entre ellos.
func isThematicBreak(line string) bool {
	if len(line) < 3 {
		return false
	}
	var marker rune
	count := 0
	for _, r := range line {
		switch r {
		case ' ', '\t':
			continue
		case '*', '_':
			if marker == 0 {
				marker = r
			} else if r != marker {
				return false
			}
			count++
		default:
			return false
		}
	}
	return count >= 3
}

// closeDollarMath da la última línea del bloque $$ que abre lines[start]:
// MathParser.parseDollarForm o, con math-source-v1, parseLiteral.
func closeDollarMath(lines []string, start int, literal bool) int {
	if literal {
		// parseLiteral: el "\r" de CRLF es del final de la línea.
		rest := strings.TrimSuffix(strings.TrimPrefix(strings.TrimLeft(lines[start], " \t"), "$$"), "\r")
		if strings.HasSuffix(rest, "$$") && len(rest) >= 2 {
			return start
		}
	} else if rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[start]), "$$")); strings.HasSuffix(rest, "$$") && rest != "$$" {
		return start
	}
	end := start
	for j := start + 1; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		if line == "---" {
			break
		}
		end = j
		if literal && (line == "$$" || strings.HasSuffix(strings.TrimSuffix(lines[j], "\r"), "$$")) || !literal && strings.HasSuffix(line, "$$") {
			break
		}
	}
	return end
}

// closeAngleMath da la última línea del bloque <<math>> que abre lines[start]
// (MathParser.parseAngleForm en flex).
func closeAngleMath(lines []string, start int) int {
	end := start
	for j := start + 1; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		if line == "---" {
			break
		}
		end = j
		if line == "<<end>>" {
			break
		}
	}
	return end
}

// tildeMathFence es mathFenceOpening (core/internal/elements/math.go) para
// un fence de ~: el fence de apertura si line abre un ~~~math, y "" si no.
func tildeMathFence(line string) string {
	n := 0
	for n < len(line) && line[n] == '~' {
		n++
	}
	if n < 3 || strings.TrimSpace(line[n:]) != "math" {
		return ""
	}
	return line[:n]
}

// longestTildeLineAfter da, para cada línea i, el largo de la línea más larga
// hecha solo de ~ desde i hasta el final: un ~~~math abierto en i-1 tiene
// cierre si ese largo alcanza el de su fence. Sin esto, cada ~~~math sin
// cierre recorría el resto del documento.
func longestTildeLineAfter(lines []string) []int {
	out := make([]int, len(lines)+1)
	for i := len(lines) - 1; i >= 0; i-- {
		out[i] = out[i+1]
		if line := strings.TrimSpace(lines[i]); line != "" && strings.Trim(line, "~") == "" && len(line) > out[i] {
			out[i] = len(line)
		}
	}
	return out
}

// closeTildeMath da la línea que cierra el ~~~math que abre lines[start]
// (MathParser.parseFenceForm), o -1 si no hay cierre y no es fórmula.
func closeTildeMath(lines []string, start int, fence string) int {
	for j := start + 1; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		if len(line) >= len(fence) && strings.Trim(line, "~") == "" {
			return j
		}
	}
	return -1
}

// MathSource se incrusta en una regla para que sepa qué líneas son de una
// fórmula. El normalizador le declara math-source-v1 con SetMathSource
// (normalizer.Config.MathSource), porque casi todas las reglas reciben el
// cuerpo sin el frontmatter que lo declara; si la regla recibe la fuente con
// su frontmatter, también lo lee de ahí.
type MathSource struct {
	mathSource bool
}

// SetMathSource declara que la fuente usa math-source-v1.
func (m *MathSource) SetMathSource(mathSource bool) {
	m.mathSource = mathSource
}

// FormulaMarks dice, para cada línea de lines, si es de una fórmula en bloque
// (FormulaLines), sin contar el frontmatter.
func (m *MathSource) FormulaMarks(lines []string) []bool {
	start := NewDocumentAnalyzer().SkipFrontmatter(lines)
	return FormulaLines(lines, start, m.mathSource || DeclaresMathSource(lines[:start]))
}

// RewriteOutsideFormulas es para las reglas que reescriben líneas en su lugar,
// sin agregar ni quitar ninguna. rewrite recibe una copia de lines y las
// marcas de sus fórmulas, reescribe las líneas que no están marcadas y dice si
// cambió alguna. Lo que reescribe puede mover dónde lee el parser una fórmula
// más abajo: un "## B" que pasa a "**B**" deja en un párrafo el "$$" de la
// línea siguiente, que entonces ya no abre una fórmula. Por eso, si las marcas
// de la salida no son las de la entrada, vuelve a reescribir lines con las de
// la salida. Lo reescrito solo cambia las marcas de las líneas que siguen, así
// que en pocas vueltas la salida reescribe justo lo que queda fuera de sus
// propias fórmulas.
func (m *MathSource) RewriteOutsideFormulas(lines []string, rewrite func(out []string, math []bool) bool) ([]string, bool) {
	math := m.FormulaMarks(lines)
	var out []string
	for range 8 {
		out = append(out[:0], lines...)
		if !rewrite(out, math) {
			return lines, false
		}
		after := m.FormulaMarks(out)
		if equalMarks(after, math) {
			break
		}
		math = after
	}
	return out, true
}

func equalMarks(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// FirstMarked da la primera línea de [from, to) marcada en marks, o -1.
func FirstMarked(marks []bool, from, to int) int {
	for i := max(from, 0); i < to && i < len(marks); i++ {
		if marks[i] {
			return i
		}
	}
	return -1
}

// AnyMarked dice si alguna línea de marks está marcada.
func AnyMarked(marks []bool) bool {
	for _, m := range marks {
		if m {
			return true
		}
	}
	return false
}
