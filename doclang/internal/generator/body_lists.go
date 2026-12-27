// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"strconv"
	"strings"

	"go.ziradocs.com/core/v2/inline"
)

// Listas dentro de la prosa de una cita o un ":::bloque".
//
// core guarda esas listas en el Content del elemento, un string, con la
// sangría de cada item anidado. Este archivo las vuelve a armar con las mismas
// reglas que el HTML de core (renderProseWithLists en core/renderer): un item
// es hijo del de arriba si su marcador empieza en la columna de contenido de
// ese item; un cambio entre numerada y de viñetas, o de delimitador, abre otra
// lista; una lista numerada solo interrumpe un párrafo si empieza en 1. DOCX y
// Markdown las escriben como listas en vez de como líneas sueltas con los
// espacios de la sangría delante.

// bodyItem es un item de lista de la prosa de una cita o un bloque.
type bodyItem struct {
	indent   int
	content  int
	ordered  bool
	delim    byte
	ordinal  int64
	text     string
	children []*bodyItem
	// textStart es el byte de la línea donde empieza text, y pieces dónde
	// está cada tramo de text en el cuerpo (la línea del item y las de
	// continuación, que text junta con un espacio): docxProseVariables
	// empareja los code spans sobre text, como el HTML, y los devuelve como
	// rangos del cuerpo.
	textStart int
	pieces    []bodyPiece
}

// bodyPiece es el tramo [start, end) de la línea line del cuerpo.
type bodyPiece struct {
	line, start, end int
}

// continueWith agrega la línea lines[i], recortada, al texto del item. Tras un
// salto forzado sigue en su propia línea.
func (it *bodyItem) continueWith(lines []string, i int) {
	piece := strings.TrimSpace(lines[i])
	start := strings.Index(lines[i], piece)
	it.text += lineJoin(it.text) + piece
	it.pieces = append(it.pieces, bodyPiece{line: i, start: start, end: start + len(piece)})
}

// lineJoin es lo que une line con la que sigue en el mismo párrafo: un espacio,
// o un salto de línea si line termina en un salto forzado.
func lineJoin(line string) string {
	if inline.HardBreak(line) {
		return "\n"
	}
	return " "
}

// hardBreakLines junta las líneas que une un salto forzado: son el mismo
// párrafo, y un formato puede empezar en una y terminar en la otra. Es
// documentLines de core/renderer.
func hardBreakLines(lines []string) []string {
	var out []string
	for i := 0; i < len(lines); {
		unit := []string{lines[i]}
		for i++; i < len(lines) && inline.HardBreak(lines[i-1]) && strings.TrimSpace(lines[i]) != ""; i++ {
			unit = append(unit, strings.TrimSpace(lines[i]))
		}
		out = append(out, strings.Join(unit, "\n"))
	}
	return out
}

// quoteBlock es un párrafo de una cita, una lista con lo que la rodea o, con
// quote, otra cita dentro de ella, sin sus ">".
type quoteBlock struct {
	text  string
	quote bool
}

// maxQuoteDepth es cuántas citas se anidan, como en el HTML. Más adentro el ">"
// es texto.
const maxQuoteDepth = 16

// quoteBlocks parte el contenido de una cita con las reglas del HTML
// (renderQuoteProse en core/renderer): una línea en blanco separa párrafos, una
// lista va entera y las líneas que siguen a una con ">" son de la cita
// anidada.
func quoteBlocks(content string, depth int) []quoteBlock {
	if !strings.Contains(content, "\n") && !strings.HasPrefix(content, ">") {
		return []quoteBlock{{text: content}}
	}
	lines := strings.Split(content, "\n")
	inFence := docxFenceLines(lines)
	var out []quoteBlock
	add := func(lines []string, quote bool) {
		if text := strings.Join(lines, "\n"); strings.TrimSpace(text) != "" {
			out = append(out, quoteBlock{text: text, quote: quote})
		}
	}
	list := 0
	for _, part := range splitBody(content) {
		if part.items != nil {
			continue
		}
		start, stop := part.start, part.start+len(part.lines)
		add(lines[list:start], false)
		list = stop
		for i := start; i < stop; {
			if strings.TrimSpace(lines[i]) == "" {
				i++
				continue
			}
			end, quote := i, -1
			for ; end < stop && (inFence[end] || strings.TrimSpace(lines[end]) != ""); end++ {
				if quote < 0 && !inFence[end] && depth < maxQuoteDepth && strings.HasPrefix(lines[end], ">") {
					quote = end
				}
			}
			if quote < 0 {
				quote = end
			}
			add(lines[i:quote], false)
			inner := make([]string, 0, end-quote)
			for _, line := range lines[quote:end] {
				if rest, ok := strings.CutPrefix(line, ">"); ok {
					line = strings.TrimPrefix(rest, " ")
				}
				inner = append(inner, line)
			}
			add(inner, true)
			i = end
		}
	}
	add(lines[list:], false)
	return out
}

// bodyPart es un tramo del cuerpo: prosa (lines, desde la línea start del
// cuerpo) o una lista (items).
type bodyPart struct {
	lines []string
	start int
	items []*bodyItem
}

