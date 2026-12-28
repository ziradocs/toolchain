// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import "strings"

// quoteParagraphsMarker marca las variables de un documento: sus citas se
// dibujan por párrafos. Viaja con el mapa, como literalCodeMarker. En una
// presentación una cita sale como siempre, en un solo <p>.
type quoteParagraphsMarker struct{}

const quoteParagraphsKey = "\xffquote-paragraphs"

func withQuoteParagraphs(variables map[string]interface{}) map[string]interface{} {
	marked := make(map[string]interface{}, len(variables)+1)
	for k, v := range variables {
		marked[k] = v
	}
	marked[quoteParagraphsKey] = quoteParagraphsMarker{}
	return marked
}

// emptyParagraph es un párrafo sin nada que dibujar: uno que sólo tenía un
// comentario no deja un <p> vacío, ni una cita dentro de otra.
const emptyParagraph = "<p></p>"

// maxQuoteDepth es cuántas citas se anidan. Más adentro el ">" es texto.
const maxQuoteDepth = 16

// renderQuoteProse arma el contenido de una cita. En un documento, cada párrafo
// va en su <p> (la cita guardaba la línea en blanco y salían pegados) y unas
// líneas con otro ">" son una cita dentro de ella.
func renderQuoteProse(content string, variables map[string]interface{}, depth int) string {
	_, ok := variables[quoteParagraphsKey].(quoteParagraphsMarker)
	if !ok || !strings.Contains(content, "\n") && !strings.HasPrefix(content, ">") {
		return renderLiteralProse(content, variables, true)
	}
	lines := strings.Split(content, "\n")
	blocks, _ := layoutProse(lines)
	inFence := fenceLinesOf(lines, true)

	var html strings.Builder
	prose := func(lines []string) {
		if out := renderLiteralProse(strings.Join(lines, "\n"), variables, true); out != emptyParagraph {
			html.WriteString(out)
		}
	}
	// Las listas están entre los tramos de prosa. Van enteras, con las líneas en
	// blanco entre sus items.
	list := 0
	for _, block := range blocks {
		if block.roots != nil {
			continue
		}
		if list < block.start {
			prose(lines[list:block.start])
		}
		list = block.end
		for i := block.start; i < block.end; {
			if strings.TrimSpace(lines[i]) == "" {
				i++
				continue
			}
			end, quote := i, -1
			for ; end < block.end && (inFence[end] || strings.TrimSpace(lines[end]) != ""); end++ {
				if quote < 0 && !inFence[end] && depth < maxQuoteDepth && strings.HasPrefix(lines[end], ">") {
					quote = end
				}
			}
			if quote < 0 {
				quote = end
			}
			if i < quote {
				prose(lines[i:quote])
			}
			if quote < end {
				// Las que siguen sin ">" son de su último párrafo, como en
				// Markdown.
				inner := make([]string, 0, end-quote)
				for _, line := range lines[quote:end] {
					if rest, ok := strings.CutPrefix(line, ">"); ok {
						line = strings.TrimPrefix(rest, " ")
					}
					inner = append(inner, line)
				}
				if out := renderQuoteProse(strings.Join(inner, "\n"), variables, depth+1); out != "" && out != emptyParagraph {
					html.WriteString("<blockquote>" + out + "</blockquote>")
				}
			}
			i = end
		}
	}
	if list < len(lines) {
		prose(lines[list:])
	}
	return html.String()
}
