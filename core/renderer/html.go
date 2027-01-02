// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/labels"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
)

// RenderElementToHTML convierte un elemento AST a HTML.
// Soporta todos los tipos de elementos incluyendo mermaid, maps, charts, etc.
// ctx controla el modo de rendering (browser/offline-assets/offline-inline)
// de los elementos que pueden pre-renderizarse vía Chromium — mermaid,
// plantuml, chart, map, y cualquier elemento (p. ej. grid) que los anide.
// Un ctx nil se resuelve a NewDefaultRenderContext() (todo en "browser").
func RenderElementToHTML(element ast.Element, variables map[string]interface{}, ctx *RenderContext) string {
	if ctx.literalCode() {
		variables = withLiteralCode(variables)
	}
	// La línea del elemento acompaña a lo que reporte como no disponible
	// (SetUnavailableReporter); un grid o un bloque especial vuelve a pasar
	// por acá con cada hijo, así que gana el elemento más interno.
	if ctx != nil {
		prev := ctx.renderLine
		ctx.renderLine = element.GetPosition().Line
		defer func() { ctx.renderLine = prev }()
	}
	html := renderElementToHTML(element, variables, ctx)
	switch element.(type) {
	case *ast.ImageElement, *ast.MermaidElement, *ast.PlantUMLElement, *ast.ChartElement,
		*ast.MapElement, *ast.MathElement, *ast.MediaElement, *ast.CodeElement, *ast.CodeGroupElement:
		// Sin markdown inline que pueda traer un ![alt](src): la imagen de
		// bloque ya se resolvió en renderImageElement, y el resto es SVG,
		// data: URIs o código escapado.
		return html
	}
	return resolveInlineImages(html, ctx)
}

// inlineImageTagPattern es exactamente el <img> que ProcessInlineMarkdownSecure
// emite para un ![alt](src) inline (sanitizer.go): src ya pasado por
// SanitizeURL, alt como texto plano escapado y el title opcional del destino.
// El texto del autor llega
// escapado a esa función, así que un "<img" literal del documento nunca tiene
// esta forma.
var inlineImageTagPattern = regexp.MustCompile(`<img src="([^"]*)" alt="([^"]*)"((?: title="[^"]*")?)>`)

// resolveInlineImages aplica a las imágenes inline de un párrafo, ítem de
// lista, celda o cita la misma resolución que renderImageElement le da a una
// imagen de bloque. Antes no pasaban por ningún lado: en offline-inline (la
// ruta de PDF) quedaba el src relativo aunque el archivo existiera, y como el
// PDF se imprime desde about:blank, Chromium mostraba siempre el ícono de
// imagen rota. Ahora una fuente local se inlinea como data: URI (con el mismo
// confinamiento a AssetRoot), y una que falta o queda fuera de la raíz deja
// el marcador inline con su alt. Fuera de offline-inline se conserva el src
// salvo que escape de AssetRoot. Es idempotente: un data: URI ya no es local.
func resolveInlineImages(html string, ctx *RenderContext) string {
	if ctx == nil || (ctx.AssetRoot == "" && !blocksRemoteImages(ctx)) || !strings.Contains(html, "<img ") {
		return html
	}
	return inlineImageTagPattern.ReplaceAllStringFunc(html, func(tag string) string {
		m := inlineImageTagPattern.FindStringSubmatch(tag)
		src, alt := UnescapeHTML(m[1]), m[2]
		if remoteImageBlocked(src, ctx) {
			return inlineImageUnavailableHTML(alt, src, ctx)
		}
		uri, status := inlineLocalAsset(src, ctx, 0, "IMAGE", "image")
		switch {
		case status == localAssetInlined:
			return fmt.Sprintf(`<img src="%s" alt="%s"%s>`, uri, alt, m[3])
		case status == localAssetUnavailable || localImageEscapesRoot(src, ctx):
			return inlineImageUnavailableHTML(alt, src, ctx)
		}
		reportMissingKeptAsset(src, unavailableImage, ctx)
		return tag
	})
}

func renderElementToHTML(element ast.Element, variables map[string]interface{}, ctx *RenderContext) string {
	switch elem := element.(type) {
	case *ast.TextElement:
		return renderTextElement(elem, variables)

	case *ast.HeadingElement:
		return renderHeadingElement(elem, variables)

	case *ast.PointsElement:
		return renderPointsElement(elem, variables)

	case *ast.CodeElement:
		return renderCodeElement(elem, variables)

	case *ast.ImageElement:
		return renderImageElement(elem, variables, ctx)

	case *ast.TableElement:
		return renderTableElement(elem, variables, ctx)

	case *ast.QuoteElement:
		return renderQuoteElement(elem, variables)

	case *ast.ChecklistElement:
		return renderChecklistElement(elem, variables)

	case *ast.QuizElement:
		return renderQuizElement(elem, variables, ctx)

	case *ast.PollElement:
		return renderPollElement(elem, variables, ctx)

	case *ast.MetricElement:
		return renderMetricElement(elem, variables)

	case *ast.MermaidElement:
		return renderMermaidElement(elem, variables, ctx)

	case *ast.PlantUMLElement:
		return renderPlantUMLElement(elem, variables, ctx)

	case *ast.ChartElement:
		return renderChartElement(elem, variables, ctx)

	case *ast.MapElement:
		return renderMapElement(elem, variables, ctx)

	case *ast.SpecialBlockElement:
		return renderSpecialBlockElement(elem, variables, ctx)

	case *ast.CodeGroupElement:
		return renderCodeGroupElement(elem, variables, ctx)

	case *ast.GridElement:
		return renderGridElement(elem, variables, ctx)

	case *ast.MathElement:
		return renderMathElement(elem, variables, ctx)

	case *ast.MediaElement:
		return renderMediaElement(elem, variables, ctx)

	default:
		return fmt.Sprintf("<!-- Unsupported element type: %T -->", element)
	}
}

// renderTextElement procesa elementos de texto con Markdown
func renderTextElement(elem *ast.TextElement, variables map[string]interface{}) string {
	var content string

	// Si es HTML crudo (un heading de subsección), HeadingContentHTML lo
	// vuelve a armar desde la fuente con las {{variables}} ya sustituidas,
	// igual que un párrafo; sin fuente, sustituye sobre el HTML de confianza
	// escapando solo el valor y sin entrar a las etiquetas.
	// Ver docs/SECURITY_AUDIT_2026-07.md, CR-2.
	if elem.IsRawHTML {
		content = HeadingContentHTML(elem, variables)
	} else {
		content = ProcessTextWithVariablesAndMarkdownSecure(elem.Content, variables)
	}

	// Si el contenido ya contiene un tag HTML block-level (h1-h6), no envolverlo en <p>
	// Esto es importante para DocLang donde los headers de subsección son HTML directo
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "<h1") || strings.HasPrefix(trimmed, "<h2") ||
		strings.HasPrefix(trimmed, "<h3") || strings.HasPrefix(trimmed, "<h4") ||
		strings.HasPrefix(trimmed, "<h5") || strings.HasPrefix(trimmed, "<h6") {
		return content
	}

	// ProcessInlineMarkdownSecure (arriba) puede meter un <ul> en CUALQUIER
	// posición del string, no solo al principio — "Antes de la lista:\n-
	// item 1\n- item 2" produce "Antes de la lista:<ul>...</ul>", prosa y
	// lista en el MISMO string de contenido (es la única lista que ese
	// procesador sabe generar; no hay forma "- " ordenada). <ul> es
	// contenido de flujo, no fraseo: <p> solo admite fraseo, así que
	// envolver esto en <p>...</p> es HTML inválido (un navegador real cierra
	// el <p> antes del <ul> al parsear, partiendo el nodo de forma que el
	// autor no pidió) — html-validate lo marca. No hace falta que empiece
	// con la lista, a diferencia del chequeo de headings de arriba (un
	// heading SIEMPRE es un TextElement de una sola línea que ES el
	// heading, nunca mezclado con prosa antes). Encontrado al agregar
	// reconstrucción de prosa entre elementos anidados dentro de un
	// ":::bloque" (PR-9): esa prosa sintética SÍ puede mezclar líneas
	// sueltas con líneas "- item" en el mismo TextElement, algo que a nivel
	// top nunca pasa (PointsParser se adelanta a TextParser en el registry
	// y separa la lista en su propio PointsElement antes de que esto se
	// vuelva un problema). No envolver es seguro: el contenedor que recibe
	// este HTML (un <div>, el body del documento) admite texto y bloques
	// como hijos directos por igual.
	return wrapTextHTML(content)
}

// wrapTextHTML envuelve en <p> el HTML de un párrafo, salvo que traiga una
// lista (ver el comentario de arriba).
func wrapTextHTML(content string) string {
	// Tampoco la prosa de un ":::bloque" con varios párrafos, que ya trae
	// cada uno en su <p> (renderProseWithLists): un <p> dentro de otro es
	// HTML inválido.
	if strings.Contains(content, "<ul") || strings.Contains(content, "<ol") || strings.Contains(content, "<p>") {
		return content
	}
	return fmt.Sprintf("<p>%s</p>", content)
}

// renderPointsElement procesa listas (ordenadas o no ordenadas) a cualquier
// profundidad; ver block_lists.go.
func renderPointsElement(elem *ast.PointsElement, variables map[string]interface{}) string {
	if typedPoints(elem.Items) {
		return renderTypedPoints(elem.Items, elem.ListType, elem.Start, variables)
	}
	return renderLegacyPoints(elem.Items, elem.ListType, elem.Start, variables)
}

func typedPoints(items []ast.PointItem) bool {
	for _, item := range items {
		if item.SubListType != "" || typedPoints(item.SubPoints) {
			return true
		}
	}
	return false
}

func renderTypedPoints(items []ast.PointItem, listType string, start *int64, variables map[string]interface{}) string {
	if start == nil && len(items) > 0 {
		start = items[0].Ordinal
	}
	var html strings.Builder
	html.WriteString(openList(listType, start))
	for _, item := range items {
		html.WriteString(openPoint(&item, variables))
		if len(item.SubPoints) > 0 {
			html.WriteString(renderTypedPoints(item.SubPoints, item.SubListType, item.SubListStart, variables))
		}
		html.WriteString("</li>")
	}
	html.WriteString(closeList(listType))
	return html.String()
}

// renderCodeElement procesa bloques de código con syntax highlighting. Con la
// opción de código literal (RenderContext.LiteralCode, que RenderElementToHTML
// pasa en variables, ver withLiteralCode) el cuerpo queda literal (issue #487);
// si no, sustituye `{{nombre}}` como siempre.
func renderCodeElement(elem *ast.CodeElement, variables map[string]interface{}) string {
	content := codeBody(elem.Content, variables)
	// Escapar HTML en el contenido del código para prevenir inyección
	content = EscapeHTML(content)
	language := elem.Language
	if language == "" {
		language = "plaintext"
	}
	// Sanitizar el nombre del lenguaje para prevenir inyección en el atributo class
	language = EscapeHTMLAttribute(language)
	block := fmt.Sprintf(`<pre><code class="language-%s">%s</code></pre>`, language, content)
	if elem.Filename == "" {
		return block
	}
	// Nombre de archivo (code-filename-v1) como pie del bloque.
	return fmt.Sprintf(`<figure class="code-block"><figcaption class="code-filename">%s</figcaption>%s</figure>`, EscapeHTML(elem.Filename), block)
}

// renderImageElement procesa imágenes con caption opcional. ctx puede ser
// nil (mismo contrato que el resto de RenderElementToHTML) — solo se
// consulta para el inlineo de fuentes locales bajo offline-inline (issue
// #167, ver TryInlineLocalImage).
func renderImageElement(elem *ast.ImageElement, variables map[string]interface{}, ctx *RenderContext) string {
	source := ProcessVariables(elem.Source, variables)
	alt := proseLineVariables(elem.Alt, variables)
	caption := proseLineVariables(elem.Caption, variables)

	// Escapar atributos para prevenir inyección
	alt = EscapeHTMLAttribute(alt)
	caption = EscapeHTML(caption)

	// issue #239: Number lo asigna el pase de numeración (xref.Transform,
	// built-in de #240) ANTES de renderizar — si Label estaba vacío nunca
	// corrió, Number queda en 0 y no se antepone nada (mismo comportamiento
	// que hoy). id=ancla usa xref.AnchorID — DEBE coincidir byte a byte con
	// el href="#..." que xref.ResolveRefs generó para los \ref a este label.
	idAttr := ""
	captionPrefix := ""
	if elem.Label != "" && elem.Number > 0 {
		idAttr = fmt.Sprintf(` id="%s"`, xref.AnchorID(elem.Label))
		// ctx puede ser nil acá (ver el doc comment de TryInlineLocalImage
		// más abajo: esta función es alcanzable sin pasar por
		// resolveRenderContext) — Labels("") cae al default "es".
		captionPrefix = fmt.Sprintf("%s %d: ", xref.Labels(contextLang(ctx))[xref.KindFigure], elem.Number)
	}

	// inlineLocalAsset produce su propio data: URI ya seguro para
	// interpolar (el alfabeto base64 no puede romper un atributo entre
	// comillas) — NO pasa por SanitizeURL, que rechaza el scheme "data"
	// (sanitizer.go) y descartaría exactamente lo que esta rama acaba de
	// construir. Solo se intenta cuando corresponde (ctx.ImageMode ==
	// "offline-inline" y la fuente es local); en cualquier otro caso cae
	// al SanitizeURL(source) de siempre.
	//
	// Una fuente local que en offline-inline no se pudo leer (falta, o
	// quedó fuera de AssetRoot) ya no deja un <img> con el src relativo:
	// en un PDF ese src no resuelve nunca (about:blank, ver
	// TryInlineLocalImage) y Chromium imprimía su ícono de imagen rota,
	// mientras el DOCX dejaba un marcador. Ahora sale un marcador con el
	// texto alternativo, y el aviso del log sigue siendo el de siempre. En
	// los demás modos (la vista previa del navegador) el src relativo se
	// conserva porque el visor lo resuelve, salvo que el confinamiento ya
	// sepa que la ruta escapa de AssetRoot.
	if remoteImageBlocked(source, ctx) {
		return imageUnavailableHTML(alt, caption, idAttr, captionPrefix, elem.Source, ctx)
	}
	inlined, status := inlineLocalAsset(source, ctx, 0, "IMAGE", "image")
	switch {
	case status == localAssetInlined:
		source = inlined
	case status == localAssetUnavailable || localImageEscapesRoot(source, ctx):
		return imageUnavailableHTML(alt, caption, idAttr, captionPrefix, elem.Source, ctx)
	default:
		reportMissingKeptAsset(source, unavailableImage, ctx)
		// Sanitizar URL de la imagen para prevenir javascript: y data: URIs
		// peligrosas. Un destino <mi carpeta/a.png> trae el espacio literal:
		// se codifica para que el src sea una URL válida.
		source = SanitizeURL(EscapeURLSpaces(source))
	}

	if source == "" {
		// Si la URL es peligrosa, no renderizar la imagen
		if ctx != nil && ctx.Logger != nil {
			ctx.Logger.Warn("[IMAGE] image source %q blocked: unsafe URL", elem.Source)
		}
		return imageUnavailableHTML(alt, caption, idAttr, captionPrefix, elem.Source, ctx)
	}

	// El título del destino Markdown (image-title-v1) va al atributo title.
	titleAttr := ""
	if elem.Title != "" {
		titleAttr = ` title="` + EscapeHTMLAttribute(proseLineVariables(elem.Title, variables)) + `"`
	}
	if caption != "" {
		return fmt.Sprintf(`<figure%s><img src="%s" alt="%s"%s><figcaption>%s%s</figcaption></figure>`,
			idAttr, source, alt, titleAttr, captionPrefix, caption)
	}
	if idAttr != "" {
		return fmt.Sprintf(`<figure%s><img src="%s" alt="%s"%s></figure>`, idAttr, source, alt, titleAttr)
	}
	return fmt.Sprintf(`<img src="%s" alt="%s"%s>`, source, alt, titleAttr)
}

