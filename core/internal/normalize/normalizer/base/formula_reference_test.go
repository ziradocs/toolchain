// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package base

import (
	"strings"

	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/internal/fence"
)

// ReferenceFormulaLines es FormulaLines como quedó en el primer commit de
// #579, en un bucle sobre lines fijas, sin el formulaScanner, con la fórmula
// de una línea con texto después y la que no llega a su cierre de después
// (closeDollarMath, closeAngleMath), y lo que sigue a un thematic break, a un
// ~~~math sin cierre y a un <<math>> debajo de un párrafo como lo lee el
// parser. Es la
// referencia de las pruebas: la marca de FormulaLines no debe moverse, y lo
// que una regla deja como se escribió se compara con la marca de su salida
// leída con esta función.
var ReferenceFormulaLines = referenceFormulaLines

func referenceFormulaLines(lines []string, start int, literal bool) []bool {
	out := make([]bool, len(lines))
	tildeAfter := longestTildeLineAfter(lines)
	para := false         // la línea anterior es de un párrafo
	unsure := false       // y corta el párrafo solo en un documento
	trailingPara := false // el párrafo es el texto después de una fórmula de una línea
	list := false         // la línea anterior es de una lista, que sigue en un renglón sin marca
	var open []byte       // bloques ":::" abiertos: 'g' un grid, 'c' una columna, 'o' otro
	gridEnd := false      // cerró una columna: el grid sigue con otra columna o termina en ":::"
	inFence, fenceEnd := false, -1
	fences := fence.NewIndex()
	tag, blank := false, false // la última marca es una etiqueta; hubo una línea vacía después
	// advance lleva la cerca y la etiqueta de SpecialBlockLines por una línea
	// que no es de una fórmula. Las de una fórmula no abren ni cierran nada.
	// La cerca sigue la regla del parser (internal/fence).
	advance := func(i int, line string) {
		if inFence {
			inFence = fenceEnd < 0 || i < fenceEnd
		} else if f, ok := openCodeFence(fences, lines, i, line); ok {
			inFence, fenceEnd = true, fenceEndOf(fences, lines, i, f)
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
		advance(i, line)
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
		case para && !special && !unsure && (!trailingPara || !strings.HasPrefix(line, "$$")):
		case strings.HasPrefix(line, "$$"):
			end = closeDollarMath(lines, i, literal)
		case tildeMathFence(line) != "":
			if fence := tildeMathFence(line); i+1 < len(lines) && tildeAfter[i+1] >= len(fence) {
				end = closeTildeMath(lines, i, fence)
			}
		}
		if special || unsure && para && end >= i && line != "<<math>>" {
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
			para, list = false, false
			if strings.HasPrefix(line, "$$") {
				// El texto después del "$$" de una fórmula de una línea es un
				// párrafo, salvo que abra otro elemento.
				if trailing := closingTrailing(lines, i, end, literal); trailing != "" && trailing != "---" && !isThematicBreak(trailing) {
					if startsElement(trailing) {
						list = startsListItem(trailing)
					} else {
						para, trailingPara = true, true
					}
				}
			}
			i = end
			continue
		}
		switch {
		case line == "":
			para, list = false, false
		case !para && tildeMathFence(line) != "":
			// Un ~~~math sin cierre al principio de un elemento se descarta.
			list = false
		case para:
			switch {
			case trailingPara && (line == "---" || elements.FlexMathBoundary(line)):
				para, trailingPara = false, false
			case interruptsParagraph(line):
				para, list = false, startsListItem(line)
			case isThematicBreak(line):
				// Un thematic break corta el párrafo en los dos dialectos.
				para = false
			default:
				// "# ", "---" o siete "#" con texto: un documento corta aquí
				// el párrafo, una presentación no.
				unsure = headingLevel(line) == 1 || line == "---" ||
					strings.HasPrefix(line, "#######") && strings.TrimLeft(line, "#") != "" && strings.HasPrefix(strings.TrimLeft(line, "#"), " ")
			}
		case startsElement(line):
			list = startsListItem(line)
		case list && !elements.StartsOtherBlock(line):
			// Un renglón de la lista sin marca: sigue la lista. Una línea que
			// abre otro bloque para PointsParser (un "<!-- ... -->", por
			// ejemplo) la corta y empieza un párrafo.
		default:
			para, list, trailingPara = true, false, false
		}
	}
	return out
}

// FrontmatterPassLimitHits dice cuántas veces RewriteOutsideFormulas llegó a
// su tope de pasadas.
func FrontmatterPassLimitHits() int64 { return frontmatterPassLimitHits.Load() }

// MarkedInOrder pregunta por cada línea de lines con formulaScanner.marked,
// en orden y sin reescribir nada, como una regla que no cambia ninguna. Con
// written, como en RewriteSeparatorsOutsideFormulas.
func MarkedInOrder(lines []string, start int, literal, written bool) []bool {
	s := newFormulaScanner(lines, start, literal)
	if written {
		w := newFormulaScanner(lines, start, literal)
		w.maybeLines = make([]bool, len(lines))
		for w.pos < len(lines) {
			w.step()
		}
		s.written = w.maybeLines
	}
	out := make([]bool, len(lines))
	for i := range lines {
		out[i] = s.marked(i)
	}
	return out
}

// FormulaRanks es formulaRanks: 2 en una línea de una fórmula, 1 en una de una
// posible fórmula sin marcar, 0 en las demás.
var FormulaRanks = formulaRanks

// KeepRoundLimitHits dice cuántas veces rewriteOutsideFormulas llegó a su
// tope de vueltas.
func KeepRoundLimitHits() int64 { return keepRoundLimitHits.Load() }

// KeepBudgetHits dice cuántas veces rewriteOutsideFormulas se quedó sin
// lecturas y no reescribió nada.
func KeepBudgetHits() int64 { return keepBudgetHits.Load() }
