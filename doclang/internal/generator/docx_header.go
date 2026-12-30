// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Encabezado y pie del DOCX: los del documento y, si una sección lleva otros
// (layout_defaults o header_footer_override, ver blockChromes), los de cada
// tramo. En Word el encabezado es de la sección (w:sectPr), así que un cambio
// abre una sección nueva en hoja nueva; la numeración sigue corrida.
//
// domain.HeaderFirst no sirve para la portada: docxgo escribe la referencia
// pero no w:titlePg, y Word ignora un encabezado de primera página sin él.

// docxHeaderLogo es un logo listo para insertar.
type docxHeaderLogo struct {
	path string
	size domain.ImageSize
}

func (l *docxHeaderLogo) widthIn() float64 { return float64(l.size.WidthEMU) / 914400 }

// docxChrome es el encabezado y el pie de un tramo de secciones.
type docxChrome = chromePlan[docxHeaderLogo]

// loadHeaderLogo resuelve el logo con la política de las demás imágenes del
// DOCX (prepareLocalImage): nunca se descarga y se lee confinado a la raíz de
// assets. Uno que no se puede usar se omite, con su aviso, y se reporta como
// no disponible; no deja marcador porque saldría en cada hoja, igual que en
// el HTML. El de --house-style solo avisa: no es contenido del documento, así
// que --fail-on-unavailable no falla por él.
//
// Se llama antes de escribir nada, así que se reporta sin la línea de ninguna
// sección.
func (g *DOCXGenerator) loadHeaderLogo(logo *ast.LogoConfig) *docxHeaderLogo {
	unavailable := func() {
		if g.house.isLogo(logo) {
			g.logger.Warn(houseLogoWarning, logo.Source)
			return
		}
		g.recordUnavailable(docxUnavailableImage, logo.Source)
	}
	source := docxBlockImagePath(renderer.ProcessVariables(logo.Source, g.chromeVariables))
	path, _, ok := g.prepareLocalImage(source, 0, false)
	if !ok {
		unavailable()
		return nil
	}
	out, err := g.fitHeaderLogo(logo, source, path)
	if err != nil {
		g.logger.Warn("DOCX: header logo %q could not be inserted: %v", logo.Source, err)
		unavailable()
		return nil
	}
	return out
}

