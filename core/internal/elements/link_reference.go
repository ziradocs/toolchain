// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/inline"
)

// linkDefinitions lee las definiciones de ligas por referencia
// (`[x]: destino "título"`) que empiezan en start: las de líneas seguidas van
// en un solo TextElement, una por línea, y no se juntan con el texto de abajo.
// En strict tienen que ser todo el cuerpo de su TEXT. Devuelve nil si ahí no
// hay ninguna, y fuera del cuerpo de una sección de documento, donde esa línea
// es texto.
func linkDefinitions(ctx *ParseContext, start int) *ParseResult {
	if !ctx.FootnoteDefinitions || ctx.footnoteBody {
		return nil
	}
	var lines []string
	next := start
	if ctx.Mode == "strict" {
		if strings.TrimSpace(ctx.Lines[start]) != "TEXT" {
			return nil
		}
		// El cuerpo termina donde el de cualquier TEXT: en la primera línea
		// menos sangrada que la que lo abre.
		body := 0
		for next++; next < len(ctx.Lines); next++ {
			line := strings.TrimSpace(ctx.Lines[next])
			if line == "" {
				continue
			}
			indent := CalculateIndentLevel(ctx.Lines[next])
			if body == 0 {
				body = indent
			}
			if indent == 0 || indent < body {
				break
			}
			if !inline.DefinesLink(line) {
				return nil
			}
			lines = append(lines, line)
		}
	} else {
		for ; next < len(ctx.Lines) && inline.DefinesLink(ctx.Lines[next]); next++ {
			lines = append(lines, strings.TrimSpace(ctx.Lines[next]))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return &ParseResult{
		Element:       ast.NewTextElement(ctx.Position(start), strings.Join(lines, "\n")),
		ConsumedLines: next - start,
	}
}
