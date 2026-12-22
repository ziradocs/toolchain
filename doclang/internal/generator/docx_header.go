// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"os"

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
	alt  string
	zone int
}

func (l *docxHeaderLogo) widthIn() float64 { return float64(l.size.WidthEMU) / 914400 }

// docxChrome es el encabezado y el pie de un tramo de secciones, con su logo
// ya resuelto.
type docxChrome struct {
	blockChrome
	logo *docxHeaderLogo
}

// planChrome resuelve los encabezados del documento antes de escribir nada:
// así un logo que falta se reporta sin la línea de ninguna sección.
func (g *DOCXGenerator) planChrome(doc *ast.AST, hf *ast.HeaderFooterConfig) (chromes []docxChrome, of []int) {
	variants, of := chromeVariants(blockChromes(doc, hf))
	loadLogo := oncePerLogo(g.loadHeaderLogo)
	for _, c := range variants {
		chrome := docxChrome{blockChrome: c}
		if c.Header != nil {
			chrome.logo = loadLogo(c.Header.Logo)
		}
		chromes = append(chromes, chrome)
	}
	return chromes, of
}

// loadHeaderLogo resuelve el logo con la política de las demás imágenes del
// DOCX (prepareLocalImage): nunca se descarga y se lee confinado a la raíz de
// assets. Uno que no se puede usar se omite, con su aviso, y se reporta como
// no disponible; no deja marcador porque saldría en cada hoja, igual que en
// el HTML.
func (g *DOCXGenerator) loadHeaderLogo(logo *ast.LogoConfig) *docxHeaderLogo {
	source := docxBlockImagePath(renderer.ProcessVariables(logo.Source, g.variables))
	path, natural, ok := g.prepareLocalImage(source, 0, false)
	if !ok {
		g.recordUnavailable(docxUnavailableImage, logo.Source)
		return nil
	}
	w, h := headerLogoSize(logo, g.variables, float64(natural.WidthEMU)/float64(natural.HeightEMU), g.contentWidthIn, g.logger)
	out := &docxHeaderLogo{
		path: g.sharpSVGLogo(source, path, w, h),
		size: imageSizeFromInches(w, h),
		alt:  headerLogoAlt(logo, g.variables),
		zone: zoneIndex(logo.Position, zoneLeft),
	}
	// docxgo vuelve a leer el archivo al insertarlo. Se comprueba aquí, en un
	// documento aparte, para que uno que no acepta se omita como cualquier
	// otra imagen en vez de detener el build a medio encabezado.
	p, err := docx.NewDocument().AddParagraph()
	if err == nil {
		_, err = p.AddImageWithSize(out.path, out.size)
	}
	if err != nil {
		g.logger.Warn("DOCX: header logo %q could not be inserted: %v", logo.Source, err)
		g.recordUnavailable(docxUnavailableImage, logo.Source)
		return nil
	}
	return out
}

