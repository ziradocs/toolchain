// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import "strings"

// columnFenceLines dice, para cada línea del cuerpo de una columna cruda de
// grid, si es de una cerca de código, de la línea que la abre a la que la
// cierra. Es la regla de las cercas de core (internal/fence, que doclang no
// puede importar), la misma con la que el HTML decide que una línea dentro de
// una cerca no es un subtítulo de columna:
//
//   - abre una línea de tres o más backticks o tres o más tildes;
//   - cierra una línea de solo el mismo carácter, al menos tantos como la
//     apertura;
//   - una de backticks sin ese cierre cierra en la primera ``` exacta, o
//     llega al final; una de tildes sin cierre no es una cerca;
//   - cierre corto: la primera línea de solo el carácter dentro de la cerca
//     que no cierra una cerca de adentro con lenguaje cierra la de afuera,
//     salvo que desde ella las cercas se lean como cercas de adentro hasta el
//     cierre (ver columnFenceEnd);
//   - una de backticks sin cierre propio que guarda un bloque completo cierra
//     en el respaldo cuando su cierre es de otra cerca (ver columnOpenCut).
func columnFenceLines(lines []string) []bool {
	out := make([]bool, len(lines))
	for i := 0; i < len(lines); i++ {
		c, n := columnFenceOpen(strings.TrimSpace(lines[i]))
		if n == 0 {
			continue
		}
		end := columnFenceEnd(lines, i, c, n)
		if end < 0 && c == '~' {
			continue
		}
		if end < 0 {
			end = len(lines) - 1
			for j := i + 1; j < len(lines); j++ {
				if strings.TrimSpace(lines[j]) == "```" {
					end = j
					break
				}
			}
		}
		for k := i; k <= end; k++ {
			out[k] = true
		}
		i = end
	}
	return out
}

// columnFenceEnd es la línea que cierra la cerca de n caracteres c que abre en
// lines[open], con la regla de CommonMark y el cierre corto de core
// (internal/fence, shortClose): en la ventana hasta el cierre, o hasta una
// línea con info string de al menos n, se saltan las cercas de adentro con
// lenguaje; la primera línea de solo c que queda cierra la cerca de afuera,
// salvo que desde ella las cercas se lean como cercas de adentro hasta el
// final de la ventana. -1 si no cierra con CommonMark.
func columnFenceEnd(lines []string, open int, c byte, n int) int {
	type fenceLine struct {
		at, n int
		pure  bool
	}
	var fs []fenceLine
	j := -1
	for i := open + 1; i < len(lines) && j < 0; i++ {
		t := strings.TrimSpace(lines[i])
		ic, in := columnFenceOpen(t)
		if ic != c {
			continue
		}
		pure := strings.Trim(t, string(c)) == ""
		fs = append(fs, fenceLine{i, in, pure})
		if pure && in >= n {
			j = i
		}
	}
	if j < 0 {
		return -1
	}
	b := len(fs) - 1
	for k := range b {
		if !fs[k].pure && fs[k].n >= n {
			b = k
			break
		}
	}
	// next: la línea de cerca que sigue a la cerca k leída como cerca de
	// adentro, después de su cierre; len(fs) si no cierra antes de j o si es
	// una línea de solo c con una apertura con info string antes de su
	// cierre.
	next := func(k int) int {
		for e := k + 1; e < len(fs); e++ {
			if !fs[e].pure || fs[e].n < fs[k].n {
				continue
			}
			if fs[k].pure {
				for q := k + 1; q < e; q++ {
					if !fs[q].pure && fs[q].n >= fs[k].n {
						return len(fs)
					}
				}
			}
			return e + 1
		}
		return len(fs)
	}
	k := 0
	for k < b && !fs[k].pure {
		k = next(k)
	}
	if k >= b {
		return columnOpenCut(lines, open, j, c, n)
	}
	short := fs[k].at
	for k < b {
		k = next(k)
	}
	if k == b {
		return columnOpenCut(lines, open, j, c, n)
	}
	return short
}

// columnOpenCut es openCut de core: la cerca de backticks de n caracteres que
// abre en open y cierra con CommonMark en j cierra en cambio en la primera
// ``` exacta f3 (antes de j) cuando el autor la dejó abierta después de un
// bloque de adentro y entre f3 y j hay una línea que corta una lámina (---)
// o abre una sección (#, ##, …): si entre f3 y j hay una apertura con info string de al
// menos n y no más larga que j, o si, leyendo las cercas que siguen una tras
// otra, cerrar en j deja una sin cerrar y cerrar en f3 no, o la deja más
// abajo. Si no, devuelve j.
func columnOpenCut(lines []string, open, j int, c byte, n int) int {
	if c != '`' {
		return j
	}
	fence := func(i int) (int, bool) {
		t := strings.TrimSpace(lines[i])
		ic, in := columnFenceOpen(t)
		if ic != c {
			return 0, false
		}
		return in, strings.Trim(t, string(c)) == ""
	}
	f3 := -1
	for i := open + 1; i < j; i++ {
		if strings.TrimSpace(lines[i]) == "```" {
			f3 = i
			break
		}
	}
	if f3 < 0 {
		return j
	}
	cut := false
	for i := f3 + 1; i < j && !cut; i++ {
		t := strings.TrimSpace(lines[i])
		h := len(t) - len(strings.TrimLeft(t, "#"))
		cut = t == "---" || h > 0 && h <= 6 && h < len(t) && t[h] == ' '
	}
	if !cut {
		return j
	}
	jn, _ := fence(j)
	for i := f3 + 1; i < j; i++ {
		if in, _ := fence(i); in >= n {
			if in <= jn {
				return f3
			}
			break
		}
	}
	// unclosed es la primera cerca desde la línea i, leídas una tras otra
	// como en next de core, que no cierra; -1 si todas cierran.
	unclosed := func(i int) int {
		for ; i < len(lines); i++ {
			in, pure := fence(i)
			if in == 0 {
				continue
			}
			e := -1
			for q := i + 1; q < len(lines); q++ {
				qn, qpure := fence(q)
				if qpure && qn >= in {
					e = q
					break
				}
			}
			if e < 0 {
				return i
			}
			if pure {
				for q := i + 1; q < e; q++ {
					if qn, qpure := fence(q); qn >= in && !qpure {
						return i
					}
				}
			}
			i = e
		}
		return -1
	}
	uj := unclosed(j + 1)
	if uj < 0 {
		return j
	}
	if u3 := unclosed(f3 + 1); u3 >= 0 && u3 <= uj {
		return j
	}
	return f3
}

// columnFenceOpen devuelve el carácter y el largo de la cerca que abre
// trimmed, o 0 si no abre una.
func columnFenceOpen(trimmed string) (byte, int) {
	if len(trimmed) < 3 || trimmed[0] != '`' && trimmed[0] != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == trimmed[0] {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	return trimmed[0], n
}
