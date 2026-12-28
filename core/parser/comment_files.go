// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/inline"
	"go.ziradocs.com/core/v2/internal/elements"
)

// ConfineComments keeps every HTML comment of a document inside the file where
// it opens. lines is the text of a document made of several files (package
// include), file says which one each line comes from, and from is the first line
// after the frontmatter. A `<!--` whose `-->` is in another file is not a
// comment, and gets the backslash that makes it text. In a comment that opens
// and closes in its own file, around the lines of others, a `-->` of those does
// not close it. lines is modified; the number of lines does not change.
func ConfineComments(lines []string, file []int, from int, strict bool) {
	if !strings.Contains(strings.Join(lines, "\n"), "<!--") {
		return
	}
	// closings son las líneas con un "-->", own las de cada archivo, blanks las
	// que terminan un párrafo y stops las que un comentario no puede cruzar.
	var closings, blanks, stops []int
	own := map[int][]int{}
	for i, line := range lines {
		if strings.Contains(line, "-->") {
			closings = append(closings, i)
			own[file[i]] = append(own[file[i]], i)
		}
		if strings.TrimSpace(line) == "" {
			blanks = append(blanks, i)
		}
		if strict && elements.OpensStrictBlock(line, false) {
			stops = append(stops, i)
		}
	}
	// after es la primera línea de list después de i, o len(lines).
	after := func(list []int, i int) int {
		if k := sort.SearchInts(list, i+1); k < len(list) {
			return list[k]
		}
		return len(lines)
	}
	literal := newLiteralScanner(strict, false)
	literal.lines = lines
	// col es dónde sigue la lectura de la línea i. block dice que antes sólo hubo
	// comentarios de bloque.
	for i, col, block := from, 0, true; i < len(lines); {
		if col == 0 {
			block = true
			if literal.step(i) != "" {
				i++
				continue
			}
		}
		open := unclosedComments(lines[i][col:])
		next := after(closings, i)
		if len(open) == 0 || next == len(lines) {
			i, col = i+1, 0
			continue
		}
		block = block && inline.StripComments(strings.TrimSpace(lines[i][col:col+open[0]]), inline.Line) == ""
		end := after(own[file[i]], i)
		limit := after(blanks, i)
		if block {
			// Un comentario de bloque sigue después de una línea en blanco.
			limit = after(stops, i)
		}
		switch {
		case next >= limit:
			// Sin cierre: ya es texto.
		case next == end || block && end < limit:
			for ; next < end; next = after(closings, next) {
				lines[next] = strings.ReplaceAll(lines[next], "-->", `--\>`)
			}
			i, col = end, strings.Index(lines[end], "-->")+len("-->")
			continue
		default:
			var b strings.Builder
			last := 0
			for _, k := range open {
				b.WriteString(lines[i][last:col+k] + `\`)
				last = col + k
			}
			lines[i] = b.String() + lines[i][last:]
		}
		i, col = i+1, 0
	}
}

// unclosedComments son los "<!--" de line que no cierran en ella, sin contar los
// que están en código o en el destino de una liga.
func unclosedComments(line string) []int {
	if !strings.Contains(line, "<!--") {
		return nil
	}
	tokens := inline.Scan(line, inline.Line)
	var open []int
	for i := 0; ; i += len("<!--") {
		k := strings.Index(line[i:], "<!--")
		if k < 0 {
			return open
		}
		i += k
		for len(tokens) > 0 && tokens[0].End <= i {
			tokens = tokens[1:]
		}
		if len(tokens) == 0 || tokens[0].Start > i {
			open = append(open, i)
		}
	}
}
