// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package data

import (
	"fmt"
	"html"
	htmltemplate "html/template"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/labels"
	"go.ziradocs.com/core/v2/layouts"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
	"go.ziradocs.com/slidelang/v2/internal/generator/config"
)

// ProcessVariables es un wrapper para el renderer compartido
// Mantiene compatibilidad con código existente
func ProcessVariables(text string, variables map[string]interface{}) string {
	return renderer.ProcessVariables(text, variables)
}

// slideHeaderLine devuelve un campo de una línea del encabezado del slide
// (title, heading, subtitle, kicker) como texto plano y como HTML inline.
//
// El HTML es el Markdown inline de una línea con las {{variables}} ya
// sustituidas y todo saneado: ProcessInlineMarkdownSecureLine sobre
// ProcessVariables, el mismo orden que un encabezado `##`. Es la misma
// composición que renderer.BlockTitleHTML usa para el titleHTML del AST sin
// código literal (lo fija TestBlockTitleHTML_MatchesSlidelangComposition en
// core); se arma acá con funciones que ya existen en el core fijado para que
// slidelang compile igual con y sin el workspace.
//
// El texto plano es ese HTML sin etiquetas y con las entidades deshechas: lo
// que va en `data-slide-title` y en el índice del JSON embebido, donde las
// marcas `**` o una etiqueta no significan nada. html/template lo escapa al
// escribirlo.
func slideHeaderLine(text string, variables map[string]interface{}) (string, htmltemplate.HTML) {
	if text == "" {
		return "", ""
	}
	inline := renderer.ProcessInlineMarkdownSecureLine(ProcessVariables(text, variables))
	return inlineHTMLText(inline), htmltemplate.HTML(inline)
}

// inlineTagPattern empareja una etiqueta del HTML inline saneado. Ahí un ">"
// dentro de un atributo siempre sale escapado (EscapeHTMLAttribute), así que
// una etiqueta termina en el primer ">".
var inlineTagPattern = regexp.MustCompile(`<[^>]*>`)

// inlineHTMLText convierte HTML inline saneado a su texto visible. Las
// entidades se deshacen en una sola pasada (html.UnescapeString), como las
// lee el navegador: renderer.UnescapeHTML reemplaza `&amp;` antes que las
// demás y convertía en `<br>` un `&lt;br&gt;` que el autor escribió como
// texto. Una imagen inline aporta su alt, igual que la lee un lector de
// pantalla, para que un título que es solo una imagen no quede vacío.
func inlineHTMLText(s string) string {
	s = inlineImgPattern.ReplaceAllStringFunc(s, func(tag string) string {
		if m := inlineImgAltPattern.FindStringSubmatch(tag); m != nil {
			return m[1]
		}
		return ""
	})
	return html.UnescapeString(inlineTagPattern.ReplaceAllString(s, ""))
}

// inlineImgPattern empareja un <img> del HTML inline saneado e
// inlineImgAltPattern su alt, que sale escapado (sin comillas sueltas
// adentro), así que termina en la siguiente comilla.
var (
	inlineImgPattern    = regexp.MustCompile(`<img\b[^>]*>`)
	inlineImgAltPattern = regexp.MustCompile(`\salt="([^"]*)"`)
)

// BuildVariables ensambla el mapa de sustitución {{variable}} a partir del
// FrontMatter de un AST: los built-ins documentados title/author/date/theme,
// seguidos de las variables personalizadas del usuario (que pueden
// sobrescribir un built-in con el mismo nombre). Reusado tanto por el
// generador de slides (PrepareTemplateDataWithTheme) como por --format json
// (generateJSON), para que ambas salidas expongan exactamente el mismo
// conjunto de placeholders (issue #64). Delega en ast.FrontMatterNode.
// BuildVariables (core), que doclang's renderer/document_html.go
// también usa, para que ambos DSLs expongan el mismo conjunto de built-ins
// (issue #81). Retorna nil si el AST no tiene FrontMatter.
func BuildVariables(astNode *ast.AST) map[string]interface{} {
	return astNode.FrontMatter.BuildVariables()
}

// ProcessPageNumberFormat procesa el formato de números de página con variables dinámicas
func ProcessPageNumberFormat(format string, currentPage, totalPages int, variables map[string]interface{}) string {
	if format == "" {
		return ""
	}

	// Crear mapa de variables dinámicas específicas para números de página
	pageVariables := make(map[string]interface{})

	// Copiar variables existentes
	for k, v := range variables {
		pageVariables[k] = v
	}

	// Agregar variables dinámicas de numeración
	pageVariables["current"] = currentPage
	pageVariables["total"] = totalPages

	// Procesar variables usando la función existente
	return ProcessVariables(format, pageVariables)
}

// PrepareTemplateData convierte el AST a datos para el template
func PrepareTemplateData(astNode *ast.AST, log util.Logger) PresentationData {
	return PrepareTemplateDataWithTheme(astNode, "default", log)
}

// PrepareTemplateDataWithTheme convierte el AST a datos para el template con tema
// específico, en modo browser (rendering client-side). Punto de entrada histórico;
// los callers que necesiten pre-render offline usan PrepareTemplateDataWithRenderMode.
func PrepareTemplateDataWithTheme(astNode *ast.AST, themeName string, log util.Logger) PresentationData {
	// Modo browser: RenderElementToHTML nunca toca un fetcher para ninguno de
	// sus branches "browser", así que un RenderContext default (todo en
	// "browser", sin fetchers) es válido acá — no hace falta que el caller
	// arme uno.
	return PrepareTemplateDataWithRenderMode(astNode, themeName, "browser", log, renderer.NewDefaultRenderContext())
}

// PrepareTemplateDataWithRenderMode es como PrepareTemplateDataWithTheme pero con
// un modo de rendering (issue #92). En modos offline, mermaid/chart/map se
// pre-renderizan vía renderer.RenderElementToHTML (a la que se le pasa ctx
// explícitamente, issue #134/G1a) y su HTML queda en ElementData.PreRenderedHTML;
// además se omite la metadata client-side (Charts/Diagrams/Maps), que solo
// alimenta el JS que ya no se carga en offline.

// offlineElementClassReplacer namespacea las clases que
// renderer.RenderElementToHTML (core) emite para mermaid/chart/map
// en modo offline (issue #123): esas clases no llevan el prefijo
// "slidelang-" que usa el resto de este generador (son las mismas que usa
// doclang, que no namespacea nada), así que sin esto un estilo futuro
// dirigido a ".slidelang-chart-wrapper"/etc nunca alcanzaría el HTML
// pre-renderizado offline, aunque el nombre de clase sugiera que sí.
//
// Construido A PARTIR de renderer.OfflineElementClasses (fuente única en
// core, junto a las funciones que realmente emiten estas clases)
// en vez de hand-copiar la lista acá: una copia hand-copied anterior ya
// divergió una vez (2 de ~13 entradas faltantes — las variantes
// chart-inline/map-inline —, encontrado en code-review de este mismo PR).
var offlineElementClassReplacer = buildOfflineElementClassReplacer()

func buildOfflineElementClassReplacer() *strings.Replacer {
	pairs := make([]string, 0, len(renderer.OfflineElementClasses)*2)
	for _, classes := range renderer.OfflineElementClasses {
		namespaced := namespaceClassTokens(classes)
		pairs = append(pairs, `class="`+classes+`"`, `class="`+namespaced+`"`)
	}
	return strings.NewReplacer(pairs...)
}

// namespaceClassTokens agrega el prefijo "slidelang-" a cada clase de un
// valor de atributo class (que puede traer más de una separada por espacio,
// p. ej. "chart-image chart-offline").
func namespaceClassTokens(classes string) string {
	tokens := strings.Fields(classes)
	for i, t := range tokens {
		tokens[i] = "slidelang-" + t
	}
	return strings.Join(tokens, " ")
}

// renderOfflineMath pre-renderiza una ecuación LaTeX a SVG para los modos
// offline llamando directamente a ctx.MathFetcher, con clases
// "slidelang-math-*" (issue de code-review sobre PR #56: sin esto, PDF y
// --render-mode=offline-* dejaban el LaTeX crudo sin tipografiar, porque
// buildCDNIncludes strippea el <script> de MathJax en todo modo offline sin
// importar si el elemento tiene o no una alternativa pre-renderizada).
//
// A diferencia de core/renderer/html.go's renderMathOfflineAssets/Inline,
// que en un fetcher nil o un error de fetch devuelven un <div class=
// "math-error"> visible, acá un fallo devuelve string vacío a propósito
// (hallazgo de code-review sobre PR #56): PreRenderedHTML queda "" y
// template/base.go's `{{if .PreRenderedHTML}}` cae al fallback de modo
// browser (el LaTeX crudo entre \[...\]) en vez de tratar el div de error
// como si fuera un pre-render exitoso — un fetch transitorio ya no borra la
// fuente de la ecuación del output ni deja el build en verde sin avisar
// (el fallo se loguea acá, con logger.Warn). cache deduplica llamadas
// repetidas al MISMO contenido dentro del mismo build (una ecuación
// reutilizada en N slides no dispara N fetches de 30s cada uno).
func renderOfflineMath(content, renderMode string, ctx *renderer.RenderContext, log util.Logger, cache map[string]htmltemplate.HTML) htmltemplate.HTML {
	if cached, ok := cache[content]; ok {
		return cached
	}

	var result htmltemplate.HTML
	switch {
	case ctx == nil || ctx.MathFetcher == nil:
		log.Warn("HTML: Math fetcher not configured for offline mode, showing raw LaTeX instead of a typeset equation")
	case renderMode == "offline-assets":
		relPath, err := ctx.MathFetcher.FetchAndSave(ctx.Ctx, content, filepath.Join(ctx.OutputDir, "assets"))
		if err != nil {
			log.Warn("HTML: failed to render equation offline, showing raw LaTeX instead: %v", err)
		} else {
			result = htmltemplate.HTML(fmt.Sprintf(`<img src="assets/%s" alt="Equation" class="slidelang-math-diagram slidelang-math-offline" type="image/svg+xml">`, relPath))
		}
	default:
		svg, err := ctx.MathFetcher.FetchInline(ctx.Ctx, content)
		if err != nil {
			log.Warn("HTML: failed to render equation offline, showing raw LaTeX instead: %v", err)
		} else {
			result = htmltemplate.HTML(fmt.Sprintf(`<div class="slidelang-math-diagram slidelang-math-inline">%s</div>`, svg))
		}
	}

	cache[content] = result
	return result
}

// plantUMLInlineSizeStyle limpia el "width:Npx;height:Npx;" que el propio
// servidor PlantUML incrusta en el style="..." del <svg> raíz (hallazgo de
// code-review sobre PR #56): un atributo style inline gana por especificidad
// sobre la regla CSS ".slidelang-plantuml-diagram { max-width:100%%; height:
// auto }", así que sin esto el diagrama queda con su ANCHO original
// encogido por la clase pero el ALTO fijo al original — deformado. Deja
// intacto cualquier otro par style (p. ej. "background:#FFFFFF;").
var plantUMLInlineSizeStyle = regexp.MustCompile(`(?:width|height):[0-9.]+px;\s*`)

// renderOfflinePlantUML pre-renderiza un diagrama PlantUML a SVG para los
// modos offline llamando directamente a ctx.Fetcher, con clases
// "slidelang-plantuml-*". `content` ya debe venir sanitizado por el caller
// (SanitizePlantUMLContent), igual que en el case browser de arriba. Mismo
// contrato de degradación silenciosa + log que renderOfflineMath: un fallo
// devuelve "" para que el template caiga al <object>/<img> de modo browser
// en vez de a un <div> de error que reemplazaría el diagrama por un mensaje
// permanente (issue de code-review sobre PR #56). cache deduplica fetches
// repetidos al mismo diagrama dentro del mismo build.
func renderOfflinePlantUML(content, renderMode string, ctx *renderer.RenderContext, log util.Logger, cache map[string]htmltemplate.HTML) htmltemplate.HTML {
	if cached, ok := cache[content]; ok {
		return cached
	}

	var result htmltemplate.HTML
	switch {
	case ctx == nil || ctx.Fetcher == nil:
		log.Warn("HTML: PlantUML fetcher not configured for offline mode, falling back to the remote-URL diagram")
	case renderMode == "offline-assets":
		assetPath, err := ctx.Fetcher.FetchDiagramToAssets(ctx.Ctx, content)
		if err != nil {
			log.Warn("HTML: failed to fetch PlantUML diagram offline, falling back to the remote-URL diagram: %v", err)
		} else {
			text := labels.ForLanguage(ctx.Lang)
			result = htmltemplate.HTML(fmt.Sprintf(`<img src="%s" alt="%s: PlantUML" lang="%s" class="slidelang-plantuml-diagram slidelang-plantuml-offline" type="image/svg+xml">`,
				assetPath, html.EscapeString(text.Diagram), text.Language))
		}
	default:
		svg, err := ctx.Fetcher.FetchDiagramInline(ctx.Ctx, content)
		if err != nil {
			log.Warn("HTML: failed to fetch PlantUML diagram offline, falling back to the remote-URL diagram: %v", err)
		} else {
			svg = plantUMLInlineSizeStyle.ReplaceAllString(svg, "")
			svg = strings.Replace(svg, `preserveAspectRatio="none"`, `preserveAspectRatio="xMidYMid meet"`, 1)
			svg = strings.Replace(svg, "<svg", `<svg class="slidelang-plantuml-diagram slidelang-plantuml-inline"`, 1)
			result = htmltemplate.HTML(svg)
		}
	}

	cache[content] = result
	return result
}

