// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/internal/hardbreak"
)

// HardBreaks pinta los saltos de línea duros de una presentación que usa
// hard-breaks-v1: el `<br>` de un párrafo o de un punto. El valor cero no
// cambia nada, así que un generador puede llamarlo siempre.
//
// El orden es Mark, {{variables}}, Markdown inline y HTML (o Text). Mark mete en
// cada `<br>` un carácter de uso privado elegido al azar y le deja su forma: el
// Markdown lee el mismo texto que sin la capability, así que un salto no crea
// ni cambia un enlace, una imagen o un formato. Un `<br>` que llega en el valor
// de una variable no lleva la marca y sigue siendo texto, y el salto no parte
// la línea (un "- " o un "1. " después de él no abre una lista).
type HardBreaks struct {
	mark string
}

// NewHardBreaks devuelve los saltos de doc, o el valor cero si doc no usa
// hard-breaks-v1 (ast.UsesHardBreaks).
func NewHardBreaks(doc *ast.AST) HardBreaks {
	if !ast.UsesHardBreaks(doc) {
		return HardBreaks{}
	}
	mark, _ := randomMarks()
	return HardBreaks{mark}
}

// Active dice si el documento usa hard-breaks-v1.
func (h HardBreaks) Active() bool { return h.mark != "" }

// Mark marca los saltos de text, la fuente de un párrafo o de un punto antes
// de sustituir sus variables, y sus `<br>` escapados.
func (h HardBreaks) Mark(text string) string {
	if !h.Active() {
		return text
	}
	return hardbreak.Mark(text, h.mark)
}

// HTML pone <br> en cada salto del HTML que salió del Markdown, y un espacio en
// el del alt de una imagen. En código, un destino o un título el `<br>` es
// texto; Mark no lo marca ahí, pero una variable puede traer los delimitadores.
func (h HardBreaks) HTML(html string) string {
	if !h.Active() || !strings.Contains(html, h.mark) {
		return html
	}
	var b strings.Builder
	code := false
	for html != "" {
		start := strings.IndexByte(html, '<')
		if start < 0 {
			start = len(html)
		}
		if code {
			b.WriteString(h.Literal(html[:start]))
		} else {
			b.WriteString(h.Text(html[:start], "<br>"))
		}
		if start == len(html) {
			break
		}
		end := htmlTagEnd(html, start)
		tag := html[start:end]
		html = html[end:]
		switch {
		case strings.HasPrefix(tag, "<code"):
			code = true
		case strings.HasPrefix(tag, "</code"):
			code = false
		}
		if from := strings.Index(tag, ` alt="`); from >= 0 && strings.HasPrefix(tag, "<img") {
			from += len(` alt="`)
			if n := strings.IndexByte(tag[from:], '"'); n >= 0 {
				b.WriteString(h.Literal(tag[:from]))
				b.WriteString(h.Text(tag[from:from+n], " "))
				tag = tag[from+n:]
			}
		}
		b.WriteString(h.Literal(tag))
	}
	return b.String()
}

// Text pone lineBreak en cada salto de un texto que no es HTML, y deja como
// texto los `<br>` escapados.
func (h HardBreaks) Text(text, lineBreak string) string {
	return hardbreak.Resolve(text, h.mark, lineBreak)
}

// Literal quita las marcas de un texto donde el `<br>` no es un salto: código o
// el destino de un enlace.
func (h HardBreaks) Literal(text string) string { return hardbreak.Literal(text, h.mark) }

// CutPrefix quita el salto con el que empieza text, si empieza con uno.
func (h HardBreaks) CutPrefix(text string) (string, bool) { return hardbreak.CutPrefix(text, h.mark) }

// hardBreaksKey lleva los HardBreaks de un documento en su mapa de variables,
// igual que literalCodeKey: no es UTF-8 válido, así que ningún frontmatter la
// produce.
const hardBreaksKey = "\xffhard-breaks"

// withHardBreaks marca variables si doc usa hard-breaks-v1. En un documento no
// hace nada: ahí `<br>` ya es un salto sin declararlo.
func withHardBreaks(variables map[string]interface{}, doc *ast.AST) map[string]interface{} {
	breaks := NewHardBreaks(doc)
	if !breaks.Active() || isDocument(variables) {
		return variables
	}
	marked := make(map[string]interface{}, len(variables)+1)
	for k, v := range variables {
		marked[k] = v
	}
	marked[hardBreaksKey] = breaks
	return marked
}

// withoutHardBreaks es variables para lo que un bloque ::: lleva adentro, que en
// una lámina se dibuja desde su Content y no lee saltos.
func withoutHardBreaks(variables map[string]interface{}) map[string]interface{} {
	if _, ok := variables[hardBreaksKey]; !ok {
		return variables
	}
	plain := make(map[string]interface{}, len(variables))
	for k, v := range variables {
		if k != hardBreaksKey {
			plain[k] = v
		}
	}
	return plain
}

// paragraphHTML es ProcessTextWithVariablesAndMarkdownSecure para un párrafo o
// un punto, los dos lugares donde hard-breaks-v1 lee un salto duro.
func paragraphHTML(text string, variables map[string]interface{}) string {
	breaks, _ := variables[hardBreaksKey].(HardBreaks)
	return breaks.HTML(ProcessTextWithVariablesAndMarkdownSecure(breaks.Mark(text), variables))
}

// paragraphLangRuns son los LangRuns del mismo texto que paragraphHTML. El Text
// de un run que cruza un salto lleva un espacio en su lugar (langRunText).
func paragraphLangRuns(text string, variables map[string]interface{}) (runs, discarded []ast.LangRun) {
	breaks, _ := variables[hardBreaksKey].(HardBreaks)
	return extractLangRuns(breaks.Mark(text), false, variables)
}

// langRunText es content[start:end] con un espacio en cada salto. Dentro de
// codeRanges, los code spans de content en orden, el `<br>` es texto, como en
// HTML: Mark no lo marca ahí, pero una variable puede traer los backticks.
func (h HardBreaks) langRunText(content string, start, end int, codeRanges [][2]int) string {
	if !h.Active() || !strings.Contains(content[start:end], h.mark) {
		return content[start:end]
	}
	var b strings.Builder
	// Solo los del run: un párrafo puede traer miles de runs y de code spans.
	first := sort.Search(len(codeRanges), func(i int) bool { return codeRanges[i][0] >= start })
	for _, r := range codeRanges[first:] {
		if r[1] > end {
			break
		}
		b.WriteString(h.Text(content[start:r[0]], " "))
		b.WriteString(h.Literal(content[r[0]:r[1]]))
		start = r[1]
	}
	b.WriteString(h.Text(content[start:end], " "))
	return b.String()
}
