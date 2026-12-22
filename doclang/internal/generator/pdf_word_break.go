// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"strings"
	"unicode"
)

// Palabras más anchas que su zona en las cajas de margen del PDF. Chromium no
// las parte ahí con overflow-wrap, word-break ni line-break: siguen de largo
// encima de la zona vecina. Sí corta donde haya un U+200B, así que a la que no
// cabe se le ponen los necesarios para que cada tramo quepa en un renglón. Van
// los menos posibles porque quedan en el texto que se copia y se busca; las
// palabras que caben no llevan ninguno.
//
// Si una palabra cabe o no lo dice el ancho probable (textEm), el mismo con el
// que se reparten las zonas. La cota (maxGlyphEm) solo mide los tramos de la
// que sí se parte: con ella, una que cabe acabaría partida.

// pdfGlyph es un grafema del texto de una zona o, si counter no está vacío,
// un número de página, que no se parte.
type pdfGlyph struct {
	text    string
	counter string  // valor de content en CSS
	em      float64 // ancho probable
	maxEm   float64 // cota
	space   bool
}

const (
	zeroWidthSpace = "\u200b"
	// pdfCounterEm es el lugar de un número de página, de tres cifras.
	pdfCounterEm = 3 * 0.64
	// pdfBoldEm es cuánto más ancha es una letra negrita.
	pdfBoldEm = 1.15
)

// maxGlyphEm es una cota del ancho de un grafema en una fuente ancha
// (Verdana, DejaVu Sans) o de ancho fijo, donde textEm se queda corto.
func maxGlyphEm(g string) float64 {
	r := []rune(g)[0]
	switch {
	case r >= 0x1F000: // emoji
		return 1.4
	case r >= 0xFF01 && r <= 0xFF60: // letras y cifras de ancho completo
		return 1.05
	case strings.ContainsRune("mwMW@%ÆŒæœ©®½¼¾—…‰™ЖМФШЩЫЮжмфшщыюΜΦΨΩφψω", r):
		return 1.05
	case strings.ContainsRune("+=<>~^#|&¬±×÷", r):
		return 0.85
	case unicode.IsUpper(r):
		return 0.82
	case unicode.IsDigit(r):
		return 0.64
	case unicode.In(r, unicode.Cyrillic, unicode.Greek):
		return 0.68
	case unicode.Is(unicode.Latin, r), r < 0x250, r >= 0x2010 && r < 0x2060: // y puntuación
		return 0.61
	case r >= 0x1100: // CJK, flechas y símbolos
		return 1.05
	}
	return 0.85
}

// pdfGlyphs separa s en grafemas. Con counters, {{current}} y {{total}} son
// números de página. scale agranda la cota.
func pdfGlyphs(s string, counters bool, scale float64) []pdfGlyph {
	parts := []pageNumberPart{{kind: pageNumberPartText, text: s}}
	if counters {
		parts = splitPageNumberFormat(s)
	}
	var out []pdfGlyph
	for _, p := range parts {
		switch p.kind {
		case pageNumberPartCurrent:
			out = append(out, pdfGlyph{counter: "counter(page)", em: textEm("999"), maxEm: pdfCounterEm * scale})
		case pageNumberPartTotal:
			out = append(out, pdfGlyph{counter: "counter(pages)", em: textEm("999"), maxEm: pdfCounterEm * scale})
		default:
			for _, g := range graphemes(p.text) {
				out = append(out, pdfGlyph{text: g, em: textEm(g), maxEm: maxGlyphEm(g) * scale, space: g != "\u00a0" && g != "\u202f" && g != "\u2007" && strings.TrimSpace(g) == ""})
			}
		}
	}
	return out
}