func PrepareTemplateDataWithRenderMode(astNode *ast.AST, themeName, renderMode string, log util.Logger, ctx *renderer.RenderContext) PresentationData {
	// `utilities` prendido no es un default de conveniencia: es lo que hacen
	// los dos callers que quedan arriba en la cadena. El del servidor de
	// preview de temas (cli/preview_theme.go) arma su TemplateBuilder con los
	// defaults —EnableUtilities: true, template/base.go— y su comando no
	// expone `--no-utilities`, así que ahí utilities.js SIEMPRE se empaqueta.
	// El camino que sí honra la opción (generator.renderHTML) entra por
	// PrepareTemplateDataWithOptions y no por acá.
	return PrepareTemplateDataWithOptions(astNode, themeName, TemplateDataOptions{
		RenderMode:       renderMode,
		UtilitiesEnabled: true,
	}, log, ctx)
}

// TemplateDataOptions son las opciones del BUILD que cambian lo que los datos
// del template pueden AFIRMAR, no lo que se renderiza.
//
// Hoy hay dos, y las dos entran por la misma puerta: un elemento se anuncia
// como interactivo solo si el bundle final trae el JS que lo engancha.
// `RenderMode` decide eso para chart y map (en offline vienen rasterizados) y
// `UtilitiesEnabled` para código, code-group y details (los engancha
// utilities.js, que `--no-utilities` no empaqueta).
type TemplateDataOptions struct {
	// RenderMode es "browser", "offline-assets" u "offline-inline".
	RenderMode string
	// UtilitiesEnabled es `!opts.NoUtilities` del generador.
	UtilitiesEnabled bool
}

// PrepareTemplateDataWithOptions es el fondo de la cadena de entrada
// (PrepareTemplateData → …WithTheme → …WithRenderMode → …WithOptions) y el
// único que ve todas las opciones del build.
func PrepareTemplateDataWithOptions(astNode *ast.AST, themeName string, opts TemplateDataOptions, log util.Logger, ctx *renderer.RenderContext) PresentationData {
	renderMode := opts.RenderMode
	offline := renderer.IsOfflineRenderMode(renderMode)
	data := PresentationData{
		HasTitle: astNode.FrontMatter != nil,
	}

	if astNode.FrontMatter != nil {
		data.Title = astNode.FrontMatter.Title
		data.Author = astNode.FrontMatter.Author
		data.Date = astNode.FrontMatter.Date
		data.Lang = astNode.FrontMatter.Lang
		data.ThemeMode = frontMatterThemeMode(astNode.FrontMatter)
	}
	if ctx == nil {
		ctx = renderer.NewDefaultRenderContext()
	}
	if ctx.Lang == "" && data.Lang != "" {
		derived := *ctx
		derived.Lang = data.Lang
		ctx = &derived
	}
	htmlLang := labels.PrimaryLanguage(data.Lang)
	if htmlLang == "" {
		htmlLang = "es"
	}

	// Obtener variables del frontmatter
	variables := BuildVariables(astNode)
	breaks := renderer.NewHardBreaks(astNode)

	// Procesar configuración de headers y footers
	if astNode.FrontMatter != nil && astNode.FrontMatter.HeaderFooter != nil {
		data.HeaderFooter = ProcessHeaderFooterConfig(astNode.FrontMatter.HeaderFooter, variables, len(astNode.ContentBlocks))
		log.Info("GEN", "🎯 Processed header/footer configuration")
	}

	// Procesar watermark (issue #179) — global, sin cascada por slide/layout,
	// así que a diferencia de header/footer no hace falta un *WatermarkData
	// propio: renderer.WatermarkHTML ya produce el fragmento final.
	if astNode.FrontMatter != nil {
		if rw, ok := renderer.ResolveWatermark(astNode.FrontMatter.Watermark, variables); ok {
			data.Watermark = htmltemplate.HTML(renderer.WatermarkHTML(rw, "slidelang-watermark"))
			log.Info("GEN", "🎯 Processed watermark configuration")
		}
	}

	// Convertir slides
	log.Info("GEN", "🎨 Converting %d slides to template data", len(astNode.ContentBlocks))

	// mathOfflineCache/plantumlOfflineCache deduplican renderOfflineMath/
	// renderOfflinePlantUML por contenido dentro de este build (issue de
	// code-review sobre PR #56): un diagrama/ecuación repetido en varios
	// slides antes disparaba un fetch de red completo por cada aparición.
	mathOfflineCache := make(map[string]htmltemplate.HTML)
	plantumlOfflineCache := make(map[string]htmltemplate.HTML)

	sectionIndexes := layouts.SectionIndexBySlide(astNode)
	// El encabezado de una lámina es de una línea: un valor con saltos va en
	// una línea, como en el PPTX y en los encabezados de los documentos.
	lineVariables := OneLineVariables(variables)
	for i, slide := range astNode.ContentBlocks {
		// Detectar elementos interactivos
		hasInteractive, interactiveElements := detectInteractiveElements(slide.Elements, offline, opts.UtilitiesEnabled)

		// Extraer presenter notes de los elementos
		notes := extractPresenterNotes(slide.Elements, variables)

		title, titleHTML := slideHeaderLine(slide.Title, lineVariables)
		heading, headingHTML := slideHeaderLine(slide.Heading, lineVariables)
		subtitle, subtitleHTML := slideHeaderLine(slide.Subtitle, lineVariables)
		kicker, kickerHTML := slideHeaderLine(slide.Kicker, lineVariables)
		slideData := SlideData{
			Type:      slide.BlockType,
			Title:     title,
			TitleHTML: titleHTML,
			// Propiedades específicas para slides tipo "title"
			Heading:           heading,
			HeadingHTML:       headingHTML,
			Subtitle:          subtitle,
			SubtitleHTML:      subtitleHTML,
			Kicker:            kicker,
			KickerHTML:        kickerHTML,
			Logo:              slide.Logo,
			IsTitle:           config.IsSlideTitle(slide.BlockType),
			IsContent:         config.IsSlideContent(slide.BlockType),
			ChromeClassType:   config.ChromeClassType(slide.BlockType),
			UsesContentChrome: config.UsesContentChrome(slide.BlockType),
			LayoutColumns:     layoutColumns(slide.LayoutConfig),
			LayoutAlign:       layoutAlign(slide.LayoutConfig),
			// Numeración del slide
			SlideNumber: i + 1,

			// NUEVOS CAMPOS PARA VISUALIZADOR AVANZADO
			Duration:            estimateSlideDuration(slide),
			Transition:          determineTransition(slide, i),
			HasInteractive:      hasInteractive,
			InteractiveElements: interactiveElements,
			Notes:               notes,
		}
		if i < len(sectionIndexes) && sectionIndexes[i] >= 0 {
			sectionIndex := sectionIndexes[i]
			slideData.SectionIndex = &sectionIndex
		}
		slideData.Background = slideBackground(slide, variables, ctx)
		slideData.DisplayTitle = displayTitle(slideData)

		// Procesar numeración de páginas para este slide
		if data.HeaderFooter != nil {
			slideData.DisplayNumber, slideData.ShowPageNumber = calculateSlideNumbering(
				slideData.SlideNumber,
				slideData.Type,
				data.HeaderFooter,
				len(astNode.ContentBlocks),
			)
		}

		// Procesar overrides específicos del slide
		if slide.HeaderFooterOverride != nil {
			slideData.HeaderFooterOverride = ProcessSlideHeaderFooterOverride(slide.HeaderFooterOverride, variables)
		}
		// pendingModifierClasses acumula las clases CSS de una directiva
		// modificadora (issue #72, ver directiveModifierClasses) para
		// adjuntarlas al elemento REAL siguiente, en vez de colgarlas del
		// <div> vacío de la propia directiva.
		var pendingModifierClasses []string

		// Convertir elementos (excluyendo presenter notes que ya se extrajeron)
		for j, element := range slide.Elements {
			// Skip presenter notes elements since they're now in the Notes field
			if directive, ok := element.(*ast.DirectiveNode); ok {
				// Son metadatos del slide, no elementos visibles. @background se
				// resolvió arriba; @reveal está retirado y el parser ya lo reportó.
				if directive.Name == "background" || directive.Name == "reveal" {
					continue
				}
				if directive.Name == "notes" || directive.Name == "notes:" {
					continue
				}
				if classes, isModifier := directiveModifierClasses(directive); isModifier {
					pendingModifierClasses = append(pendingModifierClasses, classes...)
					continue
				}
			}

			// El generador baja los encabezados tipados antes de llegar acá (ver
			// GenerateWithOptions); si alguien llama directo con el AST tipado,
			// se baja aquí para que la plantilla siga viendo un "text".
			if heading, ok := element.(*ast.HeadingElement); ok {
				element = renderer.LegacyHeadingElement(heading)
			}

			elementData := convertElement(element, i, generateElementID(element, i, j), variables, breaks, offline, renderMode, htmlLang, ctx, log, mathOfflineCache, plantumlOfflineCache)

			// Adjuntar las clases acumuladas de cualquier directiva
			// modificadora que precedió a este elemento (issue #72) — se
			// aplica sin importar el tipo (incluida otra directiva
			// standalone como timer/transition, si es lo que sigue).
			if len(pendingModifierClasses) > 0 {
				elementData.CSSClasses = append(elementData.CSSClasses, pendingModifierClasses...)
				pendingModifierClasses = nil
			}

			if elementData.ImageBleed {
				// Una bleed no puede quedarse dentro del flujo del cuerpo: su
				// porcentaje de alto se resolvería contra un contenedor auto y
				// nunca alcanzaría el canvas. El template la emite como capa
				// directa, detrás de título/subtítulo y elementos (#347).
				slideData.BleedImages = append(slideData.BleedImages, elementData)
				if elementData.Caption != "" {
					slideData.BleedCaptions = append(slideData.BleedCaptions, elementData.Caption)
				}
				continue
			}
			slideData.Elements = append(slideData.Elements, elementData)
		}

		// Una directiva modificadora al FINAL del slide no tiene a quién
		// atarse — se descarta, pero no en silencio (issue #72): mismo
		// criterio de nunca-silenciar que ya aplica --format pptx.
		if len(pendingModifierClasses) > 0 {
			log.Warn("Slide %d: modifier directive class(es) %v have no following element to attach to and were discarded", i+1, pendingModifierClasses)
		}

		data.ContentBlocks = append(data.ContentBlocks, slideData)
	}

	// NUEVOS CAMPOS PARA VISUALIZADOR AVANZADO
	totalSlides := len(astNode.ContentBlocks)
	features := generateFeaturesSummary(astNode.ContentBlocks)
	requiredLibraries := getRequiredLibraries(astNode.ContentBlocks)

	// En modos offline, mermaid/chart/map se hornean como <img>/SVG y no hay
	// render client-side; el blob de metadata (Charts/Diagrams/Maps) queda vacío
	// (se omite más abajo). Para que el blob no quede internamente inconsistente
	// (flags/librerías "presentes" pero arrays vacíos), se apagan las flags
	// client-side y se quitan sus librerías CDN, coherente con que el HTML ya no
	// carga esas librerías (issue #92). HasCode/HasQuotes/HasNotes se conservan.
	if offline {
		if features != nil {
			features.HasMermaid = false
			features.HasCharts = false
			features.HasMaps = false
		}
		requiredLibraries = removeInteractiveLibraries(requiredLibraries)
	}

	// Actualizar campos del visualizador avanzado
	data.Version = "2.0.0"
	data.TotalSlides = totalSlides
	data.EstimatedDuration = calculateTotalDuration(data.ContentBlocks)
	data.Features = features
	data.RequiredLibraries = requiredLibraries
	data.Theme = themeName

	// La metadata client-side (Charts/Diagrams/Maps) alimenta el JS que lee el
	// blob <script id="slidelang-metadata"> y renderiza contra los CDNs. En modos
	// offline ese JS no se carga (el contenido ya viene pre-renderizado en
	// PreRenderedHTML), así que se omite para no dejar un blob muerto (issue #92).
	if !offline {
		// Generar metadata de charts para JavaScript rendering
		data.Charts = generateChartsMetadata(astNode.ContentBlocks, variables, log)

		// Generar metadata de mermaid para JavaScript rendering
		data.Diagrams = generateMermaidMetadata(astNode.ContentBlocks, variables, log)

		// Generar metadata de maps para JavaScript rendering
		data.Maps = generateMapsMetadata(astNode.ContentBlocks, variables)
	}

	log.Info("GEN", "✅ Template data prepared successfully (%d slides, theme: %s)", len(data.ContentBlocks), themeName)
	return data
}

