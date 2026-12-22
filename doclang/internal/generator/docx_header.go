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
// el HTML.
//
// Se llama antes de escribir nada, así que se reporta sin la línea de ninguna
// sección.
func (g *DOCXGenerator) loadHeaderLogo(logo *ast.LogoConfig) *docxHeaderLogo {
	source := docxBlockImagePath(renderer.ProcessVariables(logo.Source, g.variables))
	path, _, ok := g.prepareLocalImage(source, 0, false)
	if !ok {
		g.recordUnavailable(docxUnavailableImage, logo.Source)
		return nil
	}
	out, err := g.fitHeaderLogo(logo, source, path)
	if err != nil {
		g.logger.Warn("DOCX: header logo %q could not be inserted: %v", logo.Source, err)
		g.recordUnavailable(docxUnavailableImage, logo.Source)
		return nil
	}
	return out
}

// fitHeaderLogo da el logo a su tamaño. path es lo que dejó prepareLocalImage
// para source: el archivo, o su PNG o JPEG si es SVG o WebP.
func (g *DOCXGenerator) fitHeaderLogo(logo *ast.LogoConfig, source, path string) (*docxHeaderLogo, error) {
	size := func(aspect float64) (float64, float64) {
		return headerLogoSize(logo, g.variables, aspect, g.contentWidthIn, g.logger)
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
// arriba del texto. Un lado vacío junto a un centro ocupado conserva su lugar.
func headerColumns(texts [3]string, logoZone int, logoW, total float64) []headerColumn {
	aligns := [3]domain.Alignment{domain.AlignmentLeft, domain.AlignmentCenter, domain.AlignmentRight}
	a, b := splitZones(total, texts, logoZone, logoW)
	var cols []headerColumn
	for z, w := range [3]float64{a, b - a, total - b} {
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
//
// Un texto que pasa de zoneMaxLines renglones se recorta con aviso, como en
// el PDF: el encabezado empuja al cuerpo en todas las hojas.
func (g *DOCXGenerator) renderLogoHeader(header domain.Header, cfg *ast.HeaderConfig, logo *docxHeaderLogo, variables map[string]interface{}) error {
	// El margen de celda de Word va por dentro del ancho de la columna.
	const cellPad = 2 * float64(docxBoxCellMargin) / 1440
	cols := headerColumns(drawnTexts(cfg.Text, variables), zoneIndex(cfg.Logo.Position, zoneLeft), logo.widthIn()+max(headerGapIn, cellPad), g.contentWidthIn)
	for i, col := range cols {
		if text, _ := wrapLines(col.text, (col.width-cellPad)*96/zoneFontPx, zoneMaxLines); textWasCut(text, col.text) {
			g.logger.Warn("DOCX: the page header text %q does not fit in %d lines and was cut", col.text, zoneMaxLines)
			cols[i].text = text
		}
	}
	alt := headerLogoAlt(cfg.Logo, variables)

	if len(cols) == 1 {
		paragraphs, err := g.renderHeaderColumn(header, cols[0], logo, alt)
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
		paragraphs, err := g.renderHeaderColumn(cell, col, logo, alt)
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
func (g *DOCXGenerator) renderHeaderColumn(target docxParagraphAdder, col headerColumn, logo *docxHeaderLogo, alt string) ([]domain.Paragraph, error) {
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
		setDOCXImageDescription(img, alt)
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
		if c.Header != nil && c.Header.Enabled && c.Header.Logo != nil && isSVGImageSource(renderer.ProcessVariables(c.Header.Logo.Source, variables)) {
			return true
		}
	}
	return false
}
