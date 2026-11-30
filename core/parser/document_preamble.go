// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import "strings"

// normalizeDocumentStart prepara el inicio de un DOCUMENTO para que su
// frontmatter se reconozca aunque no esté en el primer byte:
//
//   - quita un BOM UTF-8 inicial (editores de Windows lo agregan);
//   - si el primer renglón no vacío es `---`, mueve las líneas en blanco que
//     lo preceden a DESPUÉS del `---` de cierre.
//
// Antes cualquiera de los dos dejaba el frontmatter sin reconocer y su YAML
// (título, autor…) acababa como un párrafo del cuerpo. Mover las líneas en
// blanco en vez de borrarlas conserva exactas las posiciones del cuerpo:
// sigue teniendo el mismo número de líneas antes que él. Solo las
// posiciones dentro del frontmatter se corren tantas líneas como blancos
// había. FrontMatterParser (compartido con slidelang, que exige `---` en la
// primera línea) no cambia: esto corre solo en las entradas de documentos.
func normalizeDocumentStart(content string) string {
	content = stripBOM(content)

	lines := strings.Split(content, "\n")
	lead := 0
	for lead < len(lines) && strings.TrimSpace(lines[lead]) == "" {
		lead++
	}
	if lead == 0 || lead >= len(lines) || strings.TrimSpace(lines[lead]) != "---" {
		return content
	}
	closing := -1
	for i := lead + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			closing = i
			break
		}
	}
	if closing < 0 {
		return content
	}

	out := make([]string, 0, len(lines))
	out = append(out, lines[lead:closing+1]...)
	out = append(out, lines[:lead]...)
	out = append(out, lines[closing+1:]...)
	return strings.Join(out, "\n")
}

// stripBOM quita los BOM UTF-8 (U+FEFF) del principio de content, todos los
// que haya seguidos: una herramienta que agrega el suyo a un archivo que ya
// lo traía deja dos. Quitarlos todos hace que quitar dos veces dé lo mismo
// que quitar una, así que build (que los quita al expandir los @include y
// otra vez al parsear) lee lo mismo que fmt, el MCP y el WASM, que solo
// parsean. Un U+FEFF después de otro carácter es texto y se queda.
func stripBOM(content string) string {
	return strings.TrimLeft(content, "\ufeff")
}