// convertElement convierte UN elemento (de un slide o de una columna
// tipada de un GridElement, issue #373) a ElementData: el switch por tipo
// que antes vivia inline en el loop principal de PrepareTemplateDataWithOptions.
// No hace nada que dependa de la POSICION del elemento dentro del slide (las
// clases de una directiva modificadora, promover un ImageBleed a capa del
// slide): eso lo decide cada caller segun si el elemento es de primer nivel
// o esta dentro de una columna (ver convertColumns).
func convertElement(element ast.Element, slideIndex int, elementID string, variables map[string]interface{}, breaks renderer.HardBreaks, offline bool, renderMode, htmlLang string, ctx *renderer.RenderContext, log util.Logger, mathOfflineCache, plantumlOfflineCache map[string]htmltemplate.HTML) ElementData {
	elementData := ElementData{
		Type: string(element.GetType()),
		// NUEVOS CAMPOS PARA VISUALIZADOR AVANZADO
		ElementID:  elementID,
		SlideIndex: slideIndex,
	}

	var responses *int
	text := labels.ForLanguage(ctx.Lang)
	switch elem := element.(type) {
	case *ast.TextElement:
		if elem.IsRawHTML {
			// Encabezado de subsección (issue #194): el Content ya
			// es el <hN id> que armó el parser, HTML de confianza.
			// renderer.HeadingContentHTML lo vuelve a armar desde la
			// fuente con las {{variables}} sustituidas antes del
			// Markdown inline, igual que un párrafo, también cuando
			// xref reescribió un \ref del encabezado; sin fuente,
			// sustituye sobre el HTML sin entrar a las etiquetas.
			elementData.HeadingHTML = htmltemplate.HTML(renderer.HeadingContentHTML(elem, variables))
			elementData.HeadingLevel = elem.Level
			break
		}
		elementData.Content = ProcessVariables(elem.Content, variables)
		elementData.BreakHTML = paragraphBreakHTML(elem.Content, variables, breaks, renderer.ProcessInlineMarkdownSecureMultiline)
	case *ast.CodeElement:
		elementData.Content = ProcessVariables(elem.Content, variables)
		elementData.Language = elem.Language
		elementData.CodeFilename = elem.Filename
	case *ast.ImageElement:
		source := ProcessVariables(elem.Source, variables)
		// Validar el esquema para prevenir javascript: y data: URIs
		// peligrosas. NO se escapa aquí: el template ahora es
		// html/template, que aplica su propio escape de atributo/URL
		// al interpolar — escapar dos veces rompería query strings
		// (ver docs/SECURITY_AUDIT_2026-07.md, CR-4).
		// Si el esquema es peligroso, Source queda vacío: html/template
		// también rechazaría por su cuenta un data: URI de placeholder
		// (su propio filtro de URL no distingue "confiable" de
		// "atacante" en un string plano), así que el template renderiza
		// un aviso en vez de un <img> cuando Source == "".
		elementData.Source = renderer.ValidateURLScheme(source)
		if elementData.Source == "" {
			elementData.UnavailableLabel = text.Unavailable.Image
		}
		// InlinedSource (issue #167): --format pdf inyecta el HTML
		// final en about:blank, sin base URL contra la cual una
		// <img src="ruta/relativa"> resuelva — TryInlineLocalImage
		// lee el archivo del disco (confinado a ctx.AssetRoot) y lo
		// devuelve como data: URI. Solo aplica bajo
		// ctx.ImageMode == "offline-inline" (pdf.go lo fuerza
		// siempre); en cualquier otro modo ok es false y el template
		// cae a Source sin cambio de comportamiento. Se intenta
		// sobre el `source` YA procesado por variables pero SIN
		// pasar por ValidateURLScheme — TryInlineLocalImage hace su
		// propio chequeo de esquema (url.Parse) antes de tocar el
		// filesystem, así que no depende del resultado de la línea
		// de arriba.
		if inlined, ok := renderer.TryInlineLocalImage(source, ctx); ok {
			elementData.InlinedSource = htmltemplate.URL(inlined)
		}
		// SkipLazyLoad: independiente de si esta imagen puntual se
		// inlineó (arriba) — una imagen REMOTA bajo offline-inline
		// tiene el mismo problema de carga diferida que nunca
		// dispara sin scroll real, ver el comentario del campo en
		// types.go.
		elementData.SkipLazyLoad = ctx != nil && ctx.ImageMode == "offline-inline"
		// Alt/Caption: sin pre-escapar, por la misma razón que Source.
		elementData.Alt = ProcessVariables(elem.Alt, variables)
		// El título (image-title-v1) se lee con una aserción de interfaz
		// para seguir compilando contra un core que no lo tiene.
		if t, ok := any(elem).(interface{ ImageTitle() string }); ok {
			elementData.ImageTitle = ProcessVariables(t.ImageTitle(), variables)
		}
		elementData.Caption = ProcessVariables(elem.Caption, variables)
		elementData.Context = string(elem.Context)
		elementData.ImageFit = elem.Fit
		elementData.ImageFocus = elem.Focus
		elementData.ImageBleed = elem.Bleed
	case *ast.PointsElement:
		elementData.Items = convertPointItems(elem.Items, variables, breaks)
		fillSubListKind(elementData.Items, elem.ListType)
		elementData.ListType = elem.ListType
		elementData.TypedList = convertedTypedPoints(elementData.Items)
	case *ast.TableElement:
		// Process headers with variables and markdown formatting
		processedHeaders := make([]string, len(elem.Headers))
		for i, header := range elem.Headers {
			processedHeaders[i] = ProcessTextWithVariablesAndMarkdown(header, variables)
		}
		elementData.Headers = processedHeaders

		// Process rows with variables and markdown formatting
		processedRows := make([][]string, len(elem.Rows))
		for i, row := range elem.Rows {
			processedRow := make([]string, len(row))
			for j, cell := range row {
				processedRow[j] = ProcessTextWithVariablesAndMarkdown(cell, variables)
			}
			processedRows[i] = processedRow
		}
		elementData.Rows = processedRows
		elementData.Caption = ProcessVariables(elem.Caption, variables)
		// Cells (issue #20) solo se puebla cuando dice algo que
		// Headers/Rows no dice ya — todo TableElement.Cells viene
		// poblado (DeriveCellsFromFlat para el caso simple, ver
		// core/ast/table_cells.go), así que sin este gate CADA
		// tabla — incluso una sin ningún merge — activaría el
		// branch "Cells" del template en vez del Headers/Rows de
		// siempre, cambiando el HTML de toda tabla existente.
		if tableUsesCellStructure(elem) {
			elementData.Cells = ConvertTableCellsWithVariables(elem.Cells, variables)
			elementData.CellsLeadIsHeader = cellsLeadIsHeader(elem.Cells)
		}
	case *ast.MediaElement:
		// Mismo patrón que ImageElement arriba: ValidateURLScheme
		// bloquea javascript:/data: peligrosos sin pre-escapar (lo
		// hace html/template al interpolar); Source vacío es la
		// señal que el template usa para mostrar el aviso en vez
		// de un <video>/<audio>.
		source := ProcessVariables(elem.Source, variables)
		elementData.Source = renderer.ValidateURLScheme(source)
		if elementData.Source == "" {
			mediaType := text.Media.Type(elem.MediaType)
			if strings.TrimSpace(source) == "" {
				elementData.UnavailableLabel = fmt.Sprintf(text.Media.MissingSource, mediaType)
			} else {
				elementData.UnavailableLabel = fmt.Sprintf(text.Media.BlockedSource, mediaType)
			}
		}
		// InlinedSource (issue #181, el equivalente de #167 para
		// <video>/<audio>): mismo razonamiento que ImageElement
		// arriba — bajo offline-inline no hay base URL contra la
		// cual una fuente relativa resuelva. TryInlineLocalMedia
		// hace su propio chequeo de esquema, así que no depende de
		// ValidateURLScheme.
		if inlined, ok := renderer.TryInlineLocalMedia(source, ctx); ok {
			elementData.InlinedSource = htmltemplate.URL(inlined)
		}
		elementData.MediaType = elem.MediaType
		elementData.Autoplay = elem.Autoplay
		elementData.Controls = elem.Controls
		elementData.Loop = elem.Loop
		elementData.Muted = elem.Muted
		if elem.Poster != "" {
			poster := ProcessVariables(elem.Poster, variables)
			elementData.Poster = renderer.ValidateURLScheme(poster)
			if inlined, ok := renderer.TryInlineLocalImage(poster, ctx); ok {
				elementData.InlinedPoster = htmltemplate.URL(inlined)
			}
		}
		elementData.Caption = ProcessVariables(elem.Caption, variables)
	case *ast.SpecialBlockElement:
		elementData.BlockType = elem.BlockType
		elementData.Title = ProcessVariables(elem.Title, variables)
		elementData.Content = ProcessVariables(elem.Content, variables)
		elementData.Icon = elem.Icon
	case *ast.CodeGroupElement:
		elementData.CodeBlocks = ConvertCodeBlocksWithVariables(elem.CodeBlocks, variables)
	case *ast.MermaidElement:
		elementData.FigureLabel = text.Diagram + ": " + elem.DiagramType
		elementData.DiagramType = elem.DiagramType
		elementData.Content = renderer.PrepareMermaidContent(ProcessVariables(elem.Content, variables), elem.DiagramType)
		elementData.Title = ProcessVariables(elem.Title, variables)
	case *ast.PlantUMLElement:
		elementData.FigureLabel = text.Diagram + ": PlantUML"
		// Issue #38. Reusa el sanitizador + los encoders de URL
		// exportados de core (los mismos que
		// core/renderer/html.go's renderPlantUMLElement usa) en vez
		// de re-derivar a mano el request al servidor PlantUML —
		// pero renderiza vía el template/CSS propio de slidelang,
		// NO delegando el <div> completo de core: el modo browser
		// de core incluye un spinner de carga cuyo JS de
		// limpieza (marcar .loaded) vive en
		// core/renderer/document_html.go, exclusivo del documento
		// HTML de doclang — reusar ese HTML tal cual dejaría un
		// spinner sin nada que jamás lo oculte. Estos dos campos
		// (SVGURL/PNGURL) alimentan el <object>/<img> de MODO
		// BROWSER (template/base.go); en modos offline SÍ hay un
		// camino propio (renderOfflinePlantUML más abajo en este
		// archivo, issue de code-review sobre PR #56), que el
		// template prefiere vía PreRenderedHTML cuando está seteado.
		content := renderer.SanitizePlantUMLContent(ProcessVariables(elem.Content, variables))
		elementData.DiagramType = elem.DiagramType
		elementData.Title = ProcessVariables(elem.Title, variables)
		elementData.PlantUMLSVGURL = renderer.GeneratePlantUMLSVGURL(content, "")
		elementData.PlantUMLPNGURL = renderer.GeneratePlantUMLPNGURL(content, "")
	case *ast.MathElement:
		// Issue #38. Content es LaTeX crudo (core/ast/nodes.go) —
		// NO se procesa con ProcessVariables como un Content de
		// prosa, mismo criterio que MermaidElement.Content arriba.
		// El template interpola {{.Content}} en un nodo de texto de
		// html/template, cuyo auto-escaping estructural cumple la
		// misma garantía que core/renderer/math_html.go's
		// BuildMathDiv impone con su llamada explícita a
		// EscapeHTML (issue #73) — la diferencia es que acá lo
		// garantiza el motor de templates en sí, no una llamada que
		// un futuro edit podría olvidar.
		elementData.Content = elem.Content
		elementData.MathLabel = elem.Label
		elementData.MathNumber = elem.Number
		elementData.Caption = ProcessVariables(elem.Caption, variables)
	case *ast.ChartElement:
		elementData.FigureLabel = text.Chart
		elementData.ChartType = elem.ChartType
		elementData.SeriesTypes = elem.SeriesTypes
		elementData.ChartData = elem.Data
		elementData.Series = ProcessStringArray(elem.Series, variables)
		elementData.Labels = ProcessStringArray(elem.Labels, variables)
		elementData.Options = elem.Options
		elementData.Title = ProcessVariables(elem.Title, variables)
		elementData.IsJSONMode = elem.IsJSONMode
	case *ast.MapElement:
		elementData.FigureLabel = text.MapTitle()
		elementData.MapType = elem.MapType
		elementData.Markers = ConvertMapMarkersWithVariables(elem.Markers, variables)
		elementData.Heatmap = elem.Heatmap
		elementData.Zoom = elem.Zoom
		elementData.Title = ProcessVariables(elem.Title, variables)
		elementData.MapOptions = ProcessMapOptions(elem.Options, variables)
	case *ast.QuoteElement:
		elementData.Content = ProcessVariables(elem.Content, variables)
		elementData.Author = ProcessVariables(elem.Author, variables)
		elementData.Source = ProcessVariables(elem.Source, variables)
	case *ast.QuizElement:
		elementData.Question = ProcessVariables(elem.Question, variables)
		elementData.QuizOptions = processVariablesInSlice(elem.Options, variables)
		elementData.QuizAnswer = elem.Answer
		elementData.QuizExplanation = ProcessVariables(elem.Explanation, variables)
		elementData.QuizResults = quizResultLabels(elem.Results, len(elem.Options))
		responses = elem.Responses

	case *ast.PollElement:
		elementData.Question = ProcessVariables(elem.Question, variables)
		elementData.QuizOptions = processVariablesInSlice(elem.Options, variables)
		elementData.QuizMultiple = elem.Multiple
		elementData.QuizResults = quizResultLabels(elem.Results, len(elem.Options))
		responses = elem.Responses
	case *ast.MetricElement:
		elementData.MetricLabel = ProcessVariables(elem.Label, variables)
		elementData.MetricValue = ProcessVariables(elem.Value, variables)
		elementData.MetricDelta = ProcessVariables(elem.Delta, variables)
		elementData.MetricTrend = elem.Trend
		elementData.MetricCaption = ProcessVariables(elem.Caption, variables)

	case *ast.ChecklistElement:
		elementData.ChecklistItems = ConvertChecklistItemsWithVariables(elem.Items, variables)
	case *ast.GridElement:
		elementData.Content = ProcessVariables(elem.Content, variables)
		elementData.Columns = convertColumns(elem.Columns, slideIndex, elementID, variables, breaks, offline, renderMode, htmlLang, ctx, log, mathOfflineCache, plantumlOfflineCache)
	case *ast.ColumnElement:
		elementData.Content = ProcessVariables(elem.Content, variables)
	case *ast.DirectiveNode:
		elementData.Content = elem.Name

		// Aplicar parámetros de directiva
		elementData.DirectiveName = elem.Name
		elementData.DirectiveParams = elem.Parameters

		// Configurar clases CSS basadas en el tipo de directiva.
		// No incluir "directive" aquí: el template ya tiene la clase
		// estática "slidelang-directive" hardcodeada, así que
		// agregarla también vía CSSClasses duplicaba la clase.
		elementData.CSSClasses = []string{"directive-" + elem.Name}

		// Configuraciones específicas por tipo de directiva.
		// timer/transition llegan acá con un nombre reconocido; las
		// 13 directivas modificadoras (issue #72) se interceptan
		// más arriba, antes de construir elementData (ver
		// directiveModifierClasses), y nunca alcanzan este switch.
		// auto-play NO es modificadora (ver el doc-comment de
		// directiveModifierClasses) y cae al default de abajo,
		// donde conserva su Title genérico -- su único consumidor
		// real es el data-directive/data-interval que ya emite el
		// template genérico vía directiveDataAttrs.
		switch elem.Name {
		case "timer":
			elementData.Title = "Timer"
			if duration, ok := elem.Parameters["duration"]; ok {
				elementData.Content = duration.(string)
			}
			elementData.CSSClasses = append(elementData.CSSClasses, "slide-timer")

		case "transition":
			elementData.Title = "Transition"
			if transType, ok := elem.Parameters["type"]; ok {
				elementData.CSSClasses = append(elementData.CSSClasses, "transition-"+transType.(string))
			}

		default:
			// Directiva genérica (nombre desconocido)
			elementData.Title = "Directive: " + elem.Name
		}
	default:
		log.Warn("Unknown element type: %T", element)
	}

	// En modos offline, pre-renderizar mermaid/chart/map vía el pipeline
	// compartido de core (issue #92). RenderElementToHTML despacha según
	// ctx (offline-assets → <img src="assets/...">, offline-inline →
	// SVG/data-URI inline), pasado explícitamente por el caller en vez de
	// leído de un global (issue #134/G1a). El HTML se inyecta DENTRO del
	// placeholder del template (que conserva role="img" + aria).
	//
	// Se pasa una copia del elemento con Title vacío: RenderElementToHTML
	// emite su propio <div class="*-title"> si el elemento tiene título, lo
	// que duplicaría el <h2> que el template de slidelang ya renderiza. El
	// <h2> de slidelang gana (es un heading real con id, mejor para el
	// outline de accesibilidad; ver #14).
	//
	// Nota sobre sustitución de {{variables}} en el path offline: mermaid y
	// map ya la aplican DENTRO de RenderElementToHTML usando el parámetro
	// `variables` que se les pasa (renderMermaidElement hace
	// ProcessVariables(elem.Content,...), buildMapConfig hace
	// ProcessVariablesSecure en cada marker.Label/Details) — no requieren
	// nada especial aquí. Chart es la excepción: su export offline
	// (GenerateChartConfigForExport/WithMode) construye el config
	// Chart.js SOLO desde el elemento, sin recibir `variables` en
	// absoluto, a diferencia del path browser (ConvertChartElementToChartJS
	// SÍ sustituye Labels/Series vía ProcessStringArray). Sin esto, un
	// chart con labels: ["{{quarter}}"] mostraría el placeholder literal
	// en el PNG/WebP offline en vez del valor sustituido (review de PR
	// #122). Se sustituye aquí, antes de RenderElementToHTML, reusando el
	// mismo helper que ya usa el path browser.
	if offline {
		var offlineElem ast.Element
		switch e := element.(type) {
		case *ast.MermaidElement:
			cp := *e
			cp.Title = ""
			offlineElem = &cp
		case *ast.ChartElement:
			cp := *e
			cp.Title = ""
			cp.Labels = ProcessStringArray(e.Labels, variables)
			cp.Series = ProcessStringArray(e.Series, variables)
			offlineElem = &cp
		case *ast.MapElement:
			cp := *e
			cp.Title = ""
			offlineElem = &cp
		case *ast.PlantUMLElement:
			// PlantUML/Math (issue #38, hallazgo de code-review sobre
			// PR #56) NO pasan por RenderElementToHTML como
			// mermaid/chart/map arriba: ese camino emitiría el
			// <div class="plantuml-container"> de core, con su propio
			// loader/spinner cuyo JS de limpieza es exclusivo del
			// documento HTML de doclang (mismo motivo, ver el
			// comentario del case *ast.PlantUMLElement más arriba en
			// este archivo). Se llama al fetcher directamente y se
			// arma el wrapper con las clases slidelang- propias, sin
			// tocar renderer.OfflineElementClasses en core.
			content := renderer.SanitizePlantUMLContent(ProcessVariables(e.Content, variables))
			elementData.PreRenderedHTML = renderOfflinePlantUML(content, renderMode, ctx, log, plantumlOfflineCache)
		case *ast.MathElement:
			// Content es LaTeX crudo — no se procesa con
			// ProcessVariables, mismo criterio que el case de arriba
			// (browser) y que MermaidElement.Content.
			elementData.PreRenderedHTML = renderOfflineMath(e.Content, renderMode, ctx, log, mathOfflineCache)
		}
		if offlineElem != nil {
			elementData.PreRenderedHTML = htmltemplate.HTML(
				offlineElementClassReplacer.Replace(renderer.RenderElementToHTML(offlineElem, variables, ctx)))
		}
	}

	elementData.LabelAnchor, elementData.HasLabelAnchor = labelAnchor(element)
	if responses != nil {
		elementData.QuizResponses = text.ResponseCount(responses)
		if text.Language != htmlLang {
			elementData.QuizResponsesLang = text.Language
		}
	}
	if elementData.FigureLabel != "" && text.Language != htmlLang {
		elementData.FigureLabelLang = text.Language
	}
	if elementData.UnavailableLabel != "" && text.Language != htmlLang {
		elementData.UnavailableLabelLang = text.Language
	}
	return elementData
}