// TryInlineLocalImage lee una imagen local del filesystem y la devuelve
// como data: URI, para el modo offline-inline (issue #167): el pipeline de
// PDF inyecta el HTML final en about:blank vía Page.SetDocumentContent
// (docs/SECURITY_AUDIT_2026-07.md, AL-5), que no tiene base URL contra la
// cual una <img src="ruta/relativa"> pueda resolver — sin inlinear, esa
// imagen queda rota en CUALQUIER PDF, exista o no el archivo. Retorna
// ("", false) cuando no aplica o falla; el caller cae al SanitizeURL(source)
// de siempre, sin cambio de comportamiento.
//
// Deliberadamente NO pasa por SanitizeURL/ValidateURLScheme: ambas rechazan
// el scheme "data" (sanitizer.go), que es justo lo que esta función
// produce — mismo criterio que ya usan renderChartOfflineInline y
// renderMapOfflineInline más abajo en este archivo, que tampoco sanitizan
// su propio data: URI. Los bytes los lee ESTE proceso Go en build time,
// desde una ruta confinada a ctx.AssetRoot (util.ResolveConfinedPath —
// mismo confinamiento AL-4 que ya aplica a la incrustación de imágenes en
// DOCX/PPTX) — nada se busca desde el contexto de la página renderizada,
// así que el modelo de amenaza de AL-5 (una página no confiable
// alcanzando fuera de su sandbox) no aplica acá.
//
// Exportada: slidelang tiene su propio camino de render de ImageElement
// (data/converter.go + template/base.go, no pasa por RenderElementToHTML),
// pero quiere el mismo comportamiento — reusar esta función evita una
// segunda implementación de una ruta con confinamiento de filesystem.
//
// A diferencia de los demás métodos de este archivo que leen ctx.Logger,
// esta función es alcanzable SIN pasar antes por resolveRenderContext —
// ninguna de las dos rutas que la llaman (renderImageElement más arriba, vía
// RenderElementToHTML; el converter.go de slidelang, directo) garantiza que
// ctx ya fue normalizado. Un *RenderContext armado a mano con Logger sin
// asignar (zero-value nil) truena con nil-pointer en el primer .Warn() de
// abajo — hallazgo de code-review; ya pasó una vez en esta misma serie, con
// los literales de slidelang en offline.go que salieron sin Logger y
// necesitaron un commit de seguimiento. logger acá abajo es la misma
// normalización que resolveRenderContext le aplicaría a ctx.Logger, sin
// mutar el ctx del caller.
func TryInlineLocalImage(source string, ctx *RenderContext) (string, bool) {
	return tryInlineLocalAsset(source, ctx, 0, "IMAGE", "image")
}

// maxInlineMediaBytes limita TryInlineLocalMedia (issue #181): un video/
// audio local puede ser mucho más grande que cualquier imagen real, y
// base64 infla ~33% el resultado que cruza el socket CDP vía
// Page.SetDocumentContent — un archivo de 100MB se vuelve ~134MB de HTML
// inyectado. TryInlineLocalImage (arriba) NO tiene este cap a propósito:
// ya está publicada (v2.19.0) y agregarle un límite ahí sería una
// regresión de comportamiento para cualquier imagen real por encima del
// cap, que volvería a caer en el "src relativo roto" que #167 existió
// para arreglar. 64 MiB es generoso para cualquier imagen real (no
// debería regresar nada de #167) pero acota el peor caso de video.
const maxInlineMediaBytes = 64 * 1024 * 1024

// TryInlineLocalMedia es el equivalente de TryInlineLocalImage (issue
// #167) para <video>/<audio> locales bajo offline-inline (issue #181) —
// mismo confinamiento AL-4 (util.ResolveConfinedPath), mismo contrato de
// retorno ("", false) cuando no aplica o falla. Nombre separado en vez de
// generalizar TryInlineLocalImage a "TryInlineLocalAsset": esa función ya
// está publicada (core/v2.19.0) y renombrarla forzaría a los consumidores
// a migrar en el mismo release — mantenerla intacta y agregar esta al
// lado es un cambio puramente aditivo.
//
// La justificación real de este símbolo es --format html
// --render-mode offline-inline, NO --format pdf: headless Chromium
// capturando un <video>/<audio> en un PDF solo muestra el poster/primer
// frame en el mejor caso (ver el doc comment de renderMediaElement), así
// que inlinear los bytes de un video en un PDF que no puede reproducirlo
// no compra mucho. En un HTML offline-inline autocontenido, el video
// local sí reproduce de verdad.
func TryInlineLocalMedia(source string, ctx *RenderContext) (string, bool) {
	return tryInlineLocalAsset(source, ctx, maxInlineMediaBytes, "MEDIA", "media source")
}

// tryInlineLocalAsset es la lógica compartida entre TryInlineLocalImage y
// TryInlineLocalMedia. maxBytes <= 0 significa sin límite (el contrato
// histórico de TryInlineLocalImage); tag/kind alimentan el mensaje de
// log — p. ej. tag="IMAGE" kind="image" reproduce exactamente el texto
// que TryInlineLocalImage ya emitía antes de esta extracción.
func tryInlineLocalAsset(source string, ctx *RenderContext, maxBytes int64, tag, kind string) (string, bool) {
	uri, status := inlineLocalAsset(source, ctx, maxBytes, tag, kind)
	return uri, status == localAssetInlined
}

// localAssetStatus distingue, para inlineLocalAsset, una fuente a la que el
// inlineo no aplica (no es offline-inline, no hay AssetRoot, es remota) de
// una fuente local que debía inlinearse y no se pudo.
type localAssetStatus int

const (
	localAssetNotApplicable localAssetStatus = iota
	localAssetInlined
	localAssetUnavailable
)

// inlineLocalAsset es tryInlineLocalAsset con el motivo del fallo: el
// <img> de renderImageElement necesita saber si la fuente local quedó sin
// resolver (para no dejar un src roto) o si simplemente no tocaba inlinear.
func inlineLocalAsset(source string, ctx *RenderContext, maxBytes int64, tag, kind string) (string, localAssetStatus) {
	if ctx == nil || ctx.ImageMode != "offline-inline" || source == "" || ctx.AssetRoot == "" {
		return "", localAssetNotApplicable
	}
	logger := ctx.Logger
	if logger == nil {
		logger = util.NewNoop()
	}
	parsed, err := url.Parse(source)
	if err != nil || parsed.Scheme != "" {
		// Remoto (http/https/mailto/...) o ya es un data: URI — nada que inlinear.
		return "", localAssetNotApplicable
	}

	// La fuente es una URL: "mi%20carpeta/a.png" es el archivo
	// "mi carpeta/a.png", y "a.png?v=2" es el archivo "a.png", igual que lo
	// resuelve el navegador en modo browser (parsed.Path ya viene
	// decodificado y sin query ni fragmento).
	resolved, err := util.ResolveConfinedPathFrom(ctx.AssetRoot, ctx.AssetBaseDir, parsed.Path)
	if err != nil {
		logger.Warn("[%s] local %s %q rejected: %v", tag, kind, source, err)
		return "", localAssetUnavailable
	}

	if maxBytes > 0 {
		if info, err := os.Stat(resolved); err == nil && info.Size() > maxBytes {
			logger.Warn("[%s] local %s %q (%d bytes) exceeds the %d byte inline limit, left unresolved", tag, kind, source, info.Size(), maxBytes)
			return "", localAssetUnavailable
		}
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		logger.Warn("[%s] failed to read local %s %q: %v", tag, kind, source, err)
		return "", localAssetUnavailable
	}

	mimeType := mime.TypeByExtension(filepath.Ext(resolved))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return fmt.Sprintf("data:%s;base64,%s", mimeType, base64Encode(data)), localAssetInlined
}

// remoteImageBlocked dice si src es una imagen http(s) (o "//host/...") que
// esta salida de build no debe pedir (ver RenderContext.AllowRemoteImages), y
// en ese caso deja el aviso.
func remoteImageBlocked(src string, ctx *RenderContext) bool {
	if !blocksRemoteImages(ctx) {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	remote := scheme == "http" || scheme == "https" || (scheme == "" && u.Host != "")
	if !remote {
		return false
	}
	logger := ctx.Logger
	if logger == nil {
		logger = util.NewNoop()
	}
	logger.Warn("[IMAGE] remote image %q was not fetched: build-time outputs (PDF, offline HTML) do not download images unless remote images are explicitly allowed (--allow-remote-images)", src)
	return true
}

// localImageEscapesRoot dice si una fuente de imagen local relativa escapa de
// AssetRoot (con ".." o por un symlink) en HTML offline-assets, la única
// salida de build que deja el src relativo: ahí una ruta que el
// confinamiento rechaza no se debe mostrar, igual que en el PDF y el DOCX.
// En modo browser (o sin ImageMode) no se consulta nunca: el src relativo lo
// resuelve el visor, como dicen --base-dir y el esquema del MCP, y la vista
// previa de VS Code compila una copia temporal con --asset-root en el
// directorio del archivo, así que una imagen en ../images/ es legítima. En
// offline-inline lo resuelve inlineLocalAsset. Una ruta absoluta no cuenta:
// puede ser una URL relativa a la raíz del sitio.
func localImageEscapesRoot(source string, ctx *RenderContext) bool {
	if ctx == nil || ctx.ImageMode != "offline-assets" || ctx.AssetRoot == "" || source == "" {
		return false
	}
	parsed, err := url.Parse(source)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || strings.HasPrefix(source, "/") || filepath.IsAbs(source) {
		return false
	}
	if _, err := util.ResolveConfinedPathFrom(ctx.AssetRoot, ctx.AssetBaseDir, parsed.Path); err != nil {
		if errors.Is(err, util.ErrPathEscapesBase) {
			logger := ctx.Logger
			if logger == nil {
				logger = util.NewNoop()
			}
			logger.Warn("[IMAGE] local image %q rejected: %v", source, err)
			return true
		}
	}
	return false
}

// reportMissingKeptAsset reporta (SetUnavailableReporter) una imagen o un
// medio local que HTML offline-assets deja con su src relativo aunque el
// archivo no exista: la única salida de build que no lo reemplaza por un
// marcador, y el lector vería una imagen rota. No cambia el HTML. Una
// fuente se reporta una sola vez por contexto: un grid vuelve a resolver las
// imágenes de sus hijos y la línea que queda es la del hijo.
func reportMissingKeptAsset(source string, kind unavailableKind, ctx *RenderContext) {
	if ctx == nil || ctx.unavailableReporter == nil || ctx.ImageMode != "offline-assets" || ctx.AssetRoot == "" || source == "" {
		return
	}
	parsed, err := url.Parse(source)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || strings.HasPrefix(source, "/") || filepath.IsAbs(source) {
		return
	}
	// parsed.Path: sin query ni fragmento ("a.png?v=2" es el archivo a.png).
	resolved, err := util.ResolveConfinedPathFrom(ctx.AssetRoot, ctx.AssetBaseDir, parsed.Path)
	if err != nil {
		return // fuera de la raíz: ya es un marcador (localImageEscapesRoot)
	}
	if _, err := os.Stat(resolved); err == nil {
		return
	}
	if ctx.reportedKeptAssets == nil {
		ctx.reportedKeptAssets = map[string]bool{}
	}
	if ctx.reportedKeptAssets[source] {
		return
	}
	ctx.reportedKeptAssets[source] = true
	reportUnavailable(ctx, kind, source)
}

// tableUsesCellStructure reports whether elem.Cells declares anything that
// isn't exactly the shape ast.DeriveCellsFromFlat would produce for a
// simple table (row 0 entirely IsHeader+Scope="col"+no span, every body row
// entirely non-header+no scope+no span) — the case where it's worth paying
// for the more expensive render path (renderTableCells).
//
// This used to only check ColSpan/RowSpan/Scope=="row", which missed a
// real-world case: a `cells:` author can mark a cell IsHeader (with
// scope=="" or "col") inside a body row, or lead with a first row that
// isn't fully header — with the narrower check, that table fell through to
// the Headers/Rows path below, which renders every cell as a plain `<td>`
// while the JSON (elem.Cells) still says isHeader:true, so HTML and JSON
// disagreed and the a11y-relevant `<th>` was silently lost. Comparing
// against the full simple-table shape instead of just span/row-scope
// catches that.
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

// renderMediaElement processes embedded audio/video (issue #21).
// elem.MediaType is validated against the fixed "video"/"audio" allowlist
// before being used as a tag name — never interpolated raw — because,
// unlike the rest of this element's fields, MediaType can arrive from an
// external filter via the JSON --filter pipeline (issue #240), not just
// this package's own parser; same defensive pattern as SanitizeColor/
// inlineSpanTokens. Source goes through SanitizeURL (blocks javascript:/
// data:/vbscript:/file:), same as renderImageElement — unless
// TryInlineLocalMedia (issue #181) already resolved it to a data: URI, in
// which case SanitizeURL is skipped entirely (it rejects the "data" scheme
// by design; see the equivalent comment on renderImageElement).
//
// ctx can be nil (same contract as the rest of RenderElementToHTML) — only
// consulted for local-source inlining under offline-inline.
//
// PDF/offline caveat: under chromedp (renderer/chromium) a <video>/<audio>
// doesn't play real content during headless capture — the tag is still
// emitted (with its controls, if Controls=true) showing the initial frame/
// poster, not a limitation introduced here but inherent to capturing video
// with a headless browser with no user interaction. This is why
// TryInlineLocalMedia's real payoff is --format html --render-mode
// offline-inline, not --format pdf — see its doc comment.
func renderMediaElement(elem *ast.MediaElement, variables map[string]interface{}, ctx *RenderContext) string {
	tag := "video"
	if elem.MediaType == "audio" {
		tag = "audio"
	}

	source := ProcessVariables(elem.Source, variables)
	if strings.TrimSpace(source) == "" {
		// Distinct from the SanitizeURL block below: an empty src is missing
		// data, not a blocked dangerous scheme — reporting it as "blocked
		// for security" would mislead the author into thinking SanitizeURL
		// rejected something when nothing was ever provided.
		reportUnavailable(ctx, unavailableMedia, "")
		text := labels.ForLanguage(contextLang(ctx))
		note := fmt.Sprintf(text.Media.MissingSource, text.Media.Type(elem.MediaType))
		return `<div class="media-error"` + contextLabelLanguageAttribute(text.Language, ctx) + `>` + EscapeHTML(note) + `</div>`
	}
	// Un medio local que en offline-inline (el PDF) no se pudo inlinear, o
	// que en offline-assets no existe, sale con su src tal cual, que no
	// resuelve: se reporta como no disponible.
	inlined, status := inlineLocalAsset(source, ctx, maxInlineMediaBytes, "MEDIA", "media source")
	switch status {
	case localAssetInlined:
		source = inlined
	case localAssetUnavailable:
		reportUnavailable(ctx, unavailableMedia, elem.Source)
		source = SanitizeURL(source)
	default:
		reportMissingKeptAsset(source, unavailableMedia, ctx)
		source = SanitizeURL(source)
	}
	if source == "" {
		reportUnavailable(ctx, unavailableMedia, elem.Source)
		text := labels.ForLanguage(contextLang(ctx))
		note := fmt.Sprintf(text.Media.BlockedSource, text.Media.Type(elem.MediaType))
		return `<div class="media-error"` + contextLabelLanguageAttribute(text.Language, ctx) + `>` + EscapeHTML(note) + `</div>`
	}
	// Un video o audio remoto en una salida de build (el PDF, el HTML
	// offline) lo pediría la máquina que compila, igual que una imagen
	// remota (ver RenderContext.AllowRemoteImages).
	if remoteImageBlocked(UnescapeHTML(source), ctx) {
		return unavailableDiv("media-error", unavailableMedia, ctx)
	}

	var attrs strings.Builder
	if elem.Controls {
		attrs.WriteString(" controls")
	}
	if elem.Autoplay {
		attrs.WriteString(" autoplay")
	}
	if elem.Loop {
		attrs.WriteString(" loop")
	}
	if elem.Muted {
		attrs.WriteString(" muted")
	}
	// poster (media-figure-v1): misma política de URL que src. Un poster
	// bloqueado se omite (el video sigue siendo reproducible) en vez de
	// invalidar el elemento.
	if elem.Poster != "" && tag == "video" {
		poster := ProcessVariables(elem.Poster, variables)
		if inlined, ok := TryInlineLocalImage(poster, ctx); ok {
			poster = inlined
		} else {
			poster = SanitizeURL(poster)
		}
		if poster != "" && !remoteImageBlocked(UnescapeHTML(poster), ctx) {
			fmt.Fprintf(&attrs, ` poster="%s"`, poster) // SanitizeURL ya escapa para atributo
		}
	}

	media := fmt.Sprintf(`<%s src="%s"%s></%s>`, tag, source, attrs.String(), tag)
	if elem.Caption == "" {
		return media
	}
	caption := proseLineVariablesSecure(elem.Caption, variables)
	return fmt.Sprintf(`<figure class="media-figure">%s<figcaption>%s</figcaption></figure>`, media, caption)
}

// renderTableElement procesa tablas con headers y rows
func renderTableElement(elem *ast.TableElement, variables map[string]interface{}, ctx *RenderContext) string {
	var html strings.Builder

	// issue #239: ver el comentario equivalente en renderImageElement.
	if elem.Label != "" && elem.Number > 0 {
		fmt.Fprintf(&html, `<table id="%s">`, xref.AnchorID(elem.Label))
	} else {
		html.WriteString("<table>")
	}

	if elem.HasTableRows() {
		renderAuthoredTableRows(&html, elem, variables)
	} else if tableUsesCellStructure(elem) {
		renderTableCells(&html, elem.Cells, variables)
	} else {
		// Headers
		if len(elem.Headers) > 0 {
			html.WriteString("<thead><tr>")
			for j, header := range elem.Headers {
				processedHeader := ProcessTextWithVariablesAndMarkdownSecure(header, variables)
				fmt.Fprintf(&html, `<th scope="col"%s%s>%s</th>`, tableTokenCellClass(header), tableColumnAlignAttr(elem.ColumnAlign, j), processedHeader)
			}
			html.WriteString("</tr></thead>")
		}

		// Rows
		html.WriteString("<tbody>")
		for _, row := range elem.Rows {
			html.WriteString("<tr>")
			for j, cell := range row {
				processedCell := ProcessTextWithVariablesAndMarkdownSecure(cell, variables)
				fmt.Fprintf(&html, "<td%s%s>%s</td>", tableTokenCellClass(cell), tableColumnAlignAttr(elem.ColumnAlign, j), processedCell)
			}
			html.WriteString("</tr>")
		}
		html.WriteString("</tbody>")
	}

	html.WriteString("</table>")

	// Caption opcional
	if elem.Caption != "" {
		caption := proseLineVariablesSecure(elem.Caption, variables)
		prefix := ""
		if elem.Label != "" && elem.Number > 0 {
			lang := ""
			if ctx != nil {
				lang = ctx.Lang
			}
			prefix = fmt.Sprintf("%s %d: ", xref.Labels(lang)[xref.KindTable], elem.Number)
		}
		fmt.Fprintf(&html, `<p class="table-caption">%s%s</p>`, prefix, caption)
	}

	return html.String()
}

// tableColumnAlignAttr devuelve el atributo de alineación de la columna col
// según ColumnAlign (table-align-v1: la fila delimitadora de una tabla
// Markdown), o "" si la columna no declara ninguna, para que una tabla sin
// alineación salga byte a byte igual que antes. El valor pasa por una lista
// cerrada en vez de interpolarse: ColumnAlign puede venir de un AST externo
// (filtro, JSON) que no pasó por ast.ValidateColumnAlign.
//
// Es un style y no una clase para que la alineación viaje con la tabla a
// cualquier página que reuse este renderer, sin depender de una regla en la
// hoja de estilos de cada una; la CSP de la salida ya admite estilos inline
// (style-src 'unsafe-inline', ver csp.go). Gana sobre el text-align: left de
// "table th, table td" del tema por especificidad.
//
// Solo lo usa la forma Headers/Rows: ColumnAlign solo existe en una tabla
// con pipes, que nunca toma las formas tableRows/cells (ver
// formatter.formatTableElement), y en ellas un colspan/rowspan rompe la
// correspondencia entre la posición de la celda y la columna.
func tableColumnAlignAttr(columnAlign []string, col int) string {
	if col >= len(columnAlign) {
		return ""
	}
	switch columnAlign[col] {
	case "left", "center", "right":
		return ` style="text-align: ` + columnAlign[col] + `"`
	}
	return ""
}

// tableIDTokenMaxRunes y tableIDTokenPattern definen la forma de un ID de
// requisito u objetivo ("OB-1", "RF-12", "NFR-SEG-3"): mayúsculas y dígitos
// en dos a cuatro grupos separados por guion, empezando con letra, de hasta
// 12 caracteres. Una versión anterior aceptaba cualquier token corto con
// guion o barra y fijaba también fechas ("2026-11-02/2026-12"), "co-op" o
// URLs cortas: una tabla de ocho columnas de fechas se salía de la página
// del PDF. Las marcas de énfasis o código alrededor ("**RF-12**") no cuentan.
const tableIDTokenMaxRunes = 12

var tableIDTokenPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]*(-[A-Z0-9]+){1,3}$`)

// tableIDToken dice si el contenido de una celda es un ID corto (ver
// tableIDTokenPattern). El DOCX de doclang usa el mismo criterio al repartir
// el ancho de las columnas (docxIsShortToken).
func tableIDToken(raw string) bool {
	t := strings.Trim(strings.TrimSpace(raw), "*_`")
	return utf8.RuneCountInString(t) <= tableIDTokenMaxRunes && tableIDTokenPattern.MatchString(t)
}