// sharpSVGLogo devuelve el PNG de un logo SVG rasterizado al tamaño al que
// va. prepareLocalImage lo rasteriza a su tamaño natural, y un SVG de 24 px
// llevado a 10 mm salía borroso. Lo que no es SVG, o no se puede volver a
// rasterizar, se queda en path.
func (g *DOCXGenerator) sharpSVGLogo(source, path string, w, h float64) string {
	svgPath := source
	if g.assetRoot != "" {
		confined, err := util.ResolveConfinedPathFrom(g.assetRoot, g.sourceDir, source)
		if err != nil {
			return path
		}
		svgPath = confined
	}
	if !isSVGImageSource(svgPath) && !fileLooksLikeSVG(svgPath) {
		return path
	}
	data, err := os.ReadFile(svgPath)
	if err != nil {
		return path
	}
	sharp, err := g.rasterizeSVGData(data, w, h)
	if err != nil {
		return path
	}
	return sharp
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
	if err := g.renderHeaderFooter(section, chrome, g.variables); err != nil {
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

// headerColumn es una celda de la fila del encabezado con logo.
type headerColumn struct {
	logo  bool
	text  string
	align domain.Alignment
	width float64 // pulgadas
}

// headerColumns acomoda el logo y los textos en una fila, como el PDF: el
// logo en la orilla de su zona y el texto a su lado; al centro, el logo
// arriba del texto.
func headerColumns(texts [3]string, logoZone int, logoW, total float64) []headerColumn {
	aligns := [3]domain.Alignment{domain.AlignmentLeft, domain.AlignmentCenter, domain.AlignmentRight}
	widths := zoneWidths(total, [3]bool{texts[0] != "", texts[1] != "", texts[2] != ""}, logoZone, logoW)
	// Un lado vacío junto a un centro ocupado sigue ocupando su lugar.
	if widths[zoneCenter] > 0 {
		side := (total - widths[zoneCenter]) / 2
		widths[zoneLeft], widths[zoneRight] = side, side
	}
	var cols []headerColumn
	for z, w := range widths {
		if w <= 0 {
			continue
		}
		hasLogo := z == logoZone
		text := headerColumn{text: texts[z], align: aligns[z], width: w}
		image := headerColumn{logo: true, align: aligns[z], width: logoW}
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

// renderLogoHeader escribe el encabezado con logo. Con una sola columna son
// párrafos; con más, una tabla de una fila sin bordes: es la forma de poner
// una imagen y texto lado a lado sin tabuladores, que docxgo no expone.
func (g *DOCXGenerator) renderLogoHeader(header domain.Header, text *ast.HeaderFooterText, logo *docxHeaderLogo, variables map[string]interface{}) error {
	// El margen de celda de Word va por dentro del ancho de la columna.
	const cellPad = 2 * float64(docxBoxCellMargin) / 1440
	cols := headerColumns(zoneTexts(text, variables), logo.zone, logo.widthIn()+max(headerGapIn, cellPad), g.contentWidthIn)

	if len(cols) == 1 {
		paragraphs, err := g.renderHeaderColumn(header, cols[0], logo)
		if err != nil {
			return err
		}
		return paragraphs[len(paragraphs)-1].SetSpacingAfter(docxLogoSpaceAfter)
	}

	table, err := header.AddTable(1, len(cols))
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
		total += width
		if err := cell.SetWidth(width); err != nil {
			return fmt.Errorf("invalid header cell width: %w", err)
		}
		if err := cell.SetVerticalAlignment(domain.VerticalAlignCenter); err != nil {
			return fmt.Errorf("invalid header cell alignment: %w", err)
		}
		paragraphs, err := g.renderHeaderColumn(cell, col, logo)
		if err != nil {
			return err
		}
		// La primera y la última columna van a ras del texto del cuerpo, no
		// metidas el margen de la celda.
		for _, p := range paragraphs {
			var indent domain.Indentation
			if i == 0 {
				indent.Left = -docxBoxCellMargin
			}
			if i == len(cols)-1 {
				indent.Right = -docxBoxCellMargin
			}
			if err := p.SetIndent(indent); err != nil {
				return fmt.Errorf("invalid header indent: %w", err)
			}
		}
	}
	if err := table.SetWidth(domain.TableWidth{Type: domain.WidthDXA, Value: total}); err != nil {
		return fmt.Errorf("invalid header table width: %w", err)
	}

	// Word pide que un encabezado termine en párrafo. Este da además el aire
	// entre la fila y el cuerpo cuando el encabezado lo empuja.
	end, err := header.AddParagraph()
	if err != nil {
		return err
	}
	return end.SetLineSpacing(domain.LineSpacing{Rule: domain.LineSpacingExact, Value: docxLogoSpaceAfter})
}

// docxLogoSpaceAfter es el aire debajo de un encabezado con logo (6 pt).
const docxLogoSpaceAfter = 120

// renderHeaderColumn escribe el logo y el texto de col en target, cada uno en
// su párrafo, con el estilo del encabezado.
func (g *DOCXGenerator) renderHeaderColumn(target docxParagraphAdder, col headerColumn, logo *docxHeaderLogo) ([]domain.Paragraph, error) {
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
		img, err := p.AddImageWithSize(logo.path, logo.size)
		if err != nil {
			return nil, fmt.Errorf("failed to insert header logo: %w", err)
		}
		setDOCXImageDescription(img, logo.alt)
	}
	if col.text != "" || !col.logo {
		p, err := add()
		if err != nil {
			return nil, err
		}
		run, err := p.AddRun()
		if err != nil {
			return nil, err
		}
		if err := run.AddText(col.text); err != nil {
			return nil, err
		}
	}
	g.setRunsFont(paragraphs, domain.StyleIDHeader)
	return paragraphs, nil
}

// hasSVGHeaderLogo dice si algún encabezado visible del documento lleva un
// logo SVG local, que el DOCX rasteriza con Chromium.
func hasSVGHeaderLogo(doc *ast.AST, variables map[string]interface{}) bool {
	var hf *ast.HeaderFooterConfig
	if doc.FrontMatter != nil {
		hf = doc.FrontMatter.HeaderFooter
	}
	for _, c := range blockChromes(doc, hf) {
		if c.Header != nil && c.Header.Logo != nil && isSVGImageSource(renderer.ProcessVariables(c.Header.Logo.Source, variables)) {
			return true
		}
	}
	return false
}
