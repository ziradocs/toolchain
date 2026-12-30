// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"path/filepath"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/renderer/chromium"
	"go.ziradocs.com/core/v2/util"
)

// PDFGenerator genera documentos PDF usando Chromium
type PDFGenerator struct {
	logger util.Logger
}

// NewPDFGenerator crea un nuevo generador PDF
func NewPDFGenerator(log util.Logger) *PDFGenerator {
	return &PDFGenerator{
		logger: log,
	}
}

// Generate genera un documento PDF
// loggerAdapter adapta util.Logger a renderer.ChromiumLogger
type loggerAdapter struct {
	logger util.Logger
}

func (l *loggerAdapter) Info(tag, format string, args ...interface{}) {
	l.logger.Info(tag, format, args...)
}

func (l *loggerAdapter) Warn(tag, format string, args ...interface{}) {
	// util.Logger.Warn solo tiene (message, args...)
	message := fmt.Sprintf("[%s] %s", tag, format)
	l.logger.Warn(message, args...)
}

func (l *loggerAdapter) Error(tag, format string, args ...interface{}) {
	// util.Logger.Error solo tiene (message, args...)
	message := fmt.Sprintf("[%s] %s", tag, format)
	l.logger.Error(message, args...)
}

func (p *PDFGenerator) Generate(doc *ast.AST, outputFile string, opts GeneratorOptions) error {
	p.logger.Info("PDF", "Building PDF document...")

	// 1. Generar HTML primero (con estilos optimizados para impresión)
	p.logger.Info("PDF", "Generating HTML for PDF...")

	// El /Title (el <title> del HTML que imprime Chromium) y el encabezado
	// corrido por defecto (ver DocumentTitle).
	title := outputTitle(doc, opts.Title)

	// variables alimenta la sustitución {{var}} de las zonas de texto del
	// header/footer de Chromium (buildPDFHeaderTemplate/buildPDFFooterTemplate) —
	// el mismo BuildVariables que usa GenerateDocumentHTML internamente.
	variables := doc.FrontMatter.BuildVariables()
	if variables == nil {
		variables = make(map[string]interface{})
	}

	outputDir := filepath.Dir(outputFile)

	// ShowHeaders/ShowFooters/HeaderFooter se dejan en su default (false/
	// nil) a propósito: el chrome de un PDF va en los márgenes de la hoja
	// (pdfOpts.HeaderTemplate/FooterTemplate o cajas de margen, más abajo),
	// no en los <div class="page-header">/<div class="page-footer"> que
	// generatePageViewBody hornearía dentro del HTML impreso — pedirle
	// ambos a la vez producía un header/footer duplicado (issue #117).
	//
	// Watermark (issue #179) SÍ se pasa: a diferencia de header/footer no
	// tiene equivalente en el template de impresión de Chromium (no hay
	// "PrintToPDF watermark option"), es un <div> dentro de la propia
	// página HTML — el mismo camino que dibuja el resto del contenido que
	// termina impreso. No hay chrome de Chromium con el que pueda
	// duplicarse.

	// 2. Crear ChromiumRenderer ANTES de generar el HTML (issue "quitar
	// Chrome del pipeline", Fase 3): mermaid/chart/map/math necesitan un
	// *ChromiumRenderer YA vivo para pre-rasterizarse offline-inline más
	// abajo, y el paso de impresión también lo necesita — un solo
	// ChromiumRenderer para ambos, en vez del orden anterior (HTML primero,
	// Chromium después), que forzaba a mermaid/chart/map a depender de sus
	// CDNs dentro de la página impresa.
	p.logger.Info("PDF", "Initializing Chromium renderer...")
	adapter := &loggerAdapter{logger: p.logger}
	chromiumRenderer, err := chromium.NewChromiumRenderer(
		opts.runContext(),
		opts.ChromiumPath,
		opts.InstallChromium,
		adapter,
	)
	if err != nil {
		return fmt.Errorf("failed to initialize chromium: %w", err)
	}
	defer chromiumRenderer.Close()
	if err := restrictNetworkFn(chromiumRenderer, opts); err != nil {
		return err
	}

	// offlineMode: PDF SIEMPRE pre-rasteriza mermaid/chart/map/math y
	// resuelve plantuml offline-inline antes de imprimir — sin importar
	// --render-mode (que solo controla la salida --format html) — mismo
	// criterio que slidelang/internal/generator/pdf.go's
	// `pdfOpts.RenderMode = "offline-inline"`. La razón es la carrera
	// documentada: RenderHTMLToPDF le da a la página inyectada una ventana
	// de espera fija (chromium_renderer.go's RenderHTMLToPDF) que NO
	// alcanza para que un script CDN (mermaid.js, Chart.js, Leaflet)
	// cargue+inicialice+dibuje — el diagrama quedaba en blanco en el PDF
	// (comprobado en slidelang antes de este fix). offline-inline resuelve
	// esto en build-time, determinístico, sin depender de ningún CDN ni de
	// cuánto tarde en cargar.
	const offlineMode = pdfOfflineMode

	// offlinePlantUMLFormat: forzar offlineMode arriba implica PlantUML SIEMPRE
	// resuelve por FetchDiagramInline (renderPlantUMLOfflineInline en html.go),
	// y ese método es SVG-only por construcción (PlantUMLFetcher.FetchDiagramInline,
	// plantuml_fetcher.go: "if f.format != "svg" { return error }"). Antes de este
	// fix, PDF pasaba opts.PlantUMLFormat sin tocar: con --plantuml-format=png el
	// build no fallaba, pero el diagrama salía reemplazado por un
	// <div class="plantuml-error"> silencioso dentro del PDF — --plantuml-format
	// solo tiene efecto real en --format html --render-mode offline-assets (el
	// único modo que sí acepta PNG, vía FetchDiagramToAssets).
	const offlinePlantUMLFormat = pdfOfflinePlantUMLFormat

	renderOpts := pdfDocumentOptions(doc, opts, title)

	// ctx: cr=chromiumRenderer ya vivo (arriba) cablea mermaid/chart/map/
	// math vía Chromium (o vía Kroki para mermaid/plantuml si
	// DiagramBackend=="kroki" — ver render_context.go, no depende de cr en
	// absoluto en ese caso).
	ctx := chromium.NewRenderContext(chromiumRenderer, chromium.RenderContextOptions{
		PlantUMLMode:   offlineMode,
		PlantUMLServer: opts.PlantUMLServer,
		PlantUMLFormat: offlinePlantUMLFormat,
		MermaidMode:    offlineMode,
		ChartMode:      offlineMode,
		MapMode:        offlineMode,
		MathMode:       offlineMode,
		// ImageMode (issue #167): forzado incondicionalmente, igual que
		// los cuatro de arriba — a diferencia de --format html, acá NO
		// sigue opts.ImageMode/--render-mode. El HTML de un PDF SIEMPRE
		// se inyecta en about:blank (ver el comentario de offlineMode más
		// arriba), así que una <img src="ruta/relativa"> local está
		// SIEMPRE rota sin importar qué diga --render-mode — no hay un
		// modo "browser" válido para el resultado final de un PDF, igual
		// que no lo hay para mermaid/chart/map/math acá.
		ImageMode:          offlineMode,
		AssetRoot:          opts.AssetRoot, // issue #167 — antes solo llegaba a DOCX
		AssetBaseDir:       opts.SourceDir, // fuentes relativas contra el archivo fuente
		OutputDir:          outputDir,
		ImageFormat:        opts.ImageFormat,
		WebPQuality:        opts.WebPQuality,
		DiagramBackend:     opts.DiagramBackend,
		KrokiServer:        opts.KrokiServer,
		DiagramThemeColors: resolveDiagramThemeColors(opts.ThemeVariables),
		Ctx:                opts.runContext(),
		Logger:             p.logger,
	})
	// El código es literal (issue #487): {{variables}} no se sustituyen en
	// un bloque de código ni en el código de la prosa, igual que en get_ast y
	// en el DOCX.
	ctx.LiteralCode = true
	allowRemoteImages(ctx, opts.AllowRemoteImages)
	if err := setTileServer(ctx, opts); err != nil {
		return err
	}
	cutNetwork(ctx, opts)
	unavailable, err := watchUnavailable(ctx, opts)
	if err != nil {
		return err
	}

	pdfOpts := resolvePDFOptions(opts.Page, opts.DefaultPageSize, opts.ThemeVariables, p.logger)

	// header/footer de cada sección (blockChromes): el del front matter, el
	// de layout_defaults o el header_footer_override de la sección. Su propio
	// Enabled gana sobre el gate de tema, igual que en HTML (ver
	// headerFooterConfigured en core/renderer/document_html.go); sin config,
	// cae al fallback legado gateado por ShowHeaders/ShowFooters.
	contentWidth := pdfOpts.PaperWidth - pdfOpts.MarginLeft - pdfOpts.MarginRight
	house := newHouseChrome(opts.HouseStyle)
	// Con --house-style el encabezado y el pie van a ras del texto del cuerpo,
	// como en el DOCX. Sin la opción siguen en los márgenes de la hoja.
	insetL, insetR := 0.0, 0.0
	if house != nil {
		pad := themePrintPadding(opts.ThemeVariables, themePrintBodyPt(opts.ThemeVariables), contentWidth)
		if contentWidth-pad[1]-pad[3] >= 1 {
			insetR, insetL = pad[1], pad[3]
			contentWidth -= insetL + insetR
		}
	}
	chromeVariables := house.withTitle(variables, title)
	settings := chromeSettings{variables: chromeVariables, legacyHeader: opts.ShowHeaders, legacyFooter: opts.ShowFooters, house: house, warn: p.logger.Warn}
	plans, planOf := planChromes(doc, opts.HeaderFooter, settings, func(logo *ast.LogoConfig) *pdfHeaderLogo {
		return loadPDFHeaderLogo(logo, chromeVariables, contentWidth, ctx, opts, unavailable, p.logger, house.isLogo(logo))
	})
	showHeaderOf := func(c chromePlan[pdfHeaderLogo]) bool {
		if c.Header != nil {
			return c.Header.Enabled
		}
		return opts.ShowHeaders
	}
	showFooterOf := func(c chromePlan[pdfHeaderLogo]) bool {
		if c.Footer != nil {
			return c.Footer.Enabled
		}
		return opts.ShowFooters
	}
	showChrome := false
	// Con un logo, una línea o --house-style, o con secciones de encabezado
	// distinto, el encabezado y el pie van en cajas de margen de CSS
	// (pdf_margin_boxes.go). Sin nada de eso, en el HeaderTemplate/
	// FooterTemplate de Chromium, como siempre.
	marginBoxes := len(plans) > 1 || house != nil
	for _, c := range plans {
		showChrome = showChrome || showHeaderOf(c) || showFooterOf(c)
		marginBoxes = marginBoxes || c.logo != nil || c.headerRule.drawn() || c.footerRule.drawn()
	}

	// Con header/footer, Chromium imprime su texto en el margen, que un tema
	// externo puede pintar (--doclang-print-margin-bg): el texto toma un
	// color del tema que se lea ahí, o el margen no se pinta.
	chromeColor := ""
	if showChrome {
		renderOpts.ThemeVariables, chromeColor = pdfMarginForChrome(renderOpts.ThemeVariables, opts.ThemeVariables)
	}

	if marginBoxes {
		pages := make([]pdfPageChrome, len(plans))
		for i, c := range plans {
			if showHeaderOf(c) {
				pages[i].header = pdfHeaderZones(c.Header, c.logo, title, chromeVariables)
				pages[i].header.rule = c.headerRule
			}
			if showFooterOf(c) {
				pages[i].footer = pdfFooterZones(c.Footer, chromeVariables)
				pages[i].footer.rule, pages[i].footer.noticeAtLeft = c.footerRule, c.noticeAtLeft
				pages[i].footer.notice = strings.TrimSpace(renderer.ProcessVariables(c.notice, chromeVariables))
			}
		}
		for i := range pages {
			for _, z := range []*pdfZones{&pages[i].header, &pages[i].footer} {
				z.insetL, z.insetR = insetL, insetR
				if house != nil {
					z.bodyGap, z.house = houseBodyGapPt/72.0, true
				}
			}
		}
		renderOpts.CustomCSS = pdfMarginBoxesCSS(pages, pdfOpts, chromeColor, p.logger)
	}

	cover, err := newPDFCover(planCover(opts.HouseStyle, doc, opts.Numbering), &renderOpts, pdfOpts, opts.ThemeVariables)
	if err != nil {
		return err
	}

	// El /Lang del PDF sale del `<html lang>`: el idioma de --default-lang
	// llega por el front matter de una copia (ver withRenderLang).
	htmlContent, err := pdfGroupedHTML(doc, planOf, variables, ctx, func(d *ast.AST) string {
		return renderer.GenerateDocumentHTML(withRenderLang(d, opts.DefaultLang), renderOpts, ctx)
	})
	if err != nil {
		return err
	}
	if htmlContent, err = cover.insert(htmlContent); err != nil {
		return err
	}
	if err := unavailable.err(); err != nil {
		return err
	}

	// 3. Convertir HTML a PDF
	showHeader, showFooter := showHeaderOf(plans[0]), showFooterOf(plans[0])
	pdfOpts.DisplayHeaderFooter = !marginBoxes && (showHeader || showFooter)
	if pdfOpts.DisplayHeaderFooter {
		// Los dos lados SIEMPRE se asignan de forma explícita, nunca se
		// dejan en "" — verificado empíricamente (Edge/Chromium 151, no
		// solo por lectura de la doc de CDP): con DisplayHeaderFooter=true,
		// un HeaderTemplate/FooterTemplate vacío NO produce un lado en
		// blanco, produce el template default de Chromium (fecha + título
		// a la izquierda/derecha) — exactamente el "chrome fantasma" que
		// este fix existe para evitar. pdfBlankChromeTemplate es HTML no
		// vacío que no imprime nada visible, así que activar solo el
		// footer (o un header/footer habilitado pero sin texto/zonas) no
		// hace que Chromium rellene el otro lado con su propio default.
		pdfOpts.HeaderTemplate = pdfBlankChromeTemplate
		if showHeader {
			pdfOpts.HeaderTemplate = buildPDFHeaderTemplate(plans[0].Header, title, variables)
		}
		pdfOpts.FooterTemplate = pdfBlankChromeTemplate
		if showFooter {
			pdfOpts.FooterTemplate = buildPDFFooterTemplate(plans[0].Footer, variables)
		}
		pdfOpts.HeaderTemplate = withChromeColor(pdfOpts.HeaderTemplate, chromeColor)
		pdfOpts.FooterTemplate = withChromeColor(pdfOpts.FooterTemplate, chromeColor)
	}

	if err := chromiumRenderer.RenderHTMLToPDF(opts.runContext(), htmlContent, outputFile, pdfOpts); err != nil {
		return fmt.Errorf("PDF rendering failed: %w", err)
	}

	p.logger.Info("PDF", "✅ PDF document generated successfully: %s", outputFile)
	return nil
}

