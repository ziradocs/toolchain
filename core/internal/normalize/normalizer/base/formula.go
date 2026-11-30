// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package base

import (
	"slices"
	"sort"
	"strings"
	"sync/atomic"

	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/internal/fence"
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
	ix := fence.NewIndex()
	inFence, fenceEnd := false, -1
	tag, blank := false, false // la última marca es una etiqueta; hubo una línea vacía después
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		// Lo de antes de la línea i: la cerca abierta o, si no, la etiqueta
		// sin una línea vacía o "---" entre ella y la línea i inclusive.
		out[i] = inFence || (tag && !blank && line != "" && line != "---")
		// La cerca con la regla del parser (internal/fence): cierra en su
		// línea de cierre, no en la primera ``` exacta.
		if inFence {
			if i == fenceEnd {
				inFence = false
			}
		} else if f, ok := openCodeFence(ix, lines, i, line); ok {
			inFence, fenceEnd = true, fenceEndOf(ix, lines, i, f)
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
	s := newFormulaScanner(lines, start, literal)
	for s.pos < len(lines) {
		s.step()
	}
	return s.marks
}

// formulaScanner es FormulaLines línea por línea, para las reglas que
// reescriben mientras leen (ver marked).
type formulaScanner struct {
	lines      []string
	start      int
	literal    bool
	tildeAfter []int
	marks      []bool
	pos        int  // la siguiente línea por leer
	para       bool // la línea anterior es de un párrafo
	unsure     bool // y corta el párrafo solo en un documento
	// el párrafo es el texto después de una fórmula de una línea, que una
	// línea que abre con "$$" corta (attachTrailingText)
	trailingPara bool
	list         bool   // la línea anterior es de una lista, que sigue en un renglón sin marca
	open         []byte // bloques ":::" abiertos: 'g' un grid, 'c' una columna, 'o' otro
	gridEnd      bool   // cerró una columna: el grid sigue con otra columna o termina en ":::"
	inFence      bool
	fenceEnd     int // la línea donde cierra la cerca abierta, o -1
	fences       *fence.Index
	tag, blank   bool // la última marca es una etiqueta; hubo una línea vacía después
	// Una posible fórmula sin marcar sigue abierta (ver unsureFormula): '$'
	// un bloque $$, 'a' un <<math>>, '~' un ~~~math con un fence de
	// tildeFence tildes; 0 si no hay ninguna.
	maybe      byte
	tildeFence int
	// maybeLines, si no es nil, recibe las líneas de las posibles fórmulas sin
	// marcar, de la que abre a la que cierra. written, si no es nil, son las
	// de las líneas como se escribieron (ver RewriteSeparatorsOutsideFormulas):
	// una fórmula $$ o <<math>> que abre en una de ellas no se marca.
	maybeLines, written []bool
	// index dice dónde cierra o se detiene una fórmula de flex abierta (ver
	// indexedEnd y closesBelow).
	index *elements.MathIndex
}

func newFormulaScanner(lines []string, start int, literal bool) *formulaScanner {
	return &formulaScanner{
		lines:      lines,
		start:      start,
		literal:    literal,
		tildeAfter: longestTildeLineAfter(lines),
		marks:      make([]bool, len(lines)),
		fenceEnd:   -1,
		fences:     fence.NewIndex(),
	}
}

// openCodeFence dice si la línea i (line, recortada) abre una cerca de código
// con la regla del parser (internal/fence): una de backticks, o una de tildes
// que cierra. Un ~~~math es una fórmula (formulaKind), no una cerca.
func openCodeFence(ix *fence.Index, lines []string, i int, line string) (fence.Fence, bool) {
	if !strings.HasPrefix(line, "```") && !strings.HasPrefix(line, "~~~") || tildeMathFence(line) != "" {
		return fence.Fence{}, false
	}
	return ix.At(lines, i)
}

// fenceEndOf es la línea donde cierra la cerca f que abre en i, o -1 si
// llega al final.
func fenceEndOf(ix *fence.Index, lines []string, i int, f fence.Fence) int {
	end, closed, _ := ix.End(lines, i, f)
	if !closed {
		return -1
	}
	return end
}

// advance lleva la cerca y la etiqueta de SpecialBlockLines por una línea que
// no es de una fórmula. Las de una fórmula no abren ni cierran nada.
func (s *formulaScanner) advance(i int, line string) {
	if s.inFence {
		s.inFence = s.fenceEnd < 0 || i < s.fenceEnd
	} else if f, ok := openCodeFence(s.fences, s.lines, i, line); ok {
		s.inFence, s.fenceEnd = true, fenceEndOf(s.fences, s.lines, i, f)
	}
	switch {
	case line == "---":
		s.tag = false
	case strings.HasPrefix(line, "<<") && strings.HasSuffix(line, ">>"):
		s.tag, s.blank = true, false
	case line == "":
		s.blank = true
	}
}

// marked dice si la línea i es de una fórmula, leyendo las líneas anteriores
// como están ahora en lines: una regla que reescribe de arriba abajo pregunta
// por la línea i después de reescribir las anteriores, así que la marca es la
// del texto que deja. i no puede ser menor que una línea por la que ya
// preguntó. La línea i todavía no se lee (step la lee cuando la regla
// pregunta por una de más abajo, ya reescrita): marked solo mira si abre una
// fórmula, sin cambiar nada. Una línea que abre una fórmula queda marcada, y
// la regla no la reescribe, así que mirarla antes de que la regla pase por
// ella da lo mismo.
func (s *formulaScanner) marked(i int) bool {
	for s.pos < i {
		s.step()
	}
	if i < s.pos {
		return s.marks[i]
	}
	return s.formulaAt(i)
}

// formulaAt dice si la línea i abre una fórmula marcada con el estado de
// antes de leerla. Es lo que decide step, sin cambiar nada.
func (s *formulaScanner) formulaAt(i int) bool {
	blank := s.blank
	if s.maybe == '$' && dollarLineClass(s.lines[i], strings.TrimSpace(s.lines[i]), s.literal) == elements.DollarLineStop &&
		strings.TrimSpace(s.lines[i]) != "---" {
		// Una fórmula de una línea detiene la posible fórmula $$ (step la
		// termina con endMaybeBefore) y se lee como cualquier línea.
		blank = blank || i > 0 && strings.TrimSpace(s.lines[i-1]) == ""
	} else if s.maybe != 0 {
		return false
	}
	if i < s.start || s.inFence {
		return false
	}
	line := strings.TrimSpace(s.lines[i])
	special := s.tag && !blank && line != "" && line != "---"
	open := len(s.open)
	if s.gridEnd {
		if line == "" || line == ":::" || containerKind(line) == 'c' {
			return false
		}
		open--
	}
	if open > 0 || opensContainer(line) {
		return false
	}
	kind := s.formulaKind(i, line, special)
	if kind == 0 || special || s.unsure && s.para && kind != 'a' {
		return false
	}
	return !s.moved(i, kind)
}

// moved dice si la fórmula de tipo kind que abre la línea i es de una posible
// fórmula sin marcar en el texto como se escribió (written), y un "---" la
// termina.
func (s *formulaScanner) moved(i int, kind byte) bool {
	return s.written != nil && s.written[i] && kind != '~'
}

// formulaKind dice qué fórmula abriría la línea i fuera de un bloque ":::",
// con marca o sin ella: '$' un bloque $$, 'a' un <<math>>, '~' un ~~~math con
// cierre, o 0. Lo decide la línea i (y, para un ~~~math, si hay un cierre más
// abajo): un $$ o un <<math>> abren aunque no cierren.
func (s *formulaScanner) formulaKind(i int, line string, special bool) byte {
	switch {
	case line == "<<math>>":
		return 'a'
	case s.para && !special && !s.unsure && (!s.trailingPara || !strings.HasPrefix(line, "$$")):
	case strings.HasPrefix(line, "$$"):
		return '$'
	case tildeMathFence(line) != "":
		if i+1 < len(s.lines) && s.tildeAfter[i+1] >= len(tildeMathFence(line)) {
			return '~'
		}
	}
	return 0
}

// formulaEnd da la última línea de la fórmula de tipo kind que abre la línea i.
func (s *formulaScanner) formulaEnd(i int, line string, kind byte) int {
	switch kind {
	case 'a':
		return s.indexedEnd(i, elements.MathFormAngle)
	case '$':
		if dollarMathOneLine(s.lines[i], s.literal) {
			return i
		}
		form := elements.MathFormDollar
		if s.literal {
			form = elements.MathFormDollarLiteral
		}
		return s.indexedEnd(i, form)
	}
	return closeTildeMath(s.lines, i, tildeMathFence(line))
}

// indexedEnd es closeFlexMath con el elements.MathIndex de las líneas: una
// fórmula sin cierre no recorre el resto del documento (las líneas de abajo
// de i están como se escribieron, ver marked).
func (s *formulaScanner) indexedEnd(i, form int) int {
	if s.index == nil {
		s.index = elements.NewMathIndexFor(s.lines)
	}
	j, closes := s.index.Stop(form, i+1)
	if closes {
		return j
	}
	boundary := -1
	if b := s.index.FirstBoundary(i + 1); b < j {
		boundary = b
	}
	return unclosedEnd(s.lines, i, boundary, j)
}

// step lee la línea pos y avanza pos, hasta después de su fórmula si la abre.
func (s *formulaScanner) step() {
	i := s.pos
	s.pos = i + 1
	line := strings.TrimSpace(s.lines[i])
	if s.maybe != 0 && s.maybe != '~' && elements.FlexMathBoundary(line) && !s.closesBelow(i) {
		// Una posible fórmula $$ o <<math>> que no llega a su cierre termina
		// antes del límite de lámina o sección, como en closeFlexMath: sin
		// las líneas en blanco de antes del límite, que se leen como fuera
		// de ella.
		s.endMaybeBefore(i)
	}
	if s.maybe != 0 {
		// La posible fórmula sin marcar cierra como la cerraría el parser,
		// con la línea como está: es la del texto que deja la regla (ver
		// unsureFormula). Un "---" la termina sin ser de ella.
		if line != "---" && (s.maybe != '$' || dollarLineClass(s.lines[i], line, s.literal) != elements.DollarLineStop) || s.maybe == '~' {
			if s.maybeLines != nil {
				s.maybeLines[i] = true
			}
			if s.closesMaybe(i, line) {
				s.maybe = 0
			}
			return
		}
		if line == "---" {
			s.maybe = 0
		} else {
			// Una fórmula de una línea la detiene sin ser de ella.
			s.endMaybeBefore(i)
		}
	}
	fenced := s.inFence
	special := s.inFence || (s.tag && !s.blank && line != "" && line != "---")
	s.advance(i, line)
	if i < s.start {
		return
	}
	if fenced {
		s.para, s.list = false, false
		return
	}
	if s.gridEnd {
		// GridParser: después de una columna cerrada, el grid sigue con
		// otra "::: column", cierra con su ":::" o ya terminó.
		switch {
		case line == "":
			return
		case line == ":::":
			s.open, s.gridEnd = s.open[:len(s.open)-1], false
			s.para, s.list = false, false
			return
		case containerKind(line) == 'c':
			s.open, s.gridEnd = append(s.open, 'c'), false
			return
		default:
			s.open, s.gridEnd = s.open[:len(s.open)-1], false
		}
	}
	if len(s.open) > 0 {
		top := s.open[len(s.open)-1]
		switch {
		case line == ":::":
			s.open = s.open[:len(s.open)-1]
			s.gridEnd = top == 'c' && len(s.open) > 0 && s.open[len(s.open)-1] == 'g'
			s.para, s.list = false, false
		case line == "---":
			// Un ":::note" sin cerrar termina en "---" (SpecialBlockParser);
			// una columna de grid sigue.
			for len(s.open) > 0 && s.open[len(s.open)-1] == 'o' {
				s.open = s.open[:len(s.open)-1]
			}
			s.para, s.list = false, false
		case top == 'c' && containerKind(line) == 'c':
			// Otra columna: la anterior termina aquí, sin su ":::".
		case opensContainer(line):
			s.open = append(s.open, containerKind(line))
		}
		return
	}
	if opensContainer(line) {
		s.open = append(s.open, containerKind(line))
		s.para, s.list = false, false
		return
	}
	kind := s.formulaKind(i, line, special)
	if special || s.unsure && s.para && kind != 0 && kind != 'a' || kind != 0 && s.moved(i, kind) {
		if s.maybeLines != nil && kind != 0 {
			s.maybeLines[i] = true
		}
		s.unsureFormula(i, line, kind)
		s.unsure, s.para, s.list = false, false, false
		return
	}
	s.unsure = false
	if kind != 0 {
		end := s.formulaEnd(i, line, kind)
		for j := i; j <= end; j++ {
			s.marks[j] = true
		}
		s.pos = end + 1
		s.para, s.list = false, false
		if kind == '$' {
			// El texto que sigue al "$$" de una fórmula de una línea es un
			// párrafo (MathParser lo lee con TextParser), que sigue en la
			// línea de abajo, o el elemento que abre.
			if trailing := closingTrailing(s.lines, i, end, s.literal); trailing != "" && trailing != "---" && !isThematicBreak(trailing) {
				if startsElement(trailing) {
					// Otro elemento que empieza en la línea: una lista sigue.
					s.list = startsListItem(trailing)
				} else {
					// El párrafo termina en una línea que abre con "$$", que
					// abre otra fórmula (attachTrailingText).
					s.para, s.trailingPara = true, true
				}
			}
		}
		return
	}
	switch {
	case line == "":
		s.para, s.list = false, false
	case !s.para && tildeMathFence(line) != "":
		// Un ~~~math sin cierre al principio de un elemento: MathParser no
		// lo toma y la línea se descarta (FLEX001). Lo de abajo empieza otro
		// elemento, no sigue un párrafo.
		s.list = false
	case s.para:
		switch {
		case s.trailingPara && (line == "---" || elements.FlexMathBoundary(line)):
			// El texto después de una fórmula termina en un "---" o en un
			// "# " o "## " (attachTrailingText), en los dos dialectos.
			s.para, s.trailingPara = false, false
		case interruptsParagraph(line):
			s.para, s.list = false, startsListItem(line)
		case isThematicBreak(line):
			// TextParser corta el párrafo en un thematic break en los dos
			// dialectos.
			s.para = false
		default:
			// "# ", "---" o siete "#" con texto: un documento corta aquí el
			// párrafo, una presentación no.
			s.unsure = headingLevel(line) == 1 || line == "---" ||
				strings.HasPrefix(line, "#######") && strings.TrimLeft(line, "#") != "" && strings.HasPrefix(strings.TrimLeft(line, "#"), " ")
		}
	case startsElement(line):
		s.list = startsListItem(line)
	case s.list && !elements.StartsOtherBlock(line):
		// Un renglón de la lista sin marca: sigue la lista. Una línea que
		// abre otro bloque para PointsParser (un "<!-- ... -->", por
		// ejemplo) la corta y empieza un párrafo.
	default:
		s.para, s.list, s.trailingPara = true, false, false
	}
}

// unsureFormula: justo después de una etiqueta <<...>>, hasta la línea
// vacía, no se sabe si el parser lee una fórmula en la línea i: depende de
// dónde termina cada etiqueta. Tampoco después de una línea que solo en un
// documento corta un párrafo (ver interruptsParagraph). kind es la fórmula que
// abriría (formulaKind). No se marca, pero si sigue en las líneas de abajo,
// queda abierta hasta su cierre, para no tomar el cierre por la apertura de
// otra (#571). Las líneas de abajo se leen en step, una por una y como la
// regla las dejó: no están marcadas y la regla puede reescribirlas, y un "***"
// que pasa a "---" termina ahí la fórmula en el texto que deja. Antes se
// saltaba hasta el cierre leído en las líneas como se escribieron, y el "$$"
// que cerraba la fórmula en la entrada abría otra en la salida.
func (s *formulaScanner) unsureFormula(i int, line string, kind byte) {
	switch kind {
	case 'a':
		s.maybe = 'a'
	case '$':
		if !dollarMathOneLine(s.lines[i], s.literal) {
			s.maybe = '$'
		}
	case '~':
		s.maybe, s.tildeFence = '~', len(tildeMathFence(line))
	}
}

// endMaybeBefore termina antes de la línea i la posible fórmula abierta, que
// no llega a su cierre: sin las líneas en blanco de antes de i, que se leen
// como fuera de ella (closeFlexMath).
func (s *formulaScanner) endMaybeBefore(i int) {
	s.maybe = 0
	for j := i - 1; j > s.start && strings.TrimSpace(s.lines[j]) == "" && s.maybeLines != nil && s.maybeLines[j]; j-- {
		s.maybeLines[j] = false
	}
	if i > 0 && strings.TrimSpace(s.lines[i-1]) == "" {
		s.blank = true
	}
}

// closesBelow dice si alguna línea de i en adelante cierra la posible
// fórmula $$ o <<math>> abierta antes de que otra la detenga o del final
// (elements.MathIndex).
func (s *formulaScanner) closesBelow(i int) bool {
	if s.index == nil {
		s.index = elements.NewMathIndexFor(s.lines)
	}
	form := elements.MathFormAngle
	if s.maybe == '$' {
		form = elements.MathFormDollar
		if s.literal {
			form = elements.MathFormDollarLiteral
		}
	}
	_, closes := s.index.Stop(form, i)
	return closes
}

// closesMaybe dice si la línea i cierra, inclusive, la posible fórmula
// abierta: closeAngleMath, closeDollarMath o closeTildeMath en una línea.
func (s *formulaScanner) closesMaybe(i int, line string) bool {
	switch s.maybe {
	case 'a':
		return line == "<<end>>"
	case '$':
		return dollarLineClass(s.lines[i], line, s.literal) == elements.DollarLineClose
	}
	return len(line) >= s.tildeFence && strings.Trim(line, "~") == ""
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
// MathParser.parseDollarForm o, con math-source-v1, parseLiteral. Sin cierre
// antes de un "---" o del final, el bloque termina antes del primer límite de
// lámina o sección (elements.FlexMathBoundary), sin las líneas en blanco de
// antes de ese límite.
func closeDollarMath(lines []string, start int, literal bool) int {
	if dollarMathOneLine(lines[start], literal) {
		return start
	}
	return closeFlexMath(lines, start, func(raw, line string) int { return dollarLineClass(raw, line, literal) })
}

// closeFlexMath da la última línea de la fórmula $$ o <<math>> que abre
// lines[start], con class como la clase de cada línea de abajo
// (elements.DollarLineClass): la línea que cierra, o, si una línea la detiene
// antes (un "---", una fórmula de una línea "$$ F $$") o no hay cierre, la
// última línea con texto antes del primer límite (elements.FlexMathBoundary),
// de esa línea o del final. Es la referencia de formulaScanner.formulaEnd, que
// lo lee con un elements.MathIndex.
func closeFlexMath(lines []string, start int, class func(raw, line string) int) int {
	boundary, stop := -1, len(lines)
	for j := start + 1; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		c := class(lines[j], line)
		if c == elements.DollarLineStop {
			stop = j
			break
		}
		if c == elements.DollarLineClose {
			return j
		}
		if boundary < 0 && elements.FlexMathBoundary(line) {
			boundary = j
		}
	}
	return unclosedEnd(lines, start, boundary, stop)
}

// unclosedEnd es la última línea de una fórmula sin cierre que abre en start:
// la última con texto antes de boundary (si lo hay) o de stop.
func unclosedEnd(lines []string, start, boundary, stop int) int {
	end := stop
	if boundary >= 0 {
		end = boundary
	}
	end--
	for end > start && strings.TrimSpace(lines[end]) == "" {
		end--
	}
	return end
}

// dollarMathOneLine dice si la línea raw, que empieza con "$$", es una
// fórmula de una línea (elements.SplitDollarLine).
func dollarMathOneLine(raw string, literal bool) bool {
	_, _, ok := elements.SplitDollarLine(dollarRest(raw, literal), literal)
	return ok
}

// dollarRest es lo que sigue al "$$" de apertura de la línea raw, como lo lee
// MathParser: recortado o, con math-source-v1 (parseLiteral), sin el "\r" de
// CRLF, que es del final de la línea.
func dollarRest(raw string, literal bool) string {
	if literal {
		return strings.TrimSuffix(strings.TrimPrefix(strings.TrimLeft(raw, " \t"), "$$"), "\r")
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "$$"))
}

