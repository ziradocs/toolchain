// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package hardbreak lee el salto de línea duro de una presentación que
// declara hard-breaks-v1: un `<br>` escrito dentro de la línea, en las mismas
// grafías que un documento (`<br>`, `<br/>`, `<br />`, en cualquier
// combinación de mayúsculas). Es la única lectura de esa sintaxis fuera de los
// documentos: la usan ast, para saber si un documento la usa de verdad, y
// renderer, para pintarla.
//
// Un `<br>` es literal dentro de un code span y dentro del destino o el título
// de un enlace o una imagen. Las barras invertidas pegadas antes de él son
// escapes, como en un documento: cada par vale una barra, y una de más hace
// literal al `<br>` (`\<br>` se lee `<br>`; `\\<br>` se lee `\` y un salto).
// Cualquier otra barra del texto se queda como estaba.
package hardbreak

import (
	"regexp"
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/internal/codespan"
	"go.ziradocs.com/core/v2/internal/inlinelink"
)

var tag = regexp.MustCompile(`\\*<[bB][rR][ \t]*/?>`)

// Present dice si text tiene algún `<br>` que hard-breaks-v1 lee distinto: un
// salto, o un `<br>` escapado con barra.
func Present(text string) bool {
	found := false
	each(text, func(start, end, slashes int) { found = true })
	return found
}

// Mark devuelve text con mark, un carácter que text no tiene, metido en cada
// `<br>` que Present ve: una vez, más una por cada barra pegada antes. El `<br>`
// conserva su forma (`\<br />` queda `\<br·· />`), y con ella el resto del texto se
// lee igual que sin marcar. Cambiarlo ya por otro carácter daba un enlace a
// `[a](<br>b)`, donde `<` no abre un destino válido.
func Mark(text, mark string) string {
	var b strings.Builder
	last := 0
	each(text, func(start, end, slashes int) {
		name := start + slashes + len("<br")
		b.WriteString(text[last:name])
		b.WriteString(strings.Repeat(mark, slashes+1))
		last = name
	})
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

// Resolve cambia por lineBreak cada salto que marcó Mark y resuelve las barras
// de los escapados, que vuelven a su grafía. text puede haber pasado por el
// escape de HTML.
func Resolve(text, mark, lineBreak string) string {
	if mark == "" || !strings.Contains(text, mark) {
		return text
	}
	var b strings.Builder
	last := 0
	for {
		at := strings.Index(text[last:], mark)
		if at < 0 {
			break
		}
		at += last
		start, end, slashes := markedTag(text, at, mark)
		if start-slashes < last {
			// No queda un <br> alrededor de la marca.
			b.WriteString(text[last:at])
			last = at + len(mark)
			continue
		}
		b.WriteString(text[last : start-slashes+slashes/2])
		if slashes%2 == 1 {
			b.WriteString(Literal(text[start:end], mark))
		} else {
			b.WriteString(lineBreak)
		}
		last = end
	}
	b.WriteString(text[last:])
	return b.String()
}

// Literal devuelve text como estaba antes de Mark: lo que se muestra donde un
// `<br>` es texto.
func Literal(text, mark string) string {
	if mark == "" {
		return text
	}
	return strings.ReplaceAll(text, mark, "")
}

// CutPrefix quita el salto marcado con el que empieza text.
func CutPrefix(text, mark string) (string, bool) {
	const at = len("<br")
	if mark == "" || len(text) < at || !strings.HasPrefix(text[at:], mark) {
		return text, false
	}
	start, end, slashes := markedTag(text, at, mark)
	if start != 0 || slashes != 0 {
		return text, false
	}
	return text[end:], true
}

// markedTag da el rango del `<br>` cuya primera marca está en at y las barras
// que tenía antes, o start = -1 si ya no tiene su forma.
func markedTag(text string, at int, mark string) (start, end, slashes int) {
	switch before := text[:at]; {
	case hasSuffixFold(before, "<br"):
		start = at - len("<br")
	case hasSuffixFold(before, "&lt;br"):
		start = at - len("&lt;br")
	default:
		return -1, 0, 0
	}
	end = at + len(mark)
	for strings.HasPrefix(text[end:], mark) {
		end += len(mark)
		slashes++
	}
	for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
		end++
	}
	if strings.HasPrefix(text[end:], "/") {
		end++
	}
	switch {
	case strings.HasPrefix(text[end:], ">"):
		end++
	case strings.HasPrefix(text[end:], "&gt;"):
		end += len("&gt;")
	default:
		return -1, 0, 0
	}
	if start < slashes || strings.Trim(text[start-slashes:start], `\`) != "" {
		return -1, 0, 0
	}
	return start, end, slashes
}

func hasSuffixFold(s, suffix string) bool {
	return len(s) >= len(suffix) && strings.EqualFold(s[len(s)-len(suffix):], suffix)
}

// each llama a visit por cada `<br>` de text fuera de código y de destinos,
// con el rango de bytes que incluye sus barras y cuántas son. El Markdown
// inline de una presentación se aplica línea por línea, así que los code spans
// y los enlaces se buscan igual.
func each(text string, visit func(start, end, slashes int)) {
	if !tag.MatchString(text) {
		return
	}
	offset := 0
	for _, line := range strings.SplitAfter(text, "\n") {
		if tag.MatchString(line) {
			for _, loc := range tag.FindAllStringIndex(maskLiteral(line), -1) {
				slashes := strings.IndexByte(line[loc[0]:loc[1]], '<')
				visit(offset+loc[0], offset+loc[1], slashes)
			}
		}
		offset += len(line)
	}
}

// maskLiteral cambia por `x`, byte a byte, los code spans de line y el destino
// y título de sus enlaces e imágenes. Empareja como el renderer: el código
// primero, después las imágenes y después los enlaces con las imágenes tapadas.
func maskLiteral(line string) string {
	masked := []byte(line)
	cover := func(from, to int) {
		for i := from; i < to; i++ {
			masked[i] = 'x'
		}
	}
	if strings.Contains(line, "`") {
		for _, sp := range codespan.Find([]byte(line), func(i int) bool { return oddBackslashesBefore(line, i) }) {
			cover(sp.OpenStart, sp.CloseEnd)
		}
	}
	if !strings.Contains(line, "](") {
		return string(masked)
	}
	var ranges [][2]int
	collect := func(s string, image bool, mask []byte) {
		f := inlinelink.New(s, image, false)
		for from := 0; from < len(s); {
			loc, _ := f.Find(from)
			if loc == nil {
				return
			}
			// loc[3] es el fin de la etiqueta: ahí van "](".
			ranges = append(ranges, [2]int{loc[3] + 2, loc[1] - 1})
			for i := loc[0]; mask != nil && i < loc[1]; i++ {
				mask[i] = 'x'
			}
			from = loc[1]
		}
	}
	links := append([]byte(nil), masked...)
	collect(string(masked), true, links)
	collect(string(links), false, nil)
	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	for _, r := range ranges {
		cover(r[0], r[1])
	}
	return string(masked)
}

func oddBackslashesBefore(s string, i int) bool {
	n := 0
	for i-n-1 >= 0 && s[i-n-1] == '\\' {
		n++
	}
	return n%2 == 1
}