// pdfChromeStyle es el estilo del <div> raíz de un header/footer de
// Chromium: tres zonas repartidas con flex (mismo criterio visual que las
// tres zonas de HTML/page-view, ver core/renderer/document_html.go).
const pdfChromeStyle = `font-size:` + pdfChromeFontSize + `; width:100%; padding:0 10mm; box-sizing:border-box; display:flex; justify-content:space-between;`

// pdfChromeFontSize es el tamaño de la letra del encabezado y el pie del
// PDF. El DOCX usa el mismo (docxChromeHalfPoints).
const pdfChromeFontSize = "10px"

// pdfBlankChromeTemplate es el HeaderTemplate/FooterTemplate que se usa
// cuando ese lado no debe imprimir nada VISIBLE, pero DisplayHeaderFooter
// sigue en true porque el otro lado sí tiene contenido. Verificado
// empíricamente (Edge/Chromium 151, no solo por lectura de la doc de CDP):
// con DisplayHeaderFooter=true, un HeaderTemplate/FooterTemplate vacío
// ("") NO produce un lado en blanco — produce el template DEFAULT de
// Chromium (fecha + título a la izquierda/derecha), el mismo "chrome
// fantasma" que este fix existe para evitar. Cualquier HTML no vacío que
// no imprima nada visible sirve; un <span> vacío es el más barato.
const pdfBlankChromeTemplate = `<span></span>`