// tableTokenCellClass devuelve ` class="cell-token"` para una celda que es un
// ID corto (tableIDToken). El guion es una oportunidad de corte de línea
// (UAX #14) que hyphens/word-break/overflow-wrap no quitan, así que en una
// columna angosta junto a columnas de texto largo Chromium partía el ID en
// "RF-" / "12". La clase lleva white-space: nowrap (document_html.go) y la
// tabla automática le da a la columna el ancho del ID. Cualquier otra celda
// no lleva clase y se sigue partiendo como siempre.
func tableTokenCellClass(raw string) string {
	if !tableIDToken(raw) {
		return ""
	}
	return ` class="cell-token"`
}

// renderAuthoredTableRows follows portable section semantics. Validation
// prevents rowspans from crossing these HTML row-group boundaries.
func renderAuthoredTableRows(html *strings.Builder, elem *ast.TableElement, variables map[string]interface{}) {
	current := ""
	for i, row := range elem.TableRows {
		section := row.Section
		if section == "" {
			section = "body"
		}
		tag := map[string]string{"header": "thead", "body": "tbody", "footer": "tfoot"}[section]
		if tag != current {
			if current != "" {
				fmt.Fprintf(html, "</%s>", current)
			}
			fmt.Fprintf(html, "<%s>", tag)
			current = tag
		}
		writeTableCellRow(html, elem.Cells[i], variables)
	}
	if current != "" {
		fmt.Fprintf(html, "</%s>", current)
	}
}

// renderTableCells emits <thead>/<tbody> from the real cell structure
// (issue #20), honoring colspan/rowspan/scope per cell — unlike
// renderTableElement's Headers/Rows path, which can express none of the
// three. The leading row is treated as <thead> only if ALL of its cells are
// IsHeader AND none declares RowSpan > 1 (issue #51) — a RowSpan on a row-0
// cell reaches into row 1, which this function puts inside <tbody>, and a
// rowspan crossing the <thead>/<tbody> boundary has no consistent
// browser/AT interpretation. This deliberately DIVERGES from
// ast.FlattenCellsToRows, which still derives Headers/Rows on IsHeader
// alone: that flat view feeds doclang's markdown/DOCX output, where a
// table with no Headers renders with no header row (markdown) or is
// dropped outright (`docx.go`'s `if len(elem.Headers) == 0 { return nil
// }`) — strictly worse than the malformed <thead> this guard prevents.
// Same criterion as slidelang's cellsLeadIsHeader
// (data/converter.go, PR #50, issue #51's fix on the core side).
func renderTableCells(html *strings.Builder, cells [][]ast.TableCell, variables map[string]interface{}) {
	if len(cells) == 0 {
		return
	}

	leadIsHeader := len(cells[0]) > 0
	for _, c := range cells[0] {
		if !c.IsHeader || c.RowSpan > 1 {
			leadIsHeader = false
			break
		}
	}

	bodyStart := 0
	if leadIsHeader {
		html.WriteString("<thead>")
		writeTableCellRow(html, cells[0], variables)
		html.WriteString("</thead>")
		bodyStart = 1
	}

	html.WriteString("<tbody>")
	for _, row := range cells[bodyStart:] {
		writeTableCellRow(html, row, variables)
	}
	html.WriteString("</tbody>")
}

// writeTableCellRow emits a <tr> with one cell per ast.TableCell.
// cell.Scope is validated against the fixed "row"/"col" allowlist before
// being interpolated — any other value is discarded instead of being
// emitted raw into the attribute (same defensive pattern as
// SanitizeColor/inlineSpanTokens: never interpolate an arbitrary
// author-supplied value without going through an allowlist).
func writeTableCellRow(html *strings.Builder, row []ast.TableCell, variables map[string]interface{}) {
	html.WriteString("<tr>")
	for _, cell := range row {
		tag := "td"
		var attrs strings.Builder
		if cell.IsHeader {
			tag = "th"
			if cell.Scope == "row" || cell.Scope == "col" {
				fmt.Fprintf(&attrs, ` scope="%s"`, cell.Scope)
			}
		}
		if cell.ColSpan > 1 {
			fmt.Fprintf(&attrs, ` colspan="%d"`, cell.ColSpan)
		}
		if cell.RowSpan > 1 {
			fmt.Fprintf(&attrs, ` rowspan="%d"`, cell.RowSpan)
		}
		attrs.WriteString(tableTokenCellClass(cell.Content))
		processedContent := ProcessTextWithVariablesAndMarkdownSecure(cell.Content, variables)
		fmt.Fprintf(html, "<%s%s>%s</%s>", tag, attrs.String(), processedContent, tag)
	}
	html.WriteString("</tr>")
}

// renderQuoteElement procesa citas con autor y fuente opcionales
func renderQuoteElement(elem *ast.QuoteElement, variables map[string]interface{}) string {
	author := proseLineVariablesSecure(elem.Author, variables)
	source := proseLineVariablesSecure(elem.Source, variables)

	var html strings.Builder
	html.WriteString("<blockquote>")
	// Una lista dentro de la cita sale como lista, fuera de todo <p> (un <ul>
	// dentro de <p> es HTML inválido) y anidada como la escribió el autor.
	// Sin listas sale el mismo <p> de siempre.
	html.WriteString(renderQuoteProse(elem.Content, variables, 0))

	if author != "" || source != "" {
		html.WriteString("<footer>")
		if author != "" {
			fmt.Fprintf(&html, "— %s", author)
		}
		if source != "" {
			if author != "" {
				html.WriteString(", ")
			}
			fmt.Fprintf(&html, "<cite>%s</cite>", source)
		}
		html.WriteString("</footer>")
	}

	html.WriteString("</blockquote>")
	return html.String()
}

// renderChecklistElement procesa listas de tareas con checkboxes. Las
// sub-tareas, a cualquier profundidad, viven DENTRO del <li> de su tarea
// (issue #173, element-permitted-content/wcag): un <ul> hermano de <li> tras
// cerrarlo es contenido inválido bajo <ul>.
func renderChecklistElement(elem *ast.ChecklistElement, variables map[string]interface{}) string {
	return renderChecklistItems(elem.Items, "checklist", variables)
}

// renderQuizElement y renderPollElement emiten el markup ESTÁTICO de un quiz o
// un poll (issue #198): esta es la única versión que ven DocLang (HTML y PDF) y
// el preview, donde no hay JavaScript. Por eso el quiz sale con la opción
// correcta ya marcada (`.option.correct`) y la explicación visible — un quiz
// que no se puede responder tiene que al menos enseñar la respuesta.
//
// slidelang envuelve esto en su propio `.slidelang-element.slidelang-quiz` y le
// agrega los <button> y el JS de interacción; las clases internas de acá
// (`.question`, `.option`, `.option.correct`, `.explanation`, `.poll-option`)
// son el contrato público que documenta features/themes-styling.md, y el JS de
// slidelang se ata a ellas.
func renderQuizElement(elem *ast.QuizElement, variables map[string]interface{}, ctx *RenderContext) string {
	var html strings.Builder
	fmt.Fprintf(&html, `<div class="quiz" data-answer="%d">`, elem.Answer)

	if elem.Question != "" {
		fmt.Fprintf(&html, `<p class="question">%s</p>`,
			ProcessTextWithVariablesAndMarkdownSecure(elem.Question, variables))
	}

	if len(elem.Options) > 0 {
		html.WriteString(`<ol class="options">`)
		for i, option := range elem.Options {
			class := "option"
			if i == elem.Answer {
				class = "option correct"
			}
			fmt.Fprintf(&html, `<li class="%s" data-index="%d">%s%s</li>`,
				class, i, ProcessTextWithVariablesAndMarkdownSecure(option, variables), resultSpan(elem.Results, i))
		}
		html.WriteString("</ol>")
	}
	html.WriteString(responsesParagraph(elem.Responses, ctx))

	if elem.Explanation != "" {
		fmt.Fprintf(&html, `<p class="explanation">%s</p>`,
			ProcessTextWithVariablesAndMarkdownSecure(elem.Explanation, variables))
	}

	html.WriteString("</div>")
	return html.String()
}

func renderPollElement(elem *ast.PollElement, variables map[string]interface{}, ctx *RenderContext) string {
	var html strings.Builder
	fmt.Fprintf(&html, `<div class="poll" data-multiple="%t">`, elem.Multiple)

	if elem.Question != "" {
		fmt.Fprintf(&html, `<p class="question">%s</p>`,
			ProcessTextWithVariablesAndMarkdownSecure(elem.Question, variables))
	}

	if len(elem.Options) > 0 {
		html.WriteString(`<ol class="options">`)
		for i, option := range elem.Options {
			fmt.Fprintf(&html, `<li class="poll-option" data-index="%d">%s%s</li>`,
				i, ProcessTextWithVariablesAndMarkdownSecure(option, variables), resultSpan(elem.Results, i))
		}
		html.WriteString("</ol>")
	}
	html.WriteString(responsesParagraph(elem.Responses, ctx))

	html.WriteString("</div>")
	return html.String()
}

func renderMetricElement(elem *ast.MetricElement, variables map[string]interface{}) string {
	var html strings.Builder
	fmt.Fprintf(&html, `<section class="metric" data-trend="%s">`, EscapeHTML(elem.Trend))
	if elem.Label != "" {
		fmt.Fprintf(&html, `<p class="metric-label">%s</p>`, proseLineVariablesSecure(elem.Label, variables))
	}
	fmt.Fprintf(&html, `<p class="metric-value">%s</p>`, proseLineVariablesSecure(elem.Value, variables))
	if elem.Delta != "" {
		fmt.Fprintf(&html, `<p class="metric-delta">%s</p>`, proseLineVariablesSecure(elem.Delta, variables))
	}
	if elem.Caption != "" {
		fmt.Fprintf(&html, `<p class="metric-caption">%s</p>`, proseLineVariablesSecure(elem.Caption, variables))
	}
	html.WriteString(`</section>`)
	return html.String()
}

// OfflineElementClasses son las clases CSS literales que renderChartElement/
// renderMermaidElement/renderMapElement (y sus 4 helpers *OfflineAssets/
// *OfflineInline, debajo) emiten para el HTML alcanzable en modos offline —
// issue #123: slidelang las usa para namespacear ese HTML (con el
// prefijo "slidelang-") antes de inyectarlo, ya que ninguna de estas clases
// lleva el prefijo que usa el resto de su generador.
//
// Vive junto a las funciones que las emiten (en vez de en el módulo
// consumidor, slidelang) para que la lista completa quede en el MISMO
// archivo que cualquier futuro cambio a esas funciones — si herramientas de
// análisis estático no bastan para mantenerlas en sync automáticamente
// entre módulos (slidelang/core son módulos Go separados),
// que al menos queden a la vista de quien edite este archivo. Se
// mantuvo una lista análoga hand-copied en slidelang antes de esto y ya
// divergió una vez (issue #123, 2 de ~13 entradas faltantes, encontrado en
// code-review) — slidelang ahora construye su reemplazo namespacing
// A PARTIR de esta lista en vez de copiarla a mano.
var OfflineElementClasses = []string{
	"chart-wrapper",
	"chart-title",
	"chart-image chart-offline",
	"chart-image chart-inline",
	"chart-error",
	"mermaid-container",
	"mermaid-title",
	"mermaid-diagram mermaid-offline",
	"mermaid-diagram mermaid-inline",
	"mermaid-error",
	"map-wrapper",
	"map-title",
	"map-image map-offline",
	"map-image map-inline",
	"map-error",
}

// renderMermaidElement procesa diagramas Mermaid
// Soporta 3 modos: browser (CDN), offline-assets (archivos), offline-inline (SVG embebido)
func renderMermaidElement(elem *ast.MermaidElement, variables map[string]interface{}, ctx *RenderContext) string {
	content := PrepareMermaidContent(ProcessVariables(elem.Content, variables), elem.DiagramType)
	title := substituteLineSecure(elem.Title, variables)

	ctx = resolveRenderContext(ctx)

	var html strings.Builder
	html.WriteString(`<div class="mermaid-container">`)

	if title != "" {
		fmt.Fprintf(&html, `<div class="mermaid-title">%s</div>`, title)
	}

	// Renderizar según el modo
	switch ctx.MermaidMode {
	case "offline-assets":
		// Modo: Renderizar con Chromium y guardar en assets/diagrams/
		html.WriteString(renderMermaidOfflineAssets(content, ctx))

	case "offline-inline":
		// Modo: Renderizar con Chromium e insertar SVG inline
		html.WriteString(renderMermaidOfflineInline(content, ctx))

	default: // "browser" o vacío
		// Modo: Renderizar en browser con Mermaid.js CDN (modo actual)
		html.WriteString(renderMermaidBrowser(content))
	}

	html.WriteString(`</div>`)
	return html.String()
}

// renderMermaidBrowser genera HTML para renderizado browser (CDN).
// Delega en BuildMermaidDiv (mermaid_html.go), el único constructor del div
// escapado, para no re-copiar el patrón literal+EscapeHTML (issue #84).
func renderMermaidBrowser(content string) string {
	return BuildMermaidDiv(content)
}

