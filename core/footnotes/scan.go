// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package footnotes

import (
	"regexp"
	"strings"

	"go.ziradocs.com/core/v2/inline"
	"go.ziradocs.com/core/v2/internal/codespan"
	"go.ziradocs.com/core/v2/internal/doctext"
	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/internal/footnote"
	"go.ziradocs.com/core/v2/internal/inlinelink"
)

// Kind is how a field splits its text before reading the inline Markdown,
// which decides where a code span or a link can start and end.
type Kind = doctext.Kind

const (
	// Lines reads each line on its own: paragraphs, list items, table cells
	// and columns.
	Lines = doctext.Lines
	// Line reads the text as one line: headings and titles.
	Line = doctext.Line
	// Prose is Lines, except that a list item goes on over its continuation
	// lines: quotes and `:::` blocks.
	Prose = doctext.Prose
)

// mark es una marca `[^x]` de un texto.
type mark struct {
	start, end int
	label      string
	inLink     bool
	// inDefinition: va en el texto de una definición, donde no es referencia.
	inDefinition bool
}

// scan devuelve las marcas de text que pueden ser una referencia y las que
// abren una definición (`[^x]:` al principio de una línea). Las que caen en
// código, en una imagen o en el destino de una liga no salen en ninguna.
func scan(text string, kind Kind) (refs, openings []mark) {
	if !strings.Contains(text, "[^") {
		return nil, nil
	}
	text = literalText(text, kind)
	if _, _, ok := footnote.Definition(text); ok {
		defer func() {
			for i := range refs {
				refs[i].inDefinition = true
			}
		}()
	}
	if kind == Line || !strings.Contains(text, "\n") {
		scanUnit(text, 0, &refs, &openings)
		return refs, openings
	}
	lines := strings.Split(text, "\n")
	inFence := fence.Lines(lines, nil)
	at := 0
	for i := 0; i < len(lines); {
		n, size := 1, len(lines[i])
		if kind == Prose && !inFence[i] && listItem.MatchString(lines[i]) {
			for i+n < len(lines) && !inFence[i+n] && continuesItem(lines[i+n]) {
				size += 1 + len(lines[i+n])
				n++
			}
		}
		if !inFence[i] {
			scanUnit(text[at:at+size], at, &refs, &openings)
		}
		at += size + 1
		i += n
	}
	return refs, openings
}

var listItem = regexp.MustCompile(`^[ \t]*(?:[-*+]|[0-9]{1,9}[.)]) +`)