// buildPDFHeaderTemplate arma el HeaderTemplate que Chromium usa para
// imprimir el header de cada página del PDF. header == nil (nunca hubo
// opts.HeaderFooter.Header) cae al fallback legado: título centrado, sin
// zonas — el output previo a issue #117 (que antes concatenaba el título
// SIN escapar; ver EscapeHTML acá). Nunca retorna "" — solo se llama
// cuando el header SÍ está habilitado (ver Generate), así que un
// resultado vacío de pdfChromeZonesHTML (sin texto) cae a
// pdfBlankChromeTemplate en vez de dejar que Chromium rellene con su
// propio default.
func buildPDFHeaderTemplate(header *ast.HeaderConfig, docTitle string, variables map[string]interface{}) string {
	if header == nil {
		return fmt.Sprintf(`<div style="font-size:%s; text-align:center; width:100%%;">%s</div>`, pdfChromeFontSize, renderer.EscapeHTML(docTitle))
	}
	if html := pdfChromeZonesHTML(header.Text, nil, variables); html != "" {
		return html
	}
	return pdfBlankChromeTemplate
}

// buildPDFFooterTemplate es el análogo de buildPDFHeaderTemplate para el
// footer, sumando la numeración de página vía las clases especiales que
// Chromium reconoce (pageNumber/totalPages) — ver pdfPageNumberHTML.
func buildPDFFooterTemplate(footer *ast.FooterConfig, variables map[string]interface{}) string {
	if footer == nil {
		return `<div style="font-size:` + pdfChromeFontSize + `; text-align:center; width:100%;"><span class="pageNumber"></span> / <span class="totalPages"></span></div>`
	}
	if html := pdfChromeZonesHTML(footer.Text, footer.PageNumbers, variables); html != "" {
		return html
	}
	return pdfBlankChromeTemplate
}