// labelAnchor es el id de un objeto que xref numeró (una figura, una tabla o
// una ecuación con label:), con la misma condición que el HTML de
// documentos (core/renderer/html.go): label no vacío y número asignado. Un
// label sin caracteres para un id (label: 日本) no da id: sin él no hay a
// dónde llegar, igual que con un id vacío.
func labelAnchor(element ast.Element) (string, bool) {
	var label string
	var number int
	switch e := element.(type) {
	case *ast.ImageElement:
		label, number = e.Label, e.Number
	case *ast.TableElement:
		label, number = e.Label, e.Number
	case *ast.MathElement:
		label, number = e.Label, e.Number
	default:
		return "", false
	}
	if label == "" || number <= 0 {
		return "", false
	}
	id := xref.AnchorID(label)
	return id, id != ""
}

// DropLabelAnchors le quita el id de etiqueta a cada objeto cuyo id es uno
// que el visor usa para sí mismo (reserved): el visor lo necesita para
// funcionar, así que gana él, y el linter avisa de la etiqueta. Recorre las
// láminas, sus capas bleed y las columnas tipadas, a cualquier profundidad.
func (p *PresentationData) DropLabelAnchors(reserved func(id string) bool) {
	var drop func([]ElementData)
	drop = func(elements []ElementData) {
		for i := range elements {
			e := &elements[i]
			if e.HasLabelAnchor && reserved(e.LabelAnchor) {
				e.LabelAnchor, e.HasLabelAnchor = "", false
			}
			for j := range e.Columns {
				drop(e.Columns[j].Elements)
			}
		}
	}
	for i := range p.ContentBlocks {
		drop(p.ContentBlocks[i].Elements)
		drop(p.ContentBlocks[i].BleedImages)
	}
}

// nestedElementID construye el ID de un elemento anidado en una columna
// tipada de un GridElement (issue #373) a partir del ID del grid y la
// posición columna/elemento. Lo usan tanto convertColumns (para
// ElementData.ElementID, que el template usa en los id= del HTML) como
// walkSlideElementsWithIDs (para que los generadores de metadata de
// chart/mermaid/map emparejen el MISMO id vía el id del canvas/diagrama) —
// si alguna vez divergieran, un chart dentro de una columna tendría un
// <canvas id="..."> sin su configuración Chart.js, o viceversa.
func nestedElementID(gridElementID string, columnIndex, nestedIndex int) string {
	return fmt.Sprintf("%s-c%d-%d", gridElementID, columnIndex, nestedIndex)
}

// convertColumns convierte las columnas de un GridElement a datos de
// template (issue #373). Una columna cruda (Content, sin Elements) se
// comporta EXACTAMENTE igual que antes de este cambio: solo se procesan sus
// variables, dejando ColumnData.Elements en nil (el template sigue
// distinguiendo por longitud del slice, nunca por si Content está vacío,
// para que una columna tipada sin ningún elemento de salida visible no se
// confunda con una cruda vacía). Una columna tipada (Elements, Content
// vacío) convierte cada elemento anidado con el mismo pipeline que un
// elemento de slide (convertElement), para que un chart/mermaid/map/etc.
// dentro de una columna cargue su propio CSS/JS (ver walkSlideElementsWithIDs
// y html_modular.go, que recorren GridElement.Columns[*].Elements con el
// mismo esquema de ID que nestedElementID define acá).
//
// Directivas dentro de una columna: @background/@reveal/@notes son
// metadatos DEL SLIDE (fondo, modo presentador, notas), no de una columna
// aislada, así que se descartan en silencio, igual que el loop de
// slide.Elements. Una directiva modificadora (float-left, etc.) se acumula
// POR COLUMNA, nunca entre columnas: una columna no hereda la clase
// pendiente de la columna anterior, y una modificadora al final de la
// columna sin elemento siguiente se descarta con el mismo aviso que al
// final de un slide.
//
// Un ImageBleed dentro de una columna NO se iza a slideData.BleedImages: una
// bleed es una capa que ocupa el slide completo (ver el comentario del campo
// en types.go), algo sin sentido dentro del ancho acotado de una columna de
// grid. Queda en línea, como cualquier otra imagen — decisión explícita,
// no un descuido.
func convertColumns(columns []ast.ColumnElement, slideIndex int, gridElementID string, variables map[string]interface{}, breaks renderer.HardBreaks, offline bool, renderMode, htmlLang string, ctx *renderer.RenderContext, log util.Logger, mathOfflineCache, plantumlOfflineCache map[string]htmltemplate.HTML) []ColumnData {
	var result []ColumnData
	for colIndex, column := range columns {
		columnData := ColumnData{
			Content: ProcessVariables(column.Content, variables),
		}
		if len(column.Elements) > 0 {
			var pendingModifierClasses []string
			for nestedIndex, nested := range column.Elements {
				if directive, ok := nested.(*ast.DirectiveNode); ok {
					if directive.Name == "background" || directive.Name == "reveal" {
						continue
					}
					if directive.Name == "notes" || directive.Name == "notes:" {
						continue
					}
					if classes, isModifier := directiveModifierClasses(directive); isModifier {
						pendingModifierClasses = append(pendingModifierClasses, classes...)
						continue
					}
				}
				if heading, ok := nested.(*ast.HeadingElement); ok {
					nested = renderer.LegacyHeadingElement(heading)
				}
				nestedID := nestedElementID(gridElementID, colIndex, nestedIndex)
				nestedData := convertElement(nested, slideIndex, nestedID, variables, breaks, offline, renderMode, htmlLang, ctx, log, mathOfflineCache, plantumlOfflineCache)
				if len(pendingModifierClasses) > 0 {
					nestedData.CSSClasses = append(nestedData.CSSClasses, pendingModifierClasses...)
					pendingModifierClasses = nil
				}
				columnData.Elements = append(columnData.Elements, nestedData)
			}
			if len(pendingModifierClasses) > 0 {
				log.Warn("Slide %d: modifier directive class(es) %v inside a grid column have no following element to attach to and were discarded", slideIndex+1, pendingModifierClasses)
			}
		}
		result = append(result, columnData)
	}
	return result
}

// removeInteractiveLibraries quita las librerías CDN de rendering client-side
// (mermaid/chartjs/leaflet) de la lista de librerías requeridas, usado en modos
// offline donde esos elementos ya vienen pre-renderizados (issue #92).
func removeInteractiveLibraries(libs []string) []string {
	interactive := map[string]bool{"mermaid": true, "chartjs": true, "leaflet": true}
	out := make([]string, 0, len(libs))
	for _, lib := range libs {
		if !interactive[lib] {
			out = append(out, lib)
		}
	}
	return out
}

// ProcessTextWithVariablesAndMarkdown es un wrapper para el renderer compartido
// Mantiene compatibilidad con código existente - AHORA USA LA VERSIÓN SEGURA
func ProcessTextWithVariablesAndMarkdown(text string, variables map[string]interface{}) string {
	return renderer.ProcessTextWithVariablesAndMarkdownSecure(text, variables)
}

