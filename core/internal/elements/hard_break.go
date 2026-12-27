// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"strings"

	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/internal/footnote"
	"go.ziradocs.com/core/v2/internal/htmlcomment"
)

// En un documento, una línea que termina en dos espacios o en una diagonal
// invertida parte ahí su párrafo, como en CommonMark: el Content lleva una
// diagonal y un salto de línea ("\\\n"), venga de una forma o de la otra. Las
// demás líneas se siguen uniendo con un espacio.

// hardBreak es cómo termina una línea en un salto forzado.
type hardBreak byte

const (
	noBreak hardBreak = iota
	breakBySpaces
	breakByBackslash
)

// proseLine es una línea recortada de un párrafo.
type proseLine struct {
	text string
	brk  hardBreak
}

// hardBreak dice si line, sin recortar, termina en un salto forzado.
func (ctx *ParseContext) hardBreak(line string) hardBreak {
	if !ctx.DocumentMarkdown {
		return noBreak
	}
	text := strings.TrimRight(line, " ")
	switch backslashes := len(text) - len(strings.TrimRight(text, `\`)); {
	case backslashes%2 == 0 && len(line)-len(text) >= 2:
		return breakBySpaces
	case backslashes%2 == 1 && len(line) == len(text):
		return breakByBackslash
	}
	// "a\  " no tiene forma con diagonal: se queda como un salto suave.
	return noBreak
}

func (ctx *ParseContext) proseLine(line string) proseLine {
	return proseLine{strings.TrimSpace(line), ctx.hardBreak(line)}
}

// joinLines une las líneas de un párrafo con soft, o con el salto forzado donde
// lo hay. Dentro de un code span no lo hay: ahí la diagonal es código. El de la
// última línea no cuenta: no hay nada que partir.
func joinLines(lines []proseLine, soft string) string {
	var b strings.Builder
	breaks := map[int]hardBreak{}
	for i, l := range lines {
		if i > 0 {
			if brk := lines[i-1].brk; brk != noBreak {
				breaks[b.Len()] = brk
			}
			b.WriteString(soft)
		}
		b.WriteString(l.text)
	}
	joined := b.String()
	if len(breaks) == 0 {
		return joined
	}
	var inCode []bool
	if strings.Contains(joined, "`") {
		inCode = codeSpanRanges([]rune(joined))
	}
	var out strings.Builder
	from, char := 0, 0
	for at := range joined {
		brk, ok := breaks[at]
		if ok && !(inCode != nil && inCode[char]) {
			out.WriteString(joined[from:at])
			if brk == breakBySpaces {
				out.WriteString(`\`)
			}
			out.WriteString("\n")
			from = at + len(soft)
		}
		char++
	}
	return out.String() + joined[from:]
}

// interruptsParagraph dice si una línea recortada, escrita en flex justo debajo
// de un párrafo de un documento, abriría otra cosa. En strict una línea así es
// texto del párrafo, y por eso no puede ir después de un salto forzado: `fmt`
// la escribiría en su propia línea.
func interruptsParagraph(trimmed string) bool {
	p := &TextParser{}
	return isThematicBreak(trimmed) || contentHeadingPrefix(trimmed) || strings.Trim(trimmed, "-") == "" || strings.Trim(trimmed, "=") == "" ||
		strings.HasPrefix(trimmed, "~~~") || footnote.Opens(trimmed) ||
		p.isOtherElementType(trimmed, "flex") || p.isStartOfNumberedList(trimmed)
}

// ContinuesItem dice si una línea recortada, escrita en flex justo debajo del
// texto de un item de un documento, es parte de ese texto.
func ContinuesItem(trimmed string) bool {
	if StartsOtherBlock(trimmed) && !htmlcomment.Opens(trimmed) {
		return false
	}
	n := listOrdinal(trimmed)
	return n != nil && *n != 1 || !(&PointsParser{}).isListItem(trimmed)
}

// breakQuoteLines pone la diagonal del salto forzado en las líneas de una cita
// que terminan en dos espacios; las que terminan en una diagonal ya la traen.
// Las líneas de una cita guardan sus saltos en el Content, así que sólo cambia
// la que tiene debajo otra línea de su mismo párrafo.
func (ctx *ParseContext) breakQuoteLines(lines []string, breaks []hardBreak) {
	if !ctx.DocumentMarkdown {
		return
	}
	var code []bool
	for i, brk := range breaks {
		if brk != breakBySpaces || i+1 == len(lines) {
			continue
		}
		line, next := strings.TrimSpace(lines[i]), strings.TrimSpace(lines[i+1])
		if !IsBodyListItem(line) && StartsOtherBlock(line) || !ContinuesItem(next) || IsBodyListItem(next) || strings.HasPrefix(next, "—") ||
			strings.HasPrefix(next, "--") {
			continue
		}
		if code == nil {
			code = fence.Lines(lines, nil)
		}
		if !code[i] {
			lines[i] += `\`
		}
	}
}