// literalText es text con lo que no puede ser parte de una marca tapado, sin
// cambiar los índices: los comentarios y los corchetes con una diagonal de
// escape.
func literalText(text string, kind Kind) string {
	if !strings.Contains(text, "<!--") && !strings.Contains(text, `\`) {
		return text
	}
	masked := []byte(text)
	for _, tok := range inline.Scan(text, inline.Kind(kind)) {
		if tok.Kind == inline.Comment || tok.Kind == inline.Escape && strings.ContainsAny(tok.Text, "[]") {
			cover(masked, tok.Start, tok.End, 'x')
		}
	}
	return string(masked)
}

func continuesItem(line string) bool {
	return strings.TrimSpace(line) != "" && !listItem.MatchString(line)
}

// spanToken es el bloque que hace de `[x]{…}` un texto con clase o idioma.
var spanToken = regexp.MustCompile(`^\{(?:\.|lang=)[a-zA-Z0-9-]+\}`)

// scanUnit busca las marcas de una unidad de Markdown que empieza en base.
//
// Lee en el mismo orden que el renderer: primero el código, luego las imágenes
// y al final las ligas. Lo que ya se leyó se tapa con relleno del mismo largo,
// así que los índices no cambian. Las marcas que quedan también se tapan
// antes de buscar ligas: sin su "]", `[a [^1] b](url)` es una liga con la
// referencia en su texto, que es lo que va a ver el renderer.
func scanUnit(unit string, base int, refs, openings *[]mark) {
	if !strings.Contains(unit, "[^") {
		return
	}
	masked := []byte(unit)
	if strings.Count(unit, "`") > 1 {
		for _, sp := range codespan.Find(masked, func(i int) bool { return oddBackslashes(unit, i) }) {
			cover(masked, sp.OpenStart, sp.CloseEnd, '`')
		}
	}
	source := string(masked)

	var marks []mark
	opens := false
	first := len(listItem.FindString(source))
	first += len(source[first:]) - len(strings.TrimLeft(source[first:], " \t"))
	for i := 0; ; {
		k := strings.Index(source[i:], "[^")
		if k < 0 {
			break
		}
		i += k
		label, end, ok := footnote.Label(source, i)
		if !ok {
			i += 2
			continue
		}
		m := mark{start: i, end: end, label: label}
		i = end
		switch {
		case m.start == first && end < len(source) && source[end] == ':':
			m.start, m.end = base+m.start, base+m.end
			*openings = append(*openings, m)
			opens = true
		case end < len(source) && source[end] == '{' && spanToken.MatchString(source[end:]):
		default:
			marks = append(marks, m)
		}
	}
	if len(marks) == 0 {
		return
	}

	if strings.Contains(source, "](") {
		covered := func() string {
			out := append([]byte(nil), masked...)
			for _, m := range marks {
				cover(out, m.start, m.end, 'x')
			}
			return string(out)
		}
		// `[^x](url)` es una liga y `![^x](url)` una imagen: la marca es, o
		// cierra, su etiqueta.
		marks = drop(marks, links(source, false), func(m mark, l []int) bool { return m.end == l[3]+1 })
		// Una imagen que sólo cierra con la marca tapada tampoco la convierte:
		// sin ella vuelve a ser texto, por eso se buscan otra vez para taparlas.
		marks = drop(marks, links(covered(), true), func(mark, []int) bool { return true })
		for _, l := range links(covered(), true) {
			cover(masked, l[0], l[1], 'x')
		}
		marks = drop(marks, links(covered(), false), func(m mark, l []int) bool { return m.start >= l[3] })
		// Lo que queda dentro de una liga está en su texto.
		over(marks, links(covered(), false), func(m *mark, _ []int) { m.inLink = true })
	}
	for _, m := range marks {
		m.start, m.end, m.inDefinition = base+m.start, base+m.end, opens
		*refs = append(*refs, m)
	}
}

// links son los índices de las ligas, o las imágenes, de text (ver
// inlinelink.Finder.Find).
func links(text string, image bool) [][]int {
	var out [][]int
	f := inlinelink.New(text, image, false)
	for from := 0; from < len(text); {
		loc, _ := f.Find(from)
		if loc == nil {
			break
		}
		out = append(out, loc)
		from = loc[1]
	}
	return out
}

// over llama a visit con cada marca que cae en una de ranges. Las dos listas
// van en orden.
func over(marks []mark, ranges [][]int, visit func(m *mark, r []int)) {
	k := 0
	for i := range marks {
		for k < len(ranges) && ranges[k][1] <= marks[i].start {
			k++
		}
		if k < len(ranges) && ranges[k][0] < marks[i].end {
			visit(&marks[i], ranges[k])
		}
	}
}

// drop quita las marcas que caen en una de ranges y cumplen cond.
func drop(marks []mark, ranges [][]int, cond func(m mark, r []int) bool) []mark {
	over(marks, ranges, func(m *mark, r []int) {
		if cond(*m, r) {
			m.label = ""
		}
	})
	kept := marks[:0]
	for _, m := range marks {
		if m.label != "" {
			kept = append(kept, m)
		}
	}
	return kept
}

// cover tapa b[start:end] con c sin cambiar los índices. El código se tapa con
// backticks, que una etiqueta no puede llevar.
func cover(b []byte, start, end int, c byte) {
	for i := start; i < end; i++ {
		b[i] = c
	}
}

func oddBackslashes(s string, i int) bool {
	n := 0
	for i--; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}
