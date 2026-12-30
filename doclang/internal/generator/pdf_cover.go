// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"go.ziradocs.com/core/v2/renderer"
)

// Portada de --house-style en el PDF. El título lo dibuja core, con el ancla y
// el número del encabezado si se eleva; lo demás se escribe aquí, alrededor.
//
// Para ubicarlo, su línea de datos se pide con una marca al azar: core la
// escribe siempre, también sin título, y ningún texto del documento la imita.

const (
	coverHeaderOpen  = "<header class=\"doc-title-block\">\n"
	coverMetaOpen    = `<p class="doc-meta">`
	coverHeaderClose = "</p>\n</header>\n"
)

// pdfCover es la portada con su marca.
type pdfCover struct {
	*drawnCover
	mark string
}

// newPDFCover prepara renderOpts para dibujar cover. vars son las variables
// del tema, para el aire de la hoja.
func newPDFCover(cover *drawnCover, renderOpts *renderer.DocumentHTMLOptions, page renderer.PDFOptions, vars map[string]string) (*pdfCover, error) {
	if cover == nil {
		return nil, nil
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, err
	}
	out := &pdfCover{drawnCover: cover, mark: "doclangcover" + hex.EncodeToString(token[:])}
	renderOpts.TitleBlock = &renderer.DocumentTitleBlock{Meta: []string{out.mark}}
	if cover.plan.hoistedBlock >= 0 {
		renderOpts.TitleBlock.HoistFirstSection = true
	} else {
		renderOpts.TitleBlock.Title = cover.doc.FrontMatter.Title
	}
	ownPage := cover.ownPage(renderOpts.TOC)
	// Un índice sin entradas sería una hoja con solo su título.
	renderOpts.TOC = renderOpts.TOC && cover.index
	renderOpts.CustomCSS += out.css(renderOpts.ThemeVariables, ownPage, page, vars)
	return out, nil
}

// css son las reglas de la portada. drawn son las variables que lleva el HTML.
// Los colores van medidos contra el fondo de la página, que en el PDF puede ser
// el del tema; si el fondo o el texto no se pueden medir, la portada no pone
// colores suyos y queda el del texto.
func (c *pdfCover) css(drawn map[string]string, ownPage bool, page renderer.PDFOptions, vars map[string]string) string {
	accent, labelBg, labelText := "inherit", "none", "inherit"
	if paper, ok := themeColorOn(drawn, "page-bg", "#ffffff", "FFFFFF"); ok {
		if text, ok := themeColorOn(drawn, "text-color", bodyTextLiteral, paper); ok {
			a, bg := coverColors(drawn, paper, text)
			accent, labelBg, labelText = "#"+a, "#"+bg, "#"+text
		}
	}
	// El relleno de body al imprimir solo existe en la primera hoja; Word no
	// lo tiene.
	pad := themePrintPadding(vars, themePrintBodyPt(vars), page.PaperWidth-page.MarginLeft-page.MarginRight)

	var b strings.Builder
	b.WriteString("\n.doc-cover { overflow-wrap: anywhere; ")
	if ownPage {
		fmt.Fprintf(&b, "margin: 0; padding-top: %s; break-after: page; }", cssInches(max(coverTopIn-pad[0], 0)))
	} else {
		fmt.Fprintf(&b, "margin: 0 0 %.3gem 0; }", coverBodyGap)
	}
	fmt.Fprintf(&b, `
.doc-cover p { margin: 0; text-align: left; }
.doc-cover .doc-cover-eyebrow { margin-bottom: %.3gem; font-size: %.3gem; font-weight: 700; text-transform: uppercase; color: %s; }
.doc-cover .doc-cover-subtitle { margin-top: %.3gem; font-size: %.3gem; line-height: %.3g; }
.doc-cover .doc-meta { margin-top: %.3gem; }
.doc-cover .doc-cover-summary { margin-top: %.3gem; font-style: italic; }
.doc-cover table { table-layout: fixed; margin: %.3gem 0 0 0; font-size: 1em; background: none; color: inherit; }
.doc-cover table tr { background: none; }
.doc-cover table th, .doc-cover table td { padding: %gpt %gpt; }
.doc-cover table th { width: %.3g%%; font-weight: 700; background: %s; color: %s; }
.doc-cover-rule { margin-top: %.3gem; }
`, coverTitleGap/coverEyebrowSize, coverEyebrowSize, accent,
		coverSubtitleGap/coverSubtitleSize, coverSubtitleSize, coverSubtitleLine, coverMetaGap, coverSummaryGap,
		coverTableGap, float64(docxCellPadV)/twipsPerPoint, float64(docxBoxCellMargin+docxCellPadH)/twipsPerPoint, coverLabelShare*100, labelBg, labelText, coverRuleGap)
	if c.rule.drawn() {
		fmt.Fprintf(&b, ".doc-cover-rule { border-top: %s; }\n", c.rule.css())
	}
	// Un --page-breaks justo después de la portada, o de un índice que ya
	// corta la hoja, dejaría una en blanco: la sección que lo precede quedó
	// vacía al elevar su encabezado.
	b.WriteString(".doc-cover + .page-break, .page-break + .page-break { display: none; }\n")
	if v, ok := themeCSSValue(drawn, "--doclang-toc-break-after"); ok && cssForcesPage(v) {
		b.WriteString(".toc + .page-break { display: none; }\n")
	}
	return b.String()
}

// insert escribe la portada en html, el documento de core.
func (c *pdfCover) insert(html string) (string, error) {
	if c == nil {
		return html, nil
	}
	before, after, ok := strings.Cut(html, coverMetaOpen+c.mark+coverHeaderClose)
	open := strings.LastIndex(before, coverHeaderOpen)
	if !ok || open < 0 {
		return "", errors.New("could not draw the cover: the title block was not found in the document")
	}
	title := before[open+len(coverHeaderOpen):]

	var b strings.Builder
	b.WriteString(before[:open])
	b.WriteString("<header class=\"doc-title-block doc-cover\">\n")
	p := func(class, text string) {
		if text != "" {
			fmt.Fprintf(&b, "<p class=\"%s\">%s</p>\n", class, renderer.EscapeHTML(text))
		}
	}
	p("doc-cover-eyebrow", c.eyebrow)
	b.WriteString(title)
	p("doc-cover-subtitle", c.subtitle)
	if len(c.meta) > 0 {
		// Como la escribe core en el bloque de título.
		meta := make([]string, len(c.meta))
		for i, m := range c.meta {
			meta[i] = renderer.EscapeHTML(m)
		}
		b.WriteString(coverMetaOpen + strings.Join(meta, ` <span aria-hidden="true">·</span> `) + "</p>\n")
	}
	if c.rule.drawn() {
		b.WriteString("<div class=\"doc-cover-rule\"></div>\n")
	}
	if len(c.rows) > 0 {
		b.WriteString("<table>\n<tbody>\n")
		for _, r := range c.rows {
			fmt.Fprintf(&b, "<tr><th scope=\"row\">%s</th><td>%s</td></tr>\n", renderer.EscapeHTML(r.Label), renderer.EscapeHTML(r.Value))
		}
		b.WriteString("</tbody>\n</table>\n")
	}
	p("doc-meta doc-cover-summary", c.summary)
	b.WriteString("</header>\n")
	return b.String() + after, nil
}