// dollarTrailing es el texto que sigue a una fórmula de una línea que abre la
// línea raw, o "".
func dollarTrailing(raw string, literal bool) string {
	_, trailing, _ := elements.SplitDollarLine(dollarRest(raw, literal), literal)
	return trailing
}

// dollarLineClass es la clase de la línea raw (line, recortada) para un
// bloque $$ abierto arriba: elements.DollarLineClass o, con math-source-v1
// (parseLiteral), cierra un "$$" a secas o una línea que termina en "$$" (sin
// el "\r" de CRLF), y un "---" lo detiene.
func dollarLineClass(raw, line string, literal bool) int {
	if !literal {
		return elements.DollarLineClass(line)
	}
	switch {
	case line == "$$", strings.HasSuffix(strings.TrimSuffix(raw, "\r"), "$$"):
		return elements.DollarLineClose
	case line == "---":
		return elements.DollarLineStop
	}
	return elements.DollarLineNone
}

// angleLineClass es la clase de una línea para un <<math>> abierto arriba.
func angleLineClass(_, line string) int {
	switch line {
	case "<<end>>":
		return elements.DollarLineClose
	case "---":
		return elements.DollarLineStop
	}
	return elements.DollarLineNone
}

// closingTrailing es lo que sigue a la fórmula $$ que abre lines[start] y
// cierra en lines[end]: lo de después del último "$$" de una fórmula de una
// línea, o del "$$" del principio de una línea de cierre ("$$.", "$$, donde").
func closingTrailing(lines []string, start, end int, literal bool) string {
	if end == start {
		return dollarTrailing(lines[start], literal)
	}
	if literal {
		return ""
	}
	t := strings.TrimSpace(lines[end])
	if elements.DollarLineClass(t) != elements.DollarLineClose {
		return ""
	}
	tail, _ := elements.DollarClosingTail(t)
	return tail
}