// graphemes separa s en lo que se lee como un carácter: una letra con sus
// acentos combinados, un emoji compuesto con ZWJ o con tono de piel, una
// bandera, una sílaba de hangul o un conjunto de una escritura índica. Es una
// versión corta de UAX #29, suficiente para no partir ninguno de esos.
func graphemes(s string) []string {
	var out []string
	start, flags := 0, 0
	var prev rune
	for i, r := range s {
		flag := r >= 0x1F1E6 && r <= 0x1F1FF
		joined := i > 0 && (unicode.Is(unicode.M, r) || r == 0x200C || r == 0x200D ||
			r >= 0x1F3FB && r <= 0x1F3FF || // tono de piel
			r >= 0xE0020 && r <= 0xE007F || // etiquetas de bandera regional
			r >= 0x1160 && r <= 0x11FF || // vocal o final de hangul
			prev == 0x200D ||
			strings.ContainsRune("\u094d\u09cd\u0acd\u0b4d\u0c4d\u0d4d", prev) && unicode.IsLetter(r) ||
			flag && flags%2 == 1)
		if i > 0 && !joined {
			out = append(out, s[start:i])
			start = i
		}
		if flag {
			flags++
		} else {
			flags = 0
		}
		prev = r
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// eachWord llama a f con cada tramo de glyphs que Chromium no corta por su
// cuenta, de from a to, y su ancho probable: una palabra, o lo que va de un
// guion al siguiente.
func eachWord(glyphs []pdfGlyph, f func(from, to int, em float64)) {
	for i := 0; i < len(glyphs); {
		if glyphs[i].space {
			i++
			continue
		}
		from, em := i, 0.0
		for {
			em += glyphs[i].em
			i++
			if i == len(glyphs) || glyphs[i].space || breaksBefore(glyphs, i) {
				break
			}
		}
		f(from, i, em)
	}
}

// breaksBefore dice si Chromium puede cortar entre los grafemas i-1 e i, sin
// espacio de por medio: tras un guion o un "?", y entre los caracteres de una
// escritura que no separa las palabras. Comprobado en cajas de margen de
// Chromium 152; ahí no corta en "/", "." ni "_". El tailandés y sus vecinos
// los corta por palabras de su diccionario, cortas para cualquier zona: se
// dan por cortables en cualquier letra para no partirlas a media palabra.
func breaksBefore(glyphs []pdfGlyph, i int) bool {
	at := func(i int) rune {
		switch {
		case i < 0:
			return ' '
		case glyphs[i].counter != "":
			return '0'
		}
		return []rune(glyphs[i].text)[0]
	}
	alnum := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	unspaced := func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
	}
	prev, next := at(i-1), at(i)
	switch {
	case !alnum(next) || strings.ContainsRune("ーぁぃぅぇぉっゃゅょゎァィゥェォッャュョヮヵヶ々", next):
		return false
	case prev == '-':
		return unicode.IsLetter(next) || alnum(at(i-2))
	case strings.ContainsRune("‐–—?", prev):
		return true
	}
	return alnum(prev) && (unspaced(prev) || unspaced(next))
}

// isWide dice si una palabra de em no cabe en un renglón de widthEm. El pelo
// de más es por el redondeo al sumar por grafema.
func isWide(em, widthEm float64) bool { return em > widthEm+1e-9 }

// hasWideWord dice si alguna palabra no cabe en un renglón de widthEm.
func hasWideWord(glyphs []pdfGlyph, widthEm float64) bool {
	wide := false
	eachWord(glyphs, func(_, _ int, em float64) { wide = wide || isWide(em, widthEm) })
	return wide
}

// breakWideWords parte con U+200B, entre grafemas, cada palabra que no cabe
// en widthEm, en tramos que sí caben. Son los renglones que cuenta
// wrapGlyphs: Chromium puede juntar más en uno, nunca necesitar otro.
func breakWideWords(glyphs []pdfGlyph, widthEm float64) []pdfGlyph {
	var out []pdfGlyph
	last := 0
	eachWord(glyphs, func(from, to int, em float64) {
		if !isWide(em, widthEm) {
			return
		}
		used := 0.0
		for i := from; i < to; i++ {
			if used > 0 && used+glyphs[i].maxEm > widthEm {
				out = append(append(out, glyphs[last:i]...), pdfGlyph{text: zeroWidthSpace})
				last, used = i, 0
			}
			used += glyphs[i].maxEm
		}
	})
	return append(out, glyphs[last:]...)
}

// wrapGlyphs es wrapLines sobre grafemas: cuenta los renglones de glyphs en
// widthEm, con la cota para las palabras que se parten, y, si pasan de
// maxLines, los recorta con puntos suspensivos que caben en el último.
func wrapGlyphs(glyphs []pdfGlyph, widthEm float64, maxLines int) (out []pdfGlyph, lines int, cut bool) {
	const dotsEm = 1.05
	spaceEm := textEm(" ")
	lines = 1
	used, full, end := 0.0, 0.0, -1 // full: lo que lleva el último renglón
	newLine := func() { lines, full, used = lines+1, used, 0 }
	eachWord(glyphs, func(from, to int, em float64) {
		if end >= 0 {
			return
		}
		wide := isWide(em, widthEm)
		if used > 0 {
			gap := 0.0
			if glyphs[from-1].space {
				gap = spaceEm
			}
			if wide || used+gap+em > widthEm {
				newLine()
			} else {
				used += gap
			}
		}
		if !wide {
			if lines > maxLines {
				end = from
				return
			}
			used += em
			return
		}
		for i := from; i < to; i++ {
			if used > 0 && used+glyphs[i].maxEm > widthEm {
				newLine()
			}
			if lines > maxLines {
				end = i
				return
			}
			used += glyphs[i].maxEm
		}
	})
	if end < 0 {
		return glyphs, lines, false
	}
	for end > 0 && (glyphs[end-1].space || full+dotsEm > widthEm) {
		end--
		full -= glyphs[end].em
	}
	return append(append(out, glyphs[:end]...), pdfGlyph{text: "…", em: textEm("…"), maxEm: dotsEm}), maxLines, true
}

// glyphsContent escribe glyphs como valor de content.
func glyphsContent(glyphs []pdfGlyph) string {
	var parts []string
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			parts = append(parts, cssString(text.String()))
			text.Reset()
		}
	}
	for _, g := range glyphs {
		if g.counter == "" {
			text.WriteString(g.text)
			continue
		}
		flush()
		parts = append(parts, g.counter)
	}
	flush()
	return strings.Join(parts, " ")
}