// renderMermaidOfflineAssets renderiza con Chromium y guarda SVG como archivo
func renderMermaidOfflineAssets(content string, ctx *RenderContext) string {
	if ctx.MermaidFetcher == nil {
		// Fallback si no hay fetcher configurado
		ctx.Logger.Warn("[MERMAID] diagram not rendered: no offline mermaid renderer is configured")
		return unavailableDiv("mermaid-error", unavailableDiagram, ctx)
	}

	// Renderizar y guardar SVG
	relativePath, err := ctx.MermaidFetcher.FetchAndSave(ctx.Ctx, content, filepath.Join(ctx.OutputDir, "assets"))
	if err != nil {
		ctx.Logger.Warn("[MERMAID] failed to render diagram to assets: %v", err)
		return unavailableDiv("mermaid-error", unavailableDiagram, ctx)
	}

	// Generar HTML con referencia al archivo
	text := labels.ForLanguage(contextLang(ctx))
	return fmt.Sprintf(`<img src="assets/%s" alt="%s: Mermaid" class="mermaid-diagram mermaid-offline" type="image/svg+xml"%s>`,
		relativePath, EscapeHTMLAttribute(text.Diagram), contextLabelLanguageAttribute(text.Language, ctx))
}

// renderMermaidOfflineInline renderiza con Chromium e inserta SVG inline
func renderMermaidOfflineInline(content string, ctx *RenderContext) string {
	if ctx.MermaidFetcher == nil {
		// Fallback si no hay fetcher configurado
		ctx.Logger.Warn("[MERMAID] diagram not rendered: no offline mermaid renderer is configured")
		return unavailableDiv("mermaid-error", unavailableDiagram, ctx)
	}

	// Renderizar a SVG inline
	svgContent, err := ctx.MermaidFetcher.FetchInline(ctx.Ctx, content)
	if err != nil {
		ctx.Logger.Warn("[MERMAID] failed to render inline diagram: %v", err)
		return unavailableDiv("mermaid-error", unavailableDiagram, ctx)
	}

	// Insertar SVG directamente en el HTML
	return fmt.Sprintf(`<div class="mermaid-diagram mermaid-inline">%s</div>`, svgContent)
}

// renderMathElement procesa ecuaciones/fórmulas LaTeX (issue #239-B).
// Motor: MathJax con salida SVG (autocontenida, sin web-fonts — no
// requiere tocar renderer/csp.go, a diferencia de KaTeX). Mismos 3 modos que
// Mermaid: browser (CDN, client-side), offline-assets/offline-inline
// (pre-renderizado vía Chromium a SVG, mismo mecanismo de fetcher).
func renderMathElement(elem *ast.MathElement, variables map[string]interface{}, ctx *RenderContext) string {
	content := ProcessVariables(elem.Content, variables)
	caption := EscapeHTML(proseLineVariables(elem.Caption, variables))

	ctx = resolveRenderContext(ctx)

	idAttr := ""
	numberSpan := ""
	if elem.Label != "" && elem.Number > 0 {
		idAttr = fmt.Sprintf(` id="%s"`, xref.AnchorID(elem.Label))
		numberSpan = fmt.Sprintf(`<span class="math-number">(%d)</span>`, elem.Number)
	}

	var html strings.Builder
	fmt.Fprintf(&html, `<div class="math-block"%s>`, idAttr)

	switch {
	case elem.Image != "":
		// math-image-v1: el render ya viene hecho; el número, el ancla y
		// la leyenda son los de siempre.
		html.WriteString(renderMathImage(elem.Image, content, variables, ctx))
	case ctx.MathMode == "offline-assets":
		html.WriteString(renderMathOfflineAssets(content, ctx))
	case ctx.MathMode == "offline-inline":
		html.WriteString(renderMathOfflineInline(content, ctx))
	default: // "browser" o vacío
		html.WriteString(renderMathBrowser(content))
	}
	html.WriteString(numberSpan)

	if caption != "" {
		fmt.Fprintf(&html, `<div class="math-caption">%s</div>`, caption)
	}

	html.WriteString(`</div>`)
	return html.String()
}

// renderMathImage dibuja el render previo de una ecuación (MathElement.Image,
// math-image-v1). La fuente se resuelve con las mismas reglas que la de una
// imagen de bloque (renderImageElement): una remota no se pide en las salidas
// de build salvo --allow-remote-images, una local se inlinea como data: URI
// en offline-inline (la ruta del PDF, que se imprime desde about:blank)
// después de confinarla a AssetRoot, una que escapa de AssetRoot en
// offline-assets no se muestra, y lo demás pasa por SanitizeURL (en browser
// el src relativo queda como está, igual que el de una imagen). El texto
// alternativo es el LaTeX. Un PNG local con pHYs va a su tamaño físico
// (mathImageCSSWidth), el mismo que le da el DOCX. Una fuente que no se
// puede mostrar deja el marcador de ecuación no disponible, sin caer a
// componer el LaTeX: el filtro pidió ese render, y en offline eso pediría
// Chromium.
func renderMathImage(image, latex string, variables map[string]interface{}, ctx *RenderContext) string {
	source := ProcessVariables(image, variables)
	style := ""
	if width, ok := mathImageCSSWidth(source, ctx); ok {
		style = ` style="width:` + strconv.FormatFloat(math.Round(width*100)/100, 'f', -1, 64) + `px;max-width:100%"`
	}
	if remoteImageBlocked(source, ctx) {
		return unavailableDiv("math-error", unavailableEquation, ctx)
	}
	inlined, status := inlineLocalAsset(source, ctx, 0, "MATH", "equation image")
	switch {
	case status == localAssetInlined:
		source = inlined
	case status == localAssetUnavailable || localImageEscapesRoot(source, ctx):
		return unavailableDiv("math-error", unavailableEquation, ctx)
	default:
		source = SanitizeURL(EscapeURLSpaces(source))
	}
	if source == "" {
		ctx.Logger.Warn("[MATH] equation image %q blocked: unsafe URL", image)
		return unavailableDiv("math-error", unavailableEquation, ctx)
	}
	return fmt.Sprintf(`<img src="%s" alt="%s" class="math-diagram math-image"%s>`, source, EscapeHTMLAttribute(latex), style)
}

// renderMathBrowser genera HTML para renderizado browser (CDN, client-side).
// Delega en BuildMathDiv (math_html.go), el único constructor del div
// escapado — mismo patrón que renderMermaidBrowser/BuildMermaidDiv.
func renderMathBrowser(content string) string {
	return BuildMathDiv(content)
}

// renderMathOfflineAssets renderiza con Chromium (MathJax→SVG) y guarda el
// SVG como archivo — mismo patrón que renderMermaidOfflineAssets.
func renderMathOfflineAssets(content string, ctx *RenderContext) string {
	if ctx.MathFetcher == nil {
		ctx.Logger.Warn("[MATH] equation not rendered: no offline math renderer is configured")
		return unavailableDiv("math-error", unavailableEquation, ctx)
	}
	relativePath, err := ctx.MathFetcher.FetchAndSave(ctx.Ctx, content, filepath.Join(ctx.OutputDir, "assets"))
	if err != nil {
		ctx.Logger.Warn("[MATH] failed to render equation to assets: %v", err)
		return unavailableDiv("math-error", unavailableEquation, ctx)
	}
	text := labels.ForLanguage(contextLang(ctx))
	return fmt.Sprintf(`<img src="assets/%s" alt="%s" class="math-diagram math-offline" type="image/svg+xml"%s>`,
		relativePath, EscapeHTMLAttribute(text.Equation), contextLabelLanguageAttribute(text.Language, ctx))
}

// renderMathOfflineInline renderiza con Chromium (MathJax→SVG) e inserta el
// SVG inline — mismo patrón que renderMermaidOfflineInline.
func renderMathOfflineInline(content string, ctx *RenderContext) string {
	if ctx.MathFetcher == nil {
		ctx.Logger.Warn("[MATH] equation not rendered: no offline math renderer is configured")
		return unavailableDiv("math-error", unavailableEquation, ctx)
	}
	svgContent, err := ctx.MathFetcher.FetchInline(ctx.Ctx, content)
	if err != nil {
		ctx.Logger.Warn("[MATH] failed to render inline equation: %v", err)
		return unavailableDiv("math-error", unavailableEquation, ctx)
	}
	return fmt.Sprintf(`<div class="math-diagram math-inline">%s</div>`, svgContent)
}

// renderPlantUMLElement procesa diagramas PlantUML
// Soporta 3 modos: browser (lazy), offline-assets (archivos), offline-inline (SVG embebido)
func renderPlantUMLElement(elem *ast.PlantUMLElement, variables map[string]interface{}, ctx *RenderContext) string {
	content := ProcessVariables(elem.Content, variables)
	title := substituteLineSecure(elem.Title, variables)

	// Sanitizar contenido
	content = SanitizePlantUMLContent(content)

	ctx = resolveRenderContext(ctx)
	content = ApplyPlantUMLTheme(content, ctx.DiagramThemeColors)

	var html strings.Builder
	html.WriteString(`<div class="plantuml-container">`)

	if title != "" {
		fmt.Fprintf(&html, `<div class="plantuml-title">%s</div>`, title)
	}

	// Renderizar según el modo
	switch ctx.PlantUMLMode {
	case "offline-assets":
		// Modo: Descargar y guardar en assets/diagrams/
		html.WriteString(renderPlantUMLOfflineAssets(content, ctx))

	case "offline-inline":
		// Modo: Descargar SVG e insertar inline en el HTML
		html.WriteString(renderPlantUMLOfflineInline(content, ctx))

	default:
		// Modo browser (default): Lazy loading con JavaScript
		html.WriteString(renderPlantUMLBrowser(content, ctx))
	}

	html.WriteString(`</div>`)
	return html.String()
}

// renderPlantUMLBrowser genera HTML con lazy loading (modo por defecto)
func renderPlantUMLBrowser(content string, ctx *RenderContext) string {
	server := ctx.PlantUMLServer
	imageURL := GeneratePlantUMLSVGURL(content, server)
	text := labels.ForLanguage(contextLang(ctx))
	langAttr := contextLabelLanguageAttribute(text.Language, ctx)

	var html strings.Builder

	// Loader animado (se oculta cuando carga la imagen)
	fmt.Fprintf(&html, `
		<div class="plantuml-loader">
			<div class="plantuml-spinner"></div>
			<div class="plantuml-loader-text"%s>%s</div>
		</div>
`, langAttr, EscapeHTML(text.DiagramLoading))

	// Usar <object> para SVG (mejor soporte que <img>). Sin onload= inline: un
	// script-src con nonce (ver csp.go) bloquea atributos onXXX= igual que
	// bloquearía un script inline sin nonce — el "loaded" se activa vía JS en
	// generateInitScripts/wireUpPlantUMLLoadedClass en su lugar.
	fmt.Fprintf(&html, `
		<object type="image/svg+xml" data="%s" class="plantuml-diagram">
			<img src="%s" alt="%s: PlantUML" class="plantuml-fallback"%s>
		</object>
`, imageURL, GeneratePlantUMLPNGURL(content, server), EscapeHTMLAttribute(text.Diagram), langAttr)

	return html.String()
}

// renderPlantUMLOfflineAssets descarga y guarda en assets/diagrams/
func renderPlantUMLOfflineAssets(content string, ctx *RenderContext) string {
	if ctx.Fetcher == nil {
		// Fallback a modo browser si no hay fetcher configurado
		return renderPlantUMLBrowser(content, ctx)
	}

	// Descargar imagen y guardar en assets
	assetPath, err := ctx.Fetcher.FetchDiagramToAssets(ctx.Ctx, content)
	if err != nil {
		// En caso de error, mostrar mensaje y fallback a browser mode
		ctx.Logger.Warn("[PLANTUML] failed to fetch diagram to assets: %v", err)
		return unavailableDiv("plantuml-error", unavailableDiagram, ctx)
	}

	// Renderizar <img> simple apuntando al asset local
	imageType := "image/svg+xml"
	if ctx.PlantUMLFormat == "png" {
		imageType = "image/png"
	}

	text := labels.ForLanguage(contextLang(ctx))
	return fmt.Sprintf(`<img src="%s" alt="%s: PlantUML" class="plantuml-diagram plantuml-offline" type="%s"%s>`,
		assetPath, EscapeHTMLAttribute(text.Diagram), imageType, contextLabelLanguageAttribute(text.Language, ctx))
}

var svgRootSize = regexp.MustCompile(`([\s";])(?:width|height)\s*:[^;"]*;?`)

// renderPlantUMLOfflineInline descarga SVG y lo inserta inline
func renderPlantUMLOfflineInline(content string, ctx *RenderContext) string {
	if ctx.Fetcher == nil {
		// Fallback a modo browser si no hay fetcher configurado
		return renderPlantUMLBrowser(content, ctx)
	}

	// Descargar SVG inline
	svgContent, err := ctx.Fetcher.FetchDiagramInline(ctx.Ctx, content)
	if err != nil {
		// En caso de error, mostrar mensaje y fallback a browser mode
		ctx.Logger.Warn("[PLANTUML] failed to fetch inline diagram: %v", err)
		return unavailableDiv("plantuml-error", unavailableDiagram, ctx)
	}

	// Insertar SVG directamente (agregar clase para styling)
	svgContent = strings.Replace(svgContent, "<svg", `<svg class="plantuml-diagram plantuml-inline"`, 1)

	// PlantUML declara preserveAspectRatio="none" en la raíz: el dibujo se
	// deforma en cuanto el CSS lo reduce (max-width, o el alto de la hoja al
	// imprimir). Sin el atributo conserva su proporción. También fija width y
	// height en style, que le ganan a height: auto y dejarían franjas vacías
	// arriba y abajo de un dibujo ancho.
	if start := strings.Index(svgContent, "<svg"); start >= 0 {
		if end := strings.IndexByte(svgContent[start:], '>'); end >= 0 {
			root := svgContent[start : start+end]
			root = strings.Replace(root, ` preserveAspectRatio="none"`, "", 1)
			if style := strings.Index(root, ` style="`); style >= 0 {
				for svgRootSize.MatchString(root[style:]) {
					root = root[:style] + svgRootSize.ReplaceAllString(root[style:], "$1")
				}
			}
			svgContent = svgContent[:start] + root + svgContent[start+end:]
		}
	}

	return svgContent
}

// ResolveChartJSONMode resuelve un ast.ChartElement en modo JSON directo
// (IsJSONMode + RawJSON) a un mapa de configuración con "type" ya resuelto:
// desde el JSON si lo trae, si no desde ChartType (el tag <<chart: TYPE>>),
// parcheado de vuelta en el mapa para que ambos callers vean siempre un
// config con "type" presente.
//
// Retorna (nil, "", nil) si elem no está en modo JSON — el caller debe
// reconstruir la config desde Data/Series por el camino normal (issue #55:
// antes slidelang y doclang resolvían esto de forma independiente,
// y solo uno de los dos respetaba RawJSON/IsJSONMode en absoluto — el mismo
// chart en modo JSON directo se renderizaba distinto entre los dos DSLs,
// issue histórico #11 — este helper es la única fuente de verdad ahora).
// Retorna err!=nil si SÍ está en modo JSON pero RawJSON no parsea; el caller
// decide cómo loguear/degradar (ninguno de los dos callers actuales trata un
// error acá como fatal, ambos caen de vuelta a reconstruir desde Data/Series).
//
// Nota de code-review: esto exige que el JSON top-level sea un objeto (falla
// con err!=nil para un array u otro valor top-level, aunque sea JSON
// sintácticamente válido). Antes de este helper, doclang's
// renderChartElement decodeaba a un `interface{}` genérico (aceptaba
// cualquier forma) y re-serializaba verbatim — pero Chart.js exige un
// objeto de config (`{type, data, options}`), así que un top-level no-objeto
// nunca produjo un chart funcional en NINGÚN de los dos DSLs; slidelang
// ya exigía objeto desde antes (decodeaba directo a `map[string]interface{}`
// — issue #55: esta función unifica doclang al mismo requisito, no lo
// afloja ni lo endurece de forma nueva).
func ResolveChartJSONMode(elem *ast.ChartElement) (config map[string]interface{}, chartType string, err error) {
	if !elem.IsJSONMode || len(elem.RawJSON) == 0 {
		return nil, "", nil
	}

	if err := json.Unmarshal(elem.RawJSON, &config); err != nil {
		return nil, "", err
	}
	if config == nil {
		// `null` parsea sin error y deja el mapa en nil: escribirle "type"
		// abajo era un panic. No es un objeto, así que es el mismo caso que
		// un arreglo o un número.
		return nil, "", errors.New("chart JSON is null, expected a Chart.js config object")
	}

	chartType, _ = config["type"].(string)
	if chartType == "" && elem.ChartType != "" {
		chartType = elem.ChartType
		config["type"] = chartType
	}

	return config, chartType, nil
}