// closeAngleMath da la última línea del bloque <<math>> que abre lines[start]
// (MathParser.parseAngleForm en flex), como closeDollarMath.
func closeAngleMath(lines []string, start int) int {
	return closeFlexMath(lines, start, angleLineClass)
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
// de arriba abajo, sin agregar ni quitar ninguna. rewrite recibe una copia de
// lines y una función que dice si una línea es de una fórmula, y reescribe las
// que no lo son. Lo que reescribe puede mover dónde lee el parser una fórmula
// más abajo: un "## B" que pasa a "**B**" deja en un párrafo el "$$" de la
// línea siguiente, que entonces ya no abre una fórmula. Por eso la marca de
// la línea i se lee con las líneas de arriba como rewrite las dejó (ver
// formulaScanner.marked), en una sola pasada. rewrite pregunta por las líneas
// en orden, sin volver a una anterior.
//
// El frontmatter también puede moverse: un "***" en la primera línea pasa a
// "---" y abre uno que la entrada no tiene, y un "***" dentro de uno lo
// cierra antes. La pasada lo toma de la entrada; si la salida tiene otro (u
// otro math-source-v1), rewrite vuelve a correr sobre lines con el de la
// salida, y antes de su cierre nada se marca. Con el frontmatter de una
// pasada, la siguiente reescribe igual las líneas hasta el "---" que lo
// cierra, que ninguna marca, así que a la tercera pasada el frontmatter ya no
// se mueve (si ninguna regla reescribe un "---"; frontmatterPassLimitHits
// cuenta las veces que no fue así). La primera pasada protege las fórmulas
// como las lee la entrada: si la salida se sostiene con ese frontmatter, se
// queda.
func (m *MathSource) RewriteOutsideFormulas(lines []string, rewrite func(out []string, math func(int) bool) bool) ([]string, bool) {
	return m.rewriteOutsideFormulas(lines, rewrite, false)
}

// RewriteSeparatorsOutsideFormulas es RewriteOutsideFormulas para una regla
// que solo reescribe líneas en "---" (SeparatorsRule). Un "---" termina una
// fórmula $$ o <<math>>, y donde la regla convierte como antes (ver
// formulaScanner.unsureFormula) termina antes la que no se marcó: el "$$" que
// la cerraba en la entrada abre otra en la salida. Una fórmula $$ o <<math>>
// de la salida que abre en una línea de una posible fórmula de la entrada,
// como esa, tampoco se marca, y la regla convierte en ella como antes: el
// primer separador que convierte la termina, así que las líneas de arriba de
// él, que la regla no tocó, son las de la fórmula de la salida. Un ~~~math,
// que un "---" no termina, se marca. En una regla que reescribe otra cosa (un
// "## B" que pasa a "**B**") eso no vale: la línea reescrita quedaría en una
// fórmula de su salida. Ahí la fórmula movida se marca. Las demás fórmulas de
// la salida se marcan, también las que mueve lo que la regla reescribe
// arriba (un "***" que pasa a "---" y cierra un ":::note").
func (m *MathSource) RewriteSeparatorsOutsideFormulas(lines []string, rewrite func(out []string, math func(int) bool) bool) ([]string, bool) {
	return m.rewriteOutsideFormulas(lines, rewrite, true)
}

func (m *MathSource) rewriteOutsideFormulas(lines []string, rewrite func(out []string, math func(int) bool) bool, separators bool) ([]string, bool) {
	// Las líneas que keepFormulas deja como se escribieron se quedan así en
	// la vuelta siguiente: la regla las lee como de una fórmula, y lo que
	// reescribe abajo lo decide con ellas como están.
	var frozen []bool
	var frozenRewrite map[int]string
	// Las lecturas que se pueden hacer: maxKeepWork líneas en total, y al
	// menos minKeepScans.
	budget := max(minKeepScans, maxKeepWork/max(len(lines), 1))
	for round := 1; ; round++ {
		out, modified := m.rewritePasses(lines, rewrite, separators, frozen)
		if !modified {
			if frozenRewrite == nil {
				return lines, false
			}
			// keepFormulas reescribe en out: no en lines, que es del que
			// llama.
			out = append([]string(nil), lines...)
		}
		rewrites := append([]string(nil), out...)
		kept, reverted, ok := m.keepFormulas(lines, out, frozenRewrite, &budget)
		if !ok {
			keepBudgetHits.Add(1)
			return lines, false
		}
		if len(reverted) == 0 {
			return kept, !slices.Equal(kept, lines)
		}
		if round == maxKeepRounds {
			keepRoundLimitHits.Add(1)
			return kept, !slices.Equal(kept, lines)
		}
		if frozen == nil {
			frozen = make([]bool, len(lines))
			frozenRewrite = map[int]string{}
		}
		for _, k := range reverted {
			frozen[k] = true
			if _, ok := frozenRewrite[k]; !ok {
				frozenRewrite[k] = rewrites[k]
			}
		}
	}
}

// maxKeepRounds es el tope de vueltas de rewriteOutsideFormulas. Las lecturas
// de una salida que hace keepFormulas en todas ellas suman a lo más
// maxKeepWork líneas (y al menos minKeepScans lecturas). Pasado eso, la regla
// no reescribe nada en la fuente: una fuente así (miles de "## X" pegados a un
// "$$", cientos de separadores en bloques sin cerrar encima de fórmulas) no se
// lee miles de veces. keepRoundLimitHits y
// keepBudgetHits cuentan las veces que se llegó a cada uno, para las pruebas.
const (
	maxKeepRounds = 4
	minKeepScans  = 48
	maxKeepWork   = 2_000_000
)

var keepRoundLimitHits, keepBudgetHits atomic.Int64

// rewritePasses es una vuelta de rewriteOutsideFormulas: rewrite sobre una
// copia de lines, con las líneas de frozen leídas como de una fórmula, y otra
// pasada si el frontmatter se movió (ver RewriteOutsideFormulas).
func (m *MathSource) rewritePasses(lines []string, rewrite func(out []string, math func(int) bool) bool, separators bool, frozen []bool) ([]string, bool) {
	analyzer := NewDocumentAnalyzer()
	start := analyzer.SkipFrontmatter(lines)
	literal := m.mathSource || DeclaresMathSource(lines[:start])
	for pass := 1; ; pass++ {
		out := append([]string(nil), lines...)
		s := newFormulaScanner(out, start, literal)
		if separators {
			written := newFormulaScanner(lines, start, literal)
			written.maybeLines = make([]bool, len(lines))
			for written.pos < len(lines) {
				written.step()
			}
			s.written = written.maybeLines
		}
		math := s.marked
		if frozen != nil {
			math = func(i int) bool { return frozen[i] || s.marked(i) }
		}
		modified := rewrite(out, math)
		if !modified {
			return lines, false
		}
		outStart := analyzer.SkipFrontmatter(out)
		outLiteral := m.mathSource || DeclaresMathSource(out[:outStart])
		if outStart == start && outLiteral == literal {
			return out, true
		}
		if pass == maxFrontmatterPasses {
			frontmatterPassLimitHits.Add(1)
			return out, true
		}
		start, literal = outStart, outLiteral
	}
}

// keepFormulas deja como se escribió cada línea de out (lines reescritas en
// su lugar) cuya reescritura cambia qué líneas son de una fórmula: un
// "* * *" que pasa a "---" y cierra un "::::" sin cerrar, y debajo un "$$"
// abre una fórmula que en la entrada era texto del bloque; un "***" que pasa
// a "---" en una posible fórmula, y el "$$" que la cerraba abre otra que se
// traga lo de abajo; un "## B" pegado a un "$$" que pasa a "**B**" y deja el
// "$$" en un párrafo. Una posible fórmula (formulaScanner.unsureFormula), que
// el parser lee en uno de los dos dialectos, cuenta: su principio y su final
// tampoco cambian. Tampoco queda reescrita una línea de una fórmula de out:
// la regla la leyó fuera de una fórmula que una reescritura de arriba quitó y
// que aquí vuelve.
//
// En la primera línea de out que cambia vuelve como se escribió, de las
// reescritas más cercanas (arriba o abajo: un "## X" de abajo que pasa a
// "**X**" quita el límite donde terminaba una fórmula sin cierre), la
// primera que así la deja como en lines, o la más cercana de arriba; y out
// se vuelve a leer, hasta que ninguna cambia. Al final cada una que volvió
// (y cada una de frozen, con su reescritura, de una vuelta anterior) se
// reescribe otra vez si así ya no cambia nada. Devuelve out y las líneas que
// volvieron, y ok en false si se acabaron las lecturas de budget.
func (m *MathSource) keepFormulas(lines, out []string, frozen map[int]string, budget *int) ([]string, []int, bool) {
	if len(out) != len(lines) || !mayOpenFormula(out) && len(frozen) == 0 {
		return out, nil, true
	}
	analyzer := NewDocumentAnalyzer()
	start := analyzer.SkipFrontmatter(lines)
	in := formulaRanks(lines, start, m.mathSource || DeclaresMathSource(lines[:start]))
	var rewritten, reverted []int
	for j := range out {
		if out[j] != lines[j] {
			rewritten = append(rewritten, j)
		}
	}
	// firstMoved da la primera línea de out que cambia, -1 si ninguna, o -2
	// si ya no quedan lecturas.
	firstMoved := func() int {
		if *budget <= 0 {
			return -2
		}
		*budget--
		outStart := analyzer.SkipFrontmatter(out)
		ranks := formulaRanks(out, outStart, m.mathSource || DeclaresMathSource(out[:outStart]))
		for j := range out {
			if ranks[j] != in[j] || ranks[j] == 2 && out[j] != lines[j] {
				return j
			}
		}
		return -1
	}
	rewrites := append([]string(nil), out...)
	for {
		d := firstMoved()
		if d == -2 {
			return nil, nil, false
		}
		if d == -1 {
			break
		}
		if len(rewritten) == 0 {
			// Nada reescrito: no lo cambió la regla.
			break
		}
		r := sort.SearchInts(rewritten, d+1) - 1
		pick := -1
		for _, c := range nearestRewritten(rewritten, r, keepCandidates) {
			k := rewritten[c]
			out[k] = lines[k]
			nd := firstMoved()
			if nd == -2 {
				return nil, nil, false
			}
			if nd == -1 || nd > d {
				pick = c
				break
			}
			out[k] = rewrites[k]
		}
		if pick < 0 {
			pick = max(r, 0)
		}
		k := rewritten[pick]
		out[k] = lines[k]
		reverted = append(reverted, k)
		rewritten = append(rewritten[:pick], rewritten[pick+1:]...)
	}
	candidates := map[int]string{}
	for _, k := range reverted {
		candidates[k] = rewrites[k]
	}
	for k, v := range frozen {
		if out[k] == lines[k] {
			candidates[k] = v
		}
	}
	for pass, changed := 0, true; changed && pass < keepRefinePasses; pass++ {
		changed = false
		for _, k := range sortedKeys(candidates) {
			if out[k] != lines[k] {
				continue
			}
			out[k] = candidates[k]
			switch firstMoved() {
			case -2:
				return nil, nil, false
			case -1:
				changed = true
			default:
				out[k] = lines[k]
			}
		}
	}
	kept := reverted[:0]
	for _, k := range reverted {
		if out[k] == lines[k] {
			kept = append(kept, k)
		}
	}
	return out, kept, true
}

// sortedKeys da las llaves de m en orden.
func sortedKeys(m map[int]string) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

// nearestRewritten da hasta n índices de rewritten, de los más cercanos a la
// posición r (el último índice en o arriba de la línea que se mueve, -1 si no
// hay) hacia afuera, primero el de arriba.
func nearestRewritten(rewritten []int, r, n int) []int {
	var out []int
	up, down := r, r+1
	for len(out) < n && (up >= 0 || down < len(rewritten)) {
		if up >= 0 {
			out = append(out, up)
			up--
		}
		if len(out) < n && down < len(rewritten) {
			out = append(out, down)
			down++
		}
	}
	return out
}

// keepCandidates son las líneas reescritas que keepFormulas prueba por cada
// línea que cambia, y keepRefinePasses las veces que intenta reescribir otra
// vez las que volvieron.
const (
	keepCandidates   = 4
	keepRefinePasses = 2
)

// mayOpenFormula dice si alguna línea de lines puede abrir una fórmula: sin
// "$$", "<<math>>" ni "~~~", ninguna reescritura mueve una.
func mayOpenFormula(lines []string) bool {
	for _, line := range lines {
		if strings.Contains(line, "$$") || strings.Contains(line, "<<math>>") || strings.Contains(line, "~~~") {
			return true
		}
	}
	return false
}

// formulaRanks da, para cada línea, 2 si es de una fórmula, 1 si es de una
// posible fórmula sin marcar y 0 si no es de ninguna.
func formulaRanks(lines []string, start int, literal bool) []byte {
	s := newFormulaScanner(lines, start, literal)
	s.maybeLines = make([]bool, len(lines))
	for s.pos < len(lines) {
		s.step()
	}
	ranks := make([]byte, len(lines))
	for j := range lines {
		ranks[j] = s.rank(j)
	}
	return ranks
}

// rank es formulaRanks de la línea j, ya leída.
func (s *formulaScanner) rank(j int) byte {
	switch {
	case s.marks[j]:
		return 2
	case s.maybeLines[j]:
		return 1
	}
	return 0
}

// maxFrontmatterPasses es el tope de pasadas de RewriteOutsideFormulas. Con
// tres basta (ver RewriteOutsideFormulas); frontmatterPassLimitHits cuenta
// las veces que se llegó al tope, para las pruebas.
const maxFrontmatterPasses = 4

var frontmatterPassLimitHits atomic.Int64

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
