// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"strings"
	"unicode"
)

// Formas de una fórmula de flex abierta, para MathIndex.
const (
	mathFormDollar        = iota // $$ sin math-source-v1
	mathFormDollarLiteral        // $$ con math-source-v1
	mathFormAngle                // <<math>>, con o sin math-source-v1
	mathForms
)

// Las formas de MathIndex.Stop, para quien lo usa fuera del paquete.
const (
	MathFormDollar        = mathFormDollar
	MathFormDollarLiteral = mathFormDollarLiteral
	MathFormAngle         = mathFormAngle
)

// NewMathIndexFor devuelve el MathIndex de lines, que se arma la primera vez
// que se le pregunta: las líneas de abajo de la que se pregunta tienen que
// estar como cuando se armó.
func NewMathIndexFor(lines []string) *MathIndex { return &MathIndex{lines: lines} }

// Stop es stop, para quien lo usa fuera del paquete.
func (ix *MathIndex) Stop(form, from int) (int, bool) { return ix.stop(form, from) }

// FirstBoundary es firstBoundary, para quien lo usa fuera del paquete.
func (ix *MathIndex) FirstBoundary(from int) int { return ix.firstBoundary(from) }

// Clase de una línea para una fórmula abierta arriba de ella: la cierra, la
// detiene sin ser de ella, o ninguna.
const (
	mathLineNone = iota
	mathLineClose
	mathLineStop
)

// MathIndex dice, para cada línea de unas líneas, cuál es la primera de ahí
// para abajo que cierra o detiene una fórmula de flex abierta arriba, y cuál
// es el primer límite de lámina o sección (FlexMathBoundary). Cada tabla se
// arma una vez, de abajo arriba, la primera vez que se pide: así una fórmula
// sin cierre no recorre el resto del documento para saber que no cierra, y mil
// fórmulas sin cierre no lo recorren mil veces. Los parsers flex comparten uno
// entre las láminas o secciones (ParseContext.MathIndex); se vuelve a armar si
// las líneas no son las suyas.
type MathIndex struct {
	lines    []string
	next     [mathForms][]int32
	boundary []int32
}

// NewMathIndex devuelve un MathIndex vacío, que se arma con las primeras
// líneas por las que se le pregunta.
func NewMathIndex() *MathIndex { return &MathIndex{} }

// mathIndex da el MathIndex de ctx.Lines.
func (ctx *ParseContext) mathIndex() *MathIndex {
	ix := ctx.MathIndex
	if ix == nil {
		ix = NewMathIndex()
		ctx.MathIndex = ix
	}
	if !ix.of(ctx.Lines) {
		*ix = MathIndex{lines: ctx.Lines}
	}
	return ix
}

// of dice si el índice es de lines (las mismas, no una copia).
func (ix *MathIndex) of(lines []string) bool {
	if len(ix.lines) != len(lines) {
		return false
	}
	return len(lines) == 0 || &ix.lines[0] == &lines[0]
}

// stop da la primera línea j desde from que cierra o detiene una fórmula de la
// forma form, y si la cierra; len(lines) y false si ninguna.
func (ix *MathIndex) stop(form, from int) (int, bool) {
	if ix.next[form] == nil {
		next := make([]int32, len(ix.lines)+1)
		next[len(ix.lines)] = int32(len(ix.lines))
		for i := len(ix.lines) - 1; i >= 0; i-- {
			if mathLineClass(form, ix.lines[i]) != mathLineNone {
				next[i] = int32(i)
			} else {
				next[i] = next[i+1]
			}
		}
		ix.next[form] = next
	}
	if from > len(ix.lines) {
		from = len(ix.lines)
	}
	j := int(ix.next[form][from])
	return j, j < len(ix.lines) && mathLineClass(form, ix.lines[j]) == mathLineClose
}

// firstBoundary da la primera línea desde from que es un límite de lámina o
// sección (FlexMathBoundary), o len(lines).
func (ix *MathIndex) firstBoundary(from int) int {
	if ix.boundary == nil {
		b := make([]int32, len(ix.lines)+1)
		b[len(ix.lines)] = int32(len(ix.lines))
		for i := len(ix.lines) - 1; i >= 0; i-- {
			if FlexMathBoundary(strings.TrimSpace(ix.lines[i])) {
				b[i] = int32(i)
			} else {
				b[i] = b[i+1]
			}
		}
		ix.boundary = b
	}
	if from > len(ix.lines) {
		from = len(ix.lines)
	}
	return int(ix.boundary[from])
}