// renderChartElement procesa gráficos con datos o JSON
// Soporta 3 modos: browser (CDN), offline-assets (PNG), offline-inline (PNG embebido)
func renderChartElement(elem *ast.ChartElement, variables map[string]interface{}, ctx *RenderContext) string {
	title := substituteLineSecure(elem.Title, variables)

	ctx = resolveRenderContext(ctx)

	var html strings.Builder
	html.WriteString(`<div class="chart-wrapper">`)

	if title != "" {
		fmt.Fprintf(&html, `<div class="chart-title">%s</div>`, title)
	}

	// El título ya está en .chart-title: la gráfica va sin él (el dibujo
	// nativo lo pinta dentro del PNG, donde además se encimaba con la
	// leyenda).
	elem = ChartWithoutTitle(elem)

	// Generar configuración del chart
	var chartConfig string
	if rawConfig, _, err := ResolveChartJSONMode(elem); err == nil && rawConfig != nil {
		// No usar elem.RawJSON verbatim: es texto JSON escrito a mano por el
		// autor, nunca re-codificado por encoding/json, así que puede contener
		// literales "</script>" sin escapar. renderChartBrowser lo embebe en
		// un <script type="application/json"> (issue #19 / CR-1 del audit de
		// seguridad) - re-serializar vía json.Marshal aplica el escapado
		// HTML-safe por defecto de Go (<,>,& -> \u00xx), igual que ya hace
		// GenerateChartConfigWithMode para el modo estructurado.
		// elem.RawJSON ya fue validado con json.Valid() al parsear (ver
		// elements/chart.go), así que Marshal no debería fallar nunca acá; si
		// de todos modos falla, usar "{}" en vez de caer de vuelta al string
		// crudo (que reintroduciría la vulnerabilidad).
		chartConfig = "{}"
		if reEncoded, mErr := json.Marshal(rawConfig); mErr == nil {
			chartConfig = string(reEncoded)
		}
	} else if elem.IsJSONMode && len(elem.RawJSON) > 0 {
		// Modo JSON declarado pero RawJSON inválido — degradar a "{}" en vez
		// de reconstruir desde Data/Series (que para un chart en modo JSON
		// probablemente ni siquiera los tiene poblados).
		chartConfig = "{}"
	} else {
		// Para offline modes (que generan PNG), usar configuración optimizada
		// Llama a GenerateChartConfigWithTheme directamente (no a los dos
		// wrappers exportados de arriba, ni a GenerateChartConfigWithMode)
		// para poder pasarle AMBOS grupos de tema del contexto — este es el
		// único call site del paquete con un *RenderContext en scope, así
		// que es el único lugar donde un tema resuelto puede entrar.
		//
		// Que sea la entrada CON tema es lo que hace que el cableado exista
		// de verdad: un hallazgo de code-review encontró que este call site
		// seguía en GenerateChartConfigWithMode, que delega con
		// ChartThemeColors{} — o sea que los tokens nuevos existían en la
		// API, tenían tests, y jamás llegaban a un chart real.
		forExport := IsOfflineRenderMode(ctx.ChartMode)
		chartConfig = GenerateChartConfigWithTheme(elem, forExport, ctx.ChartCategoricalColors, ctx.ChartThemeColors)
	}

	// Obtener dimensiones (usar defaults si no están especificadas) — única
	// fuente de verdad compartida con el gate de issue #164, ver
	// ChartDimensions.
	width, height := ChartDimensions(elem)

	// Renderizar según el modo
	switch ctx.ChartMode {
	case "offline-assets":
		// Modo: Renderizar (nativo si aplica, si no Chromium) y guardar PNG
		html.WriteString(renderChartOfflineAssets(elem, chartConfig, width, height, ctx))

	case "offline-inline":
		// Modo: Renderizar (nativo si aplica, si no Chromium) e insertar inline
		html.WriteString(renderChartOfflineInline(elem, chartConfig, width, height, ctx))

	default: // "browser" o vacío
		// Modo: Renderizar en browser con Chart.js CDN (modo actual)
		html.WriteString(renderChartBrowser(chartConfig, elem.Position.Line))
	}

	html.WriteString(`</div>`)
	return html.String()
}

// ChartWithoutTitle es elem sin su título, para dibujar la imagen de una
// gráfica cuyo título se escribe aparte (el HTML y el PDF en .chart-title, el
// DOCX en la leyenda). No toca elem. Un título de options (plugins.title.text)
// que dice lo mismo también se quita, para que no salga dos veces; uno
// distinto se queda dentro de la gráfica, donde también lo dibuja Chart.js.
func ChartWithoutTitle(elem *ast.ChartElement) *ast.ChartElement {
	if elem == nil || elem.Title == "" {
		return elem
	}
	bare := *elem
	bare.Title = ""
	if plugins, ok := elem.Options["plugins"].(map[string]interface{}); ok {
		if title, ok := plugins["title"].(map[string]interface{}); ok {
			if text, ok := title["text"].(string); ok && TitleKey(text) == TitleKey(elem.Title) {
				plugins = maps.Clone(plugins)
				delete(plugins, "title")
				bare.Options = maps.Clone(elem.Options)
				bare.Options["plugins"] = plugins
			}
		}
	}
	return &bare
}

// renderChartBrowser genera HTML para renderizado browser (CDN)
func renderChartBrowser(chartConfig string, line int) string {
	chartID := fmt.Sprintf("chart-%d", line)

	var html strings.Builder
	fmt.Fprintf(&html, `<div class="chart-container" data-chart-id="%s">`, chartID)
	fmt.Fprintf(&html, `<canvas id="%s"></canvas>`, chartID)
	fmt.Fprintf(&html, `<script type="application/json" class="chart-config">%s</script>`, chartConfig)
	html.WriteString(`</div>`)

	return html.String()
}

// renderChartOfflineAssets renderiza (nativo si aplica, si no con Chromium) y guarda PNG como archivo
func renderChartOfflineAssets(elem *ast.ChartElement, chartConfig string, width, height int, ctx *RenderContext) string {
	if ctx.ChartFetcher == nil {
		ctx.Logger.Warn("[CHART] chart not rendered: no offline chart renderer is configured")
		return unavailableDiv("chart-error", unavailableChart, ctx)
	}

	// Renderizar y guardar PNG con dimensiones especificadas
	relativePath, err := ctx.ChartFetcher.FetchAndSave(ctx.Ctx, elem, chartConfig, filepath.Join(ctx.OutputDir, "assets"), width, height)
	if err != nil {
		ctx.Logger.Warn("[CHART] failed to render chart to assets: %v", err)
		return unavailableDiv("chart-error", unavailableChart, ctx)
	}

	// Generar HTML con referencia al archivo
	text := labels.ForLanguage(contextLang(ctx))
	return fmt.Sprintf(`<img src="assets/%s" alt="%s" class="chart-image chart-offline"%s>`,
		relativePath, EscapeHTMLAttribute(text.Chart), contextLabelLanguageAttribute(text.Language, ctx))
}

// renderChartOfflineInline renderiza (nativo si aplica, si no con Chromium) e inserta imagen inline (PNG o WebP)
func renderChartOfflineInline(elem *ast.ChartElement, chartConfig string, width, height int, ctx *RenderContext) string {
	if ctx.ChartFetcher == nil {
		ctx.Logger.Warn("[CHART] chart not rendered: no offline chart renderer is configured")
		return unavailableDiv("chart-error", unavailableChart, ctx)
	}

	// Renderizar imagen inline con dimensiones especificadas
	imageData, err := ctx.ChartFetcher.FetchInline(ctx.Ctx, elem, chartConfig, width, height)
	if err != nil {
		ctx.Logger.Warn("[CHART] failed to render inline chart: %v", err)
		return unavailableDiv("chart-error", unavailableChart, ctx)
	}

	// Convertir a base64
	base64Data := base64Encode(imageData)

	// Determinar MIME type según formato
	mimeType := "image/png"
	if ctx.ChartFetcher.GetImageFormat() == "webp" {
		mimeType = "image/webp"
	}

	// Insertar imagen directamente en el HTML
	text := labels.ForLanguage(contextLang(ctx))
	return fmt.Sprintf(`<img src="data:%s;base64,%s" alt="%s" class="chart-image chart-inline"%s>`,
		mimeType, base64Data, EscapeHTMLAttribute(text.Chart), contextLabelLanguageAttribute(text.Language, ctx))
}

// base64Encode codifica bytes a base64
func base64Encode(data []byte) string {
	// Implementación simple de base64
	const base64Table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var result strings.Builder

	for i := 0; i < len(data); i += 3 {
		b := [3]byte{}
		n := 0
		for j := 0; j < 3 && i+j < len(data); j++ {
			b[j] = data[i+j]
			n++
		}

		result.WriteByte(base64Table[(b[0]>>2)&0x3F])
		result.WriteByte(base64Table[((b[0]<<4)|(b[1]>>4))&0x3F])

		if n > 1 {
			result.WriteByte(base64Table[((b[1]<<2)|(b[2]>>6))&0x3F])
		} else {
			result.WriteByte('=')
		}

		if n > 2 {
			result.WriteByte(base64Table[b[2]&0x3F])
		} else {
			result.WriteByte('=')
		}
	}

	return result.String()
}

// resolveSeriesNames devuelve series, o nombres "Series N" por defecto para
// cualquier serie sin nombre (1-based) — única fuente de verdad para este
// fallback, antes triplicado independientemente entre la rama combo y la
// rama bar/line de GenerateChartConfigWithMode, y otra vez en
// native_chart.go's rasterización nativa (hallazgo de code-review sobre PR
// #163: tres copias que podían divergir en cómo cada backend etiqueta series
// sin nombre).
func resolveSeriesNames(series []string, numSeries int) []string {
	names := make([]string, numSeries)
	for i := range names {
		if i < len(series) {
			names[i] = series[i]
		} else {
			names[i] = fmt.Sprintf("Series %d", i+1)
		}
	}
	return names
}

// resolveSeriesAxes decide el yAxisID de cada serie de un combo chart.
// Si al menos una serie DECLARÓ su eje (data.series[].yAxisID en la forma
// YAML anidada, o `yAxisID: [...]` en la plana), se honran exactamente esos
// valores — "" para una serie que no lo declaró queda en la escala primaria
// por defecto, sin heurística. Si NINGUNA serie declaró nada (el caso de
// todo combo chart preexistente al campo SeriesAxes: #11/#55, F2 del audit
// 2026-09-11), cae al mismo heurístico de siempre — índice>0 va a "y1" —
// que ya usa slidelang/internal/generator/data/converter.go, para no
// cambiarle el aspecto a un chart que nunca pidió ejes explícitos.
func resolveSeriesAxes(declared []string, numSeries int) []string {
	axes := make([]string, numSeries)

	anyDeclared := false
	for i := 0; i < numSeries && i < len(declared); i++ {
		if declared[i] != "" {
			anyDeclared = true
			break
		}
	}

	for i := range axes {
		switch {
		case anyDeclared && i < len(declared):
			axes[i] = declared[i]
		case !anyDeclared && i > 0:
			axes[i] = "y1"
		}
	}
	return axes
}

// isFlatSingleRowData decide si elem.Data es una única fila de valores
// numéricos planos ([42, 27, 18, 13], típicamente con `labels:` declarado
// aparte) en vez de la forma tabular por defecto (cada fila = [label, v1,
// v2, ...]). El discriminador es la FORMA — una sola fila cuya primera
// celda no es un string —, no la cantidad de labels declarados: tratar
// [["Q1", 45, 32]] (una fila, primera celda string) como plano metería
// "Q1" adentro del array de datos como si fuera un punto numérico.
//
// Mismo criterio, a propósito, que
// slidelang/internal/generator/data/converter.go's createDatasetsFromData
// (F3 del audit 2026-09-11): los dos DSLs tienen que emitir el MISMO
// config para el mismo chart (issue #11/#55).
func isFlatSingleRowData(data [][]interface{}) bool {
	if len(data) != 1 || len(data[0]) == 0 {
		return false
	}
	_, firstCellIsString := data[0][0].(string)
	return !firstCellIsString
}

// GenerateChartConfig genera la configuración JSON de Chart.js desde un ChartElement
// Exportada para uso en generadores DOCX/PDF
// Si forExport es true, optimiza fuentes y tamaños para PNG export
func GenerateChartConfig(elem *ast.ChartElement) string {
	return GenerateChartConfigWithMode(elem, false, nil)
}

// GenerateChartConfigForExport genera configuración optimizada para exportación a PNG/PDF
func GenerateChartConfigForExport(elem *ast.ChartElement) string {
	return GenerateChartConfigWithMode(elem, true, nil)
}

// MergeChartOptions fusiona recursivamente el bloque `options:` del autor
// (source) sobre los defaults del renderer (target), mutando target in
// place: cuando una clave existe como mapa en ambos lados, sus hojas se
// combinan en vez de que source reemplace el mapa completo — así un
// `options: plugins: title: ...` del autor no borra un default hermano ya
// puesto en ese mismo mapa (p. ej. plugins.legend, puesto por
// applyExportOptimizations). Única fuente de verdad para este merge, consumida tanto por
// GenerateChartConfigWithMode (doclang) como por slidelang/.../mergeOptions,
// en la línea de lo que issue #55 hizo con ResolveChartJSONMode — antes cada
// CLI mezclaba estas opciones de forma distinta (uno superficial, el otro
// recursivo) y el mismo chart con el mismo `options:` producía configs
// distintas según el DSL, la misma clase de bug que el issue histórico #11.
// El valor que se asigna se CLONA en profundidad cuando es un mapa. Sin eso,
// una rama que existe en source pero no en target (p. ej. plugins.title o
// scales.y1, que solo aporta el autor) quedaba compartida por referencia
// entre el config generado y elem.Options, o sea el AST. Mientras nadie
// escribiera en el config después del merge eso era inocuo; en cuanto
// applyChartThemeColors empezó a hacerlo, el primer render dejaba sus
// colores DENTRO del AST, y un segundo render del mismo AST con otro tema
// los veía como overrides del autor y no los reemplazaba (hallazgo de
// code-review: dos temas seguidos daban el color del primero).
//
// Se arregla acá y no en el call site para que la invariante —el config
// generado nunca comparte estructura con el AST— valga para todos los
// callers, incluido slidelang/.../mergeOptions, que hace exactamente el
// mismo merge sobre un config que después también se muta.
func MergeChartOptions(target, source map[string]interface{}) {
	for key, value := range source {
		if existingMap, ok := target[key].(map[string]interface{}); ok {
			if sourceMap, ok := value.(map[string]interface{}); ok {
				MergeChartOptions(existingMap, sourceMap)
				continue
			}
		}
		target[key] = deepCopyChartValue(value)
	}
}

// deepCopyChartValue clona mapas y slices recursivamente; cualquier otro
// valor (string, número, bool, nil) es inmutable en la práctica para lo que
// hace este paquete y se devuelve tal cual.
func deepCopyChartValue(value interface{}) interface{} {
	// Los dos casos calientes van primero, sin reflexión: son los que
	// produce el parser y los que arma este paquete.
	switch typed := value.(type) {
	case map[string]interface{}:
		clone := make(map[string]interface{}, len(typed))
		for k, v := range typed {
			clone[k] = deepCopyChartValue(v)
		}
		return clone
	case []interface{}:
		clone := make([]interface{}, len(typed))
		for i, v := range typed {
			clone[i] = deepCopyChartValue(v)
		}
		return clone
	}

	// Cualquier OTRO contenedor se clona por reflexión. Enumerar tipos a
	// mano dejaba fuera formas de Go perfectamente válidas —
	// []map[string]interface{} es la más obvia, y este mismo paquete la usa
	// para los datasets— así que un caller programático podía mutar el
	// target y seguir alterando el source, contradiciendo justo la
	// invariante que este clon existe para sostener (hallazgo de
	// code-review). Con reflexión la invariante vale para todo slice, array
	// y mapa, no para una lista que hay que acordarse de extender.
	//
	// Lo que NO se clona, a propósito: punteros, structs y canales. Un
	// options: de chart viene de JSON/YAML decodificado, donde no aparecen;
	// copiarlos por reflexión traería sus propios problemas (ciclos, campos
	// no exportados) a cambio de nada.
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		clone := reflect.MakeSlice(reflect.SliceOf(rv.Type().Elem()), rv.Len(), rv.Len())
		for i := 0; i < rv.Len(); i++ {
			copyReflectedInto(clone.Index(i), rv.Index(i))
		}
		return clone.Interface()
	case reflect.Map:
		clone := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			entry := reflect.New(rv.Type().Elem()).Elem()
			copyReflectedInto(entry, iter.Value())
			clone.SetMapIndex(iter.Key(), entry)
		}
		return clone.Interface()
	default:
		return value
	}
}

// copyReflectedInto escribe en dst la copia profunda de src, reusando
// deepCopyChartValue para que un elemento anidado (p. ej. el
// map[string]interface{} dentro de un []map[string]interface{}) pase por la
// misma lógica en vez de copiarse superficialmente.
func copyReflectedInto(dst, src reflect.Value) {
	copied := deepCopyChartValue(src.Interface())
	cv := reflect.ValueOf(copied)
	if copied != nil && cv.Type().AssignableTo(dst.Type()) {
		dst.Set(cv)
		return
	}
	dst.Set(src)
}

// defaultChartColors6/8 son las paletas categóricas hardcodeadas que
// GenerateChartConfigWithMode usaba inline en cada rama antes de que
// RenderContext.ChartCategoricalColors pudiera reemplazarlas — se
// mantienen como dos tamaños distintos (no unificados en una sola de 8)
// para no cambiar el output de ningún caller existente cuando no hay
// override: combo y bar/line siempre ciclaron 6 colores, pie/doughnut
// siempre cicló 8 (issue #244).
var (
	defaultChartColors6 = []string{"#3498db", "#2ecc71", "#e74c3c", "#f39c12", "#9b59b6", "#1abc9c"}
	defaultChartColors8 = []string{"#3498db", "#2ecc71", "#e74c3c", "#f39c12", "#9b59b6", "#1abc9c", "#34495e", "#16a085"}
)