// ProcessHeaderFooterConfig convierte la configuración del AST a datos del template
func ProcessHeaderFooterConfig(config *ast.HeaderFooterConfig, variables map[string]interface{}, totalSlides int) *HeaderFooterData {
	if config == nil {
		return nil
	}

	data := &HeaderFooterData{
		TotalSlides:     totalSlides,
		CountableSlides: calculateCountableSlides(totalSlides), // Por ahora igual, pero puede cambiar
	}

	// Procesar header global
	if config.Header != nil {
		data.GlobalHeader = processHeaderData(config.Header, variables)
	}

	// Procesar footer global
	if config.Footer != nil {
		data.GlobalFooter = processFooterData(config.Footer, variables)
	}

	// Procesar layout defaults
	if config.LayoutDefaults != nil {
		data.LayoutDefaults = make(map[string]*LayoutHeaderFooterData)
		for layoutName, layoutConfig := range config.LayoutDefaults {
			layoutData := &LayoutHeaderFooterData{}

			if layoutConfig.Header != nil {
				layoutData.Header = processHeaderData(layoutConfig.Header, variables)
			}
			if layoutConfig.Footer != nil {
				layoutData.Footer = processFooterData(layoutConfig.Footer, variables)
			}

			data.LayoutDefaults[layoutName] = layoutData
		}
	}

	return data
}

// processHeaderData convierte configuración de header a datos del template
func processHeaderData(config *ast.HeaderConfig, variables map[string]interface{}) *HeaderData {
	if config == nil {
		return nil
	}

	data := &HeaderData{
		Enabled:    config.Enabled,
		Height:     ProcessVariables(config.Height, variables),
		Background: ProcessVariables(config.Background, variables),
	}

	if config.Text != nil {
		data.Text = &HeaderFooterTextData{
			Left:   ProcessVariables(config.Text.Left, variables),
			Center: ProcessVariables(config.Text.Center, variables),
			Right:  ProcessVariables(config.Text.Right, variables),
		}
	}

	if config.Logo != nil {
		data.Logo = &LogoData{
			Source:   ProcessVariables(config.Logo.Source, variables),
			Alt:      ProcessVariables(config.Logo.Alt, variables),
			Height:   ProcessVariables(config.Logo.Height, variables),
			Position: config.Logo.Position,
		}
	}

	if config.Border != nil {
		data.Border = &BorderData{
			Enabled:  config.Border.Enabled,
			Color:    ProcessVariables(config.Border.Color, variables),
			Width:    ProcessVariables(config.Border.Width, variables),
			Style:    config.Border.Style,
			Position: config.Border.Position,
		}
	}

	return data
}

// processFooterData convierte configuración de footer a datos del template
func processFooterData(config *ast.FooterConfig, variables map[string]interface{}) *FooterData {
	if config == nil {
		return nil
	}

	data := &FooterData{
		Enabled:    config.Enabled,
		Height:     ProcessVariables(config.Height, variables),
		Background: ProcessVariables(config.Background, variables),
	}

	if config.Text != nil {
		data.Text = &HeaderFooterTextData{
			Left:   ProcessVariables(config.Text.Left, variables),
			Center: ProcessVariables(config.Text.Center, variables),
			Right:  ProcessVariables(config.Text.Right, variables),
		}
	}

	if config.PageNumbers != nil {
		data.PageNumbers = &PageNumbersData{
			Enabled:              config.PageNumbers.Enabled,
			Format:               ProcessVariables(config.PageNumbers.Format, variables),
			Position:             config.PageNumbers.Position,
			ExcludeTitleSlides:   config.PageNumbers.ExcludeTitleSlides,
			ExcludeClosingSlides: config.PageNumbers.ExcludeClosingSlides,
			StartFrom:            config.PageNumbers.StartFrom,
			Style:                config.PageNumbers.Style,
		}
	}

	if config.Border != nil {
		data.Border = &BorderData{
			Enabled:  config.Border.Enabled,
			Color:    ProcessVariables(config.Border.Color, variables),
			Width:    ProcessVariables(config.Border.Width, variables),
			Style:    config.Border.Style,
			Position: config.Border.Position,
		}
	}

	return data
}

// ProcessSlideHeaderFooterOverride procesa overrides específicos del slide
func ProcessSlideHeaderFooterOverride(override *ast.ContentBlockHeaderFooterOverride, variables map[string]interface{}) *SlideHeaderFooterData {
	if override == nil {
		return nil
	}

	data := &SlideHeaderFooterData{}

	if override.Header != nil {
		data.Header = processHeaderData(override.Header, variables)
	}

	if override.Footer != nil {
		data.Footer = processFooterData(override.Footer, variables)
	}

	return data
}

// calculateSlideNumbering calcula si se debe mostrar número en un slide y cuál número mostrar
func calculateSlideNumbering(slideNumber int, slideType string, headerFooterData *HeaderFooterData, totalSlides int) (displayNumber int, showNumber bool) {
	// Si no hay configuración de footer o números de página, no mostrar
	if headerFooterData == nil || headerFooterData.GlobalFooter == nil ||
		headerFooterData.GlobalFooter.PageNumbers == nil ||
		!headerFooterData.GlobalFooter.PageNumbers.Enabled {
		return 0, false
	}

	pageConfig := headerFooterData.GlobalFooter.PageNumbers

	// Verificar exclusiones por tipo de slide
	if pageConfig.ExcludeTitleSlides && isSlideTypeTitle(slideType) {
		return 0, false
	}

	if pageConfig.ExcludeClosingSlides && isSlideTypeClosing(slideType) {
		return 0, false
	}

	// Verificar si está antes del inicio
	if pageConfig.StartFrom > 0 && slideNumber < pageConfig.StartFrom {
		return 0, false
	}

	// Calcular número a mostrar
	startFrom := pageConfig.StartFrom
	if startFrom <= 0 {
		startFrom = 1
	}

	displayNumber = slideNumber - startFrom + 1
	if displayNumber <= 0 {
		return 0, false
	}

	return displayNumber, true
}

// calculateCountableSlides calcula el total de slides que cuentan para numeración
func calculateCountableSlides(totalSlides int) int {
	// Por ahora retorna el total, pero podría ser más inteligente
	// considerando exclusiones de title/closing slides
	return totalSlides
}

// isSlideTypeTitle verifica si un tipo de slide es considerado "title"
func isSlideTypeTitle(slideType string) bool {
	titleTypes := []string{"title", "cover", "intro", "presentation_title"}
	for _, titleType := range titleTypes {
		if slideType == titleType {
			return true
		}
	}
	return false
}

// isSlideTypeClosing verifica si un tipo de slide es considerado "closing"
func isSlideTypeClosing(slideType string) bool {
	closingTypes := []string{"closing", "end", "thank_you", "credits", "contact"}
	for _, closingType := range closingTypes {
		if slideType == closingType {
			return true
		}
	}
	return false
}

// === FUNCIONES AUXILIARES PARA VISUALIZADOR AVANZADO ===

// detectInteractiveElements dice qué elementos de un slide el visor puede
// TOCAR. Es lo que sale a `data-interactive` / `data-interactive-types` y al
// JSON del visor.
//
// El criterio —fijado en #290 al arreglar media— es literal: tiene que existir
// un control, un handler o una librería que responda al puntero. No basta con
// que el elemento lo pinte JavaScript.
//
// Quién queda adentro y por qué, verificado sobre el HTML generado:
//
//   - chart: Chart.js trae tooltips al pasar el puntero.
//   - map: Leaflet arrastra, hace zoom y abre popups.
//   - code: `initCopyButtons` (template/utilities.go) le cuelga un botón
//     "Copiar" a todo `.slidelang-element.slidelang-code`, sea cual sea el
//     lenguaje del fence.
//   - code-group / details: `initInteractiveElements` les asigna `.onclick`.
//
// Los tres últimos viven en utilities.js, así que `--no-utilities` los deja sin
// handler; chart y map se rasterizan en los modos offline. Por eso la función
// recibe las dos opciones del build: el metadato describe el bundle que se
// generó, no el que se podría haber generado.
//   - quiz / poll: quizpoll.js marca la opción, revela la explicación y llena
//     las barras.
//   - video / audio: solo con `controls` (#290).
//
// Y quién NO, que es lo que este criterio corrigió:
//
//   - quote: el HTML de una cita es un `<blockquote>` pelado. No tiene botón,
//     ni handler, ni línea de JS; lo único que reacciona al puntero es un
//     `:hover` decorativo de CSS. Salía con `data-interactive="true"`,
//     `["quote"]`.
//   - mermaid: el diagrama lo dibuja JS, pero el resultado es un SVG estático.
//     mermaid.js solo escucha `slideChanged` y `DOMContentLoaded` —ciclo de
//     vida, no interacción— e inicializa con `securityLevel: 'strict'`, que en
//     Mermaid desactiva las directivas `click`; hay un test
//     (TestMermaidAsset_SafeAndConsistent) que impide relajarlo. Que un
//     elemento necesite JavaScript para existir no es lo mismo que que el
//     visor pueda hacerle algo.
//
// Ojo con el nombre: `hasInteractiveElements` (offline.go, pdf.go) es OTRA
// función y otra pregunta —"¿hace falta Chromium para rasterizar esto?"—, y
// ahí mermaid sí cuenta. Las dos no tienen por qué coincidir.
func detectInteractiveElements(elements []ast.Element, offline, utilitiesEnabled bool) (bool, []string) {
	interactiveTypes := []string{}

	// `--no-utilities` no empaqueta utilities.js, y con él se van
	// `initCopyButtons` (el botón de copiar de todo `.slidelang-code`) e
	// `initInteractiveElements` (los `.onclick` de las tabs de un code-group y
	// del toggle de un details). El markup NO cambia —las clases siguen ahí—,
	// así que lo único que distingue los dos builds es el JS del bundle.
	//
	// Medido sobre el mismo deck, con --no-utilities: `initCopyButtons` e
	// `initInteractiveElements` ausentes del HTML servido, y sin embargo los
	// tres elementos salían con `data-interactive="true"`. Es exactamente el
	// mismo error que el de los modos offline, con otro interruptor.
	//
	// El gate va SOLO sobre esos tres. Quiz y poll los engancha quizpoll.js,
	// chart y map sus propios módulos, y un <video controls> lo maneja el
	// navegador: ninguno depende de utilities.js, así que filtrar la función
	// entera por la opción sería el error simétrico.
	addUtilityDriven := func(t string) {
		if utilitiesEnabled {
			interactiveTypes = append(interactiveTypes, t)
		}
	}

	// En los modos offline el chart y el mapa ya vienen RASTERIZADOS: el
	// generador los dibuja al build y emite un <img>, sin <canvas> y sin
	// Chart.js ni Leaflet en el bundle. Lo que queda es una imagen, y una
	// imagen no se toca. Medido sobre el mismo deck con --embed-assets:
	//
	//	                 canvas  Chart.js  Leaflet  copiar  quiz
	//	browser              1         1        4       sí    sí
	//	offline-assets       0         0        0       sí    sí
	//	offline-inline       0         0        0       sí    sí
	//
	// Por eso el gate va SOLO sobre chart y map: el botón de copiar, las tabs
	// y quiz/poll siguen enganchados en los tres modos, así que filtrar la
	// función entera por modo sería el error simétrico.
	addRasterizable := func(t string) {
		if !offline {
			interactiveTypes = append(interactiveTypes, t)
		}
	}

	// flattenElements (issue #373): un chart/map/code/quiz/etc. dentro de
	// una columna tipada de un GridElement debe gatillar su misma clase
	// "interactiva" que si estuviera a nivel de slide.
	for _, elem := range flattenElements(elements) {
		switch e := elem.(type) {
		case *ast.ChartElement:
			addRasterizable("chart")
		case *ast.MapElement:
			addRasterizable("map")
		case *ast.CodeElement:
			// Sin mirar el lenguaje: la plantilla decide por TIPO de nodo, no
			// por el lenguaje del fence. Un ```mermaid escrito en el fuente
			// llega acá como MermaidElement (`.slidelang-mermaid`), pero un
			// CodeElement con `Language: "mermaid"` construido por API
			// renderiza `.slidelang-code` y sí recibe el botón de copiar. La
			// primera versión de este cambio filtraba por lenguaje y marcaba
			// ese caso como no interactivo; el test de controles lo cazó.
			addUtilityDriven("code")
		case *ast.SpecialBlockElement:
			// Solo queda `details`, que es el único blockType cuyo markup
			// trae un control: `.slidelang-details` lo engancha
			// initInteractiveElements.
			//
			// Salieron `chart`/`charts`, `map`/`maps` y `code-group`/
			// `codegroup`. Los tres grupos estaban acá por el NOMBRE del
			// bloque, no por lo que se renderiza: la plantilla les da un
			// contenedor de prosa, el linter emite SPECIAL001 y el HTML no
			// trae ni un <canvas>, ni un .slidelang-map-container, ni un
			// .slidelang-tab.
			//
			// Con `code-group` había dudado, argumentando que el defecto
			// estaba en el render (#300) y no en el metadato. Es al revés: el
			// metadato tiene que describir lo que hay HOY, y hoy no hay tabs.
			// El `<<code-group>>` de verdad llega como CodeGroupElement y
			// tiene su propia rama, así que la forma que sí funciona no
			// pierde nada. Cuando #300 arregle el render, esta rama vuelve
			// con un test que la respalde.
			switch strings.ToLower(e.BlockType) {
			case "details":
				// `.slidelang-details` sí lo agarra initInteractiveElements.
				// `collapsible` estaba en esta misma lista y no: emite
				// `.slidelang-collapsible`, que ningún selector del JS busca,
				// y no aparece ni en los schemas del linter ni en el kit ni en
				// el corpus.
				addUtilityDriven("interactive")
			}
		case *ast.QuizElement:
			interactiveTypes = append(interactiveTypes, "quiz")
		case *ast.PollElement:
			interactiveTypes = append(interactiveTypes, "poll")
		case *ast.CodeGroupElement:
			// El mismo hueco, encontrado al revisar el de quiz/poll: las tabs
			// de un code-group SÍ se clickean —`initInteractiveElements` de
			// template/utilities.go les asigna `.onclick`— y solo llegaban acá
			// las escritas como `::: code-group`, que caen en la rama de
			// SpecialBlockElement. Un `<<code-group>>` real quedaba fuera.
			addUtilityDriven("code")
		case *ast.MediaElement:
			// Un <video>/<audio> es interactivo si —y solo si— lleva los
			// controles del navegador. Sin `controls` es una pieza que se
			// reproduce sola y no hay nada que el visor pueda tocar, así que
			// marcarlo sería el error simétrico al que esta función tenía.
			if e.Controls {
				interactiveTypes = append(interactiveTypes, e.MediaType)
			}
		}
	}

	// Remover duplicados
	uniqueTypes := make([]string, 0)
	seen := make(map[string]bool)
	for _, t := range interactiveTypes {
		if !seen[t] {
			uniqueTypes = append(uniqueTypes, t)
			seen[t] = true
		}
	}

	return len(uniqueTypes) > 0, uniqueTypes
}

