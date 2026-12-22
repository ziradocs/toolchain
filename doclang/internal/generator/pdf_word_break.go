// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"strings"
	"unicode"
)

// Palabras más anchas que su zona en las cajas de margen del PDF. Chromium no
// las parte ahí con overflow-wrap, word-break ni line-break: siguen de largo
// encima de la zona vecina. Sí corta donde haya un U+200B, así que a la que
// puede no caber se le ponen los necesarios para que cada tramo quepa en un
// renglón. Van los menos posibles porque quedan en el texto que se copia y se
// busca; las palabras que caben no llevan ninguno.

// pdfGlyph es un grafema del texto de una zona o, si counter no está vacío,
// un número de página, que no se parte.
type pdfGlyph struct {
	text    string
	counter string // valor de content en CSS
	em      float64
	space   bool
}

const (
	zeroWidthSpace = "\u200b"
	// pdfCounterEm es el lugar de un número de página, de tres cifras.
	pdfCounterEm = 3 * 0.64
	// pdfBoldEm es cuánto más ancha es una letra negrita.
	pdfBoldEm = 1.15
)

// maxGlyphEm es una cota del ancho de un grafema, para decidir si una palabra
// puede no caber y cuántos renglones reservar cuando se parte. textEm estima
// el ancho usual y se queda corto en una fuente ancha (Verdana, DejaVu Sans)
// o de ancho fijo.
func maxGlyphEm(g string) float64 {
	r := []rune(g)[0]
	switch {
	case r >= 0x1F000: // emoji
		return 1.4
	case r >= 0x250 || strings.ContainsRune("mwMW@%ÆŒæœ©®½¼¾", r):
		return 1.05
	case strings.ContainsRune("+=<>~^#|&¬±×÷", r):
		return 0.85
	case unicode.IsUpper(r):
		return 0.82
	case unicode.IsDigit(r):
		return 0.64
	}
	return 0.61
}

// pdfGlyphs separa s en grafemas. Con counters, {{current}} y {{total}} son
// números de página.
func pdfGlyphs(s string, counters bool, scale float64) []pdfGlyph {
	parts := []pageNumberPart{{kind: pageNumberPartText, text: s}}
	if counters {
		parts = splitPageNumberFormat(s)
	}
	var out []pdfGlyph
	for _, p := range parts {
		switch p.kind {
		case pageNumberPartCurrent:
			out = append(out, pdfGlyph{counter: "counter(page)", em: pdfCounterEm * scale})
		case pageNumberPartTotal:
			out = append(out, pdfGlyph{counter: "counter(pages)", em: pdfCounterEm * scale})
		default:
			for _, g := range graphemes(p.text) {
				out = append(out, pdfGlyph{text: g, em: maxGlyphEm(g) * scale, space: g != "\u00a0" && g != "\u202f" && g != "\u2007" && strings.TrimSpace(g) == ""})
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

// eachWord llama a f con cada palabra de glyphs, de from a to, y su ancho.
func eachWord(glyphs []pdfGlyph, f func(from, to int, em float64)) {
	for i := 0; i < len(glyphs); {
		if glyphs[i].space {
			i++
			continue
		}
		from, em := i, 0.0
		for ; i < len(glyphs) && !glyphs[i].space; i++ {
			em += glyphs[i].em
		}
		f(from, i, em)
	}
}

// hasWideWord dice si alguna palabra puede no caber en un renglón de widthEm.
func hasWideWord(glyphs []pdfGlyph, widthEm float64) bool {
	wide := false
	eachWord(glyphs, func(_, _ int, em float64) { wide = wide || em > widthEm })
	return wide
}

// breakWideWords parte con U+200B, entre grafemas, cada palabra que puede no
// caber en widthEm, en tramos que sí caben. Son los renglones que cuenta
// wrapGlyphs: Chromium puede juntar más en uno, nunca necesitar otro.
func breakWideWords(glyphs []pdfGlyph, widthEm float64) []pdfGlyph {
	var out []pdfGlyph
	last := 0
	eachWord(glyphs, func(from, to int, em float64) {
		if em <= widthEm {
			return
		}
		used := 0.0
		for i := from; i < to; i++ {
			if used > 0 && used+glyphs[i].em > widthEm {
				out = append(append(out, glyphs[last:i]...), pdfGlyph{text: zeroWidthSpace})
				last, used = i, 0
			}
			used += glyphs[i].em
		}
	})
	return append(out, glyphs[last:]...)
}

// wrapGlyphs es wrapLines sobre grafemas y con la cota de ancho: cuenta los
// renglones de glyphs en widthEm y, si pasan de maxLines, los recorta con
// puntos suspensivos que caben en el último.
func wrapGlyphs(glyphs []pdfGlyph, widthEm float64, maxLines int) (out []pdfGlyph, lines int, cut bool) {
	const spaceEm, dotsEm = 0.61, 1.05
	lines = 1
	used, end := 0.0, -1
	eachWord(glyphs, func(from, to int, em float64) {
		if end >= 0 {
			return
		}
		switch {
		case used == 0:
		case used+spaceEm+em > widthEm:
			lines, used = lines+1, 0
		default:
			used += spaceEm
		}
		for i := from; i < to; i++ {
			if used > 0 && used+glyphs[i].em > widthEm {
				lines, used = lines+1, 0
			}
			if lines > maxLines {
				end = i
				return
			}
			used += glyphs[i].em
		}
	})
	if end < 0 {
		return glyphs, lines, false
	}
	room := 0.0
	for end > 0 && (room < dotsEm || glyphs[end-1].space) {
		end--
		room += glyphs[end].em
	}
	return append(append(out, glyphs[:end]...), pdfGlyph{text: "…", em: dotsEm}), maxLines, true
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