// chartCategoricalPalette devuelve override si no está vacío, o fallback
// en caso contrario — así un RenderContext.ChartCategoricalColors nil
// (todo caller hoy) reproduce exactamente la paleta literal que reemplaza.
func chartCategoricalPalette(override, fallback []string) []string {
	if len(override) > 0 {
		return override
	}
	return fallback
}

// hex6ColorRe/hex3ColorRe recognize the two hex forms chartAreaFillColor can
// safely expand — "#rrggbb" and its "#rgb" shorthand.
var (
	hex6ColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	hex3ColorRe = regexp.MustCompile(`^#([0-9a-fA-F])([0-9a-fA-F])([0-9a-fA-F])$`)
)

// chartAreaFillColor returns a translucent (~20% opacity) variant of color
// for a line chart's area fill, suffixing a hex alpha channel — but only
// when color is actually a 6- or 3-digit hex string. Before
// RenderContext.ChartCategoricalColors existed, color could only ever be
// one of this file's own hardcoded literals (always "#rrggbb"), so
// `color + "33"` was safe by construction. Now color can be anything a
// theme's chart-cat-* token resolves to — rgb()/rgba()/hsl()/a named
// color/already-alpha'd 8-digit hex — and blindly concatenating onto any
// of those produces broken CSS (e.g. "red33", or "#abc33", which is 5 hex
// digits and invalid) that a canvas 2D context silently ignores, dropping
// back to its own default fill (code-review finding on PR #224). For
// anything outside the two safely-expandable forms, this degrades to the
// opaque color instead of guessing — losing the translucency touch, never
// producing invalid output.
func chartAreaFillColor(color string) string {
	if hex6ColorRe.MatchString(color) {
		return color + "33"
	}
	if m := hex3ColorRe.FindStringSubmatch(color); m != nil {
		return "#" + m[1] + m[1] + m[2] + m[2] + m[3] + m[3] + "33"
	}
	return color
}

// GenerateChartConfigWithMode genera la configuración con modo específico.
// categoricalColors, si no está vacío, reemplaza la paleta hardcodeada de
// cada rama de tipo de chart de abajo (motor-temas-v2.md §2.2's
// chart-cat-* — un set ORDENADO indexado por módulo, igual que las
// paletas fijas que reemplaza). nil reproduce el comportamiento de
// siempre byte por byte — es lo que pasan las dos funciones exportadas de
// arriba, y lo único que cualquier caller externo de hoy (doclang's
// docx.go, vía GenerateChartConfigForExport) puede seguir observando: el
// camino que sí resuelve un tema real (slidelang, vía RenderContext) llega
// en un PR aparte.
func GenerateChartConfigWithMode(elem *ast.ChartElement, forExport bool, categoricalColors []string) string {
	return GenerateChartConfigWithTheme(elem, forExport, categoricalColors, ChartThemeColors{})
}

// GenerateChartConfigWithTheme es GenerateChartConfigWithMode más los tokens
// chart-* no categóricos (ChartThemeColors). Entrada NUEVA en vez de un
// parámetro más en la existente: GenerateChartConfigWithMode y
// GenerateChartConfigForExport ya las consume doclang (docx.go) por nombre, y
// CI corre workspace-integration contra el core DEL ÁRBOL además de
// build-test contra el PUBLICADO — cambiarle la firma a cualquiera de las dos
// rompería uno de los dos gates sin importar el orden de merge.
//
// themeColors solo tiene efecto con forExport=true: el camino de navegador ya
// lo cubre PR #228 desde el cliente. Zero value reproduce el config de
// siempre byte por byte.
func GenerateChartConfigWithTheme(elem *ast.ChartElement, forExport bool, categoricalColors []string, themeColors ChartThemeColors) string {
	config := make(map[string]interface{})

	// Tipo de chart
	chartType := elem.ChartType
	if chartType == "combo" {
		chartType = "bar" // Chart.js no tiene "combo", se maneja con mixed types
	}
	config["type"] = chartType

	// Preparar datos
	data := make(map[string]interface{})

	// Labels (primera columna o configurado). NO aplican a treemap: ese
	// controlador no consume data.labels en absoluto — cada hoja lleva su
	// propia etiqueta dentro de dataset.tree, y emitir un data.labels
	// paralelo solo mete ruido en el config.
	if chartType != "treemap" {
		if isFlatSingleRowData(elem.Data) {
			// Fila plana: la "columna 0" es un VALOR, no una categoría —
			// derivar labels de ella metería el primer dato como si fuera
			// su propia etiqueta. Solo los labels explícitos aplican.
			if len(elem.Labels) > 0 {
				data["labels"] = elem.Labels
			}
		} else if len(elem.Data) > 0 && len(elem.Data[0]) > 0 {
			labels := make([]interface{}, 0)
			for _, row := range elem.Data {
				if len(row) > 0 {
					labels = append(labels, row[0])
				}
			}
			data["labels"] = labels
		} else if len(elem.Labels) > 0 {
			data["labels"] = elem.Labels
		}
	}

	// Datasets
	datasets := make([]map[string]interface{}, 0)

	if elem.ChartType == "combo" && len(elem.SeriesTypes) > 0 {
		// Combo chart: cada serie puede tener su propio tipo
		numSeries := len(elem.SeriesTypes)
		names := resolveSeriesNames(elem.Series, numSeries)
		axes := resolveSeriesAxes(elem.SeriesAxes, numSeries)
		for i := 0; i < numSeries; i++ {
			dataset := make(map[string]interface{})

			dataset["label"] = names[i]

			// Tipo de chart para esta serie
			dataset["type"] = elem.SeriesTypes[i]

			// Datos de la serie (columna i+1)
			seriesData := make([]interface{}, 0)
			for _, row := range elem.Data {
				if len(row) > i+1 {
					seriesData = append(seriesData, row[i+1])
				}
			}
			dataset["data"] = seriesData

			// Eje Y: solo se emite si la serie NO usa la escala primaria por
			// defecto ("y"), que Chart.js ya asume sin necesidad de yAxisID.
			if axes[i] != "" {
				dataset["yAxisID"] = axes[i]
			}

			// Colores por defecto
			colors := chartCategoricalPalette(categoricalColors, defaultChartColors6)
			dataset["backgroundColor"] = colors[i%len(colors)]
			dataset["borderColor"] = colors[i%len(colors)]
			dataset["borderWidth"] = 2

			datasets = append(datasets, dataset)
		}
	} else if elem.ChartType == "treemap" {
		// Treemap (chartjs-chart-treemap): la forma del dataset no se parece
		// a la de ningún tipo nativo — no hay data[] plano ni data.labels,
		// sino un `tree` de objetos más `key` (qué campo trae el número) y
		// `groups` (por qué campo agrupar). Se alimenta de la MISMA matriz
		// que todos los demás tipos del DSL (columna 0 = etiqueta de la hoja,
		// columna 1 = valor), así que el parser no necesita sintaxis propia.
		//
		// Todo lo que se emite acá es serializable a JSON: `captions` dibuja
		// el nombre del grupo sin ninguna función (display:true por defecto),
		// a diferencia de `labels.formatter`, que SÍ exige un callback JS y
		// por lo tanto no sobreviviría a este json.Marshal ni al
		// <script type="application/json"> por donde viaja el config.
		tree := make([]map[string]interface{}, 0, len(elem.Data))
		for _, row := range elem.Data {
			if len(row) > 1 {
				tree = append(tree, map[string]interface{}{
					"label": row[0],
					"value": row[1],
				})
			}
		}

		dataset := make(map[string]interface{})
		dataset["label"] = "Data"
		if len(elem.Series) > 0 && elem.Series[0] != "" {
			dataset["label"] = elem.Series[0]
		}
		dataset["tree"] = tree
		dataset["key"] = "value"
		// groups NO es opcional aunque cada hoja sea única: sin él, el
		// formatter por defecto de labels solo dibuja el número — el nombre
		// de la hoja se saca del campo por el que se agrupa. Verificado en
		// Chromium contra el plugin real.
		dataset["groups"] = []string{"label"}
		// labels.display trae su propio formatter por defecto (nombre + valor
		// dentro del rectángulo), así que NO hace falta el callback JS que
		// documenta el plugin — sigue siendo config puramente serializable.
		// Su color por defecto es negro, que sobre el fondo de abajo da 6.7:1
		// de contraste (AA), así que tampoco se sobreescribe.
		dataset["labels"] = map[string]interface{}{"display": true}
		dataset["spacing"] = 0.5
		dataset["borderWidth"] = 1
		dataset["borderColor"] = "#ffffff"

		// Un solo color, NO la paleta ciclada de las demás ramas: en un
		// TreemapElement backgroundColor no es indexable — verificado en
		// Chromium, un arreglo llega crudo a options.backgroundColor y el
		// rectángulo termina sin relleno. Pintar cada hoja distinto exigiría
		// una opción "scriptable" (una función JS), que no sobrevive al
		// json.Marshal de acá ni al <script type="application/json"> por
		// donde viaja el config. Tampoco se pierde información: en un
		// treemap el dato lo codifica el ÁREA, no el color.
		dataset["backgroundColor"] = "#3498db"

		datasets = append(datasets, dataset)
	} else if elem.ChartType == "pie" || elem.ChartType == "doughnut" {
		// Pie/Doughnut: un solo dataset con múltiples valores
		dataset := make(map[string]interface{})
		dataset["label"] = "Data"

		// Datos
		values := make([]interface{}, 0)
		if isFlatSingleRowData(elem.Data) {
			values = append(values, elem.Data[0]...)
		} else if len(elem.Data) > 0 {
			for _, row := range elem.Data {
				if len(row) > 1 {
					values = append(values, row[1])
				}
			}
		}
		dataset["data"] = values

		// Colores — ciclando la paleta con el módulo, igual que las demás
		// ramas (combo arriba, bar/line abajo): colors[:len(values)] paniqueaba
		// con "slice bounds out of range" en cuanto values tenía más filas que
		// colores (8), con input perfectamente válido (issue #244).
		colors := chartCategoricalPalette(categoricalColors, defaultChartColors8)
		backgroundColors := make([]string, len(values))
		for i := range values {
			backgroundColors[i] = colors[i%len(colors)]
		}
		dataset["backgroundColor"] = backgroundColors

		datasets = append(datasets, dataset)
	} else if isFlatSingleRowData(elem.Data) {
		// Fila plana de valores numéricos ([42, 27, 18, 13]): UNA serie
		// sobre todos los valores, no N series de un punto cada una — la
		// rama de abajo asume que la primera columna es una etiqueta y
		// trataría los primeros dos valores como la etiqueta+dato de una
		// serie sola, perdiendo el resto (F3, audit 2026-09-11).
		dataset := make(map[string]interface{})
		names := resolveSeriesNames(elem.Series, 1)
		dataset["label"] = names[0]

		seriesData := make([]interface{}, len(elem.Data[0]))
		copy(seriesData, elem.Data[0])
		dataset["data"] = seriesData

		colors := chartCategoricalPalette(categoricalColors, defaultChartColors6)
		color := colors[0]

		if elem.ChartType == "line" {
			dataset["borderColor"] = color
			dataset["backgroundColor"] = chartAreaFillColor(color)
			dataset["fill"] = false
			dataset["tension"] = 0.4
		} else {
			dataset["backgroundColor"] = color
			dataset["borderColor"] = color
		}
		dataset["borderWidth"] = 2

		datasets = append(datasets, dataset)
	} else {
		// Charts normales (bar, line, etc.): una serie por columna (excepto primera)
		if len(elem.Data) > 0 && len(elem.Data[0]) > 1 {
			numSeries := len(elem.Data[0]) - 1 // -1 por la columna de labels
			names := resolveSeriesNames(elem.Series, numSeries)

			for i := 0; i < numSeries; i++ {
				dataset := make(map[string]interface{})

				dataset["label"] = names[i]

				// Datos
				seriesData := make([]interface{}, 0)
				for _, row := range elem.Data {
					if len(row) > i+1 {
						seriesData = append(seriesData, row[i+1])
					}
				}
				dataset["data"] = seriesData

				// Colores
				colors := chartCategoricalPalette(categoricalColors, defaultChartColors6)
				color := colors[i%len(colors)]

				if elem.ChartType == "line" {
					dataset["borderColor"] = color
					dataset["backgroundColor"] = chartAreaFillColor(color) // ~20% opacity when safely expandable
					dataset["fill"] = false
					dataset["tension"] = 0.4
				} else {
					dataset["backgroundColor"] = color
					dataset["borderColor"] = color
				}
				dataset["borderWidth"] = 2

				datasets = append(datasets, dataset)
			}
		}
	}

	data["datasets"] = datasets
	config["data"] = data

	// Options
	options := make(map[string]interface{})
	options["responsive"] = true
	options["maintainAspectRatio"] = false

	if elem.ChartType == "combo" {
		// Chart.js necesita las escalas declaradas explícitamente: sin esto
		// (el estado antes de este fix) el navegador nunca emitía
		// options.scales en absoluto, así que un dataset.yAxisID:"y1" apuntaba
		// a una escala que Chart.js jamás materializaba y la serie se
		// dibujaba sobre "y" igual que las demás — un combo con dos
		// magnitudes muy distintas (p.ej. revenue en miles vs. margen en %)
		// terminaba con la serie chica aplanada a ~0px de alto (F2, audit
		// 2026-09-11). "y" siempre se declara; el resto son los yAxisID que
		// resolveSeriesAxes le puso a algún dataset (declarados por el autor,
		// o el heurístico índice>0 cuando nadie declaró nada).
		scales := map[string]interface{}{
			"y": map[string]interface{}{
				"type":        "linear",
				"display":     true,
				"position":    "left",
				"beginAtZero": true,
			},
		}
		// "y" queda afuera aunque algún dataset lo declare explícito (un
		// autor que escribe SeriesAxes: ["y", "y1"] — "esta serie va en la
		// primaria, esta otra en la secundaria" es una forma válida y
		// explícita de declarar un combo, no solo el fallback heurístico):
		// "y" YA está armado arriba como la escala primaria izquierda; sin
		// este chequeo, el loop de abajo lo volvía a escribir con
		// "position":"right" y "grid.drawOnChartArea":false, perdiendo la
		// escala primaria izquierda entera (hallazgo de revisión
		// independiente).
		extraAxes := make(map[string]bool)
		for _, dataset := range datasets {
			if id, ok := dataset["yAxisID"].(string); ok && id != "" && id != "y" {
				extraAxes[id] = true
			}
		}
		ids := make([]string, 0, len(extraAxes))
		for id := range extraAxes {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			scales[id] = map[string]interface{}{
				"type":        "linear",
				"display":     true,
				"position":    "right",
				"beginAtZero": true,
				"grid": map[string]interface{}{
					"drawOnChartArea": false,
				},
			}
		}
		options["scales"] = scales
	}

	if chartType == "treemap" {
		// La leyenda de un treemap solo repite el label del dataset ("Data"),
		// no discrimina nada — cada rectángulo ya trae su nombre dentro. Se
		// apaga por defecto. Quitar dataset.label en su lugar NO sirve: la
		// leyenda entonces dibuja "undefined" (verificado en Chromium).
		//
		// El merge de abajo (MergeChartOptions) es recursivo por clave, así
		// que un options.plugins.title del autor NO pisa este default: solo
		// se pierde si el autor toca options.plugins.legend directamente.
		options["plugins"] = map[string]interface{}{
			"legend": map[string]interface{}{"display": false},
		}
	}

	// Si es para export, agregar configuración optimizada para PNG/PDF
	if forExport {
		applyExportOptimizations(options)
		// applyExportOptimizations arma scales.x/scales.y con
		// grid.display:true, pensado para los tipos cartesianos. En un tipo
		// que no dibuja sobre ellos, Chart.js los pinta igual: una rejilla y
		// unos ticks encima del treemap, del pastel o del radar. Se quitan
		// acá y no dentro de la función porque las escalas son lo ÚNICO que
		// no aplica: el padding, la leyenda y el título grandes sí se
		// quieren igual.
		if !usesCartesianAxes(config, chartType) {
			delete(options, "scales")
			if radial := radialScaleIDs(config, chartType); len(radial) > 0 {
				scales := make(map[string]interface{}, len(radial))
				for id := range radial {
					scales[id] = radialExportScale()
				}
				options["scales"] = scales
			}
		}
	}

	// Merge con opciones del usuario si existen
	if elem.Options != nil {
		MergeChartOptions(options, elem.Options)
	}

	config["options"] = options

	// El tema se aplica AL FINAL, después del merge, y nunca antes. Un
	// hallazgo de code-review mostró por qué: aplicarlo dentro de
	// applyExportOptimizations dejaba dos ramas muertas, porque en ese
	// momento `options` todavía no tiene ni plugins.title ni scales.y1 —
	// esos los aporta el autor y llegan recién en MergeChartOptions. Correr
	// después arregla eso y, de paso, permite la semántica correcta: el
	// autor SIEMPRE gana (cada color se pone solo si la clave no existe),
	// igual que los guards `=== undefined` de charts.js en el navegador.
	if forExport {
		applyChartThemeColors(config, chartType, themeColors)
	}

	// Convertir a JSON
	jsonBytes, err := json.Marshal(config)
	if err != nil {
		return fmt.Sprintf(`{"error": "Failed to generate chart config: %s"}`, err.Error())
	}

	return string(jsonBytes)
}

