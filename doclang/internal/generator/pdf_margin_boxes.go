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
	"math"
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
// puede hacer: un logo, una línea (border:) a lo ancho del texto, el
// encabezado de --house-style, o uno que cambia de una sección a otra.
// HeaderTemplate es uno solo para todo el PDF; una caja de margen pertenece a
// una @page con nombre, y cada sección dice con `page:` en cuál va. Un
// documento sin nada de eso sigue en HeaderTemplate/FooterTemplate (ver
// Generate), así que su PDF no cambia. Ahí una palabra más ancha que su zona
// no se parte.
//
// La caja de la esquina izquierda va corrida sobre el ancho del texto y lleva
// las líneas y el aviso debajo del pie. El corrimiento va en su margen derecho:
// con el ancho fijo, el izquierdo no la mueve.
//
// Lo que las cajas de margen de Chromium 152 no hacen, comprobado ahí:
//   - No recortan: con overflow, clip-path o contain, el texto que no cabe
//     se imprime encima del cuerpo. Por eso el alto se estima acá, el margen
//     crece hasta donde haga falta y un texto fuera de medida se recorta con
//     puntos suspensivos antes de llegar al CSS.
//   - No parten una palabra con overflow-wrap ni con word-break (ver
//     pdf_word_break.go).
//   - La imagen de `content: url()` sale a su tamaño en píxeles. El logo va
//     como fondo de la caja, que sí acepta un tamaño.
//
// Un cambio de encabezado empieza hoja: una hoja tiene una sola @page.

const (
	// pdfMarginPadIn es el aire arriba y abajo del contenido (3 mm). Con el
	// margen por defecto (0.4in) cabe un renglón sin que el margen crezca.
	pdfMarginPadIn = 3 / 25.4
	// pdfChromeLineIn es el alto de un renglón: pdfChromeFontSize a 1.2.
	pdfChromeLineIn = 12.0 / 96
	// pdfRemoteLogoAspect es la proporción de la caja que se reserva para un
	// logo remoto (--allow-remote-images), que nadie midió antes de imprimir.
	// Uno más ancho se reduce hasta caber en ella.
	pdfRemoteLogoAspect = 4.0
	// pdfRuleGapIn es el aire entre el texto y una línea (1.2 mm), y
	// pdfRulePadIn el que queda entre la línea y el cuerpo o la orilla
	// (2 mm). Con un renglón de texto caben en el margen por defecto.
	pdfRuleGapIn = 1.2 / 25.4
	pdfRulePadIn = 2 / 25.4
	// pdfNoticeGapIn es el aire entre el pie y el aviso (0.7 mm).
	pdfNoticeGapIn = 0.7 / 25.4
)

// pdfHeaderLogo es un logo listo para CSS.
type pdfHeaderLogo struct {
	src  string // data: o, con --allow-remote-images, http(s)
	w, h float64
	// remote: w y h son la caja reservada, no la proporción de la imagen.
	remote bool
}