func parseBodyItem(line string) (*bodyItem, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	indent := bodyIndent(line)
	trimmed = strings.TrimRight(trimmed, " \t")
	if isBodyRule(trimmed) {
		return nil, false
	}
	item := &bodyItem{indent: indent}
	lead := len(line) - len(strings.TrimLeft(line, " \t"))
	if len(trimmed) >= 2 && (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') && trimmed[1] == ' ' {
		item.text = strings.TrimSpace(trimmed[2:])
		item.textStart = lead + 2 + strings.Index(trimmed[2:], item.text)
		item.content = indent + 2
		return item, true
	}
	i := 0
	for i < len(trimmed) && i < 9 && trimmed[i] >= '0' && trimmed[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(trimmed) || (trimmed[i] != '.' && trimmed[i] != ')') || trimmed[i+1] != ' ' {
		return nil, false
	}
	item.ordered = true
	item.delim = trimmed[i]
	item.ordinal, _ = strconv.ParseInt(trimmed[:i], 10, 64)
	item.text = strings.TrimSpace(trimmed[i+2:])
	item.textStart = lead + i + 2 + strings.Index(trimmed[i+2:], item.text)
	item.content = indent + i + 2
	return item, true
}

// isBodyRule: "* * *", "***", "___" son una regla, no una viñeta.
func isBodyRule(s string) bool {
	if len(s) < 3 || (s[0] != '*' && s[0] != '_') {
		return false
	}
	count := 0
	for _, c := range s {
		switch {
		case byte(c) == s[0]:
			count++
		case c == ' ' || c == '\t':
		default:
			return false
		}
	}
	return count >= 3
}

// splitBody parte el cuerpo de una cita o un bloque en tramos de prosa y
// listas. Sin listas devuelve un solo tramo de prosa con todas las líneas.
func splitBody(content string) []bodyPart {
	lines := strings.Split(content, "\n")
	var parts []bodyPart
	var prose []string
	proseStart := 0
	flush := func() {
		if len(prose) > 0 {
			parts = append(parts, bodyPart{lines: prose, start: proseStart})
			prose = nil
		}
	}
	for i := 0; i < len(lines); {
		first, ok := parseBodyItem(lines[i])
		inParagraph := len(prose) > 0 && strings.TrimSpace(prose[len(prose)-1]) != ""
		if !ok || inParagraph && first.ordered && first.ordinal != 1 {
			if len(prose) == 0 {
				proseStart = i
			}
			prose = append(prose, lines[i])
			i++
			continue
		}
		flush()
		var roots, stack []*bodyItem
		var last *bodyItem
		blank := false
		for i < len(lines) {
			item, ok := parseBodyItem(lines[i])
			if !ok {
				trimmed := strings.TrimSpace(lines[i])
				if trimmed == "" {
					next := i + 1
					for next < len(lines) && strings.TrimSpace(lines[next]) == "" {
						next++
					}
					if next < len(lines) {
						if _, ok := parseBodyItem(lines[next]); ok {
							i = next
							blank = true
							continue
						}
					}
					break
				}
				if last != nil && bodyIndent(lines[i]) > last.indent && !startsBodyBlock(trimmed) {
					last.continueWith(lines, i)
					i++
					continue
				}
				break
			}
			item.pieces = []bodyPiece{{line: i, start: item.textStart, end: item.textStart + len(item.text)}}
			depth := len(stack)
			for depth > 0 && item.indent < stack[depth-1].content {
				depth--
			}
			siblings := roots
			if depth > 0 {
				siblings = stack[depth-1].children
			}
			newList := len(siblings) == 0 || siblings[len(siblings)-1].ordered != item.ordered || siblings[len(siblings)-1].delim != item.delim
			if last != nil && !blank && depth == len(stack) && newList && item.ordered && item.ordinal != 1 {
				last.continueWith(lines, i)
				i++
				continue
			}
			stack = stack[:depth]
			if depth == 0 {
				roots = append(roots, item)
			} else {
				parent := stack[depth-1]
				parent.children = append(parent.children, item)
			}
			stack = append(stack, item)
			last = item
			blank = false
			i++
		}
		parts = append(parts, bodyPart{items: roots})
	}
	flush()
	return parts
}

// bodyRuns agrupa hermanos en listas: un cambio de tipo o de delimitador abre
// otra.
func bodyRuns(items []*bodyItem) [][]*bodyItem {
	var runs [][]*bodyItem
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && items[j].ordered == items[i].ordered && items[j].delim == items[i].delim {
			j++
		}
		runs = append(runs, items[i:j])
		i = j
	}
	return runs
}

// bodyIndent es la sangría en columnas, con tabuladores a paradas de 4 como
// CommonMark.
func bodyIndent(line string) int {
	col := 0
	for _, c := range line {
		switch c {
		case ' ':
			col++
		case '\t':
			col += 4 - col%4
		default:
			return col
		}
	}
	return col
}

// startsBodyBlock: una línea que abre otro bloque (una cerca, "$$", "---",
// un encabezado...) no es texto de un item.
func startsBodyBlock(trimmed string) bool {
	if isBodyRule(trimmed) || strings.Trim(trimmed, "-") == "" {
		return true
	}
	for _, prefix := range []string{"<<", "$$", "@", ":::", ">", "|", "#", "```", "~~~", "<", "![", `\[`} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}
