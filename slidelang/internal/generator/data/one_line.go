// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package data

import (
	"fmt"
	"sort"
	"strings"
)

// OneLineVariables es variables con cada valor cuyo texto ("%v", como lo
// escribe renderer.ProcessVariables) tiene un salto de línea escrito en una
// línea, para un campo de una línea: el título, el heading, el subtítulo y
// el kicker de una lámina en el HTML (slideHeaderLine) y los campos de una
// línea del PPTX. Los textos de adentro de una lista o un mapa primero
// (oneLineAny), para que el salto final de uno no deje un espacio antes del
// "]", y después lo que quede en el texto entero. Es la regla de los
// encabezados de core (oneLineValue en core/renderer) y del DOCX (docxFlatten
// en doclang). Devuelve variables si ningún valor tiene un salto.
func OneLineVariables(variables map[string]interface{}) map[string]interface{} {
	var flat map[string]interface{}
	for k, val := range variables {
		if !strings.ContainsAny(fmt.Sprintf("%v", val), "\r\n") {
			continue
		}
		if flat == nil {
			flat = make(map[string]interface{}, len(variables))
			for k2, v2 := range variables {
				flat[k2] = v2
			}
		}
		flat[k] = oneLineText(fmt.Sprintf("%v", oneLineAny(val)))
	}
	if flat == nil {
		return variables
	}
	return flat
}

// oneLineText escribe en una línea el texto s de un valor que tiene saltos de
// línea: sus saltos del principio y del final se van, con los espacios y tabs
// del principio de la primera línea y del final de la última, y cada salto o
// cada secuencia de saltos de adentro (LF, CRLF o CR, con las líneas vacías o
// de puros espacios que haya entre ellos y los espacios que los rodean) es un
// solo espacio. Un texto sin saltos queda igual.
func oneLineText(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	var parts []string
	for _, line := range strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s), "\n") {
		if strings.TrimSpace(line) != "" {
			parts = append(parts, strings.Trim(line, " \t"))
		}
	}
	return strings.Join(parts, " ")
}

// oneLineAny es v con cada texto, también los de una lista o un mapa (claves
// incluidas) a cualquier profundidad, escrito en una línea (oneLineText).
func oneLineAny(v interface{}) interface{} {
	switch x := v.(type) {
	case string:
		return oneLineText(x)
	case []interface{}:
		out := make([]interface{}, len(x))
		for i, e := range x {
			out[i] = oneLineAny(e)
		}
		return out
	case map[string]interface{}:
		// En el orden de las claves originales: dos que quedan iguales en una
		// línea ("a\n" y "a") dan siempre la misma, la última en ese orden.
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]interface{}, len(x))
		for _, k := range keys {
			out[oneLineText(k)] = oneLineAny(x[k])
		}
		return out
	case map[interface{}]interface{}:
		// Pares clave y valor, no solo claves: una clave NaN (".nan" en YAML)
		// no es igual a sí misma y x[k] no la encontraría.
		type entry struct{ k, v interface{} }
		entries := make([]entry, 0, len(x))
		for k, e := range x {
			entries = append(entries, entry{k, e})
		}
		sort.SliceStable(entries, func(i, j int) bool {
			return fmt.Sprintf("%T %v", entries[i].k, entries[i].k) < fmt.Sprintf("%T %v", entries[j].k, entries[j].k)
		})
		out := make(map[interface{}]interface{}, len(x))
		for _, e := range entries {
			out[oneLineAny(e.k)] = oneLineAny(e.v)
		}
		return out
	}
	return v
}