// radialChartTypes son los tipos que NO dibujan sobre ejes cartesianos sino
// sobre una escala radial "r". Espeja CHART_SCALE_DIMENSIONS de charts.js
// (PR #228) para que el export y el navegador coincidan.
var radialChartTypes = map[string]bool{"radar": true, "polarArea": true}

// setColorIfUnset pone color en child[key] solo si nadie lo puso antes,
// creando el bloque si hace falta. Es la traducción del guard
// `=== undefined` que usa charts.js: el tema es un DEFAULT, nunca pisa lo
// que el autor escribió en su bloque options:.
func setColorIfUnset(parent map[string]interface{}, block, color string) {
	if color == "" {
		return
	}
	child, ok := parent[block].(map[string]interface{})
	if !ok {
		child = make(map[string]interface{})
		parent[block] = child
	}
	if _, exists := child["color"]; !exists {
		child["color"] = color
	}
}

// scaleDimensionByAxis clasifica una escala YA declarada en options.scales:
// su `axis` si el autor lo puso, y si no la primera letra de su id — el mismo
// fallback que usa Chart.js para inferir el eje, y el mismo criterio que
// scaleDimensionByAxis en charts.js, de donde se porta.
//
// Sirve solo para decidir los colores específicamente radiales
// (angleLines/pointLabels). NUNCA para decidir qué escalas materializar: una
// escala con nombre propio no suprime la que Chart.js crea por su cuenta.
func scaleDimensionByAxis(id string, scale map[string]interface{}) string {
	if axis, ok := scale["axis"].(string); ok && axis != "" {
		return strings.ToLower(axis)
	}
	if id == "" {
		return ""
	}
	return strings.ToLower(id[:1])
}

// radialScaleIDs devuelve los ids de escala radial que ESTE config necesita,
// calculados POR DATASET y no solo con el tipo global — el mismo criterio que
// scaleIdsByDimension en charts.js (PR #228).
//
// Mirar solo el tipo global no alcanza y el caso es real: un `combo` se
// normaliza a "bar" antes de llegar acá, pero cada dataset lleva su propio
// `type` (elem.SeriesTypes). Con SeriesTypes ["radar"] el dataset ES radial y
// Chart.js crea "r", mientras que el config exportado no la materializaba ni
// le aplicaba angleLines/pointLabels (hallazgo de code-review).
//
// Se respeta además el override por dataset `rAxisID`, igual que hace
// charts.js: si el dataset apunta a una escala radial con nombre propio, es
// ESA la que hay que tematizar, no la "r" por defecto.
func radialScaleIDs(config map[string]interface{}, chartType string) map[string]bool {
	ids := make(map[string]bool)

	addFor := func(dataset map[string]interface{}) {
		effective := chartType
		if dataset != nil {
			if own, ok := dataset["type"].(string); ok && own != "" {
				effective = own
			}
		}
		if !radialChartTypes[effective] {
			return
		}
		id := "r"
		if dataset != nil {
			if override, ok := dataset["rAxisID"].(string); ok && override != "" {
				id = override
			}
		}
		ids[id] = true
	}

	datasets, _ := datasetsOf(config)
	if len(datasets) == 0 {
		addFor(nil)
		return ids
	}
	for _, dataset := range datasets {
		addFor(dataset)
	}
	return ids
}

// datasetsOf devuelve los datasets del config. El tipo concreto es
// []map[string]interface{} mientras el config lo arma este paquete, pero se
// acepta también []interface{} por si alguna vez llega deserializado.
func datasetsOf(config map[string]interface{}) ([]map[string]interface{}, bool) {
	data, ok := config["data"].(map[string]interface{})
	if !ok {
		return nil, false
	}
	switch typed := data["datasets"].(type) {
	case []map[string]interface{}:
		return typed, true
	case []interface{}:
		out := make([]map[string]interface{}, 0, len(typed))
		for _, raw := range typed {
			if dataset, ok := raw.(map[string]interface{}); ok {
				out = append(out, dataset)
			}
		}
		return out, true
	default:
		return nil, false
	}
}

// applyChartThemeColors superpone los tokens chart-* no categóricos sobre la
// config ya completa (después de MergeChartOptions). Es el equivalente
// server-side de applyExtensionChartColors en charts.js, y se escribió
// espejándolo a propósito: mantener las dos rutas convergentes por
// construcción es lo que evita que el mismo token se vea distinto en el
// navegador y en el PNG, que es la clase de divergencia que ya cerró un
// hallazgo de revisión de #224.
//
// chart-surface NO se maneja acá: no es una opción de Chart.js (el canvas es
// transparente), sino el fondo de la página — entra por buildChartHTML, ver
// RenderChartToPNGWithSurface.
func applyChartThemeColors(config map[string]interface{}, chartType string, themeColors ChartThemeColors) {
	if themeColors.IsZero() {
		return
	}
	options, ok := config["options"].(map[string]interface{})
	if !ok {
		return
	}

	// Escalas. Pueden no existir: para treemap se borran arriba a propósito,
	// y ahí no hay ninguna que pintar.
	if scales, ok := options["scales"].(map[string]interface{}); ok {
		radialIDs := radialScaleIDs(config, chartType)
		// Una gráfica solo radial ya trae su "r" (radialExportScale). Falta la
		// de una mixta, con datasets sobre x/y y otros radiales: sin
		// materializarla se quedaba sin tematizar.
		//
		// La materialización usa SOLO los ids que piden los datasets: una
		// escala con nombre propio declarada por el autor no suprime la que
		// Chart.js crea por su cuenta (ver el doc de scaleIdsByDimension en
		// charts.js, donde esa distinción costó su propia ronda de revisión).
		for id := range radialIDs {
			if _, exists := scales[id]; !exists {
				scales[id] = make(map[string]interface{})
			}
		}
		// Segunda mitad del criterio del navegador: además de las requeridas
		// por datasets, cuentan como radiales las escalas YA declaradas que
		// se clasifican así por su propio axis/id. Esto se usa ÚNICAMENTE
		// para decidir angleLines/pointLabels, nunca para materializar —
		// hacerlo también para materializar resucitaría el bug del párrafo
		// anterior desde el otro lado.
		for id, raw := range scales {
			scale, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			if scaleDimensionByAxis(id, scale) == "r" {
				radialIDs[id] = true
			}
		}
		for id, raw := range scales {
			scale, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			setColorIfUnset(scale, "grid", themeColors.Grid)
			setColorIfUnset(scale, "ticks", themeColors.Axis)
			setColorIfUnset(scale, "border", themeColors.Axis)
			// Una escala radial dibuja dos elementos más que una cartesiana
			// no tiene: los rayos y las etiquetas alrededor del círculo.
			// charts.js ya los pinta en el navegador; sin esto el PNG se
			// vería a medio tematizar.
			if radialIDs[id] {
				setColorIfUnset(scale, "angleLines", themeColors.Grid)
				setColorIfUnset(scale, "pointLabels", themeColors.Axis)
			}
		}
	}

	if themeColors.Label != "" {
		plugins, ok := options["plugins"].(map[string]interface{})
		if !ok {
			plugins = make(map[string]interface{})
			options["plugins"] = plugins
		}
		if legend, ok := plugins["legend"].(map[string]interface{}); ok {
			setColorIfUnset(legend, "labels", themeColors.Label)
		} else {
			plugins["legend"] = map[string]interface{}{
				"labels": map[string]interface{}{"color": themeColors.Label},
			}
		}
		// El título solo existe si el autor lo declaró; por eso se pinta acá
		// y no en applyExportOptimizations, que corre antes del merge y nunca
		// lo ve.
		if title, ok := plugins["title"].(map[string]interface{}); ok {
			if _, exists := title["color"]; !exists {
				title["color"] = themeColors.Label
			}
		}
		applyTreemapLabelColor(config, chartType, themeColors.Label)
	}
}

// applyTreemapLabelColor pinta las etiquetas DENTRO de los rectángulos de un
// treemap. Es el único tipo donde chart-label no llega por la leyenda: la
// config generada la apaga (solo repetiría el label del dataset) y borra las
// escalas, así que el único texto visible del chart vive en
// dataset.labels.color — cuyo default en chartjs-chart-treemap@4.2.0 (el
// bundle que fija cdn_tags.go) es "black", verificado en su fuente:
// labels:{align:"center",color:"black",display:!1,...}. Nuestro generador sí
// enciende display, así que sin esto las etiquetas quedaban negras incluso
// sobre una superficie oscura (hallazgo de code-review).
func applyTreemapLabelColor(config map[string]interface{}, chartType, label string) {
	if chartType != "treemap" {
		return
	}
	datasets, ok := datasetsOf(config)
	if !ok {
		return
	}
	for _, dataset := range datasets {
		setColorIfUnset(dataset, "labels", label)
	}
}

// nonCartesianChartTypes son los tipos sin ejes x/y: los radiales, que usan
// "r", y los que no usan ninguna escala visible.
var nonCartesianChartTypes = map[string]bool{
	"radar": true, "polarArea": true, "pie": true, "doughnut": true, "treemap": true,
}

// usesCartesianAxes dice si algún dataset del config se dibuja sobre x/y. Mira
// el type de cada dataset, no solo el global, por la misma razón que
// radialScaleIDs: un combo puede llevar datasets de otro tipo.
func usesCartesianAxes(config map[string]interface{}, chartType string) bool {
	datasets, _ := datasetsOf(config)
	if len(datasets) == 0 {
		return !nonCartesianChartTypes[chartType]
	}
	for _, dataset := range datasets {
		effective := chartType
		if own, ok := dataset["type"].(string); ok && own != "" {
			effective = own
		}
		if !nonCartesianChartTypes[effective] {
			return true
		}
	}
	return false
}

// radialExportScale es la escala "r" de un export, con la letra y la rejilla
// que applyExportOptimizations les pone a x/y. beginAtZero no se toca: queda
// el default de Chart.js para el tipo, como en el navegador.
func radialExportScale() map[string]interface{} {
	font := func() map[string]interface{} {
		return map[string]interface{}{"size": 18, "weight": "normal"}
	}
	return map[string]interface{}{
		"ticks":       map[string]interface{}{"font": font()},
		"pointLabels": map[string]interface{}{"font": font()},
		"grid":        map[string]interface{}{"lineWidth": 1.5},
	}
}

// applyExportOptimizations aplica configuración optimizada para exportación a PNG/PDF
func applyExportOptimizations(options map[string]interface{}) {
	// Layout padding
	options["layout"] = map[string]interface{}{
		"padding": 30,
	}

	// Plugins (leyenda, título)
	plugins := make(map[string]interface{})
	if existingPlugins, ok := options["plugins"].(map[string]interface{}); ok {
		plugins = existingPlugins
	}

	// Leyenda con fuentes grandes
	legend := make(map[string]interface{})
	if existingLegend, ok := plugins["legend"].(map[string]interface{}); ok {
		legend = existingLegend
	}
	legend["position"] = "top"
	legend["labels"] = map[string]interface{}{
		"font": map[string]interface{}{
			"size":   20,
			"weight": "bold",
		},
		"padding":       15,
		"usePointStyle": false,
		"boxWidth":      20,
		"boxHeight":     20,
	}
	plugins["legend"] = legend

	// Título con fuentes grandes (si existe)
	if title, ok := plugins["title"].(map[string]interface{}); ok {
		title["font"] = map[string]interface{}{
			"size":   28,
			"weight": "bold",
		}
		title["padding"] = 25
	}

	options["plugins"] = plugins

	// Escalas (ejes) con fuentes grandes
	scales := make(map[string]interface{})
	if existingScales, ok := options["scales"].(map[string]interface{}); ok {
		scales = existingScales
	}

	// Eje X
	x := make(map[string]interface{})
	if existingX, ok := scales["x"].(map[string]interface{}); ok {
		x = existingX
	}
	x["ticks"] = map[string]interface{}{
		"font": map[string]interface{}{
			"size":   18,
			"weight": "normal",
		},
		"padding": 12,
	}
	x["grid"] = map[string]interface{}{
		"lineWidth": 1.5,
		"display":   true,
	}
	scales["x"] = x

	// Eje Y
	y := make(map[string]interface{})
	if existingY, ok := scales["y"].(map[string]interface{}); ok {
		y = existingY
	}
	y["ticks"] = map[string]interface{}{
		"font": map[string]interface{}{
			"size":   18,
			"weight": "normal",
		},
		"padding": 12,
	}
	y["grid"] = map[string]interface{}{
		"lineWidth": 1.5,
		"display":   true,
	}
	if _, hasBeginAtZero := y["beginAtZero"]; !hasBeginAtZero {
		y["beginAtZero"] = true
	}
	scales["y"] = y

	// Eje Y1 (para combo charts)
	if existingY1, ok := scales["y1"].(map[string]interface{}); ok {
		y1 := existingY1
		y1["ticks"] = map[string]interface{}{
			"font": map[string]interface{}{
				"size":   18,
				"weight": "normal",
			},
			"padding": 12,
		}
		y1["grid"] = map[string]interface{}{
			"lineWidth": 1.5,
			"display":   true,
		}
		scales["y1"] = y1
	}

	options["scales"] = scales
}

// renderMapElement procesa mapas con marcadores
// Soporta 3 modos: browser (CDN), offline-assets (PNG), offline-inline (PNG embebido)
func renderMapElement(elem *ast.MapElement, variables map[string]interface{}, ctx *RenderContext) string {
	title := substituteLineSecure(elem.Title, variables)

	ctx = resolveRenderContext(ctx)

	var html strings.Builder
	html.WriteString(`<div class="map-wrapper">`)

	if title != "" {
		fmt.Fprintf(&html, `<div class="map-title">%s</div>`, title)
	}

	// Construir MapConfig desde el elemento
	mapConfig := buildMapConfig(elem, variables)
	mapConfig.tiles = ctx.mapTiles

	// Obtener dimensiones (usar defaults si no están especificadas)
	width := 800
	height := 600
	if elem.Width > 0 {
		width = elem.Width
	}
	if elem.Height > 0 {
		height = elem.Height
	}

	// Renderizar según el modo
	switch ctx.MapMode {
	case "offline-assets":
		// Modo: Renderizar con Chromium y guardar PNG
		html.WriteString(renderMapOfflineAssets(mapConfig, width, height, ctx))

	case "offline-inline":
		// Modo: Renderizar con Chromium e insertar PNG inline
		html.WriteString(renderMapOfflineInline(mapConfig, width, height, ctx))

	default: // "browser" o vacío
		// Modo: Renderizar en browser con Leaflet CDN (modo actual)
		html.WriteString(renderMapBrowser(elem, variables))
	}

	html.WriteString(`</div>`)
	return html.String()
}

// BuildMapConfig construye el contrato de renderizado común de un MapElement.
// Los generadores que rasterizan fuera del HTML (DOCX/PPTX) deben usar esta
// función en vez de reconstruir los marcadores a mano, para conservar la
// sustitución segura de variables en labels/details.
func BuildMapConfig(elem *ast.MapElement, variables map[string]interface{}) MapConfig {
	config := MapConfig{
		MapType: elem.MapType,
		Zoom:    elem.Zoom,
		Markers: make([]MapMarker, 0, len(elem.Markers)),
	}

	// Configurar center si existe
	if elem.Center != nil {
		config.CenterLat = elem.Center.Lat
		config.CenterLng = elem.Center.Lng
	}

	// Convertir marcadores
	for _, marker := range elem.Markers {
		label := substituteLineSecure(marker.Label, variables)
		details := substituteLineSecure(marker.Details, variables)

		config.Markers = append(config.Markers, MapMarker{
			Lat:     marker.Lat,
			Lng:     marker.Lng,
			Label:   label,
			Details: details,
			Color:   marker.Color,
			Value:   marker.Value,
		})
	}

	return config
}

// buildMapConfig se conserva como alias interno para los call sites del
// renderer HTML. La forma exportada es la API para otros generadores.
func buildMapConfig(elem *ast.MapElement, variables map[string]interface{}) MapConfig {
	return BuildMapConfig(elem, variables)
}