// pdfChromeZonesHTML arma las tres zonas (left/center/right) de un header o
// footer de Chromium. pageNumbers, si no es nil y está Enabled, se agrega a
// la zona que indique su Position (default "right"). "" (sin <div> alguno)
// si las tres zonas terminan vacías — los callers (buildPDFHeaderTemplate/
// buildPDFFooterTemplate) son responsables de no dejar pasar ese "" hasta
// PDFOptions cuando DisplayHeaderFooter es true (ver pdfBlankChromeTemplate).
//
// El logo y las líneas no pasan por acá: un documento con ellos, o con
// encabezados distintos por sección, no usa este template sino cajas de margen
// (ver pdf_margin_boxes.go).
//
// StartFrom/ExcludeTitleSlides/ExcludeClosingSlides de PageNumbersConfig NO
// se evalúan en el PDF, por ninguno de los dos caminos. Para quitar la
// numeración de la portada, layout_defaults.title.footer con enabled: false.
func pdfChromeZonesHTML(text *ast.HeaderFooterText, pageNumbers *ast.PageNumbersConfig, variables map[string]interface{}) string {
	left, center, right := "", "", ""
	if text != nil {
		left = renderer.EscapeHTML(renderer.ProcessVariables(text.Left, variables))
		center = renderer.EscapeHTML(renderer.ProcessVariables(text.Center, variables))
		right = renderer.EscapeHTML(renderer.ProcessVariables(text.Right, variables))
	}

	if pageNumbers != nil && pageNumbers.Enabled {
		numHTML := pdfPageNumberHTML(pageNumbers, variables)
		switch pageNumbers.Position {
		case "left":
			left = joinNonEmpty(left, numHTML)
		case "center":
			center = joinNonEmpty(center, numHTML)
		default:
			right = joinNonEmpty(right, numHTML)
		}
	}

	if left == "" && center == "" && right == "" {
		return ""
	}
	return fmt.Sprintf(`<div style="%s"><span>%s</span><span>%s</span><span>%s</span></div>`, pdfChromeStyle, left, center, right)
}

