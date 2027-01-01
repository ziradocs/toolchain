// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package generator

import (
	"bytes"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

// Saltos de línea duros en el PPTX (hard-breaks-v1).
//
// Los saltos de cada párrafo y de cada punto se marcan sobre la fuente antes de
// sustituir las {{variables}}, como en el HTML, y la marca viaja en el texto
// hasta que está partido en segmentos: el salto queda dentro del segmento que
// lo lleva, así que una negrita, un color o un vínculo siguen después de él.
// Paragraph.Text escribe cada "\n" como un <a:br/>, dentro del mismo párrafo o
// viñeta; pptxgo no le da propiedades al <a:br/>, así que el alto de una línea
// vacía entre dos saltos lo decide PowerPoint.

// pptxMarkHardBreaks devuelve block, o una copia si el deck usa hard-breaks-v1,
// con los saltos de sus párrafos y puntos marcados.
func pptxMarkHardBreaks(block *ast.ContentBlock, breaks renderer.HardBreaks) *ast.ContentBlock {
	if !breaks.Active() {
		return block
	}
	c := *block
	c.Elements = make([]ast.Element, len(block.Elements))
	for i, elem := range block.Elements {
		switch e := elem.(type) {
		case *ast.TextElement:
			if !e.IsRawHTML {
				marked := *e
				marked.Content = breaks.Mark(e.Content)
				elem = &marked
			}
		case *ast.PointsElement:
			marked := *e
			marked.Items = pptxPointItemsWithVariables(e.Items, breaks.Mark)
			elem = &marked
		}
		c.Elements[i] = elem
	}
	return &c
}

// pptxSplitParagraph es pptxSplitInline para un párrafo o un punto, con cada
// salto duro como un salto de línea dentro de su segmento. Los espacios pegados
// a un salto no se escriben: el HTML no los dibuja, y en el PPTX el de adelante
// sería una sangría ("a<br> b" es también lo que dan dos líneas de fuente).
func pptxSplitParagraph(content string, breaks renderer.HardBreaks) []pptxInlineSegment {
	segments := pptxSplitInline(content)
	if !breaks.Active() {
		return segments
	}
	const spaces = " \t"
	out := make([]pptxInlineSegment, 0, len(segments))
	atLineStart := false // lo último escrito es un salto duro
	for _, seg := range segments {
		seg.link = breaks.Literal(seg.link)
		if seg.code {
			seg.text = breaks.Literal(seg.text)
		} else {
			seg.text = breaks.Text(seg.text, pptxHardBreak)
		}
		lines := strings.Split(seg.text, pptxHardBreak)
		var text []byte
		for i, line := range lines {
			if i > 0 {
				// Lo que ya se escribió en este segmento, o en los anteriores si
				// en este no queda nada, pierde sus espacios finales.
				text = bytes.TrimRight(text, spaces)
				for n := len(out); len(text) == 0 && n > 0; n = len(out) {
					out[n-1].text = strings.TrimRight(out[n-1].text, spaces)
					if out[n-1].text != "" {
						break
					}
					out = out[:n-1]
				}
				text = append(text, '\n')
				atLineStart = true
			}
			if atLineStart {
				line = strings.TrimLeft(line, spaces)
				atLineStart = line == ""
			}
			text = append(text, line...)
		}
		if seg.text = string(text); seg.text != "" {
			out = append(out, seg)
		}
	}
	return out
}

// pptxHardBreak separa las líneas de un segmento mientras se parten. No es
// UTF-8 válido, así que ningún texto lo trae.
const pptxHardBreak = "\xff"

// pptxTrimImageGap quita del principio de text lo que puede ir entre las
// imágenes de un párrafo de puras imágenes: espacios y saltos duros.
func pptxTrimImageGap(text string, breaks renderer.HardBreaks) string {
	for {
		text = strings.TrimLeft(text, " \t\n")
		rest, ok := breaks.CutPrefix(text)
		if !ok {
			return text
		}
		text = rest
	}
}