// mathLineClass es la clase de la línea raw para una fórmula de la forma form
// abierta arriba, en el orden en que la lee MathParser.
func mathLineClass(form int, raw string) int {
	t := strings.TrimSpace(raw)
	switch form {
	case mathFormDollar:
		return DollarLineClass(t)
	case mathFormDollarLiteral:
		switch {
		case t == "$$":
			return mathLineClose
		case t == "---":
			return mathLineStop
		case strings.HasSuffix(strings.TrimSuffix(raw, "\r"), "$$"):
			return mathLineClose
		}
	default:
		switch t {
		case "<<end>>":
			return mathLineClose
		case "---":
			return mathLineStop
		}
	}
	return mathLineNone
}

// DollarLineClass es la clase de la línea t (recortada) para un bloque $$ sin
// math-source-v1 abierto arriba:
//
//   - una línea que empieza con "$$" y es una fórmula de una línea
//     ("$$ F $$", "$$x$$.") detiene el bloque sin ser de él: el bloque no
//     llega a su cierre y esa línea es otra fórmula;
//   - una que empieza con "$$" y sigue con prosa lo cierra, y la prosa es lo
//     de después de la fórmula ("$$.", "$$, donde", ver DollarClosingTail);
//   - una que empieza con "$$" y sigue con LaTeX ("$$ \begin{aligned}",
//     "$$x = 1") abre otra fórmula: detiene el bloque, como una de una línea;
//   - una que termina en "$$" lo cierra ("x $$", "$$", "$$$$", "$$ $$");
//   - un "---" lo detiene.
func DollarLineClass(t string) int {
	if strings.HasPrefix(t, "$$") && t != "$$" {
		rest := strings.TrimSpace(t[2:])
		if rest != "$$" {
			if _, _, oneLine := SplitDollarLine(rest, false); oneLine {
				return mathLineStop
			}
			if _, ok := DollarClosingTail(t); ok {
				return mathLineClose
			}
			return mathLineStop
		}
	}
	switch {
	case strings.HasSuffix(t, "$$"):
		return mathLineClose
	case t == "---":
		return mathLineStop
	}
	return mathLineNone
}

// DollarClosingTail dice si la línea t (recortada), dentro de un bloque $$
// abierto, lo cierra con el "$$" del principio, y qué sigue a ese "$$": el
// texto de después de la fórmula. Decide el principio de ese texto:
//
//   - abre otra fórmula, y no cierra, si empieza con LaTeX: una "\" seguida
//     de letras ("$$ \begin{aligned}", "$$ \quad"), o una letra o un dígito
//     sueltos seguidos de "=", "^", "_", "+" o "{" ("$$x = 1",
//     "$$ E = mc^2");
//   - cierra en cualquier otro caso: puntuación ("$$.", "$$ (1)", "$$ — fin",
//     "$$ -> resultado"), una palabra ("$$ donde E = energía", "$$ y $x_i$
//     son") o lo que no se sabe qué es ("$$ = 42"), como cerraba siempre.
//
// Un cierre "$$" a secas, "$$ $$" o una fórmula de una línea no llevan texto
// después (DollarLineClass).
func DollarClosingTail(t string) (string, bool) {
	if !strings.HasPrefix(t, "$$") || t == "$$" {
		return "", false
	}
	rest := strings.TrimSpace(t[2:])
	if rest == "$$" || strings.Contains(rest, "$$") || opensWithLatex(rest) {
		return "", false
	}
	return rest, true
}

// opensWithLatex dice si s empieza con LaTeX (ver DollarClosingTail). Un
// espaciado de LaTeX ("\\quad", "\\qquad") al principio no cuenta: un
// "$$ \\quad" es un cierre con relleno, no el principio de una fórmula, y
// decide lo que sigue.
func opensWithLatex(s string) bool {
	for {
		trimmed := strings.TrimLeft(s, " ")
		for _, sp := range []string{"\\qquad", "\\quad"} {
			if rest, ok := strings.CutPrefix(trimmed, sp); ok && (rest == "" || !unicode.IsLetter([]rune(rest)[0])) {
				trimmed = rest
			}
		}
		if trimmed == s {
			break
		}
		s = trimmed
	}
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) >= 2 && r[0] == '\\' && unicode.IsLetter(r[1]) {
		return true
	}
	if len(r) < 2 || !unicode.IsLetter(r[0]) && !unicode.IsDigit(r[0]) {
		return false
	}
	if unicode.IsLetter(r[1]) || unicode.IsDigit(r[1]) {
		// Una palabra o un número de más de un carácter: prosa.
		return false
	}
	j := 1
	for j < len(r) && r[j] == ' ' {
		j++
	}
	return j < len(r) && strings.ContainsRune("=^_+{", r[j])
}

// Clases de DollarLineClass, para quien la usa fuera del paquete.
const (
	DollarLineNone  = mathLineNone
	DollarLineClose = mathLineClose
	DollarLineStop  = mathLineStop
)
