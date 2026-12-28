// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package htmlcomment dice qué líneas de un documento son un comentario HTML
// de bloque: `<!-- … -->` desde el principio de una línea, con las líneas que
// ocupe, también en blanco. Es el bloque HTML de tipo 2 de CommonMark, con dos
// diferencias: un comentario sin cierre es texto, y una sola línea que sigue
// con texto después de `-->` es un párrafo que empieza con un comentario.
package htmlcomment

import "strings"

const (
	opening = "<!--"
	closing = "-->"
)

// Index sabe dónde se cierra un comentario en unas líneas. Se arma de una
// pasada la primera vez que hace falta, para que muchos `<!--` sin cierre no
// recorran el documento una vez cada uno. Se vuelve a armar si las líneas no
// son las suyas.
type Index struct {
	// Stop, si no es nil, dice qué línea no puede quedar dentro de un
	// comentario: uno que no cierra antes de ella no cierra.
	Stop func(line string) bool

	lines []string
	built bool
	next  []int32 // next[i]: la primera línea desde i que tiene `-->`
}

// Opens dice si trimmed, una línea ya recortada, empieza con `<!--`.
func Opens(trimmed string) bool { return strings.HasPrefix(trimmed, opening) }

// Block dice si lines[i] abre un comentario de bloque, y en qué línea termina.
// Varios comentarios seguidos en la misma línea son un solo bloque. Si después
// del cierre de uno de varias líneas hay texto, esa línea es parte del bloque.
func (x *Index) Block(lines []string, i int) (end int, ok bool) {
	rest := strings.TrimSpace(lines[i])
	for line := i; Opens(rest); {
		// `<!-->` y `<!--->` son comentarios completos.
		at := strings.Index(rest[len(opening)-2:], closing)
		if at >= 0 {
			rest = strings.TrimSpace(rest[len(opening)-2+at+len(closing):])
		} else {
			if line = x.nextClosing(lines, line+1); line < 0 {
				return 0, false
			}
			_, rest, _ = strings.Cut(lines[line], closing)
			rest = strings.TrimSpace(rest)
		}
		if rest == "" || line > i && !Opens(rest) {
			return line, true
		}
	}
	return 0, false
}

// nextClosing es la primera línea desde from que tiene `-->`, o -1.
func (x *Index) nextClosing(lines []string, from int) int {
	if !x.built || len(x.lines) != len(lines) || len(lines) > 0 && &x.lines[0] != &lines[0] {
		x.lines, x.built = lines, true
		x.next = make([]int32, len(lines)+1)
		x.next[len(lines)] = -1
		for k := len(lines) - 1; k >= 0; k-- {
			x.next[k] = x.next[k+1]
			if x.Stop != nil && x.Stop(lines[k]) {
				x.next[k] = -1
			} else if strings.Contains(lines[k], closing) {
				x.next[k] = int32(k)
			}
		}
	}
	return int(x.next[from])
}

// Text es el comentario de lines, tal como se escribió, sin la sangría de su
// primera línea: la que traiga de más cada una de las otras se conserva.
func Text(lines []string) string {
	first := lines[0]
	lead := first[:len(first)-len(strings.TrimLeft(first, " \t"))]
	out := make([]string, len(lines))
	for k, line := range lines {
		n := 0
		for n < len(lead) && n < len(line) && line[n] == lead[n] {
			n++
		}
		out[k] = line[n:]
		if strings.TrimSpace(out[k]) == "" {
			out[k] = ""
		}
	}
	return strings.TrimRight(strings.Join(out, "\n"), " \t")
}