// pdfPageNumberHTML traduce PageNumbersConfig.Format a HTML que Chromium
// puede imprimir. Dos sustituciones distintas, en orden: primero
// numberFormatText resuelve las variables del documento del autor (p. ej.
// `{{company}}` — code review sobre este PR: Format es texto de front
// matter como cualquier otro, así que debe pasar por el mismo mecanismo de
// variables que header.text/footer.text, no solo los dos tokens de
// paginación). Después, "{{current}}"/"{{total}}" — que numberFormatText
// deja intactos aunque el documento tenga variables con esos nombres — se reemplazan por las clases especiales que Chromium reconoce y
// rellena en tiempo de impresión (pageNumber/totalPages). El resto del
// formato (separadores como " / ", y cualquier variable ya sustituida) se
// escapa antes de ese segundo reemplazo: como ninguno de los dos tokens
// contiene caracteres que EscapeHTML toque, escapar primero y reemplazar
// después no los rompe, y sí cierra la puerta a un Format (o un valor de
// variable) con HTML arbitrario.
func pdfPageNumberHTML(config *ast.PageNumbersConfig, variables map[string]interface{}) string {
	format := config.Format
	if format == "" {
		format = pdfDefaultNumberFormat
	}
	format = numberFormatText(format, variables)
	html := renderer.EscapeHTML(format)
	html = strings.ReplaceAll(html, "{{current}}", `<span class="pageNumber"></span>`)
	html = strings.ReplaceAll(html, "{{total}}", `<span class="totalPages"></span>`)
	switch config.Style {
	case "bold":
		html = "<b>" + html + "</b>"
	case "caption":
		html = "<i>" + html + "</i>"
	}
	return html
}