// displayTitle elige, entre los dos campos donde puede vivir el título de un
// slide, el que corresponde a su familia: `Heading` en los de título, `Title` en
// el resto. Si el campo que le toca está vacío cae al otro, porque un slide sin
// identificador es peor que uno identificado por el campo "equivocado".
func displayTitle(s SlideData) string {
	// Un slide de título cae a `Title` si no trae `Heading`: los dos campos
	// nombran la misma cosa ahí y el `<h1>` hace exactamente ese fallback, así
	// que copiarlo mantiene el metadato y lo visible de acuerdo.
	if config.ChromeClassType(s.Type) == "title" {
		if s.Heading != "" {
			return s.Heading
		}
		return s.Title
	}
	// En la dirección contraria NO hay fallback. Un slide de contenido con solo
	// `heading:` renderiza un `<h1>` que dice "Slide N" —el heading no es su
	// título—, así que caer a `Heading` haría que el atributo afirmara un
	// título que no está en la diapositiva. Una omisión visible es mejor que una
	// contradicción; el linter ya avisa que a ese slide le falta `title:`.
	return s.Title
}

// estimateSlideDuration calcula la duración estimada de un slide en segundos.
//
// El switch consultaba `slide.Type`, que es el NodeType del BaseNode embebido
// —"content_block" para TODO slide— y no el tipo declarado por el autor, que
// vive en `slide.BlockType`. Ninguna rama matcheaba nunca, así que el ajuste por
// tipo no existía y un slide de título pesaba lo mismo que uno de contenido.
// Los dos campos se llaman parecido y uno de ellos se promueve por embedding,
// que es lo que hace este error invisible al leerlo.
//
// La familia se resuelve con config.ChromeClassType, la misma función que
// decide la clase del chrome: `cover` e `intro` son títulos y `chapter` es una
// sección, y una segunda tabla de alias acá volvería a desincronizarse de la
// primera en cuanto alguien agregue un tipo.
func estimateSlideDuration(slide ast.ContentBlock) int {
	baseDuration := 30 // 30 segundos por defecto

	switch config.ChromeClassType(slide.BlockType) {
	case "title":
		baseDuration = 10
	case "section":
		baseDuration = 15
	case "closing", "end":
		baseDuration = 20
	}

	// Contar palabras y elementos complejos
	wordCount := 0
	hasComplexElements := false

	for _, elem := range flattenElements(slide.Elements) {
		switch e := elem.(type) {
		case *ast.TextElement:
			wordCount += len(strings.Fields(e.Content))
		case *ast.PointsElement:
			// Contar palabras en los puntos
			for _, item := range e.Items {
				wordCount += countWordsInPointItem(item)
			}
		case *ast.MermaidElement, *ast.ChartElement, *ast.MapElement:
			hasComplexElements = true
		case *ast.SpecialBlockElement:
			// La quinta rama por NOMBRE de bloque, y la última. Un bloque
			// especial llamado `chart`, `map` o `mermaid` renderiza prosa: se
			// lee como prosa, así que sumar los 15 segundos de "elemento
			// complejo" le daba 45 a un párrafo. Sus palabras ya se cuentan
			// abajo, que es todo lo que hace falta.
			//
			// Los elementos REALES siguen sumando, en el case de arriba.
			wordCount += len(strings.Fields(e.Content))
		}
	}

	// Calcular tiempo de lectura (200 palabras por minuto)
	readingTime := 15 // mínimo 15 segundos
	if wordCount > 0 {
		readingTime = (wordCount * 60) / 200
	}

	// Agregar tiempo extra por elementos complejos
	if hasComplexElements {
		baseDuration += 15
	}

	// Retornar el mayor entre duración base y tiempo de lectura
	if readingTime > baseDuration {
		return readingTime
	}
	return baseDuration
}

// countWordsInPointItem cuenta palabras recursivamente en items de puntos
func countWordsInPointItem(item ast.PointItem) int {
	count := len(strings.Fields(item.Content))
	for _, subItem := range item.SubPoints {
		count += countWordsInPointItem(subItem)
	}
	return count
}

// generateFeaturesSummary analiza todos los slides para generar un resumen de características
func generateFeaturesSummary(slides []ast.ContentBlock) *PresentationFeatures {
	features := &PresentationFeatures{}

	for _, slide := range slides {
		for _, elem := range flattenElements(slide.Elements) {
			switch e := elem.(type) {
			case *ast.MermaidElement:
				features.HasMermaid = true
			case *ast.ChartElement:
				features.HasCharts = true
			case *ast.MapElement:
				features.HasMaps = true
			case *ast.CodeElement:
				// Sin mirar el lenguaje, por la misma razón que
				// detectInteractiveElements: la plantilla decide por TIPO de
				// nodo. Un ```mermaid del fuente llega como MermaidElement y
				// tiene su propio case; un CodeElement con Language "mermaid"
				// renderiza `.slidelang-code` —hasta recibe el botón de
				// copiar—, así que declarar hasMermaid por su lenguaje describe
				// un diagrama que no está en la página.
				_ = e
				features.HasCode = true
			case *ast.CodeGroupElement:
				// El case que faltaba desde siempre. Ninguna de estas tres
				// funciones tenía el elemento REAL: el `hasCode` de un deck
				// cuyo código vive en `::::code-group` salía de la rama por
				// NOMBRE del bloque especial, o sea por accidente. Al retirar
				// esa rama, dos decks del corpus —con 5 y 13 tabs de verdad—
				// pasaron a declarar `hasCode: false`. Lo cazó el barrido de
				// corpus, no los tests.
				features.HasCode = true
			case *ast.QuoteElement:
				features.HasQuotes = true
			case *ast.DirectiveNode:
				// Detectar notas del presentador
				if e.Name == "notes" || e.Name == "notes:" {
					features.HasNotes = true
				}
			case *ast.SpecialBlockElement:
				// Sin ramas por el NOMBRE del bloque. Un `::: chart` emite un
				// contenedor de prosa: cero `<canvas>`, cero
				// `.slidelang-chart-canvas`. Lo mismo `::: map` (sin
				// `.slidelang-map-container`), `::: mermaid` y `::: diagram`
				// (sin el `.slidelang-mermaid` anidado que busca el módulo) y
				// `::: code-group` (sin `.slidelang-tab`). Declarar
				// `hasCharts: true` por el nombre del bloque le miente al que
				// lee el metadato, igual que se lo mentía data-interactive.
				_ = e
			}
		}
	}

	return features
}

// getRequiredLibraries determina qué librerías JavaScript se necesitan
func getRequiredLibraries(slides []ast.ContentBlock) []string {
	libraries := []string{}
	seen := make(map[string]bool)

	for _, slide := range slides {
		for _, elem := range flattenElements(slide.Elements) {
			switch e := elem.(type) {
			case *ast.MermaidElement:
				if !seen["mermaid"] {
					libraries = append(libraries, "mermaid")
					seen["mermaid"] = true
				}
			case *ast.ChartElement:
				if !seen["chartjs"] {
					libraries = append(libraries, "chartjs")
					seen["chartjs"] = true
				}
			case *ast.MapElement:
				if !seen["leaflet"] {
					libraries = append(libraries, "leaflet")
					seen["leaflet"] = true
				}
			case *ast.CodeElement:
				// Idem: un CodeElement renderiza `.slidelang-code`, que el
				// módulo de mermaid no busca. Pedir la librería por el lenguaje
				// del fence la cargaba para no encontrar nada.
				_ = e
			case *ast.SpecialBlockElement:
				// Idem: ninguna de esas librerías tiene a qué engancharse en
				// el markup de un bloque especial. Pedirlas por el nombre
				// hacía que un `::: map` de pura prosa declarara Leaflet.
				_ = e
			}
		}
	}

	return libraries
}

// calculateTotalDuration suma las duraciones de todos los slides
func calculateTotalDuration(slides []SlideData) int {
	total := 0
	for _, slide := range slides {
		total += slide.Duration
	}
	return total
}

// determineTransition determina el tipo de transición para un slide
func determineTransition(slide ast.ContentBlock, index int) string {
	// Por defecto usar "fade", pero se puede personalizar según el tipo o configuración
	switch slide.Type {
	case "title", "section":
		return "fade"
	case "closing":
		return "fade"
	default:
		return "fade"
	}
}

// tableUsesCellStructure reporta si elem.Cells dice algo que la vista plana
// Headers/Rows no dice ya — mismo criterio que core/renderer/html.go's
// tableUsesCellStructure (no exportado ahí, así que se duplica acá; issue
// #20). Comparar contra la forma "tabla simple" (fila 0 = todo IsHeader +
// scope="col", el resto = ni header ni scope) en vez de mirar solo
// ColSpan/RowSpan >1 importa: un TableElement donde el AST externo (p. ej.
// un --filter) puso IsHeader=false o Scope="" en la fila de headers debe
// tratarse como estructura real también, no solo los merges.
func tableUsesCellStructure(elem *ast.TableElement) bool {
	for i, row := range elem.Cells {
		for _, cell := range row {
			if cell.ColSpan > 1 || cell.RowSpan > 1 {
				return true
			}
			if i == 0 {
				if !cell.IsHeader || cell.Scope != "col" {
					return true
				}
			} else if cell.IsHeader || cell.Scope != "" {
				return true
			}
		}
	}
	return false
}

// cellsLeadIsHeader reporta si TODAS las celdas de cells[0] son IsHeader Y
// ninguna declara RowSpan > 1 — mismo criterio base que
// core/renderer/html.go's renderTableCells (léase su comentario), MÁS una
// guarda que ese código de referencia no tiene: un RowSpan > 1 en la fila
// 0 significa que esa celda sigue ocupando una columna en la fila 1, que
// el template pone dentro de <tbody> — un rowspan que cruza el límite
// thead/tbody es inválido en el modelo de tablas HTML (rompe la
// asociación de accesibilidad que <thead> existe para dar) y ningún
// navegador lo interpreta de forma consistente. Ante esa señal, degradar
// a "sin thead" (toda la tabla en un único <tbody>) es más seguro que
// emitir un <thead> que no puede contener el rowspan que declara.
func cellsLeadIsHeader(cells [][]ast.TableCell) bool {
	if len(cells) == 0 || len(cells[0]) == 0 {
		return false
	}
	for _, c := range cells[0] {
		if !c.IsHeader || c.RowSpan > 1 {
			return false
		}
	}
	return true
}

// generateElementID genera un ID único para un elemento
func generateElementID(elem ast.Element, slideIndex, elementIndex int) string {
	// Solo devolvemos el índice del elemento, el template se encarga del resto
	return fmt.Sprintf("%d", elementIndex)
}

// flattenElements aplana los elementos de un slide bajando a los elementos
// anidados de cada columna tipada de un GridElement (issue #373). Un
// recorrido que solo necesita el TIPO de los elementos del slide —no su
// posición/ID original— usa esto en vez de iterar slide.Elements
// directamente, para no perder un chart/mermaid/map/código/directiva que
// vive dentro de una columna tipada (p. ej. detectInteractiveElements,
// getRequiredLibraries, generateFeaturesSummary, estimateSlideDuration).
// Una columna cruda no tiene Elements que aplanar. Un GridElement anidado
// dentro de una columna es un error de parseo (ver
// docs/portable-typed-columns.md, "Strict grammar"), así que un solo nivel
// de descenso basta: nunca hay un grid dentro de un grid.
func flattenElements(elements []ast.Element) []ast.Element {
	result := make([]ast.Element, 0, len(elements))
	for _, elem := range elements {
		result = append(result, elem)
		if grid, ok := elem.(*ast.GridElement); ok {
			for _, col := range grid.Columns {
				result = append(result, col.Elements...)
			}
		}
	}
	return result
}

