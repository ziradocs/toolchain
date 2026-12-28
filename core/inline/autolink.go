// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package inline

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// bareLink lee la liga suelta que empieza en s[i], https://…, http://… o
// www.…, con las reglas de las ligas extendidas de GFM. Devuelve dónde termina
// y lo que le falta para ser una dirección; end es 0 si no hay liga.
//
// inBrackets dice que hay un "[" abierto, donde el "]" cierra; fresh, que en i
// empieza el texto después de un salto o de un comentario. domains recuerda el
// último dominio leído de s.
func bareLink(s string, i, limit int, inBrackets, fresh bool, domains *domainRun) (end int, prefix string) {
	line := s[i:limit]
	n := 0
	switch {
	case strings.HasPrefix(line, "www."):
		n, prefix = len("www."), "http://"
	case len(line) > 7 && strings.EqualFold(line[:7], "http://"):
		n = len("http://")
	case len(line) > 8 && strings.EqualFold(line[:8], "https://"):
		n = len("https://")
	default:
		return 0, ""
	}
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	if i > 0 && !fresh {
		if unicode.IsLetter(before) || unicode.IsDigit(before) {
			return 0, ""
		}
		if prefix != "" && !unicode.IsSpace(before) && !strings.ContainsRune("*_~=([\"'“‘«¡¿", before) {
			return 0, ""
		}
	}
	domain := domains.length(s, i+n)
	if domain == 0 {
		return 0, ""
	}
	stop := n + domain
	marked := strings.HasSuffix(s[:i], "==")
	for stop < len(line) {
		r, size := utf8.DecodeRuneInString(line[stop:])
		// Los planos de uso privado 15 y 16 son las marcas con las que el
		// renderer señala las notas y los valores de las {{variables}}.
		if unicode.IsSpace(r) || r == '<' || r >= 0xF0000 || inBrackets && r == ']' ||
			strings.HasPrefix(line[stop:], "[^") || marked && strings.HasPrefix(line[stop:], "==") {
			break
		}
		stop += size
	}
	if stop == len(line) && limit < len(s) && HardBreak(line) {
		stop-- // la barra del salto forzado
	}
	if stop = trimLink(line[:stop]); stop <= n {
		return 0, ""
	}
	return i + stop, prefix
}

// domainRun es la última corrida de caracteres de dominio que se leyó de un
// texto: letras, dígitos, guiones, guiones bajos y puntos. Varias ligas pueden
// intentar empezar dentro de la misma ("www.a_www.b"), y se lee una sola vez.
type domainRun struct {
	start, end int
	// tail es dónde empiezan los dos últimos tramos, y underscore el último
	// guion bajo antes de los signos finales, o -1.
	tail, underscore int
}

// length es el largo del dominio que empieza en s[i], o 0 si no es válido:
// letras, dígitos, guiones y guiones bajos separados por puntos, sin guion bajo
// en los dos últimos tramos.
func (d *domainRun) length(s string, i int) int {
	if first, _ := utf8.DecodeRuneInString(s[i:]); !unicode.IsLetter(first) && !unicode.IsDigit(first) {
		return 0
	}
	if i < d.start || i >= d.end {
		d.read(s, i)
	}
	if d.underscore >= max(i, d.tail) {
		return 0
	}
	return d.end - i
}

func (d *domainRun) read(s string, i int) {
	d.start, d.end = i, i
	for d.end < len(s) {
		r, size := utf8.DecodeRuneInString(s[d.end:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.' {
			break
		}
		d.end += size
	}
	name := strings.TrimRight(s[i:d.end], "._-")
	last := strings.LastIndexByte(name, '.')
	if last > 0 {
		last = strings.LastIndexByte(name[:last], '.')
	}
	d.tail, d.underscore = i+last+1, -1
	if k := strings.LastIndexByte(name, '_'); k >= 0 {
		d.underscore = i + k
	}
}

// trimLink es el largo de link sin lo que GFM deja fuera al final: puntuación,
// un ")" sin su "(" y una referencia de carácter. Las comillas de cierre
// también quedan fuera.
func trimLink(link string) int {
	extra := strings.Count(link, ")") - strings.Count(link, "(")
	for len(link) > 0 {
		r, size := utf8.DecodeLastRuneInString(link)
		switch {
		case strings.ContainsRune(`?!.,:*_~'"”’»`, r):
		case r == ')':
			if extra <= 0 {
				return len(link)
			}
			extra--
		case r == ';':
			k := len(link) - 1
			for k > 0 && (link[k-1] >= 'a' && link[k-1] <= 'z' || link[k-1] >= 'A' && link[k-1] <= 'Z' || link[k-1] >= '0' && link[k-1] <= '9' || link[k-1] == '#') {
				k--
			}
			if k > 0 && k < len(link)-1 && link[k-1] == '&' {
				size = len(link) - k + 1
			}
		default:
			return len(link)
		}
		link = link[:len(link)-size]
	}
	return 0
}
