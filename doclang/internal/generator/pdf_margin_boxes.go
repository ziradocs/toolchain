// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"net/url"
	"strconv"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Encabezado y pie del PDF con cajas de margen de CSS (@page { @top-left
// {...} }). Se usan cuando hay algo que el HeaderTemplate de Chromium no
// puede hacer: un logo, o un encabezado que cambia de una sección a otra.
// HeaderTemplate es uno solo para todo el PDF; una caja de margen pertenece a
// una @page con nombre, y cada sección dice con `page:` en cuál va. Un
// documento sin logo y con el mismo encabezado en todas sus secciones sigue
// en HeaderTemplate/FooterTemplate (ver Generate), así que su PDF no cambia.
//
// Lo que las cajas de margen de Chromium 152 no hacen, comprobado ahí:
//   - No recortan: con overflow, clip-path o contain, el texto que no cabe
//     se imprime encima del cuerpo. Por eso el alto se estima acá, el margen
//     crece hasta donde haga falta y un texto fuera de medida se recorta con
//     puntos suspensivos antes de llegar al CSS.
//   - La imagen de `content: url()` sale a su tamaño en píxeles. El logo va
//     como fondo de la caja, que sí acepta un alto.
//
// Un cambio de encabezado empieza hoja: una hoja tiene una sola @page.

const (
	// pdfMarginPadIn es el aire arriba y abajo del contenido (3 mm). Con el
	// margen por defecto (0.4in) cabe un renglón sin que el margen crezca.
	pdfMarginPadIn = 3 / 25.4
	// pdfChromeLineIn es el alto de un renglón: pdfChromeFontSize a 1.2.
	pdfChromeLineIn = 12.0 / 96
	// pdfChromeMaxLines es el tope de renglones de una zona.
	pdfChromeMaxLines = 6
	// pdfRemoteLogoAspect es la proporción que se reserva para un logo
	// remoto (--allow-remote-images), que nadie midió antes de imprimir.
	pdfRemoteLogoAspect = 4.0
)

// pdfHeaderLogo es un logo listo para CSS.
type pdfHeaderLogo struct {
	src  string // data: o, con --allow-remote-images, http(s)
	w, h float64
}

// loadPDFHeaderLogo resuelve el logo con la política de las demás imágenes
// del PDF: uno remoto no se pide sin --allow-remote-images, y uno local se
// lee confinado a AssetRoot. Uno que falta, queda fuera de la raíz o no se
// puede medir se omite con un aviso, se reporta como no disponible y da nil.
func loadPDFHeaderLogo(logo *ast.LogoConfig, variables map[string]interface{}, contentWidthIn float64, ctx *renderer.RenderContext, opts GeneratorOptions, unavailable *unavailableCollector, logger util.Logger) *pdfHeaderLogo {
	fail := func(format string, args ...interface{}) *pdfHeaderLogo {
		if format != "" {
			logger.Warn("[IMAGE] header logo %q "+format, append([]interface{}{logo.Source}, args...)...)
		}
		if unavailable != nil {
			unavailable.add(docxUnavailableImage.String(), 0, logo.Source)
		}
		return nil
	}

	source := strings.TrimSpace(renderer.ProcessVariables(logo.Source, variables))
	u, err := url.Parse(source)
	if err != nil {
		return fail("is not a valid path or URL")
	}
	if u.Scheme != "" || u.Host != "" {
		remote := u.Host != "" && (u.Scheme == "" || strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https"))
		if !remote {
			return fail("blocked: unsafe URL")
		}
		if !opts.AllowRemoteImages {
			return fail("was not fetched: a PDF does not download images unless remote images are explicitly allowed (--allow-remote-images)")
		}
		src := renderer.ValidateURLScheme(source)
		if src == "" {
			return fail("blocked: unsafe URL")
		}
		w, h := headerLogoSize(logo, variables, pdfRemoteLogoAspect, contentWidthIn, logger)
		return &pdfHeaderLogo{src: src, w: w, h: h}
	}

	if opts.AssetRoot == "" {
		return fail("was not read: there is no asset root to confine it to")
	}
	uri, ok := renderer.TryInlineLocalImage(source, ctx)
	if !ok {
		return fail("") // TryInlineLocalImage ya avisó
	}
	_, encoded, _ := strings.Cut(uri, ";base64,")
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return fail("could not be read: %v", err)
	}
	mime, aspect, err := headerLogoFormat(data)
	if err != nil {
		return fail("could not be used: %v", err)
	}
	w, h := headerLogoSize(logo, variables, aspect, contentWidthIn, logger)
	return &pdfHeaderLogo{src: "data:" + mime + ";base64," + encoded, w: w, h: h}
}

// headerLogoFormat reconoce el logo por su contenido y da su tipo y su
// proporción. Un archivo dañado como fondo de una caja de margen no deja
// rastro en el PDF, así que se descarta aquí.
func headerLogoFormat(data []byte) (mime string, aspect float64, err error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		if !looksLikeSVG(data) {
			return "", 0, fmt.Errorf("cannot read image dimensions (PNG, JPEG, GIF, WebP and SVG are supported): %w", err)
		}
		w, h, err := svgNaturalSizePx(data)
		if err != nil {
			return "", 0, err
		}
		return "image/svg+xml", w / h, nil
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return "", 0, fmt.Errorf("image has no pixels (%dx%d)", cfg.Width, cfg.Height)
	}
	return "image/" + format, float64(cfg.Width) / float64(cfg.Height), nil
}

// pdfPageChrome es lo que se dibuja en los márgenes de un grupo de páginas.
type pdfPageChrome struct {
	header, footer pdfZones
}

// pdfZones son las tres zonas de un encabezado o un pie.
type pdfZones struct {
	text     [3]string
	logo     *pdfHeaderLogo
	logoZone int
	// number es el formato de la numeración, con {{current}} y {{total}}
	// sin sustituir; vacío si no hay.
	number      string
	numberZone  int
	numberStyle string
}

// pdfHeaderZones arma las zonas del encabezado. header == nil es el
// encabezado del tema page-view: el título, al centro.
func pdfHeaderZones(header *ast.HeaderConfig, logo *pdfHeaderLogo, docTitle string, variables map[string]interface{}) pdfZones {
	if header == nil {
		return pdfZones{text: [3]string{zoneCenter: docTitle}}
	}
	z := pdfZones{text: zoneTexts(header.Text, variables)}
	if logo != nil && header.Logo != nil {
		z.logo, z.logoZone = logo, zoneIndex(header.Logo.Position, zoneLeft)
	}
	return z
}

// pdfFooterZones es el análogo para el pie. footer == nil es el pie del tema
// page-view: la numeración, al centro.
func pdfFooterZones(footer *ast.FooterConfig, variables map[string]interface{}) pdfZones {
	if footer == nil {
		return pdfZones{number: pdfDefaultNumberFormat, numberZone: zoneCenter}
	}
	z := pdfZones{text: zoneTexts(footer.Text, variables)}
	if n := footer.PageNumbers; n != nil && n.Enabled {
		z.number = n.Format
		if z.number == "" {
			z.number = pdfDefaultNumberFormat
		}
		z.number = renderer.ProcessVariables(z.number, variables)
		z.numberZone, z.numberStyle = zoneIndex(n.Position, zoneRight), n.Style
	}
	return z
}

// pdfDefaultNumberFormat es el format de una numeración que no lo declara.
const pdfDefaultNumberFormat = "{{current}} / {{total}}"

// pdfMarginBoxesCSS arma las reglas @page de cada variante. La 0 es la @page
// sin nombre: la llevan el título, el índice y la primera sección. Las demás
// se llaman pdfPageName(i) y, como heredan de la primera, dicen siempre las
// seis cajas y los dos márgenes.
func pdfMarginBoxesCSS(pages []pdfPageChrome, page renderer.PDFOptions, color string, logger util.Logger) string {
	if color == "" {
		color = "#000"
	}
	var b strings.Builder
	// Una caja de margen pide su imagen al imprimir, y una remota ya no
	// llega. Esta la pide al cargar la página, sin ocupar lugar en ella.
	var remote []string
	for _, p := range pages {
		if l := p.header.logo; l != nil && !strings.HasPrefix(l.src, "data:") {
			remote = append(remote, "url("+cssString(l.src)+")")
		}
	}
	if len(remote) > 0 {
		fmt.Fprintf(&b, "html::after { content: \"\"; position: absolute; top: 0; left: 0; width: 1px; height: 1px; opacity: 0; background-image: %s; }\n", strings.Join(remote, ", "))
	}
	for i, p := range pages {
		name := ""
		if i > 0 {
			name = pdfPageName(i) + " "
		}
		fmt.Fprintf(&b, "@page %s{\n", name)
		writePDFMargin(&b, "top", p.header, page, page.MarginTop, color, logger)
		writePDFMargin(&b, "bottom", p.footer, page, page.MarginBottom, color, logger)
		b.WriteString("}\n")
	}
	return b.String()
}

func pdfPageName(variant int) string { return "doclang-page-" + strconv.Itoa(variant) }

// writePDFMargin escribe el margen de un lado (edge es "top" o "bottom") y
// sus tres cajas. El margen crece si su contenido no cabe, como lo hace Word
// con el encabezado; si cabe, queda el del documento. Lo más que puede pedir
// son unos 5 cm: headerLogoMaxIn y pdfChromeMaxLines lo acotan.
func writePDFMargin(b *strings.Builder, edge string, z pdfZones, page renderer.PDFOptions, margin float64, color string, logger util.Logger) {
	margin = max(margin, 0)
	total := max(page.PaperWidth-max(page.MarginLeft, 0)-max(page.MarginRight, 0), 0)

	logoW, logoH := 0.0, 0.0
	if z.logo != nil {
		logoW, logoH = z.logo.w+headerGapIn, z.logo.h
	}
	var hasText [3]bool
	for i, t := range z.text {
		hasText[i] = strings.TrimSpace(t) != "" || (z.number != "" && z.numberZone == i)
	}
	widths := zoneWidths(total, hasText, z.logoZone, logoW)

	// Aire a los lados del texto: el logo, y el medio espacio que separa una
	// zona de la siguiente.
	var padL, padR [3]float64
	for i, w := range widths {
		if w <= 0 || w >= total {
			continue
		}
		if i != zoneLeft {
			padL[i] = headerGapIn / 2
		}
		if i != zoneRight {
			padR[i] = headerGapIn / 2
		}
	}
	if z.logo != nil && z.logoZone == zoneLeft {
		padL[zoneLeft] = logoW
	}
	if z.logo != nil && z.logoZone == zoneRight {
		padR[zoneRight] = logoW
	}

	// Renglones de cada zona, y el alto de la más alta.
	var text [3]string
	var lines [3]int
	height := 0.0
	for i := range z.text {
		if !hasText[i] {
			if z.logo != nil && z.logoZone == i {
				height = max(height, logoH)
			}
			continue
		}
		w := widths[i] - padL[i] - padR[i]
		em := w * 96 / pdfChromeFontPx
		numberLines := 0
		if z.number != "" && z.numberZone == i {
			sample := strings.NewReplacer("{{current}}", "999", "{{total}}", "999").Replace(z.number)
			_, numberLines = wrapLines(sample, em, pdfChromeMaxLines)
		}
		var n int
		if strings.TrimSpace(z.text[i]) != "" {
			text[i], n = wrapLines(z.text[i], em, max(pdfChromeMaxLines-numberLines, 1))
			if strings.HasSuffix(text[i], "…") && !strings.HasSuffix(strings.TrimSpace(z.text[i]), "…") {
				logger.Warn("the page %s text %q does not fit in %d lines and was cut in the PDF", map[string]string{"top": "header", "bottom": "footer"}[edge], z.text[i], pdfChromeMaxLines)
			}
		}
		lines[i] = n + numberLines
		h := float64(lines[i]) * pdfChromeLineIn
		if z.logo != nil && z.logoZone == i {
			if i == zoneCenter {
				h += logoH + headerGapIn/2
			} else {
				h = max(h, logoH)
			}
		}
		height = max(height, h)
	}
	if height > 0 {
		margin = max(margin, height+2*pdfMarginPadIn)
	}
	fmt.Fprintf(b, "  margin-%s: %s;\n", edge, cssInches(margin))

	for i, side := range [3]string{"left", "center", "right"} {
		fmt.Fprintf(b, "  @%s-%s { ", edge, side)
		logo := z.logo
		if z.logoZone != i {
			logo = nil
		}
		if logo == nil && !hasText[i] {
			b.WriteString("content: none; }\n")
			continue
		}
		weight, style := "400", "normal"
		content := cssString(text[i])
		if z.number != "" && z.numberZone == i {
			number := pdfNumberContent(z.number)
			if text[i] == "" {
				content = number
				// Una caja tiene un solo estilo: con texto en la misma
				// zona, bold y caption lo cambiarían también a él.
				switch z.numberStyle {
				case "bold":
					weight = "700"
				case "caption":
					style = "italic"
				}
			} else {
				content += ` " " ` + number
			}
		}
		fmt.Fprintf(b, "content: %s; width: %s; box-sizing: border-box; margin: 0; border: 0; text-align: %s; vertical-align: middle; "+
			"font-family: var(--doclang-font-main, sans-serif); font-size: %s; font-weight: %s; font-style: %s; line-height: 1.2; "+
			"letter-spacing: normal; text-transform: none; white-space: normal; overflow-wrap: anywhere; color: %s; ",
			content, cssInches(widths[i]), side, pdfChromeFontSize, weight, style, color)
		padTop, position := 0.0, side+" center"
		if logo != nil && i == zoneCenter && hasText[i] {
			// El logo arriba y el texto debajo, los dos centrados en el alto
			// del margen.
			block := logo.h + headerGapIn/2 + float64(lines[i])*pdfChromeLineIn
			top := max((margin-block)/2, 0)
			padTop, position = top+logo.h+headerGapIn/2, "center "+cssInches(top)
			b.WriteString("vertical-align: top; ")
		}
		if !hasText[i] {
			padL[i], padR[i] = 0, 0
		}
		fmt.Fprintf(b, "padding: %s %s 0 %s; ", cssInches(padTop), cssInches(padR[i]), cssInches(padL[i]))
		if logo == nil {
			b.WriteString("background: none; }\n")
			continue
		}
		fmt.Fprintf(b, "background: url(%s) no-repeat %s / auto %s; }\n", cssString(logo.src), position, cssInches(logo.h))
	}
}

// pdfChromeFontPx es pdfChromeFontSize como número.
const pdfChromeFontPx = 10.0

// pdfNumberContent traduce el formato de la numeración a un valor de
// `content`: los contadores de página de CSS y, entre ellos, cadenas.
func pdfNumberContent(format string) string {
	var parts []string
	for _, p := range splitPageNumberFormat(format) {
		switch p.kind {
		case pageNumberPartCurrent:
			parts = append(parts, "counter(page)")
		case pageNumberPartTotal:
			parts = append(parts, "counter(pages)")
		default:
			parts = append(parts, cssString(p.text))
		}
	}
	return strings.Join(parts, " ")
}

// cssInches escribe una longitud en pulgadas. El valor es siempre un número
// calculado aquí, nunca el texto del autor.
func cssInches(v float64) string {
	return strconv.FormatFloat(v, 'f', 4, 64) + "in"
}

// cssString escribe s como cadena CSS dentro de un <style>. Todo lo que no
// es una letra o un dígito ASCII, un espacio o un signo inofensivo va como
// escape hexadecimal: una comilla, una barra invertida o un salto de línea
// no cierran la cadena, y sin "<" en la salida no hay "</style>" que cierre
// la hoja. NUL y lo que no es UTF-8 válido quedan como U+FFFD, que es como
// CSS los lee.
func cssString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			strings.ContainsRune(" .,:;/+=-_()", r):
			b.WriteRune(r)
		case r == 0:
			b.WriteString(`\fffd `)
		default:
			fmt.Fprintf(&b, `\%x `, r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// pdfGroupedHTML genera el HTML del cuerpo con cada tramo de secciones de una
// misma variante dentro de un <div style="page: ...">, que es lo que lleva
// una hoja a su @page. of dice la variante de cada sección (ver
// chromeVariants); las de la variante 0 van sin <div>.
//
// GenerateDocumentHTML escribe el cuerpo corrido, sin nada que separe una
// sección de otra, así que donde cambia la variante se pone un párrafo con
// una marca al azar y, ya generado el HTML, la marca se cambia por el <div>.
// El --page-breaks que caiga justo ahí se quita: el cambio de @page ya
// empieza hoja y los dos juntos dejaban una en blanco.
func pdfGroupedHTML(doc *ast.AST, of []int, variables map[string]interface{}, ctx *renderer.RenderContext, generate func(*ast.AST) string) (string, error) {
	uniform := true
	for _, v := range of {
		uniform = uniform && v == of[0]
	}
	if uniform || len(of) != len(doc.ContentBlocks) {
		return generate(doc), nil
	}

	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	type boundary struct {
		mark string
		to   int
	}
	var boundaries []boundary
	marked := *doc
	marked.ContentBlocks = append([]ast.ContentBlock(nil), doc.ContentBlocks...)
	for i := range marked.ContentBlocks {
		next := 0 // después de la última sección se cierra el tramo abierto
		if i+1 < len(of) {
			next = of[i+1]
		}
		if next == of[i] {
			continue
		}
		elem := ast.NewTextElement(diagnostics.Position{}, fmt.Sprintf("doclangpage%sx%d", hex.EncodeToString(token[:]), i))
		block := &marked.ContentBlocks[i]
		block.Elements = append(append([]ast.Element(nil), block.Elements...), elem)
		boundaries = append(boundaries, boundary{mark: renderer.RenderElementToHTML(elem, variables, ctx) + "\n", to: next})
	}

	html := generate(&marked)
	open := false
	for _, b := range boundaries {
		before, after, ok := strings.Cut(html, b.mark)
		if !ok {
			return "", fmt.Errorf("could not split the document by page header: the section boundary was not found")
		}
		after = strings.TrimPrefix(after, "<div class=\"page-break\"></div>\n")
		sep := ""
		if open {
			sep = "</div>\n"
		}
		open = b.to != 0
		if open {
			sep += fmt.Sprintf("<div style=\"page: %s\">\n", pdfPageName(b.to))
		}
		html = before + sep + after
	}
	return html, nil
}