// renderMapBrowser genera HTML para renderizado browser (CDN)
func renderMapBrowser(elem *ast.MapElement, variables map[string]interface{}) string {
	var html strings.Builder

	// Sanitizar el tipo de mapa para atributo
	mapType := EscapeHTMLAttribute(elem.MapType)
	fmt.Fprintf(&html, `<div class="map" data-type="%s"`, mapType)

	if elem.Heatmap {
		html.WriteString(` data-heatmap="true"`)
	}

	if elem.Zoom > 0 {
		fmt.Fprintf(&html, ` data-zoom="%d"`, elem.Zoom)
	}

	if elem.Center != nil {
		fmt.Fprintf(&html, ` data-center-lat="%f" data-center-lng="%f"`,
			elem.Center.Lat, elem.Center.Lng)
	}

	html.WriteString(">")

	// Marcadores
	for _, marker := range elem.Markers {
		// ProcessVariablesSecure ya escapa HTML internamente (EscapeHTML) —
		// llamar EscapeHTMLAttribute aquí encima re-escapaba el resultado
		// ya escapado (p.ej. "&" → "&amp;" → "&amp;amp;"), mostrando
		// entidades dobles en el popup del marcador ("Café &amp;amp; bar"
		// en vez de "Café & bar"). No es un problema de seguridad
		// (doble-escape es más restrictivo, no menos), pero es un bug
		// cosmético (#68). Se conserva solo la normalización de espacio en
		// blanco de EscapeHTMLAttribute (NormalizeAttributeWhitespace,
		// ver sanitizer.go) — sin ella, un salto de línea/tab literal en
		// el label/details de un marcador quedaría intacto dentro del
		// atributo HTML generado.
		label := NormalizeAttributeWhitespace(substituteLineSecure(marker.Label, variables))
		details := NormalizeAttributeWhitespace(substituteLineSecure(marker.Details, variables))

		fmt.Fprintf(&html, `<div class="map-marker" data-lat="%f" data-lng="%f" data-label="%s"`,
			marker.Lat, marker.Lng, label)

		if marker.HasValue() {
			fmt.Fprintf(&html, ` data-value="%f"`, marker.Value)
		}
		if marker.Color != "" {
			color := EscapeHTMLAttribute(SanitizeColor(marker.Color))
			fmt.Fprintf(&html, ` data-color="%s"`, color)
		}
		if marker.Size != "" {
			size := EscapeHTMLAttribute(marker.Size)
			fmt.Fprintf(&html, ` data-size="%s"`, size)
		}
		if details != "" {
			fmt.Fprintf(&html, ` data-details="%s"`, details)
		}

		html.WriteString("></div>")
	}

	html.WriteString("</div>")
	return html.String()
}

// renderMapOfflineAssets renderiza con Chromium y guarda PNG como archivo
func renderMapOfflineAssets(mapConfig MapConfig, width, height int, ctx *RenderContext) string {
	if ctx.MapFetcher == nil {
		ctx.Logger.Warn("[MAP] map not rendered: no offline map renderer is configured")
		return unavailableDiv("map-error", unavailableMap, ctx)
	}

	// Renderizar y guardar PNG con dimensiones especificadas
	relativePath, err := ctx.MapFetcher.FetchAndSave(ctx.Ctx, mapConfig, filepath.Join(ctx.OutputDir, "assets"), width, height)
	if err != nil {
		ctx.Logger.Warn("[MAP] failed to render map to assets: %v", err)
		return unavailableDiv("map-error", unavailableMap, ctx)
	}

	// Generar HTML con referencia al archivo
	text := labels.ForLanguage(contextLang(ctx))
	return fmt.Sprintf(`<img src="assets/%s" alt="%s" class="map-image map-offline"%s>`,
		relativePath, EscapeHTMLAttribute(text.MapTitle()), contextLabelLanguageAttribute(text.Language, ctx))
}

// renderMapOfflineInline renderiza con Chromium e inserta imagen inline (PNG o WebP)
func renderMapOfflineInline(mapConfig MapConfig, width, height int, ctx *RenderContext) string {
	if ctx.MapFetcher == nil {
		ctx.Logger.Warn("[MAP] map not rendered: no offline map renderer is configured")
		return unavailableDiv("map-error", unavailableMap, ctx)
	}

	// Renderizar imagen inline con dimensiones especificadas
	imageData, err := ctx.MapFetcher.FetchInline(ctx.Ctx, mapConfig, width, height)
	if err != nil {
		ctx.Logger.Warn("[MAP] failed to render inline map: %v", err)
		return unavailableDiv("map-error", unavailableMap, ctx)
	}

	// Convertir a base64
	base64Data := base64Encode(imageData)

	// Determinar MIME type según formato
	mimeType := "image/png"
	if ctx.MapFetcher.GetImageFormat() == "webp" {
		mimeType = "image/webp"
	}

	// Insertar imagen directamente en el HTML
	text := labels.ForLanguage(contextLang(ctx))
	return fmt.Sprintf(`<img src="data:%s;base64,%s" alt="%s" class="map-image map-inline"%s>`,
		mimeType, base64Data, EscapeHTMLAttribute(text.MapTitle()), contextLabelLanguageAttribute(text.Language, ctx))
}

// renderSpecialBlockElement procesa bloques especiales (info, warning, etc.)
// renderSpecialBlockElement recibe ctx para propagarlo al contenido anidado
// (un chart/mermaid/plantuml dentro de un ":::bloque" también debe respetar
// el modo de rendering offline — mismo motivo que renderGridElement).
func renderSpecialBlockElement(elem *ast.SpecialBlockElement, variables map[string]interface{}, ctx *RenderContext) string {
	title := proseLineVariablesSecure(elem.Title, variables)
	icon := EscapeHTML(elem.Icon)
	blockType := EscapeHTMLAttribute(elem.BlockType)

	var html strings.Builder
	fmt.Fprintf(&html, `<div class="alert alert-%s">`, blockType)

	if icon != "" {
		fmt.Fprintf(&html, `<span class="alert-icon">%s</span>`, icon)
	}

	if title != "" {
		fmt.Fprintf(&html, `<strong class="alert-title">%s</strong>`, title)
	}

	// Elements, si el parser lo pobló (contenido anidado tipado), es la
	// fuente de verdad estructural — Content queda como prosa suelta sin
	// tipar y no se renderiza dos veces. Mismo criterio "o, no ambos" que
	// GridElement.Columns todavía no aplica (issue #9) pero que
	// SpecialBlockElement adopta desde el primer commit que puebla Elements.
	if len(elem.Elements) > 0 {
		html.WriteString(`<div class="alert-content">`)
		for _, nested := range elem.Elements {
			// La prosa entre los elementos de un bloque arma sus listas como
			// el Content del bloque (renderProseWithLists).
			if text, ok := nested.(*ast.TextElement); ok && !text.IsRawHTML {
				html.WriteString(wrapTextHTML(renderLiteralProse(text.Content, variables, false)))
				continue
			}
			html.WriteString(RenderElementToHTML(nested, variables, ctx))
		}
		html.WriteString(`</div>`)
	} else {
		content := renderLiteralProse(elem.Content, variables, false)
		fmt.Fprintf(&html, `<div class="alert-content">%s</div>`, content)
	}
	html.WriteString("</div>")

	return html.String()
}

// renderCodeGroupElement procesa grupos de código con tabs. En papel no hay
// pestañas: cada bloque lleva además su etiqueta en un .code-group-label, que
// en pantalla no se ve (hidden) y que las reglas de impresión muestran en vez
// de la barra. Una etiqueta vacía toma ahí el lenguaje o "Código N", como en
// el DOCX.
func renderCodeGroupElement(elem *ast.CodeGroupElement, variables map[string]interface{}, ctx *RenderContext) string {
	var html strings.Builder
	codeLabel := labels.ForLanguage(contextLang(ctx)).Code

	html.WriteString(`<div class="code-group">`)

	// Tabs
	html.WriteString(`<div class="code-group-tabs">`)
	for i, block := range elem.CodeBlocks {
		activeClass := ""
		if i == 0 {
			activeClass = " active"
		}
		// La etiqueta no es código: es un campo de una línea, como una
		// leyenda, con las {{variables}} sustituidas fuera de sus code spans
		// y sin Markdown. Es lo mismo que el LabelHTML del AST
		// (populateElementHTML).
		label := substituteLineSecure(block.Label, variables)
		fmt.Fprintf(&html, `<button type="button" class="code-group-tab%s" data-index="%d">%s</button>`,
			activeClass, i, label)
	}
	html.WriteString("</div>")

	// Code blocks
	html.WriteString(`<div class="code-group-content">`)
	for i, block := range elem.CodeBlocks {
		activeClass := ""
		if i == 0 {
			activeClass = " active"
		}
		content := EscapeHTML(codeBody(block.Content, variables))
		language := EscapeHTMLAttribute(block.Language)
		label := substituteLineSecure(block.Label, variables)
		if label == "" {
			label = EscapeHTML(block.Language)
		}
		if label == "" {
			label = fmt.Sprintf("%s %d", codeLabel, i+1)
		}
		fmt.Fprintf(&html, `<div class="code-group-block%s" data-index="%d">`, activeClass, i)
		fmt.Fprintf(&html, `<div class="code-group-label" hidden>%s</div>`, label)
		fmt.Fprintf(&html, `<pre><code class="language-%s">%s</code></pre>`, language, content)
		html.WriteString("</div>")
	}
	html.WriteString("</div>")

	html.WriteString("</div>")
	return html.String()
}

// renderGridElement procesa layouts de grid con columnas. Recibe ctx para
// propagarlo a los elementos anidados (mermaid/chart/map dentro de una
// columna de grid también deben respetar el modo de rendering offline).
func renderGridElement(elem *ast.GridElement, variables map[string]interface{}, ctx *RenderContext) string {
	var html strings.Builder

	fmt.Fprintf(&html, `<div class="grid" data-columns="%d">`, len(elem.Columns))

	// Prosa suelta dentro del grid pero fuera de cualquier columna (issue #9)
	if elem.Content != "" {
		html.WriteString(`<div class="grid-content">`)
		html.WriteString(ProcessTextWithVariablesAndMarkdownSecure(elem.Content, variables))
		html.WriteString(`</div>`)
	}

	for _, column := range elem.Columns {
		html.WriteString(`<div class="grid-column">`)

		// Si la columna tiene contenido de texto
		if column.Content != "" {
			html.WriteString(renderRawColumnContent(column.Content, variables))
		}

		// Si la columna tiene elementos anidados
		for _, element := range column.Elements {
			html.WriteString(renderColumnElement(element, variables, ctx))
		}

		html.WriteString("</div>")
	}

	html.WriteString("</div>")
	return html.String()
}

// columnSubtitlePattern es una línea "## x", "### x" o "#### x" de una
// columna de grid, sin sangría y con texto que no es solo espacios: un
// subtítulo de columna. El grupo 1 es su texto. "###" seguido solo de
// espacios es texto, como se escribió (antes daba un <strong> vacío). Es la misma regla que el DOCX de doclang (columnSubtitlePattern en
// doclang/internal/generator/docx.go, issue #562).
var columnSubtitlePattern = regexp.MustCompile(`^#{2,4} (.*\S.*)`)

// renderColumnSubtitle escribe text, el texto de un subtítulo de columna sin
// sus "#", como un párrafo en negritas: <p class="grid-column-subtitle">
// <strong>…</strong></p>. No es un encabezado: no lleva <hN> ni id, no entra
// al TOC ni a la cuenta de ids únicos, y un vínculo #id no llega a él (ver
// "Typed columns" en core/spec/language-specification.md). Las {{variables}}
// se sustituyen como en un párrafo, y el Markdown inline se aplica línea por
// línea sin HTML de bloque: un valor de dos líneas queda en dos líneas, con
// un <br>, como en el DOCX, y un "- " no abre una lista dentro del <strong>.
func renderColumnSubtitle(text string, variables map[string]interface{}) string {
	source, marks := proseVariables(text, variables)
	return `<p class="grid-column-subtitle"><strong>` + marks.html(multilineHTML(source, isDocument(variables))) + `</strong></p>`
}

// renderRawColumnContent escribe el cuerpo de una columna cruda. Una línea
// "### x" sin sangría (columnSubtitlePattern) es un subtítulo de columna
// (renderColumnSubtitle), decidido sobre la fuente, antes de sustituir las
// {{variables}}. El resto del cuerpo, en tramos entre subtítulos y sin las
// líneas en blanco de sus orillas, sale como siempre
// (ProcessTextWithVariablesAndMarkdownSecure). Sin ningún subtítulo el HTML
// es el mismo de antes, byte por byte.
//
// Una línea con cinco "#", una sangrada y un <h3> escrito en la fuente
// siguen siendo texto tal cual, como en el DOCX. Antes la línea salía con sus
// "#" a la vista y pegada a lo que seguía: "### Notas", una línea en blanco y
// "c1" daban "### Notasc1".
func renderRawColumnContent(content string, variables map[string]interface{}) string {
	if !strings.Contains(content, "#") {
		return ProcessTextWithVariablesAndMarkdownSecure(content, variables)
	}
	lines := strings.Split(content, "\n")
	// Una línea dentro de una cerca de código (internal/fence) es código,
	// nunca un subtítulo: el "## comentario" de un ```bash.
	var code []bool
	if strings.Contains(content, "```") || strings.Contains(content, "~~~") {
		code = fence.Lines(lines, nil)
	}
	subtitle := func(i int) []string {
		if code != nil && code[i] {
			return nil
		}
		return columnSubtitlePattern.FindStringSubmatch(lines[i])
	}
	hasSubtitle := false
	for i := range lines {
		if subtitle(i) != nil {
			hasSubtitle = true
			break
		}
	}
	if !hasSubtitle {
		return ProcessTextWithVariablesAndMarkdownSecure(content, variables)
	}
	var b strings.Builder
	var chunk []string
	flush := func() {
		for len(chunk) > 0 && strings.TrimSpace(chunk[0]) == "" {
			chunk = chunk[1:]
		}
		for len(chunk) > 0 && strings.TrimSpace(chunk[len(chunk)-1]) == "" {
			chunk = chunk[:len(chunk)-1]
		}
		if len(chunk) > 0 {
			b.WriteString(ProcessTextWithVariablesAndMarkdownSecure(strings.Join(chunk, "\n"), variables))
		}
		chunk = nil
	}
	for i, line := range lines {
		if m := subtitle(i); m != nil {
			flush()
			b.WriteString(renderColumnSubtitle(m[1], variables))
			continue
		}
		chunk = append(chunk, line)
	}
	flush()
	return b.String()
}

// renderColumnElement es RenderElementToHTML para un elemento de una columna
// tipada. Un TextElement sin Level ni HTML crudo cuya primera línea es
// "### x" (columnSubtitlePattern) no es un encabezado: el parser lo deja como
// texto (una línea de encabezado en una columna tipada nunca es un
// encabezado tipado) y sale como subtítulo de columna (renderColumnSubtitle)
// con todo lo que el parser le unió, igual que en el DOCX. El parser une
// esas líneas con espacio; solo un texto que llega por un --filter puede
// traer un salto de línea, y entonces la primera línea es el subtítulo y el
// resto un párrafo. Un encabezado de verdad (Level > 0, como el de un bloque
// ::: dentro de la columna) sigue siendo encabezado.
func renderColumnElement(element ast.Element, variables map[string]interface{}, ctx *RenderContext) string {
	text, ok := element.(*ast.TextElement)
	if !ok || text.Level != 0 || text.IsRawHTML {
		return RenderElementToHTML(element, variables, ctx)
	}
	first, rest, _ := strings.Cut(text.Content, "\n")
	m := columnSubtitlePattern.FindStringSubmatch(first)
	if m == nil {
		return RenderElementToHTML(element, variables, ctx)
	}
	// variables ya trae la marca de código literal y las imágenes inline del
	// subtítulo las resuelve el RenderElementToHTML del grid, que envuelve a
	// este.
	out := renderColumnSubtitle(m[1], variables)
	if strings.TrimSpace(rest) != "" {
		para := *text
		para.Content = rest
		out += RenderElementToHTML(&para, variables, ctx)
	}
	return out
}

// QuizPollResultLabel devuelve el porcentaje de la opción i ("40%") o "" si
// el quiz/poll no trae results para ella (quiz-poll-results-v1). Lo comparten
// HTML y los generadores de los CLIs para que el número salga igual en todos.
func QuizPollResultLabel(results []float64, i int) string {
	if i < 0 || i >= len(results) {
		return ""
	}
	return strconv.FormatFloat(results[i], 'f', -1, 64) + "%"
}

// QuizPollResponsesLabel returns the response count in English for existing
// callers. For localized output, use labels.ForLanguage(tag).ResponseCount.
func QuizPollResponsesLabel(responses *int) string {
	return labels.ForLanguage("en").ResponseCount(responses)
}

func resultSpan(results []float64, i int) string {
	label := QuizPollResultLabel(results, i)
	if label == "" {
		return ""
	}
	return fmt.Sprintf(` <span class="result" data-percent="%s">%s</span>`, strings.TrimSuffix(label, "%"), label)
}

func responsesParagraph(responses *int, ctx *RenderContext) string {
	lang := contextLang(ctx)
	text := labels.ForLanguage(lang)
	label := text.ResponseCount(responses)
	if label == "" {
		return ""
	}
	return fmt.Sprintf(`<p class="responses" data-responses="%d"%s>%s</p>`,
		*responses, contextLabelLanguageAttribute(text.Language, ctx), EscapeHTML(label))
}
