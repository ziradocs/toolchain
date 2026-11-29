// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package lineend deja los finales de línea de una fuente como los de LF.
package lineend

import "strings"

// ToLF quita los "\r" que van justo antes de cada "\n": son parte del final
// de línea, no del texto de la línea. Así una fuente con CRLF, o con LF y
// CRLF mezclados, se lee igual que su versión LF, también dentro de lo que
// se lee tal cual (un bloque de código, un diagrama, una fórmula).
//
// No cambia cuántas líneas hay ni dónde empieza cada carácter de una línea,
// así que la línea y la columna de todo lo que el parser ubica son las del
// archivo. Un "\r" que no va antes de un "\n" no es final de línea y se
// queda: un archivo que solo usa "\r" sigue siendo una sola línea, y un "\r"
// al final del archivo, sin "\n" después, sigue en su línea.
//
// Quita todos los "\r" seguidos antes de un "\n" y no solo el último, para
// que ToLF(ToLF(s)) == ToLF(s): con "x\r\r\n" quitando uno quedaría
// "x\r\n", que una segunda lectura (la de la fuente expandida por @include,
// o la de lo que escribió fmt) tomaría por otro CRLF.
func ToLF(s string) string {
	if !strings.Contains(s, "\r\n") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(strings.TrimRight(s[:i], "\r"))
		b.WriteByte('\n')
		s = s[i+1:]
	}
}