// loadPDFHeaderLogo resuelve el logo con la política de las demás imágenes
// del PDF: uno remoto no se pide sin --allow-remote-images, y uno local se
// lee confinado a AssetRoot. Uno que falta, queda fuera de la raíz o no se
// puede medir se omite con un aviso, se reporta como no disponible y da nil.
// El de --house-style (house) solo avisa: no es contenido del documento, así
// que --fail-on-unavailable no falla por él.
func loadPDFHeaderLogo(logo *ast.LogoConfig, variables map[string]interface{}, contentWidthIn float64, ctx *renderer.RenderContext, opts GeneratorOptions, unavailable *unavailableCollector, logger util.Logger, house bool) *pdfHeaderLogo {
	fail := func(format string, args ...interface{}) *pdfHeaderLogo {
		if format != "" {
			logger.Warn("[IMAGE] header logo %q "+format, append([]interface{}{logo.Source}, args...)...)
		}
		if house {
			logger.Warn(houseLogoWarning, logo.Source)
		} else if unavailable != nil {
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
		return &pdfHeaderLogo{src: src, w: w, h: h, remote: true}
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
	mime, data, aspect, err := headerLogoFormat(data)
	if err != nil {
		return fail("could not be used: %v", err)
	}
	w, h := headerLogoSize(logo, variables, aspect, contentWidthIn, logger)
	return &pdfHeaderLogo{src: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), w: w, h: h}
}

// headerLogoFormat reconoce el logo por su contenido y da su tipo, los bytes
// que van al PDF y la proporción a la que Chromium lo dibuja. Un archivo
// dañado como fondo de una caja de margen no deja rastro en el PDF, así que
// se descarta aquí.
func headerLogoFormat(data []byte) (mime string, out []byte, aspect float64, err error) {
	if _, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil && looksLikeSVG(data) {
		sized, w, h, err := sizedSVG(data)
		if err != nil {
			return "", nil, 0, err
		}
		return "image/svg+xml", sized, w / h, nil
	}
	img, format, err := decodeHeaderLogo(data)
	if err != nil {
		return "", nil, 0, err
	}
	w, h := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	if imageOrientation(data) >= 5 { // girada un cuarto de vuelta
		w, h = h, w
	}
	return "image/" + format, data, w / h, nil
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
	// notice es el aviso que va debajo de las tres zonas, a todo lo ancho.
	notice string
	// noticeAtLeft: el texto izquierdo es el aviso (ver splitNotice).
	noticeAtLeft bool
	rule         chromeRule
	// insetL e insetR meten todo desde los márgenes de la hoja, en pulgadas:
	// el relleno del cuerpo al imprimir, para quedar a ras de su texto.
	insetL, insetR float64
	// bodyGap es el aire mínimo, en pulgadas, entre esto y el cuerpo (ver
	// houseBodyGapPt). 0 deja lo que haya.
	bodyGap float64
	// house es con --house-style: los textos se miden con houseFit.
	house bool
}

// pdfHeaderZones arma las zonas del encabezado. header == nil es el
// encabezado del tema page-view: el título, al centro.
func pdfHeaderZones(header *ast.HeaderConfig, logo *pdfHeaderLogo, docTitle string, variables map[string]interface{}) pdfZones {
	if header == nil {
		return pdfZones{text: [3]string{zoneCenter: docTitle}}
	}
	z := pdfZones{text: drawnTexts(header.Text, variables)}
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
	z := pdfZones{text: drawnTexts(footer.Text, variables)}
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
// cajas y los dos márgenes.
func pdfMarginBoxesCSS(pages []pdfPageChrome, page renderer.PDFOptions, color string, logger util.Logger) string {
	if color == "" {
		color = "#000"
	}
	var b strings.Builder
	// Una caja de margen pide su imagen al imprimir, y una remota ya no
	// llega. Esta la pide al cargar la página, sin ocupar lugar en ella.
	var remote []string
	for _, p := range pages {
		if l := p.header.logo; l != nil && l.remote {
			remote = append(remote, "url("+cssString(l.src)+")")
		}
	}
	if len(remote) > 0 {
		fmt.Fprintf(&b, "html::after { content: \"\"; position: absolute; top: 0; left: 0; width: 1px; height: 1px; opacity: 0; background-image: %s; }\n", strings.Join(remote, ", "))
	}
	wide := false
	for _, p := range pages {
		wide = wide || p.header.rule.drawn() || p.footer.rule.drawn() || p.footer.notice != ""
	}
	for i, p := range pages {
		name := ""
		if i > 0 {
			name = pdfPageName(i) + " "
		}
		fmt.Fprintf(&b, "@page %s{\n", name)
		writePDFMargin(&b, "top", p.header, page, page.MarginTop, color, wide, logger)
		writePDFMargin(&b, "bottom", p.footer, page, page.MarginBottom, color, wide, logger)
		b.WriteString("}\n")
	}
	return b.String()
}

func pdfPageName(variant int) string { return "doclang-page-" + strconv.Itoa(variant) }

// layout reparte total entre las zonas. number es la numeración con cifras de
// muestra y sample, el texto de cada zona con ella. La zona i va de from[i] a
// to[i], y su texto deja padL[i] y padR[i] a los lados.
func (z pdfZones) layout(total float64) (number string, sample [3]string, from, to, padL, padR [3]float64) {
	logoW := 0.0
	if z.logo != nil {
		logoW = z.logo.w + headerGapIn
	}
	number = samplePageNumber(z.number)
	sample = z.text
	if number != "" {
		sample[z.numberZone] += " " + number
	}
	// La zona i va de from[i] a to[i], desde la orilla izquierda del texto.
	zoneA, zoneB := splitZones(total, sample, z.logoZone, logoW)
	if z.noticeAtLeft {
		zoneA, zoneB = splitNotice(total, sample)
	} else if z.house {
		zoneA, zoneB = splitHouseZones(total, sample, z.logoZone, logoW)
	}
	from, to = [3]float64{0, zoneA, zoneB}, [3]float64{zoneA, zoneB, total}

	// Aire a los lados del texto: el logo, y el medio espacio que separa una
	// zona de la siguiente.
	for i := range from {
		if from[i] > 0 {
			padL[i] = headerGapIn / 2
		}
		if to[i] < total {
			padR[i] = headerGapIn / 2
		}
	}
	if z.logo != nil && z.logoZone == zoneLeft {
		padL[zoneLeft] = logoW
	}
	if z.logo != nil && z.logoZone == zoneRight {
		padR[zoneRight] = logoW
	}
	return number, sample, from, to, padL, padR
}

// content da el valor de content de la zona i en un ancho de em, sus
// renglones y, si hubo que recortar algo, el texto entero. number es la
// numeración con cifras de muestra.
func (z pdfZones) content(i int, number string, em float64) (css string, lines int, cut string) {
	text := z.text[i]
	hasNumber := z.number != "" && z.numberZone == i
	scale := 1.0
	if hasNumber && text == "" && z.numberStyle == "bold" {
		scale = pdfBoldEm
	}
	var numberGlyphs []pdfGlyph
	numberLines := 0
	if hasNumber {
		numberGlyphs = pdfGlyphs(z.number, true, scale)
		_, numberLines = wrapLines(number, em, zoneMaxLines)
		css = pdfNumberContent(z.number)
	}
	plain, n := "", 0
	if text != "" {
		plain, n = wrapLines(text, em, max(zoneMaxLines-numberLines, 1))
		if textWasCut(plain, text) {
			cut = text
		}
	}
	// Si lo que queda a la vista no tiene una palabra que no quepa, va tal
	// cual.
	if !hasWideWord(numberGlyphs, em) && !hasWideWord(pdfGlyphs(strings.TrimSuffix(plain, "…"), false, 1), em) {
		switch {
		case text == "":
			return css, numberLines, ""
		case hasNumber:
			return cssString(plain) + ` " " ` + css, numberLines + n, cut
		}
		return cssString(plain), n, cut
	}

	cut, numberLines = "", 0
	if hasNumber {
		most := zoneMaxLines
		if text != "" {
			most--
		}
		var wasCut bool
		if numberGlyphs, numberLines, wasCut = wrapGlyphs(numberGlyphs, em, most); wasCut {
			cut = z.number
		}
	}
	glyphs := numberGlyphs
	lines = numberLines
	if text != "" {
		out, n, wasCut := wrapGlyphs(pdfGlyphs(strings.Join(strings.Fields(text), " "), false, 1), em, zoneMaxLines-numberLines)
		if wasCut {
			cut = text
		}
		if hasNumber {
			out = append(append(out[:len(out):len(out)], pdfGlyph{text: " ", space: true}), numberGlyphs...)
		}
		glyphs, lines = out, lines+n
	}
	return glyphsContent(breakWideWords(glyphs, em)), lines, cut
}

// writePDFMargin escribe el margen de un lado (edge es "top" o "bottom") y
// sus cajas. El margen crece si su contenido no cabe, como lo hace Word con
// el encabezado; si cabe, queda el del documento. Lo más que puede pedir son
// unos 5 cm: headerLogoMaxIn y zoneMaxLines lo acotan, también para el aviso.
// wide dice si alguna variante lleva líneas o aviso: la caja que los dibuja se
// hereda de la primera, así que entonces la dicen todas.
func writePDFMargin(b *strings.Builder, edge string, z pdfZones, page renderer.PDFOptions, margin float64, color string, wide bool, logger util.Logger) {
	margin = max(margin, 0)
	total := max(page.PaperWidth-max(page.MarginLeft, 0)-max(page.MarginRight, 0)-z.insetL-z.insetR, 0)

	logoH := 0.0
	if z.logo != nil {
		logoH = z.logo.h
	}
	number, sample, from, to, padL, padR := z.layout(total)
	warnCut := func(cut string) {
		if cut != "" {
			logger.Warn("the page %s text %q does not fit in %d lines and was cut in the PDF", map[string]string{"top": "header", "bottom": "footer"}[edge], cut, zoneMaxLines)
		}
	}

	fit := 1.0
	if z.house {
		fit = houseFit
	}

	// Renglones de cada zona, y el alto de la más alta.
	content := [3]string{`""`, `""`, `""`} // con `content` vacío, el logo tampoco sale
	var lines [3]int
	height := 0.0
	for i := range z.text {
		if sample[i] != "" {
			em := (to[i] - from[i] - padL[i] - padR[i]) * 96 / pdfChromeFontPx * fit
			var cut string
			content[i], lines[i], cut = z.content(i, number, em)
			warnCut(cut)
		}
		h := float64(lines[i]) * pdfChromeLineIn
		if z.logo != nil && z.logoZone == i {
			if i == zoneCenter && lines[i] > 0 {
				h += logoH + headerGapIn/2
			} else {
				h = max(h, logoH)
			}
		}
		height = max(height, h)
	}
	// El aviso va debajo de las zonas; zonesTop y zonesBottom son lo que
	// queda arriba y abajo de ellas en el margen, y 0 sin aviso.
	zonesH, notice := height, ""
	if z.notice != "" {
		css, n, cut := pdfZones{text: [3]string{z.notice}}.content(zoneLeft, "", total*96/pdfChromeFontPx*fit)
		warnCut(cut)
		notice = css
		height += pdfNoticeGapIn + float64(n)*pdfChromeLineIn
	}
	ruleW := z.rule.px / 96
	switch {
	case z.rule.drawn():
		margin = max(margin, height+2*(pdfRuleGapIn+ruleW+pdfRulePadIn))
	case height > 0:
		margin = max(margin, height+2*pdfMarginPadIn)
	}
	// El contenido va en medio de margin. Lo que le falte de aire con el
	// cuerpo se agrega de ese lado, sin moverlo de su lugar en la hoja.
	contentTop := (margin - height) / 2
	contentBottom := contentTop
	zonesTop, zonesBottom := 0.0, 0.0
	if height > 0 || z.rule.drawn() {
		free, onBodySide := contentBottom, z.rule.bottom
		if edge == "bottom" {
			free, onBodySide = contentTop, z.rule.top
		}
		if onBodySide {
			free -= pdfRuleGapIn + ruleW
		}
		if extra := z.bodyGap - free; z.bodyGap > 0 && extra > 0 {
			margin += extra
			if edge == "bottom" {
				contentTop += extra
				zonesTop = extra
			} else {
				contentBottom += extra
				zonesBottom = extra
			}
		}
	}
	if notice != "" {
		zonesTop, zonesBottom = contentTop, margin-contentTop-zonesH
	}
	fmt.Fprintf(b, "  margin-%s: %s;\n", edge, cssInches(margin))

	corner := "content: none; "
	for i, side := range [3]string{"left", "center", "right"} {
		fmt.Fprintf(b, "  @%s-%s { ", edge, side)
		logo := z.logo
		if z.logoZone != i {
			logo = nil
		}
		if logo == nil && sample[i] == "" {
			b.WriteString("content: none; }\n")
			continue
		}
		weight, style := "400", "normal"
		if z.number != "" && z.numberZone == i && z.text[i] == "" {
			// Una caja tiene un solo estilo: con texto en la misma zona, bold
			// y caption lo cambiarían también a él.
			switch z.numberStyle {
			case "bold":
				weight = "700"
			case "caption":
				style = "italic"
			}
		}
		// La caja del centro siempre queda en medio de la hoja: si la zona no
		// lo está, la caja se ensancha hasta cubrirla y el relleno la corre.
		boxFrom, boxTo := from[i], to[i]
		if i == zoneCenter {
			half := max(total/2-from[i], to[i]-total/2)
			boxFrom, boxTo = total/2-half, total/2+half
		}
		left, right, top := padL[i]+from[i]-boxFrom, padR[i]+boxTo-to[i], zonesTop
		logoX, logoY := 0.0, 0.0
		valign := "middle"
		if logo != nil {
			logoY = (margin - zonesTop - zonesBottom - logo.h) / 2
			switch i {
			case zoneCenter:
				logoX = (from[i]+to[i]-logo.w)/2 - boxFrom
				if sample[i] != "" {
					// El logo arriba y el texto debajo, los dos centrados en
					// el alto del margen.
					block := logo.h + headerGapIn/2 + float64(lines[i])*pdfChromeLineIn
					logoY = max((margin-zonesTop-zonesBottom-block)/2, 0)
					top, valign = logoY+logo.h+headerGapIn/2, "top"
				}
			case zoneRight:
				logoX = boxTo - boxFrom - logo.w
			}
		}
		boxMargin := "0"
		if z.insetL > 0 || z.insetR > 0 {
			// La del centro va en medio de la hoja: se corre lo que un lado
			// tenga de más.
			boxMargin = [3]string{
				"0 0 0 " + cssInches(z.insetL),
				fmt.Sprintf("0 %s 0 %s", cssInches(max(z.insetR-z.insetL, 0)), cssInches(max(z.insetL-z.insetR, 0))),
				"0 " + cssInches(z.insetR) + " 0 0",
			}[i]
		}
		textBox := func(width, left, right float64) string {
			return pdfTextBox(content[i], width, side, valign, weight, style, color, top, right, zonesBottom, left)
		}
		switch {
		case logo == nil:
			b.WriteString(textBox(boxTo-boxFrom, left, right) + "margin: " + boxMargin + "; background: none; }\n")
		case logo.remote:
			// Solo "contain" acota una imagen de proporción desconocida, y lo
			// hace contra la caja entera, sin lugar para el texto: el relleno
			// deja como área la reservada y el texto va en la caja de la
			// esquina, corrida hasta esta zona.
			fmt.Fprintf(b, `content: ""; width: %s; box-sizing: border-box; margin: %s; border: 0; padding: %s %s %s %s; background: url(%s) no-repeat %s center / contain content-box; }`+"\n",
				cssInches(boxTo-boxFrom), boxMargin, cssInches(logoY), cssInches(boxTo-boxFrom-logoX-logo.w), cssInches(margin-logoY-logo.h), cssInches(logoX), cssString(logo.src), side)
			if sample[i] != "" {
				corner = textBox(to[i]-from[i], padL[i], padR[i]) + fmt.Sprintf("margin: 0 0 0 %s; background: none; ", cssInches(from[i]-total-z.insetR))
			}
		default:
			b.WriteString(textBox(boxTo-boxFrom, left, right))
			fmt.Fprintf(b, "margin: %s; background: url(%s) no-repeat %s %s / %s %s; }\n",
				boxMargin,
				cssString(logo.src), cssInches(logoX), cssInches(logoY), cssInches(logo.w), cssInches(logo.h))
		}
	}
	fmt.Fprintf(b, "  @%s-right-corner { %s}\n", edge, corner)

	if !wide {
		return
	}
	if !z.rule.drawn() && notice == "" {
		fmt.Fprintf(b, "  @%s-left-corner { content: none; }\n", edge)
		return
	}
	// La caja va de la línea de arriba a la de abajo, o a la orilla del
	// margen del lado que no lleva.
	above, below, lineTop, lineBottom := 0.0, 0.0, "0", "0"
	if z.rule.top {
		above, lineTop = contentTop-pdfRuleGapIn-ruleW, z.rule.css()
	}
	if z.rule.bottom {
		below, lineBottom = contentBottom-pdfRuleGapIn-ruleW, z.rule.css()
	}
	text, top := `""`, 0.0
	if notice != "" {
		text, top = notice, zonesTop+zonesH+pdfNoticeGapIn-above
		if z.rule.top {
			top -= ruleW
		}
	}
	printed := pdfPrintedWidthIn(page) - z.insetL - z.insetR
	fmt.Fprintf(b, "  @%s-left-corner { %sborder-top: %s; border-bottom: %s; margin: %s %s %s 0; background: none; }\n", edge,
		pdfTextBox(text, printed, "left", "top", "400", "normal", color, top, 0, 0, 0),
		lineTop, lineBottom, cssInches(above), cssInches(-printed-z.insetL), cssInches(below))
}

// pdfPrintedWidthIn es el ancho del texto como lo imprime Chromium: la hoja
// en puntos hacia arriba y cada margen en puntos redondos. En A4 da 1.4 pt más
// que la resta, que en una línea larga se nota contra el borde de una tabla.
// Medido en Chromium 159 con A3, A4, A5, Letter y Legal (a menos de 1.5 pt).
func pdfPrintedWidthIn(page renderer.PDFOptions) float64 {
	return (math.Ceil(page.PaperWidth*72-1e-6) - math.Round(page.MarginLeft*72) - math.Round(page.MarginRight*72)) / 72
}

// pdfTextBox son las declaraciones de una caja de margen con texto, salvo su
// margen y su fondo. content ya es un valor de CSS.
func pdfTextBox(content string, width float64, align, valign, weight, style, color string, top, right, bottom, left float64) string {
	paddingBottom := "0"
	if bottom > 0 {
		paddingBottom = cssInches(bottom)
	}
	return fmt.Sprintf("content: %s; width: %s; box-sizing: border-box; border: 0; text-align: %s; vertical-align: %s; "+
		"font-family: var(--doclang-font-main, sans-serif); font-size: %s; font-weight: %s; font-style: %s; line-height: 1.2; "+
		"letter-spacing: normal; text-transform: none; white-space: normal; color: %s; padding: %s %s %s %s; ",
		content, cssInches(width), align, valign, pdfChromeFontSize, weight, style, color, cssInches(top), cssInches(right), paddingBottom, cssInches(left))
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
// planChromes); las de la variante 0 van sin <div>.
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