// fitHeaderLogo da el logo a su tamaño. path es lo que dejó prepareLocalImage
// para source: el archivo, o su PNG o JPEG si es SVG o WebP.
func (g *DOCXGenerator) fitHeaderLogo(logo *ast.LogoConfig, source, path string) (*docxHeaderLogo, error) {
	size := func(aspect float64) (float64, float64) {
		return headerLogoSize(logo, g.chromeVariables, aspect, g.contentWidthIn, g.logger)
	}
	if svg, ok := g.headerLogoSVG(source); ok {
		// prepareLocalImage lo rasterizó a su tamaño natural, y uno de 24 px
		// llevado a 10 mm salía borroso.
		sized, w, h, err := sizedSVG(svg)
		if err != nil {
			return nil, err
		}
		w, h = size(w / h)
		if path, err = g.rasterizeSVGData(sized, w, h); err != nil {
			return nil, err
		}
		return &docxHeaderLogo{path: path, size: imageSizeFromInches(w, h)}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	img, format, err := decodeHeaderLogo(data)
	if err != nil {
		return nil, err
	}
	if o := imageOrientation(data); o > 1 {
		// Word no aplica la orientación EXIF: el logo entra ya girado, con
		// los colores tal cual (el perfil ICC no pasa a la copia).
		img = orientImage(img, o)
		if path, err = g.writeOrientedLogo(img, data, format); err != nil {
			return nil, err
		}
	}
	b := img.Bounds()
	w, h := size(float64(b.Dx()) / float64(b.Dy()))
	out := &docxHeaderLogo{path: path, size: imageSizeFromInches(w, h)}
	// docxgo vuelve a leer el archivo al insertarlo. Se comprueba aquí, en un
	// documento aparte, para que uno que no acepta se omita como cualquier
	// otra imagen en vez de detener el build a medio encabezado.
	p, err := docx.NewDocument().AddParagraph()
	if err == nil {
		_, err = p.AddImageWithSize(out.path, out.size)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// headerLogoSVG lee source, ya aceptado por prepareLocalImage, si es un SVG.
func (g *DOCXGenerator) headerLogoSVG(source string) ([]byte, bool) {
	if g.assetRoot != "" {
		confined, err := util.ResolveConfinedPathFrom(g.assetRoot, g.sourceDir, source)
		if err != nil {
			return nil, false
		}
		source = confined
	}
	if !isSVGImageSource(source) && !fileLooksLikeSVG(source) {
		return nil, false
	}
	data, err := os.ReadFile(source)
	return data, err == nil
}

// writeOrientedLogo guarda img en el directorio temporal, en el formato del
// archivo original.
func (g *DOCXGenerator) writeOrientedLogo(img image.Image, original []byte, format string) (string, error) {
	ext, encode := ".png", encodePNGWithICC
	if format == "jpeg" {
		ext, encode = ".jpg", encodeJPEGWithICC
	}
	data, err := encode(img, nil)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(original)
	path := filepath.Join(g.tempDir, "logo_"+hex.EncodeToString(sum[:8])+ext)
	return path, os.WriteFile(path, data, 0o644)
}

// startChromeSection cierra la sección en curso y abre otra en hoja nueva con
// la misma geometría y el encabezado, el pie y la marca de agua que le tocan.
func (g *DOCXGenerator) startChromeSection(doc domain.Document, chrome docxChrome, watermark *ast.WatermarkConfig) error {
	first, err := doc.DefaultSection()
	if err != nil {
		return fmt.Errorf("failed to get default section: %w", err)
	}
	section, err := doc.AddSectionWithBreak(domain.SectionBreakTypeNextPage)
	if err != nil {
		return fmt.Errorf("failed to add section: %w", err)
	}
	if err := section.SetPageSize(first.PageSize()); err != nil {
		return fmt.Errorf("failed to set section page size: %w", err)
	}
	if err := section.SetMargins(first.Margins()); err != nil {
		return fmt.Errorf("failed to set section margins: %w", err)
	}
	if err := section.SetOrientation(first.Orientation()); err != nil {
		return fmt.Errorf("failed to set section orientation: %w", err)
	}
	return g.renderSectionChrome(section, chrome, watermark, true)
}

// renderSectionChrome escribe el encabezado, el pie y la marca de agua de una
// sección de Word. explicit pide las dos partes aunque no lleven nada: en un
// documento de varias secciones, una sin referencia hereda el encabezado de
// la anterior.
func (g *DOCXGenerator) renderSectionChrome(section domain.Section, chrome docxChrome, watermark *ast.WatermarkConfig, explicit bool) error {
	if err := g.renderHeaderFooter(section, chrome, g.chromeVariables); err != nil {
		return fmt.Errorf("error rendering header/footer: %w", err)
	}
	if err := g.renderWatermark(section, watermark, g.variables); err != nil {
		return fmt.Errorf("error rendering watermark: %w", err)
	}
	if !explicit {
		return nil
	}
	header, err := section.Header(domain.HeaderDefault)
	if err != nil {
		return fmt.Errorf("failed to get header: %w", err)
	}
	if len(header.Blocks()) == 0 {
		if _, err := header.AddParagraph(); err != nil {
			return err
		}
	}
	footer, err := section.Footer(domain.FooterDefault)
	if err != nil {
		return fmt.Errorf("failed to get footer: %w", err)
	}
	if len(footer.Blocks()) == 0 {
		if _, err := footer.AddParagraph(); err != nil {
			return err
		}
	}
	return nil
}

// headerColumn es una celda de la fila del encabezado o del pie.
type headerColumn struct {
	zone   int
	logo   bool
	number bool // la numeración, después del texto
	text   string
	align  domain.Alignment
	width  float64 // pulgadas
}

// headerColumns acomoda el logo y los textos en una fila, como el PDF: el
// logo en la orilla de su zona y el texto a su lado; al centro, el logo
// arriba del texto. Un lado vacío junto a un centro ocupado conserva su lugar.
// a y b son el reparto (ver splitZones).
func headerColumns(a, b float64, texts [3]string, logoZone int, logoW, total float64) []headerColumn {
	aligns := [3]domain.Alignment{domain.AlignmentLeft, domain.AlignmentCenter, domain.AlignmentRight}
	var cols []headerColumn
	for z, w := range [3]float64{a, b - a, total - b} {
		if w <= 0 {
			continue
		}
		hasLogo := logoW > 0 && z == logoZone
		text := headerColumn{zone: z, text: texts[z], align: aligns[z], width: w}
		image := headerColumn{zone: z, logo: true, align: aligns[z], width: logoW}
		switch {
		case hasLogo && texts[z] == "", hasLogo && z == zoneCenter:
			text.logo = true
			cols = append(cols, text)
		case hasLogo && z == zoneLeft:
			text.width -= logoW
			cols = append(cols, image, text)
		case hasLogo:
			text.width -= logoW
			cols = append(cols, text, image)
		default:
			cols = append(cols, text)
		}
	}
	return cols
}

// chromeRow es lo que lleva un encabezado o un pie que va en una fila: el
// logo, los textos ya resueltos y la numeración, con su línea y, debajo, el
// aviso de la organización.
type chromeRow struct {
	footer      bool
	texts       [3]string
	logo        *docxHeaderLogo
	logoZone    int
	logoAlt     string
	number      string // con {{current}} y {{total}}; vacío si no hay
	numberZone  int
	numberStyle string
	notice      string
	// noticeAtLeft: el texto izquierdo es el aviso (ver splitNotice).
	noticeAtLeft bool
	// whole dice qué textos salen enteros aunque pasen de zoneMaxLines.
	whole [3]bool
	rule  chromeRule
}

// docxChromeTarget es lo común a domain.Header y domain.Footer.
type docxChromeTarget interface {
	docxParagraphAdder
	AddTable(rows, cols int) (domain.Table, error)
	Paragraphs() []domain.Paragraph
}

func (r chromeRow) styleID() string {
	if r.footer {
		return domain.StyleIDFooter
	}
	return domain.StyleIDHeader
}

// cutChromeText recorta text a los renglones que caben en width pulgadas (hasta
// lines), con aviso, como el PDF: el encabezado y el pie le quitan alto al
// cuerpo en todas las hojas. No es para un pie del documento, ni con
// --house-style para ningún texto suyo: Word crece y su contenido no se pierde
// (ver chromeRow.whole).
func (g *DOCXGenerator) cutChromeText(text string, width float64, lines int, footer bool) string {
	out, _ := wrapLines(text, width*96/zoneFontPx, lines)
	if !textWasCut(out, text) {
		return text
	}
	part := "header"
	if footer {
		part = "footer"
	}
	g.logger.Warn("DOCX: the page %s text %q does not fit in %d lines and was cut", part, text, lines)
	return out
}

// renderChromeRow escribe r en target. Con una sola columna son párrafos; con
// más, una tabla de una fila sin bordes: es la forma de poner una imagen y
// texto lado a lado sin tabuladores, que docxgo no expone. La numeración va
// en el renglón de los textos, después del de su zona si lo hay, como en el
// PDF.
func (g *DOCXGenerator) renderChromeRow(target docxChromeTarget, r chromeRow) error {
	// El margen de celda de Word va por dentro del ancho de la columna.
	const cellPad = 2 * float64(docxBoxCellMargin) / 1440
	logoW := 0.0
	if r.logo != nil {
		logoW = r.logo.widthIn() + max(headerGapIn, cellPad)
	}
	number := samplePageNumber(r.number)
	sample := r.texts
	if number != "" {
		sample[r.numberZone] = strings.TrimSpace(sample[r.numberZone] + " " + number)
	}
	a, b := splitZones(g.contentWidthIn, sample, r.logoZone, logoW)
	if r.noticeAtLeft {
		a, b = splitNotice(g.contentWidthIn, sample)
	}
	cols := headerColumns(a, b, sample, r.logoZone, logoW, g.contentWidthIn)
	for i, col := range cols {
		if col.text == "" {
			continue // solo el logo, o un lado vacío
		}
		width, lines := col.width-cellPad, zoneMaxLines
		if number != "" && col.zone == r.numberZone {
			cols[i].number = true
			_, n := wrapLines(number, width*96/zoneFontPx, zoneMaxLines)
			lines = max(lines-n, 1)
		}
		cols[i].text = r.texts[col.zone]
		if !r.whole[col.zone] {
			cols[i].text = g.cutChromeText(cols[i].text, width, lines, r.footer)
		}
	}

	if len(cols) == 1 {
		paragraphs, err := g.renderHeaderColumn(target, cols[0], r)
		if err != nil {
			return err
		}
		if !r.footer {
			if err := paragraphs[len(paragraphs)-1].SetSpacingAfter(docxLogoSpaceAfter); err != nil {
				return err
			}
		}
		if err := g.renderNotice(target, r); err != nil {
			return err
		}
		return g.ruleChromeParagraphs(target, r.rule, r.styleID())
	}

	// Una línea arriba de la tabla va en un párrafo propio, que abarca todo el
	// ancho del texto: el borde de un párrafo de la fila solo abarca su celda.
	// Con --house-style un pie sin línea también lo lleva, para el aire con el
	// cuerpo (ver spaceChromeFromBody).
	if r.rule.top || r.footer && g.house != nil {
		if err := g.addRuleParagraph(target, chromeRule{top: r.rule.top, px: r.rule.px, style: r.rule.style, color: r.rule.color}, r.styleID()); err != nil {
			return err
		}
	}
	table, err := target.AddTable(1, len(cols))
	if err != nil {
		return err
	}
	if err := table.SetLayout(domain.TableLayoutFixed); err != nil {
		return fmt.Errorf("invalid header table layout: %w", err)
	}
	total := 0
	row, err := table.Row(0)
	if err != nil {
		return err
	}
	for i, col := range cols {
		cell, err := row.Cell(i)
		if err != nil {
			return err
		}
		width := max(int(col.width*1440), docxBoxCellMargin*2+1)
		if i == len(cols)-1 {
			// La última celda sale del margen de la hoja lo que mide el suyo:
			// así su texto llega a ras del cuerpo y no a la orilla de la
			// celda, donde Word recorta en pantalla la última letra.
			width += docxBoxCellMargin
		}
		total += width
		if err := cell.SetWidth(width); err != nil {
			return fmt.Errorf("invalid header cell width: %w", err)
		}
		if err := cell.SetVerticalAlignment(domain.VerticalAlignCenter); err != nil {
			return fmt.Errorf("invalid header cell alignment: %w", err)
		}
		paragraphs, err := g.renderHeaderColumn(cell, col, r)
		if err != nil {
			return err
		}
		// La primera columna va a ras del texto del cuerpo, no metida el
		// margen de la celda.
		if i > 0 {
			continue
		}
		for _, p := range paragraphs {
			if err := p.SetIndent(domain.Indentation{Left: -docxBoxCellMargin}); err != nil {
				return fmt.Errorf("invalid header indent: %w", err)
			}
		}
	}
	if err := table.SetWidth(domain.TableWidth{Type: domain.WidthDXA, Value: total}); err != nil {
		return fmt.Errorf("invalid header table width: %w", err)
	}

	// Word pide que un encabezado y un pie terminen en párrafo: el del aviso,
	// el de la línea de abajo o uno vacío. El vacío de un encabezado da además
	// el aire entre la fila y el cuerpo cuando el encabezado lo empuja.
	below := chromeRule{bottom: r.rule.bottom, px: r.rule.px, style: r.rule.style, color: r.rule.color}
	switch {
	case r.notice != "":
		if err := g.renderNotice(target, r); err != nil {
			return err
		}
		if below.drawn() {
			paragraphs := target.Paragraphs()
			return g.setChromeRule(paragraphs[len(paragraphs)-1], below, r.styleID())
		}
		return nil
	case below.drawn():
		return g.addRuleParagraph(target, below, r.styleID())
	}
	end, err := target.AddParagraph()
	if err != nil {
		return err
	}
	height := docxLogoSpaceAfter
	if r.footer || g.house != nil {
		height = docxRuleLine
		g.setRunsFont([]domain.Paragraph{end}, r.styleID())
	}
	return end.SetLineSpacing(domain.LineSpacing{Rule: domain.LineSpacingExact, Value: height})
}

const (
	// docxLogoSpaceAfter es el aire debajo de un encabezado con logo, y
	// entre una línea y el cuerpo (6 pt).
	docxLogoSpaceAfter = 120
	// docxRuleLine es el alto de un párrafo que solo lleva una línea (1 pt).
	docxRuleLine = 20
	// docxRuleSpacePt es el aire entre una línea y el texto.
	docxRuleSpacePt = 3
	// docxNoticeSpaceBefore es el aire entre el pie y el aviso (2 pt).
	docxNoticeSpaceBefore = 40
)

// renderNotice escribe el aviso de la organización en su propio párrafo.
func (g *DOCXGenerator) renderNotice(target docxChromeTarget, r chromeRow) error {
	if r.notice == "" {
		return nil
	}
	p, err := target.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetSpacingBefore(docxNoticeSpaceBefore); err != nil {
		return err
	}
	run, err := p.AddRun()
	if err != nil {
		return err
	}
	if err := run.AddText(g.cutChromeText(r.notice, g.contentWidthIn, zoneMaxLines, r.footer)); err != nil {
		return err
	}
	g.setRunsFont([]domain.Paragraph{p}, r.styleID())
	return nil
}

// ruleChromeParagraphs pone rule a un encabezado o un pie hecho de párrafos:
// la de arriba sobre el primero y la de abajo bajo el último. Sin párrafos,
// en uno propio.
func (g *DOCXGenerator) ruleChromeParagraphs(target docxChromeTarget, rule chromeRule, styleID string) error {
	if !rule.drawn() {
		return nil
	}
	paragraphs := target.Paragraphs()
	last := len(paragraphs) - 1
	if last < 0 {
		return g.addRuleParagraph(target, rule, styleID)
	}
	if last == 0 {
		return g.setChromeRule(paragraphs[0], rule, styleID)
	}
	if rule.top {
		top := rule
		top.bottom = false
		if err := g.setChromeRule(paragraphs[0], top, styleID); err != nil {
			return err
		}
	}
	if rule.bottom {
		bottom := rule
		bottom.top = false
		return g.setChromeRule(paragraphs[last], bottom, styleID)
	}
	return nil
}

// spaceChromeFromBody deja houseBodyGapPt entre el encabezado y el cuerpo, y
// entre el cuerpo y el pie. Word lo cuenta en el alto de cada uno, así que solo
// se nota si no cabe en el margen de la hoja. Uno que quedó sin nada (un logo
// que falta, sin textos) lleva un párrafo vacío de 1 pt, porque Word no admite
// la parte vacía, y no mueve al cuerpo.
func spaceChromeFromBody(section domain.Section, chrome docxChrome) error {
	if chrome.Header != nil && chrome.Header.Enabled {
		header, err := section.Header(domain.HeaderDefault)
		if err != nil {
			return err
		}
		if blank, err := fillEmptyChrome(header, len(header.Blocks())); err != nil {
			return err
		} else if p := header.Paragraphs(); !blank && len(p) > 0 {
			if err := p[len(p)-1].SetSpacingAfter(houseBodyGapPt * 20); err != nil {
				return err
			}
		}
	}
	if chrome.Footer != nil && chrome.Footer.Enabled {
		footer, err := section.Footer(domain.FooterDefault)
		if err != nil {
			return err
		}
		if blank, err := fillEmptyChrome(footer, len(footer.Blocks())); err != nil {
			return err
		} else if p := footer.Paragraphs(); !blank && len(p) > 0 {
			return p[0].SetSpacingBefore(houseBodyGapPt * 20)
		}
	}
	return nil
}

// fillEmptyChrome agrega a target un párrafo vacío si no tiene bloques, y dice
// si lo hizo.
func fillEmptyChrome(target docxParagraphAdder, blocks int) (bool, error) {
	if blocks > 0 {
		return false, nil
	}
	p, err := target.AddParagraph()
	if err != nil {
		return false, err
	}
	return true, p.SetLineSpacing(domain.LineSpacing{Rule: domain.LineSpacingExact, Value: docxRuleLine})
}

// addRuleParagraph agrega un párrafo que solo lleva rule.
func (g *DOCXGenerator) addRuleParagraph(target docxParagraphAdder, rule chromeRule, styleID string) error {
	p, err := target.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetLineSpacing(domain.LineSpacing{Rule: domain.LineSpacingExact, Value: docxRuleLine}); err != nil {
		return err
	}
	g.setRunsFont([]domain.Paragraph{p}, styleID)
	return g.setChromeRule(p, rule, styleID)
}

// setChromeRule pone rule como bordes de p. La que queda del lado del cuerpo
// lleva aire, para que un encabezado o un pie que lo empuja no la deje pegada
// a él.
func (g *DOCXGenerator) setChromeRule(p domain.Paragraph, rule chromeRule, styleID string) error {
	if !rule.drawn() {
		return nil
	}
	footer := styleID == domain.StyleIDFooter
	var borders domain.ParagraphBorders
	space := docxBorderSpace{}
	if rule.top {
		borders.Top, space["top"] = rule.docx(), docxRuleSpacePt
		if footer {
			if err := p.SetSpacingBefore(docxLogoSpaceAfter); err != nil {
				return err
			}
		}
	}
	if rule.bottom {
		borders.Bottom, space["bottom"] = rule.docx(), docxRuleSpacePt
		if !footer {
			if err := p.SetSpacingAfter(docxLogoSpaceAfter); err != nil {
				return err
			}
		}
	}
	return setBordersWithFix(p, borders, docxBorderFix{space: space}, &g.chromeBorderFixes)
}

// renderHeaderColumn escribe el logo y el texto de col, con la numeración si
// le toca, en target, cada uno en su párrafo, con el estilo del encabezado o
// el pie.
func (g *DOCXGenerator) renderHeaderColumn(target docxParagraphAdder, col headerColumn, r chromeRow) ([]domain.Paragraph, error) {
	var paragraphs []domain.Paragraph
	add := func() (domain.Paragraph, error) {
		p, err := target.AddParagraph()
		if err != nil {
			return nil, err
		}
		paragraphs = append(paragraphs, p)
		return p, p.SetAlignment(col.align)
	}
	if col.logo {
		p, err := add()
		if err != nil {
			return nil, err
		}
		img, err := p.AddImageWithSize(r.logo.path, r.logo.size)
		if err != nil {
			return nil, fmt.Errorf("failed to insert header logo: %w", err)
		}
		setDOCXImageDescription(img, r.logoAlt)
	}
	if col.text != "" || col.number || !col.logo {
		p, err := add()
		if err != nil {
			return nil, err
		}
		text := col.text
		if text != "" && col.number {
			text += " "
		}
		if text != "" || !col.number {
			run, err := p.AddRun()
			if err != nil {
				return nil, err
			}
			if err := run.AddText(text); err != nil {
				return nil, err
			}
		}
		if col.number {
			if err := addPageNumberRuns(p, r.number, r.numberStyle, g.opts.SkipFieldUpdateOnOpen); err != nil {
				return nil, err
			}
		}
	}
	g.setRunsFont(paragraphs, r.styleID())
	return paragraphs, nil
}

// hasSVGHeaderLogo dice si algún encabezado visible del documento lleva un
// logo SVG local, que el DOCX rasteriza con Chromium. Con --house-style cuenta
// también el del documento: sale si el de la organización no se puede usar, y
// eso no se sabe hasta leerlo.
func hasSVGHeaderLogo(doc *ast.AST, variables map[string]interface{}, house *houseChrome) bool {
	if house != nil && house.logo != nil && isSVGImageSource(renderer.ProcessVariables(house.logo.Source, variables)) {
		return true
	}
	var hf *ast.HeaderFooterConfig
	if doc.FrontMatter != nil {
		hf = doc.FrontMatter.HeaderFooter
	}
	for _, c := range blockChromes(doc, hf) {
		if c.Header != nil && c.Header.Enabled && c.Header.Logo != nil && isSVGImageSource(renderer.ProcessVariables(c.Header.Logo.Source, variables)) {
			return true
		}
	}
	return false
}
