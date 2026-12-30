// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"math"
	"strings"

	"github.com/mmonterroca/docxgo/v2/domain"
)

// Portada de --house-style en el DOCX. Lleva formato directo sobre el estilo
// Normal: un párrafo con estilo de título o nivel de esquema entraría en el
// índice al actualizarlo. El único que entra es el encabezado elevado.

// renderCover escribe la portada, sin lo que la separa del contenido (ver
// endCover). ownPage dice si va en su propia hoja.
func (g *DOCXGenerator) renderCover(doc domain.Document, c *drawnCover, ownPage bool) error {
	text := g.style.TextColor
	accent, labelBg := coverColors(g.opts.ThemeVariables, strings.TrimPrefix(docxPaperColor, "#"), text)
	// Lo primero que se dibuja lleva el aire de arriba en vez del suyo.
	first := true
	above := func(gap float64) int {
		switch {
		case !first:
			return g.coverEm(gap)
		case ownPage:
			first = false
			return int(math.Round(coverTopIn * twipsPerInch))
		}
		first = false
		return 0
	}
	line := func(text string, size, lineHeight, gap float64, format func(domain.Run)) error {
		if text == "" {
			return nil
		}
		p, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := p.SetSpacingBefore(above(gap)); err != nil {
			return err
		}
		if err := p.SetSpacingAfter(0); err != nil {
			return err
		}
		halfPoints := docxHalfPoints(size * g.style.BodySizePt)
		if lineHeight > 0 {
			if err := g.setHeadingLineSpacing(p, lineHeight, fmt.Sprint(halfPoints)); err != nil {
				return err
			}
		}
		return g.addPlainRun(p, text, halfPoints, format)
	}
	color := func(c string) func(domain.Run) { return func(r domain.Run) { _ = r.SetColor(g.parseColor(c)) } }

	if err := line(c.eyebrow, coverEyebrowSize, 0, 0, func(r domain.Run) {
		color(accent)(r)
		_ = r.SetBold(true)
		_ = r.SetCaps(true)
	}); err != nil {
		return err
	}
	if fm := c.doc.FrontMatter; declaredTitle(fm) {
		if err := g.renderDocumentTitle(doc, fm, c.plan, above(coverTitleGap), 0); err != nil {
			return err
		}
	}
	if err := line(c.subtitle, coverSubtitleSize, coverSubtitleLine, coverSubtitleGap, color(text)); err != nil {
		return err
	}
	if err := line(strings.Join(c.meta, " · "), 1, 0, coverMetaGap, color(g.titleMetaColor())); err != nil {
		return err
	}
	if c.rule.drawn() {
		p, err := g.addCoverSpacer(doc, above(coverRuleGap))
		if err != nil {
			return err
		}
		// Es el borde de arriba de su propio párrafo: uno de abajo con el
		// grosor y el color de la regla de h1 tomaría su aire (ver
		// docxBorderSetKey).
		if err := p.SetBorders(domain.ParagraphBorders{Top: c.rule.docx()}); err != nil {
			return fmt.Errorf("invalid cover rule: %w", err)
		}
	}
	if len(c.rows) > 0 {
		if _, err := g.addCoverSpacer(doc, above(coverTableGap)); err != nil {
			return err
		}
		if err := g.renderCoverTable(doc, c.rows, labelBg); err != nil {
			return err
		}
	}
	return line(c.summary, 1, 0, coverSummaryGap, func(r domain.Run) {
		color(g.titleMetaColor())(r)
		_ = r.SetItalic(true)
	})
}

// addPlainRun escribe text tal cual en p, en la fuente del cuerpo.
func (g *DOCXGenerator) addPlainRun(p domain.Paragraph, text string, halfPoints int, format func(domain.Run)) error {
	r, err := p.AddRun()
	if err != nil {
		return err
	}
	if err := r.SetText(text); err != nil {
		return err
	}
	if err := r.SetSize(halfPoints); err != nil {
		return fmt.Errorf("invalid font size: %w", err)
	}
	_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
	format(r)
	return nil
}

// addCoverSpacer agrega un párrafo vacío de 1 pt con before twips arriba.
func (g *DOCXGenerator) addCoverSpacer(doc domain.Document, before int) (domain.Paragraph, error) {
	p, err := doc.AddParagraph()
	if err != nil {
		return nil, err
	}
	if err := compactSpacer(p); err != nil {
		return nil, err
	}
	return p, p.SetSpacingBefore(before)
}

// renderCoverTable escribe la ficha: una tabla del ancho del texto, sin fila de
// encabezado, con las etiquetas a la izquierda.
func (g *DOCXGenerator) renderCoverTable(doc domain.Document, rows []HouseCoverField, labelBg string) error {
	table, err := doc.AddTable(len(rows), 2)
	if err != nil {
		return err
	}
	if err := table.SetLayout(domain.TableLayoutFixed); err != nil {
		return fmt.Errorf("invalid cover table layout: %w", err)
	}
	total := int(math.Round(g.contentWidthIn * twipsPerInch))
	label := int(math.Round(float64(total) * coverLabelShare))
	if err := table.SetWidth(domain.TableWidth{Type: domain.WidthDXA, Value: total}); err != nil {
		return fmt.Errorf("invalid cover table width: %w", err)
	}
	if err := g.setTableBorders(table); err != nil {
		return err
	}
	for i, field := range rows {
		row, err := table.Row(i)
		if err != nil {
			return err
		}
		if err := row.SetCantSplit(true); err != nil {
			return err
		}
		for j, text := range []string{field.Label, field.Value} {
			cell, err := row.Cell(j)
			if err != nil {
				return err
			}
			width := label
			if j == 1 {
				width = total - label
			}
			if err := cell.SetWidth(width); err != nil {
				return fmt.Errorf("invalid cover cell width: %w", err)
			}
			if j == 0 {
				if err := cell.SetShading(g.parseColor(labelBg)); err != nil {
					return err
				}
			}
			p, err := g.addTableCellParagraph(cell, nil, j, width)
			if err != nil {
				return err
			}
			if err := g.addPlainRun(p, text, g.parseSize(g.style.FontSizeBase), func(r domain.Run) {
				_ = r.SetColor(g.parseColor(g.style.TextColor))
				if j == 0 {
					_ = r.SetBold(true)
				}
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// coverEm son v em del cuerpo en twips.
func (g *DOCXGenerator) coverEm(v float64) int {
	return int(math.Round(v * g.style.BodySizePt * twipsPerPoint))
}

// coverBodySpace es el aire, en twips, entre la portada y el contenido que
// sigue en la misma hoja. Si lo primero es un encabezado, el suyo cuenta: Word
// suma los dos y en el CSS queda el mayor.
func (g *DOCXGenerator) coverBodySpace(heading bool) int {
	space := g.coverEm(coverBodyGap)
	if heading {
		space = max(space-g.parseTwips(g.style.H1SpaceBefore), 0)
	}
	return space
}

// endCover cierra la portada con un párrafo de 1 pt, con before twips arriba:
// con el salto de hoja si pageBreak, y sin él para separar el contenido y para
// que el documento no termine en una tabla, que Word no admite.
func (g *DOCXGenerator) endCover(doc domain.Document, before int, pageBreak bool) error {
	p, err := g.addCoverSpacer(doc, before)
	if err != nil || !pageBreak {
		return err
	}
	r, err := p.AddRun()
	if err != nil {
		return err
	}
	return r.AddBreak(domain.BreakTypePage)
}