// joinNonEmpty concatena dos fragmentos de HTML con un espacio separador,
// sin dejar un espacio colgante cuando alguno está vacío.
func joinNonEmpty(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " " + b
}

// pdfOfflineMode y pdfOfflinePlantUMLFormat: ver los comentarios de
// offlineMode y offlinePlantUMLFormat en Generate.
const (
	pdfOfflineMode           = "offline-inline"
	pdfOfflinePlantUMLFormat = "svg"
)

// pdfDocumentOptions arma las opciones del HTML que se imprime a PDF. Está
// aparte para poder probar sin Chromium que el PDF recibe las variables del
// tema con las superficies derivadas (htmlThemeVariables) y el bloque de
// título (documentTitleBlock).
func pdfDocumentOptions(doc *ast.AST, opts GeneratorOptions, title string) renderer.DocumentHTMLOptions {
	const offlineMode = pdfOfflineMode
	const offlinePlantUMLFormat = pdfOfflinePlantUMLFormat
	return renderer.DocumentHTMLOptions{
		Title:              title,
		TOC:                opts.TOC,
		TOCDepth:           opts.TOCDepth,
		Numbering:          opts.Numbering,
		PageBreaks:         opts.PageBreaks,
		Theme:              opts.Theme,
		ThemeVariables:     htmlThemeVariables(opts.ThemeVariables, opts.ThemeExternal),
		DiagramThemeColors: resolveDiagramThemeColors(opts.ThemeVariables),
		InteractiveViewer:  false, // No viewer en PDF
		TitleBlock:         documentTitleBlock(doc, opts),
		Watermark:          opts.Watermark, // watermark: front matter (issue #179)
		EmbedAssets:        true,
		PlantUMLMode:       offlineMode,
		PlantUMLFormat:     offlinePlantUMLFormat,
		MermaidMode:        offlineMode,
		ChartMode:          offlineMode,
		MapMode:            offlineMode,
		MathMode:           offlineMode,
		// Image format options (for charts and maps in offline modes)
		ImageFormat: opts.ImageFormat, // 🆕 "png" o "webp"
		WebPQuality: opts.WebPQuality, // 🆕 Calidad WebP (1-100)
	}
}

// pdfMarginForChrome decide qué pasa con el margen pintado cuando el PDF
// lleva header/footer de Chromium, que se imprimen en ese margen con texto
// negro por defecto. Si el tema tiene un color de texto que se lea sobre el
// margen (--doclang-text-light o --doclang-text-color, a 4.5:1), lo devuelve
// para el texto del header/footer. Si no, y el margen lo pintó la derivación
// (no el tema), quita --doclang-print-margin-bg de una copia de las variables
// y el margen queda blanco, como antes; si lo definió el tema, se respeta.
func pdfMarginForChrome(vars, themeVars map[string]string) (map[string]string, string) {
	bg, ok := vars["--doclang-print-margin-bg"]
	if !ok {
		return vars, ""
	}
	for _, name := range []string{"--doclang-text-light", "--doclang-text-color"} {
		if c := vars[name]; safeDerivedValue(name, c) && reads(c, minTextContrast, bg) {
			return vars, c
		}
	}
	if _, own := themeVars["--doclang-print-margin-bg"]; own {
		return vars, ""
	}
	out := make(map[string]string, len(vars))
	for k, v := range vars {
		if k != "--doclang-print-margin-bg" {
			out[k] = v
		}
	}
	return out, ""
}

// withChromeColor envuelve un template de header/footer para fijar el color
// de su texto. Sin color lo devuelve tal cual. El color viene de una variable
// del tema que pasó safeDerivedValue (sin ";", "<", ">" ni cadenas abiertas),
// pero puede traer comillas balanceadas, así que se escapa para el atributo.
func withChromeColor(template, color string) string {
	if color == "" {
		return template
	}
	return fmt.Sprintf(`<div style="color:%s; width:100%%;">%s</div>`, renderer.EscapeHTMLAttribute(color), template)
}