// walkSlideElementsWithIDs invoca fn con cada elemento del slide y el mismo
// ID que convertElement/generateElementID le asignarían, incluido cada
// elemento anidado en una columna tipada de un GridElement (issue #373).
// Centraliza el esquema de IDs para que convertElement/convertColumns (el
// ElementData.ElementID que el template usa en los id= del HTML) y los
// generadores de metadata client-side (generateChartsMetadata,
// generateMermaidMetadata, generateMapsMetadata, que emparejan por ese mismo
// ID vía el id del canvas/diagrama/mapa) nunca diverjan. Sin esto, un chart
// dentro de una columna tendría un <canvas id="..."> sin su configuración
// Chart.js (o viceversa), porque cada recorrido habría inventado su propio
// esquema de ID por separado.
func walkSlideElementsWithIDs(slide ast.ContentBlock, fn func(elem ast.Element, elementID string)) {
	for elementIndex, element := range slide.Elements {
		id := generateElementID(element, 0, elementIndex)
		fn(element, id)
		if grid, ok := element.(*ast.GridElement); ok {
			for colIndex, col := range grid.Columns {
				for nestedIndex, nested := range col.Elements {
					fn(nested, nestedElementID(id, colIndex, nestedIndex))
				}
			}
		}
	}
}

// directiveModifierClasses reporta si directive es una directiva
// "modificadora" (issue #72): en vez de dibujarse a sí misma en un <div>
// vacío, adjunta su(s) clase(s) CSS al elemento SIGUIENTE del slide (ver el
// acumulador pendingModifierClasses en el loop de arriba). Antes de este
// fix, TODAS las directivas — incluidas estas 13 — colgaban su clase del
// div de la propia directiva; para float-left/float-right eso significaba
// que "flotar" un div vacío no hacía nada, porque el CSS
// (.slidelang-element.slidelang-image.slidelang-float-left) exige las tres
// clases en el MISMO elemento que la imagen.
//
// timer/transition NO son modificadoras: se dibujan como su propio widget
// visible (ver template/base.go, rama .Type "directive"). Un nombre de
// directiva desconocido tampoco lo es — deny-by-default, mismo criterio
// que el clasificador de options de chart de core (issue #148): no
// sabemos qué significaría atarlo a un vecino, así que se sigue dibujando
// como el indicador genérico de siempre en vez de arriesgar.
//
// auto-play TAMPOCO es modificadora (hallazgo de code-review sobre este
// mismo PR): a diferencia de las 13 de abajo, no tiene ninguna regla CSS
// que dependa de una clase en el elemento vecino — su única semántica es
// el par data-directive="auto-play"/data-interval que lee
// initAutoPlay() en template/directives.go via
// querySelectorAll('[data-directive="auto-play"]'). Clasificarla como
// modificadora hacía que el converter la consumiera por completo (nunca
// llega a construir su ElementData), así que esos data-* nunca se emitían
// y auto-play dejaba de funcionar. Cae al default (no modificadora) y
// sigue dibujándose como el directive genérico de siempre, que ya emite
// data-directive/data-interval vía directiveDataAttrs.
func directiveModifierClasses(directive *ast.DirectiveNode) ([]string, bool) {
	switch directive.Name {
	case "center":
		return []string{"text-center"}, true
	case "fade-in":
		return []string{"animate-fade-in"}, true
	case "slide-up":
		return []string{"animate-slide-up"}, true
	case "bounce":
		return []string{"animate-bounce"}, true
	case "large":
		return []string{"text-large"}, true
	case "small":
		return []string{"text-small"}, true
	case "spacing-wide":
		return []string{"spacing-wide"}, true
	case "margin-large":
		return []string{"margin-large"}, true
	case "float-left":
		return []string{"float-left"}, true
	case "float-right":
		return []string{"float-right"}, true
	case "no-transition":
		return []string{"no-transition"}, true
	case "full-screen":
		return []string{"full-screen"}, true
	case "highlight":
		if color, ok := directive.Parameters["color"].(string); ok && color != "" {
			return []string{"highlight-" + color}, true
		}
		return []string{"highlight-default"}, true
	default:
		return nil, false
	}
}

// max retorna el mayor de dos enteros
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// extractPresenterNotes extracts presenter notes from slide elements
func extractPresenterNotes(elements []ast.Element, variables map[string]interface{}) []string {
	var notes []string

	for _, element := range elements {
		if directive, ok := element.(*ast.DirectiveNode); ok {
			if directive.Name == "notes" || directive.Name == "notes:" {
				var noteContent string
				if content, exists := directive.Parameters["content"]; exists {
					noteContent = content.(string)
				}
				// Process variables in note content
				processedNote := ProcessVariables(noteContent, variables)
				if processedNote != "" {
					notes = append(notes, processedNote)
				}
			}
		}
	}

	return notes
}

// ProcessStringArray procesa variables en un array de strings
func ProcessStringArray(stringArray []string, variables map[string]interface{}) []string {
	if stringArray == nil {
		return nil
	}

	result := make([]string, len(stringArray))
	for i, str := range stringArray {
		result[i] = ProcessVariables(str, variables)
	}
	return result
}

// Chart conversion functions

// ChartJSConfig representa una configuración completa de Chart.js
type ChartJSConfig struct {
	Type    string                 `json:"type"`
	Data    ChartJSData            `json:"data"`
	Options map[string]interface{} `json:"options"`
}

// ChartJSData representa la estructura de datos de Chart.js.
//
// Labels lleva omitempty por el treemap: ese controlador no consume
// data.labels, y emitir un "labels":null al lado del tree solo mete ruido
// en el config. Para los demás tipos no cambia nada — cuando hay labels se
// serializan igual.
type ChartJSData struct {
	Labels   []string         `json:"labels,omitempty"`
	Datasets []ChartJSDataset `json:"datasets"`
}

// ChartJSDataset representa un dataset de Chart.js.
//
// Tree/Key/Groups/Labels son exclusivos de chartjs-chart-treemap, cuyo
// dataset no se parece al de ningún tipo nativo: no hay data[] plano, sino
// un tree de objetos más key (qué campo trae el número) y groups (por qué
// campo agrupar). Todos con omitempty para que un chart normal serialice
// exactamente igual que antes. Data también, por la misma razón: un
// treemap no lo usa.
type ChartJSDataset struct {
	Label           string                   `json:"label"`
	Data            []interface{}            `json:"data,omitempty"`
	Type            string                   `json:"type,omitempty"`
	BackgroundColor interface{}              `json:"backgroundColor,omitempty"`
	BorderColor     interface{}              `json:"borderColor,omitempty"`
	BorderWidth     int                      `json:"borderWidth,omitempty"`
	YAxisID         string                   `json:"yAxisID,omitempty"`
	Tension         float64                  `json:"tension,omitempty"`
	Tree            []map[string]interface{} `json:"tree,omitempty"`
	Key             string                   `json:"key,omitempty"`
	Groups          []string                 `json:"groups,omitempty"`
	Labels          map[string]interface{}   `json:"labels,omitempty"`
	Spacing         float64                  `json:"spacing,omitempty"`
}

// ConvertChartElementToChartJS convierte un ChartElement del AST a configuración Chart.js
func ConvertChartElementToChartJS(chart *ast.ChartElement, elementID string, variables map[string]interface{}) ChartJSConfig {
	config := ChartJSConfig{
		Type: convertChartType(chart.ChartType),
		Data: ChartJSData{
			Labels:   ProcessStringArray(chart.Labels, variables),
			Datasets: []ChartJSDataset{},
		},
		Options: make(map[string]interface{}),
	}

	// Configurar opciones básicas
	config.Options["responsive"] = true
	config.Options["maintainAspectRatio"] = false

	// Si es un chart combo, cambiar a tipo 'bar' y configurar escalas
	if chart.ChartType == "combo" {
		config.Type = "bar"
		config.Options["scales"] = createComboChartScales()
	}

	// Procesar datasets
	if chart.ChartType == "treemap" {
		// El treemap no comparte NADA de la forma de los demás tipos, así
		// que no pasa por createDatasetsFrom*: ni datasets por serie/columna
		// ni extracción de labels (data.labels no se consume). Espejo exacto
		// de la rama treemap de renderer.GenerateChartConfigWithMode en core
		// — los dos DSLs tienen que emitir el MISMO config para el mismo
		// chart, que es la lección de #11/#55.
		config.Data.Labels = nil
		config.Data.Datasets = []ChartJSDataset{buildTreemapDataset(chart, variables)}
		config.Options["plugins"] = map[string]interface{}{
			"legend": map[string]interface{}{"display": false},
		}
	} else {
		if len(chart.Series) > 0 {
			config.Data.Datasets = createDatasetsFromSeries(chart, variables)
		} else if len(chart.Data) > 0 {
			config.Data.Datasets = createDatasetsFromData(chart, variables)
		}

		// Si no hay labels explícitos pero hay datos, extraer labels de los datos
		if len(config.Data.Labels) == 0 && len(chart.Data) > 0 {
			config.Data.Labels = extractLabelsFromData(chart.Data)
		}
	}

	// Agregar opciones personalizadas
	if chart.Options != nil {
		mergeOptions(config.Options, chart.Options)
	}

	// Agregar título si existe
	if chart.Title != "" {
		processedTitle := ProcessVariables(chart.Title, variables)
		plugins, exists := config.Options["plugins"].(map[string]interface{})
		if !exists {
			plugins = make(map[string]interface{})
			config.Options["plugins"] = plugins
		}
		plugins["title"] = map[string]interface{}{
			"display": true,
			"text":    processedTitle,
		}
	}

	return config
}

// convertChartType convierte tipos de chart SlideLang a Chart.js
func convertChartType(chartType string) string {
	switch chartType {
	case "combo":
		return "bar" // Chart.js usa 'bar' para mixed charts
	case "doughnut", "pie", "line", "bar", "area", "scatter", "bubble", "polarArea", "radar", "treemap":
		// treemap no viene en el bundle base de Chart.js: lo registra
		// renderer.ChartJSTreemapCDNScriptTag, que buildCDNIncludes emite
		// junto al bundle. Sin él en esta lista caía al fallback "bar" de
		// abajo y un <<chart: treemap>> se dibujaba como barras.
		return chartType
	default:
		return "bar" // fallback
	}
}

// createComboChartScales crea la configuración de escalas para combo charts
func createComboChartScales() map[string]interface{} {
	return map[string]interface{}{
		"y": map[string]interface{}{
			"beginAtZero": true,
			"position":    "left",
		},
		"y1": map[string]interface{}{
			"type":        "linear",
			"display":     true,
			"position":    "right",
			"beginAtZero": true,
			"grid": map[string]interface{}{
				"drawOnChartArea": false,
			},
		},
	}
}

// buildTreemapDataset arma el único dataset de un chart treemap a partir de
// la MISMA matriz que usan todos los demás tipos del DSL (columna 0 =
// etiqueta de la hoja, columna 1 = valor), así que el treemap no estrena
// sintaxis propia.
//
// Cada pieza de acá se verificó contra el plugin real corriendo en Chromium,
// y las tres primeras no son cosméticas — cada una por su cuenta deja el
// treemap ilegible o invisible:
//
//   - BackgroundColor NO es indexable en un TreemapElement: un arreglo llega
//     crudo a options.backgroundColor del elemento y el rectángulo queda sin
//     relleno. Va un color único. No se pierde información: en un treemap el
//     dato lo codifica el área, no el color.
//   - Labels{display:true} prende el formatter POR DEFECTO del plugin
//     (nombre + valor dentro del rectángulo). Es lo que evita el callback JS
//     que documenta el plugin, que no sobreviviría al json.Marshal de este
//     config ni al <script type="application/json"> por donde viaja.
//   - Groups hace falta aunque cada hoja sea única: sin él ese formatter
//     dibuja SOLO el número.
func buildTreemapDataset(chart *ast.ChartElement, variables map[string]interface{}) ChartJSDataset {
	tree := make([]map[string]interface{}, 0, len(chart.Data))
	for _, row := range chart.Data {
		if len(row) < 2 {
			continue
		}
		label := row[0]
		if s, ok := label.(string); ok {
			label = ProcessVariables(s, variables)
		}
		tree = append(tree, map[string]interface{}{
			"label": label,
			"value": row[1],
		})
	}

	label := "Data"
	if len(chart.Series) > 0 && chart.Series[0] != "" {
		label = ProcessVariables(chart.Series[0], variables)
	}

	return ChartJSDataset{
		Label:           label,
		Tree:            tree,
		Key:             "value",
		Groups:          []string{"label"},
		Labels:          map[string]interface{}{"display": true},
		Spacing:         0.5,
		BackgroundColor: "#3498db",
		BorderColor:     "#ffffff",
		BorderWidth:     1,
	}
}

// createDatasetsFromSeries crea datasets cuando hay series definidas
func createDatasetsFromSeries(chart *ast.ChartElement, variables map[string]interface{}) []ChartJSDataset {
	datasets := make([]ChartJSDataset, 0, len(chart.Series))

	for i, seriesName := range chart.Series {
		processedName := ProcessVariables(seriesName, variables)

		// Extraer datos para esta serie (columna i+1 de todas las filas)
		data := make([]interface{}, 0)
		for _, row := range chart.Data {
			if len(row) > i+1 {
				data = append(data, row[i+1])
			}
		}

		dataset := ChartJSDataset{
			Label:       processedName,
			Data:        data,
			BorderWidth: 2,
			Tension:     0.1,
		}

		// Para combo charts, asignar tipo específico y escala Y
		if chart.ChartType == "combo" && len(chart.SeriesTypes) > i {
			dataset.Type = chart.SeriesTypes[i]
			if i > 0 { // Segunda serie y siguientes usan escala Y secundaria
				dataset.YAxisID = "y1"
			}
		}

		datasets = append(datasets, dataset)
	}

	return datasets
}

// createDatasetsFromData crea datasets cuando solo hay datos sin series
func createDatasetsFromData(chart *ast.ChartElement, variables map[string]interface{}) []ChartJSDataset {
	if len(chart.Data) == 0 {
		return []ChartJSDataset{}
	}

	data := make([]interface{}, 0)

	// Estándar Chart.js: para pie/doughnut, los datos vienen como array simple
	// Los datos ya vienen parseados correctamente como [[890, 640, 390, 280]]
	// Simplemente extraemos todos los valores.
	//
	// El discriminador es la PRIMERA celda: si NO es un string, es una fila
	// plana de valores numéricos ([890, 640, 390, 280], típicamente con
	// `labels:` explícito aparte) y hay que esparcirla entera como UNA
	// serie. Si SÍ es un string ([["Q1", 45, 32]]), es la forma tabular de
	// SIEMPRE con una sola fila — "Q1" es la categoría, no un valor — y
	// tratarla igual que el caso plano metía el string adentro del array de
	// datos (Chart.js recibía ["Q1", 45, 32] como si los tres fueran
	// puntos), mientras que las labels derivadas (extractLabelsFromData,
	// más abajo) solo veían esa única fila y producían 1 label para 3
	// "valores" — un desalineamiento silencioso (F3 del audit 2026-09-11;
	// espejo exacto de la misma regla en core/renderer/html.go, PR de esta
	// misma serie). Antes de este fix, `len(chart.Data) == 1` solo miraba
	// la CANTIDAD de filas, nunca su forma.
	//
	// chart.Data[0] puede ser una fila VACÍA (`data: [[]]` — el schema no lo
	// prohíbe, y un AST armado a mano tampoco) — chart.Data[0][0] sin este
	// guard entra en pánico (hallazgo de revisión independiente). Una fila
	// vacía no es ni "string" ni "no string": no aporta ningún valor, así
	// que cae al mismo camino tabular de abajo (que ya tolera len(row)==0 y
	// simplemente no agrega nada para esa fila).
	firstCellIsString := false
	if len(chart.Data[0]) > 0 {
		_, firstCellIsString = chart.Data[0][0].(string)
	}
	if len(chart.Data) == 1 && len(chart.Data[0]) > 0 && !firstCellIsString {
		// Data inline: [890, 640, 390, 280] -> usar todos los valores
		data = append(data, chart.Data[0]...)
	} else {
		// Datos tabulares: extraer segunda columna (primera es label)
		for _, row := range chart.Data {
			if len(row) > 1 {
				data = append(data, row[1])
			} else if len(row) == 1 {
				data = append(data, row[0])
			}
		}
	}

	// Crear dataset estándar Chart.js
	dataset := ChartJSDataset{
		Data:        data,
		BorderWidth: 2,
		Tension:     0.1,
	}

	// Solo agregar label si no es pie/doughnut (Chart.js estándar)
	if chart.ChartType != "pie" && chart.ChartType != "doughnut" {
		dataset.Label = "Dataset 1"
	}

	return []ChartJSDataset{dataset}
}

// extractLabelsFromData extrae labels de la primera columna de datos
func extractLabelsFromData(data [][]interface{}) []string {
	labels := make([]string, 0, len(data))
	for _, row := range data {
		if len(row) > 0 {
			labels = append(labels, fmt.Sprintf("%v", row[0]))
		}
	}
	return labels
}

// mergeOptions combina opciones personalizadas con la configuración base.
// El merge recursivo en sí es renderer.MergeChartOptions — la misma función
// que usa doclang (core/renderer/html.go's GenerateChartConfigWithMode) —
// para que un `options:` con claves anidadas produzca el mismo resultado en
// ambos DSLs (issue #11/#55). Lo que sigue siendo específico de slidelang es
// la conversión de callbacks: Chart.js acepta funciones JS en `callbacks`,
// pero el AST solo puede traer el cuerpo como string, así que se marca con
// `_function`/`body` para que charts.js (cargado en el browser generado por
// slidelang) lo reconstruya en tiempo de carga — doclang nunca ejecuta ese
// JS (su salida es HTML/PDF/DOCX/Markdown estático), así que esa conversión
// no aplica ahí y se queda solo en este paquete.
func mergeOptions(target, source map[string]interface{}) {
	renderer.MergeChartOptions(target, source)
	convertCallbackStrings(target)
}

// convertCallbackStrings recorre options ya fusionado buscando cualquier
// mapa bajo la clave "callbacks", a cualquier profundidad, y envuelve sus
// valores string en el marcador {_function: true, body: <string>} que
// charts.js reconoce (modules/charts.js). Los defaults del renderer nunca
// traen "callbacks", así que esto solo afecta a lo que vino de options del
// autor — equivalente al procesamiento que antes vivía inline en el merge
// recursivo, ahora separado porque el merge en sí se delega a core.
func convertCallbackStrings(options map[string]interface{}) {
	for key, value := range options {
		valueMap, ok := value.(map[string]interface{})
		if !ok {
			continue
		}

		if key == "callbacks" {
			for cbKey, cbValue := range valueMap {
				if cbString, ok := cbValue.(string); ok {
					valueMap[cbKey] = map[string]interface{}{
						"_function": true,
						"body":      cbString,
					}
				}
			}
			continue
		}

		convertCallbackStrings(valueMap)
	}
}

// generateChartsMetadata extrae todos los charts de los slides y genera metadata Chart.js
func generateChartsMetadata(slides []ast.ContentBlock, variables map[string]interface{}, log util.Logger) []ChartMetadata {
	var charts []ChartMetadata

	for slideIndex, slide := range slides {
		// walkSlideElementsWithIDs (issue #373): baja a GridElement.Columns[*].
		// Elements con el MISMO esquema de ID que convertElement/convertColumns
		// usan para el ElementData del chart, para que el <canvas id="..."> del
		// HTML y esta metadata Chart.js nunca diverjan.
		walkSlideElementsWithIDs(slide, func(element ast.Element, elementID string) {
			if chartElement, ok := element.(*ast.ChartElement); ok {
				canvasID := fmt.Sprintf("slidelang-element-chart-%d-%s", slideIndex, elementID)

				var metadata ChartMetadata
				usedRawJSON := false

				// Modo JSON directo: usar la config tal cual, sin reconstruirla
				// desde Data/Series. renderer.ResolveChartJSONMode es la misma
				// fuente de verdad que usa doclang (renderer.renderChartElement)
				// para esta resolución — issue #55: antes cada CLI la
				// reimplementaba de forma independiente, causando el bug
				// histórico #11 (el mismo chart en modo JSON directo se
				// renderizaba distinto entre los dos DSLs).
				if rawConfig, chartType, err := renderer.ResolveChartJSONMode(chartElement); err != nil {
					log.Warn("Chart en modo JSON con RawJSON inválido, reconstruyendo desde Data/Series: %v", err)
				} else if rawConfig != nil {
					metadata = ChartMetadata{
						ID:     canvasID,
						Type:   chartType,
						Config: rawConfig,
					}
					usedRawJSON = true
				}

				if !usedRawJSON {
					// Convertir ChartElement a configuración Chart.js
					chartConfig := ConvertChartElementToChartJS(chartElement, elementID, variables)

					metadata = ChartMetadata{
						ID:   canvasID,
						Type: chartConfig.Type,
						Config: map[string]interface{}{
							"type":    chartConfig.Type,
							"data":    chartConfig.Data,
							"options": chartConfig.Options,
						},
					}
				}

				charts = append(charts, metadata)
			}
		})
	}

	return charts
}

// generateMermaidMetadata extrae todos los diagramas Mermaid de los slides y genera metadata
func generateMermaidMetadata(slides []ast.ContentBlock, variables map[string]interface{}, log util.Logger) []MermaidMetadata {
	var diagrams []MermaidMetadata

	for slideIndex, slide := range slides {
		// walkSlideElementsWithIDs (issue #373): mismo motivo que en
		// generateChartsMetadata — un mermaid dentro de una columna tipada
		// necesita el mismo ID que su ElementData.
		walkSlideElementsWithIDs(slide, func(element ast.Element, elementID string) {
			if mermaidElement, ok := element.(*ast.MermaidElement); ok {
				diagramID := fmt.Sprintf("slidelang-element-mermaid-%d-%s", slideIndex, elementID)

				// Process content with variables
				processedContent := renderer.PrepareMermaidContent(ProcessVariables(mermaidElement.Content, variables), mermaidElement.DiagramType)

				// DEBUG: Log del contenido del diagrama
				// Crear metadata
				metadata := MermaidMetadata{
					ID:          diagramID,
					DiagramType: mermaidElement.DiagramType,
					Content:     processedContent,
					Title:       ProcessVariables(mermaidElement.Title, variables),
				}

				diagrams = append(diagrams, metadata)
			}
		})
	}

	return diagrams
}

// generateMapsMetadata extrae todos los mapas de los slides y genera metadata
func generateMapsMetadata(slides []ast.ContentBlock, variables map[string]interface{}) []MapMetadata {
	var maps []MapMetadata

	for slideIndex, slide := range slides {
		// walkSlideElementsWithIDs (issue #373): mismo motivo que en
		// generateChartsMetadata — un mapa dentro de una columna tipada
		// necesita el mismo ID que su ElementData.
		walkSlideElementsWithIDs(slide, func(element ast.Element, elementID string) {
			if mapElement, ok := element.(*ast.MapElement); ok {
				mapID := fmt.Sprintf("slidelang-element-map-%d-%s", slideIndex, elementID)

				// Convertir marcadores con variables
				markers := ConvertMapMarkersWithVariables(mapElement.Markers, variables)

				// Crear metadata
				metadata := MapMetadata{
					ID:      mapID,
					MapType: mapElement.MapType,
					Markers: markers,
					Options: ProcessMapOptions(mapElement.Options, variables),
					Title:   ProcessVariables(mapElement.Title, variables),
					Heatmap: mapElement.Heatmap,
					Zoom:    mapElement.Zoom,
				}

				maps = append(maps, metadata)
			}
		})
	}

	return maps
}

// processVariablesInSlice sustituye {{variables}} en cada string de un slice.
func processVariablesInSlice(values []string, variables map[string]interface{}) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = ProcessVariables(v, variables)
	}
	return out
}

// layoutColumns y layoutAlign leen las opciones del layout tolerando el nil
// (issue #255): un slide sin opciones no tiene LayoutConfig, que es lo normal.
func layoutColumns(cfg *ast.LayoutConfig) int {
	if cfg == nil {
		return 0
	}
	return cfg.Columns
}

func layoutAlign(cfg *ast.LayoutConfig) string {
	if cfg == nil {
		return ""
	}
	return cfg.Align
}

// slideBackground extrae la única directiva de fondo por slide. El valor se
// restringe a colores simples o a una URL/ruta de imagen que se vuelve a
// escapar antes de marcarse como CSS confiable para el template.
func slideBackground(slide ast.ContentBlock, variables map[string]interface{}, ctx *renderer.RenderContext) htmltemplate.CSS {
	for _, element := range slide.Elements {
		d, ok := element.(*ast.DirectiveNode)
		if !ok || d.Name != "background" {
			continue
		}
		value, _ := d.Parameters["color"].(string)
		if value == "" {
			value, _ = d.Parameters["image"].(string)
		}
		if value == "" {
			value, _ = d.Parameters["value"].(string)
		}
		value = strings.TrimSpace(ProcessVariables(value, variables))
		if value == "" {
			return ""
		}
		if safeBackgroundColor(value) {
			return htmltemplate.CSS(value)
		}
		if inlined, ok := renderer.TryInlineLocalImage(value, ctx); ok {
			return backgroundImageCSS(inlined)
		}
		if safeBackgroundImageReference(value) {
			return backgroundImageCSS(value)
		}
		return ""
	}
	return ""
}

func backgroundImageCSS(value string) htmltemplate.CSS {
	escaped := strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(value)
	return htmltemplate.CSS(`url("` + escaped + `")`)
}

var safeBackgroundColorPattern = regexp.MustCompile(`^(?:#[0-9A-Fa-f]{3,8}|(?:rgb|hsl)a?\([0-9.%\s,+-]+\)|[A-Za-z-]+)$`)

func safeBackgroundColor(value string) bool {
	return safeBackgroundColorPattern.MatchString(value)
}

func safeBackgroundImageReference(value string) bool {
	if strings.ContainsAny(value, "\x00\r\n\"") {
		return false
	}
	if safeBackgroundDataImagePattern.MatchString(value) {
		return true
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	// Rutas relativas/locales son el caso normal del DSL. Las únicas rutas
	// remotas permitidas son http(s); javascript:, file: y data: fuera de la
	// forma image/base64 cerrada se rechazan antes de marcar CSS confiable.
	scheme := strings.ToLower(parsed.Scheme)
	return scheme == "" || scheme == "http" || scheme == "https"
}

var safeBackgroundDataImagePattern = regexp.MustCompile(`^data:image/(?:png|jpeg|gif|webp|avif);base64,[A-Za-z0-9+/]+={0,2}$`)

// quizResultLabels arma una etiqueta por opción (vacía cuando no hay dato)
// para que la plantilla pueda indexarla sin salirse del rango.
func quizResultLabels(results []float64, options int) []string {
	out := make([]string, options)
	for i := range out {
		out[i] = renderer.QuizPollResultLabel(results, i)
	}
	return out
}
