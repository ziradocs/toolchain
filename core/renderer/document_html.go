// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/mazznoer/csscolorparser"
	"golang.org/x/text/unicode/norm"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/inline"
	"go.ziradocs.com/core/v2/internal/footnote"
	"go.ziradocs.com/core/v2/labels"
	"go.ziradocs.com/core/v2/util"
)

// DocumentHTMLOptions configura la generación del documento HTML
type DocumentHTMLOptions struct {
	Title          string
	TOC            bool
	TOCDepth       int
	Numbering      bool
	PageBreaks     bool
	Theme          string
	ThemeVariables map[string]string // 🆕 Variables CSS del tema
	// DiagramThemeColors is already resolved by the language adapter. It is
	// used for Mermaid's browser configuration and matches the offline path.
	DiagramThemeColors DiagramThemeColors
	ShowHeaders        bool // 🆕 Mostrar headers (para page-view)
	ShowFooters        bool // 🆕 Mostrar footers con numeración (para page-view)
	InteractiveViewer  bool // 🆕 Viewer interactivo con sidebar, dark mode, etc.
	// TitleBlock es el bloque de título que se dibuja al inicio del
	// documento, antes del índice estático y del cuerpo. nil no dibuja nada:
	// la salida es la de siempre. Cuándo se dibuja y con qué datos lo decide
	// quien llama (doclang aplica la regla de duplicados del título del
	// DOCX); core solo lo dibuja. Ver DocumentTitleBlock.
	TitleBlock *DocumentTitleBlock
	// HeaderFooter es la config de front matter (`header:`/`footer:`/
	// `layout_defaults:`) parseada a ast.HeaderFooterConfig — issue #117.
	// Cuando está presente, gana sobre el gate de tema que gobierna
	// ShowHeaders/ShowFooters (ver headerFooterConfigured): un
	// `header: {enabled: true}` se dibuja aunque el tema no sea
	// "page-view", y un `enabled: false` explícito lo suprime aunque sí lo
	// sea. nil preserva el comportamiento previo a #117 exactamente
	// (fallback hardcodeado título + "Página N", gateado solo por
	// ShowHeaders/ShowFooters).
	HeaderFooter *ast.HeaderFooterConfig
	// Watermark is the parsed `watermark:` front matter namespace (issue
	// #179) — a repeating, semi-transparent text overlay drawn on top of
	// content, behind nothing: unlike HeaderFooter, there is no theme
	// gate or enabled-cascade to resolve, since a watermark applies
	// uniformly to every page. nil or an Enabled:false config draws
	// nothing. See ResolveWatermark for how a nil/empty field degrades.
	Watermark   *ast.WatermarkConfig
	EmbedAssets bool
	CustomCSS   string
	CustomJS    string
	// PlantUML options
	PlantUMLMode   string // "browser", "offline-assets", "offline-inline"
	PlantUMLServer string // Custom PlantUML server URL
	PlantUMLFormat string // "svg" or "png"
	// Mermaid options
	MermaidMode string // "browser", "offline-assets", "offline-inline"
	// Chart.js options
	ChartMode string // "browser", "offline-assets", "offline-inline"
	// Leaflet Maps options
	MapMode string // "browser", "offline-assets", "offline-inline"
	// Math (LaTeX/MathJax) options (issue #239-B)
	MathMode string // "browser", "offline-assets", "offline-inline"
	// Image format options (for charts and maps in offline modes)
	ImageFormat string // "png" or "webp" (default: "png")
	WebPQuality int    // WebP quality: 1-100 (default: 85)
	// Footnotes dibuja las notas al pie: cada referencia `[^x]` con
	// definición sale como un número con liga a la nota, y las notas van en
	// una sección al final del cuerpo (ver footnotes.Resolve). Apagado, las
	// referencias y las definiciones salen como texto.
	Footnotes bool
	// notes son esas notas, mientras se genera el HTML.
	notes *documentNotes
}

// DocumentTitleBlock es el bloque de título del documento (título y una
// línea de datos como autor y fecha) que GenerateDocumentHTML dibuja con
// DocumentHTMLOptions.TitleBlock. Su valor cero es un bloque vacío, que no
// dibuja nada.
type DocumentTitleBlock struct {
	// Title es el título, leído como una línea del cuerpo: Markdown en línea
	// y {{variables}} del front matter, con el mismo escapado y filtro de
	// esquemas que un encabezado. Vacío no dibuja la línea del título (queda
	// solo la de datos). Se ignora con HoistFirstSection.
	Title string
	// Meta son los datos de la línea bajo el título (autor, fecha...), en
	// ese orden y como texto plano: se escapan y se separan con un punto
	// medio. Los vacíos o de puros espacios se omiten.
	Meta []string
	// HoistFirstSection eleva el encabezado de la primera sección con título
	// al lugar del título: se dibuja ahí, con su ancla (sigue siendo el
	// destino de su entrada del índice y de cualquier vínculo) y su número, y
	// el cuerpo ya no lo repite. Es para cuando el título dice lo mismo que
	// ese encabezado y no hay contenido antes; core no lo comprueba. Sin
	// ninguna sección con título no se eleva nada.
	HoistFirstSection bool
}

// GenerateDocumentHTML genera un documento HTML completo desde un AST. Usa
// el mismo renderer de elementos que SlideLang para mantener consistencia.
//
// ctx controla el rendering offline de mermaid/chart/map/plantuml (issue
// #92) — el caller lo arma explícitamente (issue #134/G1b, mismo patrón que
// RenderElementToHTML desde G1a) en vez de que este método construya sus
// propios fetchers a partir de un *ChromiumRenderer: eso movería una
// dependencia de renderer/chromium hacia este paquete puro. Un ctx nil
// (o con los fetchers en nil) degrada a los modos "browser" de cada
// elemento vía resolveRenderContext.
func GenerateDocumentHTML(doc *ast.AST, opts DocumentHTMLOptions, ctx *RenderContext) string {
	ctx = resolveRenderContext(ctx)
	// An explicit context language selects the labels. Keep the surrounding
	// HTML language separately so fixed text can carry its own lang attribute
	// when the two differ. Copy the context for callers that reuse it.
	derived := *ctx
	derived.documentLang = documentHTMLLanguage(doc)
	if derived.Lang == "" {
		derived.Lang = derived.documentLang
	}
	ctx = &derived

	// Nonce único para este documento: autoriza en la CSP tanto el <meta>
	// emitido por generateDocumentHeader como cada <style>/<script> inline
	// que este árbol de funciones escribe (ver
	// docs/SECURITY_AUDIT_2026-07.md, BA-10). Si la generación falla (solo
	// posible por una fuente de entropía rota del sistema), se degrada a
	// servir sin CSP en vez de romper el build.
	cspNonce, nonceErr := GenerateCSPNonce()
	if nonceErr != nil {
		ctx.Logger.Debug("CSP", "failed to generate nonce, omitting CSP: %v", nonceErr)
		cspNonce = ""
	}

	var html strings.Builder

	// Variables del frontmatter, incluyendo los built-ins title/author/date/
	// theme (issue #81 — antes solo se exponían las variables personalizadas
	// del usuario, así que `{{title}}` no se sustituía en doclang aunque sí
	// funcionara en slidelang).
	variables := doc.FrontMatter.BuildVariables()
	if variables == nil {
		variables = make(map[string]interface{})
	}
	variables = withQuoteParagraphs(variables)
	if ctx.literalCode() {
		variables = withLiteralCode(variables)
	}
	// Antes que las notas: una marca dentro de un comentario no es de ninguna.
	links := inline.Read(doc)
	variables = withDocument(variables, links)
	doc = links.Body(doc, HeadingHTML)

	opts.notes = nil
	if opts.Footnotes {
		opts.notes, doc = newDocumentNotes(doc)
	}

	// Header HTML
	html.WriteString(generateDocumentHeader(doc, opts, variables, cspNonce, blocksRemoteImages(ctx), ctx.Logger))

	// Watermark (issue #179): a single position:fixed overlay, emitted once
	// right after <body> opens, covers every printed physical page —
	// Chromium repeats fixed-positioned elements on each page when printing
	// to PDF. This single mechanism handles flow mode, page-view mode, the
	// static TOC (which lives outside both), and any page-view
	// .document-page whose content overflows onto more than one physical
	// sheet — a per-.document-page div (the original design) covered none
	// of those, since the TOC and any overflow page fall outside the
	// .document-page it was attached to.
	if rw, ok := ResolveWatermark(opts.Watermark, variables); ok {
		html.WriteString(WatermarkHTML(rw, "doclang-watermark-fixed"))
	}

	var tocLabels labels.Labels
	var tocLangAttr string
	if opts.TOC {
		tocLabels = labels.ForLanguage(ctx.Lang)
		tocLangAttr = labelLanguageAttribute(tocLabels.Language, ctx.documentLang)
	}

	// Interactive Viewer: Sidebar con TOC
	if opts.InteractiveViewer && opts.TOC {
		html.WriteString(opts.notes.strip(generateViewerSidebar(doc, opts, variables, tocLabels, tocLangAttr)))
	}

	// Wrapper para contenido principal (necesario para layout con sidebar)
	if opts.InteractiveViewer {
		html.WriteString(`<main class="doclang-content">
    <div class="reading-progress"></div>
`)
	}

	// Bloque de título: antes del índice, que puede apuntar al encabezado
	// elevado (ver DocumentTitleBlock).
	notesSection := func() string { return opts.notes.section(variables, ctx) }
	html.WriteString(opts.notes.resolve(generateDocumentTitleBlock(doc, opts, variables), notesSection))

	// Table of Contents estático (solo si NO hay viewer interactivo)
	if opts.TOC && !opts.InteractiveViewer {
		html.WriteString(opts.notes.strip(generateDocumentTOC(doc, opts, variables, tocLabels.ContentsTitle, tocLangAttr)))
	}

	// Document Body
	html.WriteString(opts.notes.resolve(generateDocumentBody(doc, opts, variables, ctx), notesSection))

	// Cerrar wrapper de contenido principal
	if opts.InteractiveViewer {
		html.WriteString(`</main>
`)
	}

	// Init Scripts (before closing body)
	html.WriteString(generateInitScripts(opts, cspNonce))

	// Viewer Scripts (si está habilitado)
	if opts.InteractiveViewer {
		html.WriteString(generateViewerScripts(opts, cspNonce))
	}

	// Footer HTML
	html.WriteString(generateDocumentFooter())

	return html.String()
}

func documentHTMLLanguage(doc *ast.AST) string {
	if doc.FrontMatter != nil && doc.FrontMatter.Lang != "" {
		return doc.FrontMatter.Lang
	}
	return "es"
}

// declaredDocumentTitle es el `title:` del frontmatter, o "" si no hay o es de
// puros espacios: uno así cuenta como no declarado, como en doclang
// (declaredTitle). Sin opts.Title, el <title> cae entonces a "Document" y el
// encabezado y el pie de la vista de página quedan vacíos, igual que sin
// `title:`. Antes un `title: "   "` dejaba el <title> en blanco en la vista
// previa del MCP, la única salida de doclang que llega sin título resuelto.
func declaredDocumentTitle(doc *ast.AST) string {
	if doc.FrontMatter == nil || strings.TrimSpace(doc.FrontMatter.Title) == "" {
		return ""
	}
	return doc.FrontMatter.Title
}

// generateDocumentHeader genera el header HTML con estilos. cspNonce, si no
// está vacío, se emite como <meta http-equiv="Content-Security-Policy"> y
// debe ser el mismo nonce usado para cada <style>/<script> inline del
// documento (ver GenerateDocumentHTML).
// offlineCSP elige BuildOfflineOutputCSP (salida de build sin imágenes
// remotas permitidas) en vez de BuildDefaultOutputCSP.
func generateDocumentHeader(doc *ast.AST, opts DocumentHTMLOptions, variables map[string]interface{}, cspNonce string, offlineCSP bool, logger util.Logger) string {
	title := opts.Title
	if title == "" {
		title = declaredDocumentTitle(doc)
	}
	// Un título puede traer Markdown, y quedar vacío si era un comentario.
	title = documentTitleText(opts.notes.plain(title), documentOnly(variables))
	if title == "" {
		title = "Document"
	}

	// lang: issue #62/#63 prerequisite — antes este atributo estaba
	// hardcodeado a "es" sin importar lo que el frontmatter declarara, así
	// que un documento con `lang: fr` emitía `<html lang="es">` y A11Y005
	// (que sí lee FrontMatter.Variables["lang"]) lo aprobaba de todas
	// formas: un falso negativo, no solo un seam faltante. "es" se conserva
	// como default para no cambiar el comportamiento de documentos que no
	// declaran idioma. Escapado (no validado como BCP 47 — eso es
	// responsabilidad de una regla de linter, ver a11y.IsValidLangTag) para
	// que el valor no pueda romper el atributo.
	lang := EscapeHTMLAttribute(documentHTMLLanguage(doc))

	// theme_mode is an explicit document choice, so it takes precedence over
	// the interactive viewer's saved preference. Only the two parser-accepted
	// literals ever reach an HTML attribute; a manually-constructed invalid
	// AST safely falls back to the historical light default.
	themeMode := "light"
	declaredThemeMode := ""
	if doc.FrontMatter != nil && (doc.FrontMatter.ThemeMode == "light" || doc.FrontMatter.ThemeMode == "dark") {
		themeMode = doc.FrontMatter.ThemeMode
		declaredThemeMode = fmt.Sprintf(` data-theme-mode="%s"`, themeMode)
	}

	// Add classes based on options
	bodyClass := "doclang-document"
	if opts.ShowHeaders || opts.ShowFooters || headerFooterConfigured(opts.HeaderFooter) {
		bodyClass += " page-view-mode"
	}
	if opts.InteractiveViewer {
		bodyClass += " doclang-viewer"
	}

	cspMeta := ""
	if cspNonce != "" {
		csp := BuildDefaultOutputCSP(cspNonce)
		if offlineCSP {
			csp = BuildOfflineOutputCSP(cspNonce)
		}
		cspMeta = fmt.Sprintf("    <meta http-equiv=\"Content-Security-Policy\" content=\"%s\">\n", csp)
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" data-theme="%s"%s>
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
%s    <title>%s</title>
    %s
    %s
</head>
<body class="%s">
`, lang, themeMode, declaredThemeMode, cspMeta, title, generateDocumentStyles(opts, logger), generateDocumentScripts(opts), bodyClass)
}

// generateDocumentStyles genera los estilos CSS del documento. No recibe
// nonce: style-src usa 'unsafe-inline' (ver BuildDefaultOutputCSP) porque
// Mermaid inyecta su CSS de tema en runtime vía un <style> sin nonce y sin
// forma de asignarle uno.
func generateDocumentStyles(opts DocumentHTMLOptions, logger util.Logger) string {
	var css strings.Builder

	// Generar variables CSS del tema si están disponibles
	if len(opts.ThemeVariables) > 0 {
		css.WriteString("    <style>\n")
		css.WriteString(generateThemeVariables(opts.ThemeVariables, logger))
		css.WriteString("    </style>\n")
	}

	css.WriteString("    <style>\n")
	css.WriteString(`        /* Reset and Base Styles */
        * {
            margin: 0;
            padding: 0;
            box-sizing: border-box;
        }

        body.doclang-document {
            font-family: var(--doclang-font-main, 'Segoe UI', -apple-system, BlinkMacSystemFont, sans-serif);
            line-height: var(--doclang-line-height, 1.7);
            color: var(--doclang-text-color, #2c3e50);
            max-width: var(--doclang-page-max-width, 210mm);
            margin: var(--doclang-page-margin, 0 auto);
            padding: var(--doclang-page-padding, 20mm);
            background: var(--doclang-page-bg, #fff);
        }

        /* Superficies tematizables. Los elementos de abajo tenían un fondo o
           un color literal mientras el texto salía del tema: con un tema
           oscuro (texto claro) una tabla, una columna de grid o una tecla
           quedaban con texto claro sobre blanco. Cada literal pasa a una
           variable propia con el literal de antes como fallback, así que
           sin la variable el render es el mismo.

           Ningún tema embebido ni el modo oscuro del viewer define estas
           variables, y eso es deliberado: los temas embebidos sí definen
           --doclang-link-color, --doclang-quote-*, --doclang-alert-* y
           --doclang-page-bg con valores que este CSS nunca leyó para
           vínculos, citas, alertas ni el margen del PDF; leerlos aquí
           cambiaría su render. doclang deriva estas variables de esas
           otras solo para temas externos (ver
           doclang/internal/generator/html_theme_bindings.go). Los colores
           de texto que hoy se heredan caen a inherit. */
        @page {
            /* Sin margin aquí: los márgenes del PDF van por las opciones de
               impresión (PDFOptions), y Chromium imprime con
               preferCSSPageSize, así que un margin de @page pisaría los de
               page.margins del front matter.
               Margen del PDF: Chromium pinta el fondo de @page detrás del
               área de la página; sin la variable no se pinta nada, igual
               que antes (el margen queda blanco). */
            background: var(--doclang-print-margin-bg, transparent);
        }

        /* Vínculos del cuerpo. :where() deja la especificidad en la del
           selector de tipo (0,0,1), así que las reglas de clase del TOC y
           del viewer (.toc > ul > li > a, .toc-link) siguen ganando.
           LinkText y VisitedText son los colores que el navegador ya usa
           por defecto para un vínculo sin y con visita. */
        a:where(:link) {
            color: var(--doclang-body-link-color, LinkText);
        }

        a:where(:visited) {
            color: var(--doclang-body-link-color, VisitedText);
        }

        /* Una cita o una alerta conserva su fondo claro literal mientras el
           tema no defina el suyo. Un vínculo ahí dentro no puede tomar el
           color de vínculo de un tema oscuro (claro sobre claro): lleva su
           propia variable, que solo se define junto con el fondo. El
           contenedor va en :where() para que estas reglas tengan la misma
           especificidad que las de arriba (0,0,1) y ganen solo por orden;
           así la regla de :active, que va al final, las alcanza a todas. */
        :where(blockquote) a:where(:link) { color: var(--doclang-blockquote-link-color, LinkText); }
        :where(blockquote) a:where(:visited) { color: var(--doclang-blockquote-link-color, VisitedText); }
        :where(.alert-info) a:where(:link) { color: var(--doclang-callout-info-link-color, LinkText); }
        :where(.alert-info) a:where(:visited) { color: var(--doclang-callout-info-link-color, VisitedText); }
        :where(.alert-warning) a:where(:link) { color: var(--doclang-callout-warning-link-color, LinkText); }
        :where(.alert-warning) a:where(:visited) { color: var(--doclang-callout-warning-link-color, VisitedText); }
        :where(.alert-error, .alert-danger) a:where(:link) { color: var(--doclang-callout-danger-link-color, LinkText); }
        :where(.alert-error, .alert-danger) a:where(:visited) { color: var(--doclang-callout-danger-link-color, VisitedText); }
        :where(.alert-success) a:where(:link) { color: var(--doclang-callout-success-link-color, LinkText); }
        :where(.alert-success) a:where(:visited) { color: var(--doclang-callout-success-link-color, VisitedText); }
        :where(.alert-tip) a:where(:link) { color: var(--doclang-callout-tip-link-color, LinkText); }
        :where(.alert-tip) a:where(:visited) { color: var(--doclang-callout-tip-link-color, VisitedText); }

        /* Las celdas y el encabezado de una tabla tienen fondo propio (el
           del tema, el derivado o el de siempre), así que un vínculo ahí
           dentro tampoco puede tomar sin más el color de vínculo del
           cuerpo: lleva su propia variable y, sin ella, cae al vínculo del
           cuerpo, como hasta ahora fuera de una alerta. Van después de las
           de la cita y las alertas para ganarles en una tabla dentro de una
           alerta (entre reglas de igual especificidad gana la última).
           La celda lee --_doclang-table-link (interna, no es contrato), que
           la tabla toma de --doclang-table-link-color y la fila alterna de
           --doclang-table-stripe-link-color o, sin ella, de la de la tabla:
           la fila alterna puede tener un fondo muy distinto. Sin ninguna,
           la copia es inválida y queda el vínculo del cuerpo. */
        :where(td) a:where(:link) { color: var(--_doclang-table-link, var(--doclang-body-link-color, LinkText)); }
        :where(td) a:where(:visited) { color: var(--_doclang-table-link, var(--doclang-body-link-color, VisitedText)); }
        table { --_doclang-table-link: var(--doclang-table-link-color); }
        table tr:nth-child(even) { --_doclang-table-link: var(--doclang-table-stripe-link-color, var(--doclang-table-link-color)); }
        :where(th) a:where(:link) { color: var(--doclang-table-header-link-color, var(--doclang-body-link-color, LinkText)); }
        :where(th) a:where(:visited) { color: var(--doclang-table-header-link-color, var(--doclang-body-link-color, VisitedText)); }

        /* Vínculo presionado: la hoja del navegador lo pinta con ActiveText
           (rojo), pero las reglas de arriba, de autor, le ganarían. Esta va
           al final para restituirlo. */
        a:where(:any-link:active) {
            color: var(--doclang-body-link-active-color, ActiveText);
        }

        /* Typography */
        h1 {
            font-size: var(--doclang-h1-size, 2.5em);
            line-height: 1.2;
            margin: 1.6em 0 0.7em 0;
            color: var(--doclang-h1-color, #1a202c);
            border-bottom: var(--doclang-h1-border, 3px solid) var(--doclang-h1-border-color, #3498db);
            padding-bottom: 0.3em;
            font-weight: var(--doclang-h1-weight, 700);
            font-family: var(--doclang-font-heading, inherit);
        }

        h2 {
            font-size: var(--doclang-h2-size, 2em);
            line-height: 1.25;
            margin: 1.5em 0 0.5em 0;
            color: var(--doclang-h2-color, #2d3748);
            font-weight: var(--doclang-h2-weight, 600);
            font-family: var(--doclang-font-heading, inherit);
        }

        h3 {
            font-size: var(--doclang-h3-size, 1.5em);
            line-height: 1.3;
            margin: 1.3em 0 0.4em 0;
            color: var(--doclang-h3-color, #4a5568);
            font-weight: var(--doclang-h3-weight, 600);
            font-family: var(--doclang-font-heading, inherit);
        }

        h4 {
            font-size: var(--doclang-h4-size, 1.2em);
            line-height: 1.35;
            margin: 1.2em 0 0.3em 0;
            color: var(--doclang-h4-color, #718096);
            font-weight: var(--doclang-h4-weight, 600);
            font-family: var(--doclang-font-heading, inherit);
        }

        p {
            margin: 0.7em 0;
            text-align: var(--doclang-text-align, left);
        }

        /* Lists */
        ul, ol {
            margin: 0.7em 0;
            padding-left: 1.7em;
        }

        li {
            margin: 0.3em 0;
        }

        ul ul, ol ul, ul ol, ol ol {
            margin: 0.3em 0;
        }

        /* Code */
        code {
            background: var(--doclang-code-inline-bg, #f6f8fa);
            padding: 0.1em 0.35em;
            border-radius: 3px;
            font-family: var(--doclang-code-font, 'Consolas', 'Monaco', 'Courier New', monospace);
            font-size: 0.88em;
            color: var(--doclang-code-inline-color, #e83e8c);
            border: 1px solid var(--doclang-code-inline-border, var(--doclang-code-border, #e1e4e8));
        }

        pre {
            background: var(--doclang-code-bg, #1e1e1e);
            color: var(--doclang-code-color, #d4d4d4);
            padding: 0.9em 1.1em;
            border-radius: var(--doclang-border-radius, 6px);
            overflow-x: auto;
            margin: 1.2em 0;
            line-height: 1.5;
            font-size: 0.92em;
            border: 1px solid var(--doclang-code-block-border, #333);
        }

        pre code {
            background: none;
            padding: 0;
            color: inherit;
            border: none;
            font-size: 0.95em;
        }

        /* Tables */
        table {
            width: 100%;
            border-collapse: collapse;
            margin: 1.3em 0;
            background: var(--doclang-table-bg, white);
            color: var(--doclang-table-color, inherit);
            font-size: 0.95em;
            font-variant-numeric: tabular-nums;
        }

        table th,
        table td {
            border: 1px solid var(--doclang-table-border, #e2e8f0);
            padding: 0.5em 0.8em;
            text-align: left;
            vertical-align: top;
        }

        /* Una celda que es un solo ID corto ("RF-12", "NFR-SEG-3") no se
           parte en el guion: ver tableTokenCellClass en html.go. */
        table th.cell-token,
        table td.cell-token {
            white-space: nowrap;
        }

        table th {
            background: var(--doclang-table-header-bg, #f3f5f8);
            color: var(--doclang-table-header-color, #111827);
            font-weight: 600;
        }

        /* Encabezado de columnas: alineado abajo y con una regla más marcada
           debajo. La regla es una sombra sin desenfoque dentro de la celda y
           no el borde inferior: con border-collapse, Chromium no pinta ese
           borde en el encabezado que una tabla partida repite en la hoja
           siguiente. Solo en <thead>: un <th scope="row"> del cuerpo es un
           encabezado de fila. */
        thead th {
            vertical-align: bottom;
            box-shadow: inset 0 -1.5px 0 var(--doclang-table-header-rule, var(--doclang-table-border, #e2e8f0));
        }

        table tr:nth-child(even) {
            background: var(--doclang-table-stripe-bg, #f8fafc);
        }

        table tr:hover {
            background: var(--doclang-table-hover-bg, #edf2f7);
            transition: background 0.2s ease;
        }

        .table-caption {
            text-align: center;
            font-style: italic;
            color: var(--doclang-caption-color, #718096);
            margin-top: 0.5em;
            font-size: 0.9em;
        }

        /* Blockquotes */
        blockquote {
            border-left: 3px solid var(--doclang-blockquote-border, #3498db);
            padding: 0.2em 0 0.2em 1.2em;
            margin: 1.3em 0;
            background: var(--doclang-blockquote-bg, #f7fafc);
            font-style: italic;
            color: var(--doclang-blockquote-color, #4a5568);
        }

        blockquote p {
            margin: 0.3em 0;
        }

        blockquote footer {
            margin-top: 0.8em;
            font-style: normal;
            font-size: 0.9em;
            color: var(--doclang-blockquote-footer-color, #718096);
        }

        blockquote cite {
            font-style: normal;
        }

        /* Images */
        img {
            max-width: 100%;
            height: auto;
            display: block;
            margin: 1.5em auto;
            border-radius: 4px;
        }

        /* Una imagen inline (dentro de un párrafo, un ítem, una celda, una
           cita o una definición) va en la línea, no como bloque centrado:
           conserva su tamaño natural, acotado al ancho disponible. */
        p img, li img, td img, th img, blockquote img, dd img, dt img {
            display: inline;
            vertical-align: middle;
            margin: 0;
            border-radius: 0;
        }

        figure {
            margin: 1.5em 0;
            text-align: center;
        }

        figcaption {
            margin-top: 0.8em;
            font-style: italic;
            color: var(--doclang-caption-color, #718096);
            font-size: 0.9em;
        }

        /* Checklist */
        ul.checklist {
            list-style: none;
            padding-left: 0;
        }

        ul.checklist li {
            padding-left: 1.8em;
            position: relative;
        }

        /* Una tarea dentro de una lista de viñetas o de números: la casilla
           va donde iría la viñeta. */
        li.task {
            list-style: none;
            position: relative;
        }

        ul.checklist input[type="checkbox"], li.task > input[type="checkbox"] {
            appearance: none;
            -webkit-appearance: none;
            position: absolute;
            left: 0;
            top: 0.22em;
            width: 1.05em;
            height: 1.05em;
            border: 1.5px solid var(--doclang-checklist-border, var(--doclang-text-light, #8a94a3));
            border-radius: 3px;
            background: transparent;
            opacity: 1;
            cursor: default;
            print-color-adjust: exact;
            -webkit-print-color-adjust: exact;
        }

        li.task > input[type="checkbox"] {
            left: -1.5em;
        }

        ul.checklist input[type="checkbox"]:checked, li.task > input[type="checkbox"]:checked {
            background: var(--doclang-checklist-checked, var(--doclang-link-color, #3498db));
            border-color: var(--doclang-checklist-checked, var(--doclang-link-color, #3498db));
        }

        ul.checklist input[type="checkbox"]:checked::after, li.task > input[type="checkbox"]:checked::after {
            content: "";
            position: absolute;
            left: 0.28em;
            top: 0.06em;
            width: 0.26em;
            height: 0.54em;
            /* La palomita toma el color de la página: blanca sobre el
               relleno de un tema claro, oscura sobre el de uno oscuro. */
            border: solid var(--doclang-page-bg, #fff);
            border-width: 0 0.14em 0.14em 0;
            transform: rotate(45deg);
        }

        ul.checklist-sub {
            list-style: none;
            margin-top: 0.5em;
            padding-left: 0;
        }

        /* Special Blocks */
        .alert {
            display: grid;
            grid-template-columns: auto 1fr;
            align-items: start;
            padding: 0.75em 1em;
            margin: 1.3em 0;
            border-radius: 4px;
            border-left: 3px solid;
            position: relative;
        }

        /* Marca del aviso. El marcado trae un emoji como ícono (el mismo que
           pinta slidelang), que depende de una fuente de emoji y no toma el
           color del aviso: aquí no se ve y en su lugar se dibuja una marca
           con CSS en el color del borde del aviso (--_doclang-alert-mark),
           sin texto ni fuentes, igual en pantalla, en el PDF y en modo
           oscuro. En pantalla el emoji queda fuera de la caja (text-indent,
           con overflow: hidden) pero en el árbol de accesibilidad: en un
           aviso sin título es lo único que dice su tipo. Al imprimir se
           oculta con visibility: hidden, para que el PDF no lleve una
           fuente de emoji. La separación con el texto es margen
           de la marca y no column-gap, para que un aviso sin ícono no deje
           una columna vacía con su hueco. */
        .alert-icon {
            grid-column: 1;
            grid-row: 1;
            position: relative;
            display: block;
            width: 1.1em;
            height: 1.1em;
            margin-right: 0.7em;
            /* Centrada en el primer renglón del aviso (1lh es su alto). */
            margin-top: 0.2em;
            margin-top: calc((1lh - 1.1em) / 2);
            overflow: hidden;
            white-space: nowrap;
            text-indent: 2em;
            --_doclang-alert-mark-stroke: 0.15em;
        }

        @media print {
            .alert-icon {
                visibility: hidden;
            }
        }

        .alert-icon::before {
            content: "";
            content: "" / "";
            visibility: visible;
            position: absolute;
            inset: 0.32em;
            border-radius: 50%;
            background: var(--_doclang-alert-mark, currentColor);
            forced-color-adjust: none;
            print-color-adjust: exact;
            -webkit-print-color-adjust: exact;
        }

        /* info: círculo con una "i" (punto y trazo) del color del fondo del
           aviso; warning: círculo con un "!"; danger: círculo con una "×"
           (dos trazos cruzados y girados). */
        .alert-info .alert-icon::before {
            inset: 0;
            background:
                linear-gradient(var(--_doclang-alert-mark-ink), var(--_doclang-alert-mark-ink)) center top 0.2em / var(--_doclang-alert-mark-stroke) var(--_doclang-alert-mark-stroke) no-repeat,
                linear-gradient(var(--_doclang-alert-mark-ink), var(--_doclang-alert-mark-ink)) center bottom 0.2em / var(--_doclang-alert-mark-stroke) 0.45em no-repeat,
                var(--_doclang-alert-mark, currentColor);
        }

        .alert-warning .alert-icon::before {
            inset: 0;
            background:
                linear-gradient(var(--_doclang-alert-mark-ink), var(--_doclang-alert-mark-ink)) center top 0.2em / var(--_doclang-alert-mark-stroke) 0.45em no-repeat,
                linear-gradient(var(--_doclang-alert-mark-ink), var(--_doclang-alert-mark-ink)) center bottom 0.2em / var(--_doclang-alert-mark-stroke) var(--_doclang-alert-mark-stroke) no-repeat,
                var(--_doclang-alert-mark, currentColor);
        }

        .alert-error .alert-icon::before,
        .alert-danger .alert-icon::before {
            inset: 0;
            transform: rotate(45deg);
            background:
                linear-gradient(var(--_doclang-alert-mark-ink), var(--_doclang-alert-mark-ink)) center / var(--_doclang-alert-mark-stroke) 0.62em no-repeat,
                linear-gradient(var(--_doclang-alert-mark-ink), var(--_doclang-alert-mark-ink)) center / 0.62em var(--_doclang-alert-mark-stroke) no-repeat,
                var(--_doclang-alert-mark, currentColor);
        }

        /* success: palomita trazada con dos bordes girados, como la de la
           casilla. */
        .alert-success .alert-icon::before {
            inset: auto;
            left: 0.36em;
            top: 0.08em;
            width: 0.34em;
            height: 0.68em;
            border-radius: 0;
            background: none;
            border: solid var(--_doclang-alert-mark, currentColor);
            border-width: 0 0.17em 0.17em 0;
            transform: rotate(45deg);
        }

        /* tip: rombo relleno pequeño. note y example (y cualquier otro tipo
           con ícono): un punto, en el color del aviso, que en esos tipos es
           el del texto. */
        .alert-tip .alert-icon::before {
            inset: 0.3em;
            border-radius: 0.06em;
            transform: rotate(45deg);
        }


        .alert-title {
            grid-column: 2;
            font-weight: 600;
            display: block;
            margin-bottom: 0.2em;
        }

        .alert-content {
            grid-column: 2;
            min-width: 0;
        }

        /* --doclang-callout-*: ver "Superficies tematizables" arriba. Los
           temas embebidos definen --doclang-alert-* con otros valores que
           este CSS nunca leyó, por eso el nombre es otro. */
        .alert-info {
            background: var(--doclang-callout-info-bg, #ebf8ff);
            border-color: var(--doclang-callout-info-border, #3182ce);
            --_doclang-alert-mark: var(--doclang-callout-info-mark, var(--doclang-callout-info-border, #3182ce));
            --_doclang-alert-mark-ink: var(--doclang-callout-info-bg, #ebf8ff);
            color: var(--doclang-callout-info-color, #2c5282);
        }

        .alert-warning {
            background: var(--doclang-callout-warning-bg, #fffaf0);
            border-color: var(--doclang-callout-warning-border, #ed8936);
            /* La marca no usa el naranja literal del borde: da 2.45:1
               sobre el fondo literal del aviso, menos del 3:1 de un gráfico.
               Este, del mismo tono, da 3.26:1. --doclang-callout-<tipo>-mark
               fija la marca aparte del borde (doclang la deriva para un tema
               externo cuyo borde no llega a 3:1 sobre el fondo del aviso). */
            --_doclang-alert-mark: var(--doclang-callout-warning-mark, var(--doclang-callout-warning-border, #dd6b20));
            --_doclang-alert-mark-ink: var(--doclang-callout-warning-bg, #fffaf0);
            color: var(--doclang-callout-warning-color, #7c2d12);
        }

        .alert-error, .alert-danger {
            background: var(--doclang-callout-danger-bg, #fff5f5);
            border-color: var(--doclang-callout-danger-border, #e53e3e);
            --_doclang-alert-mark: var(--doclang-callout-danger-mark, var(--doclang-callout-danger-border, #e53e3e));
            --_doclang-alert-mark-ink: var(--doclang-callout-danger-bg, #fff5f5);
            color: var(--doclang-callout-danger-color, #742a2a);
        }

        .alert-success {
            background: var(--doclang-callout-success-bg, #f0fff4);
            border-color: var(--doclang-callout-success-border, #38a169);
            --_doclang-alert-mark: var(--doclang-callout-success-mark, var(--doclang-callout-success-border, #38a169));
            --_doclang-alert-mark-ink: var(--doclang-callout-success-bg, #f0fff4);
            color: var(--doclang-callout-success-color, #22543d);
        }

        .alert-tip {
            background: var(--doclang-callout-tip-bg, #faf5ff);
            border-color: var(--doclang-callout-tip-border, #805ad5);
            --_doclang-alert-mark: var(--doclang-callout-tip-mark, var(--doclang-callout-tip-border, #805ad5));
            --_doclang-alert-mark-ink: var(--doclang-callout-tip-bg, #faf5ff);
            color: var(--doclang-callout-tip-color, #44337a);
        }

        /* Inline style spans (issue #81): core/renderer/sanitizer.go's
           inlineSpanTokens ([texto]{.danger} etc.) emits these classes for
           BOTH CLIs — slidelang defines them in its own text.css, but
           doclang never had a matching rule, so a doclang document using
           this syntax rendered plain, unstyled text. Dedicated
           --doclang-*-color variables (not the --doclang-alert-*-border
           ones above): those are tuned for a thick left-border accent
           against a light alert background, not for standalone body text —
           several of them fail WCAG AA as text-on-white (verified with
           a11y.ContrastRatio, issue #57's fix). The fallback hex values
           below are the same ones slidelang's text.css already ships and
           are independently AA-verified against white/near-white page
           backgrounds (the doclang --doclang-page-bg across the four
           themes is #ffffff/#fafafa/#f5f5f5). No doclang theme defines
           these variables today, so every theme renders via the fallback;
           a theme is free to override them like any other CSS variable. */
        .slidelang-text-danger  { color: var(--_doclang-ink-danger,  var(--doclang-danger-color,  #dc2626)); }
        .slidelang-text-info    { color: var(--_doclang-ink-info,    var(--doclang-info-color,    #2563eb)); }
        .slidelang-text-success { color: var(--_doclang-ink-success, var(--doclang-success-color, #15803d)); }
        .slidelang-text-warning { color: var(--_doclang-ink-warning, var(--doclang-warning-color, #b45309)); }
        .slidelang-text-accent  { color: var(--_doclang-ink-accent,  var(--doclang-accent-color,  #7c3aed)); }
`)
	// Tintas por superficie: ver documentInkSurfaceCSS.
	css.WriteString(documentInkSurfaceCSS())
	css.WriteString(`
        .slidelang-text-small   { font-size: 0.875em; }
        .slidelang-text-large   { font-size: 1.25em; font-weight: 500; }
        /* [x]{.kbd} — una tecla. Es el único token nuevo de #243 que emite
           clase: <sub>/<sup> son tags peladas y el navegador ya las posiciona. */
        .slidelang-kbd {
            font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, monospace;
            font-size: 0.85em;
            padding: 0.15em 0.4em;
            border: 1px solid var(--doclang-kbd-border, #ccc);
            border-bottom-width: 2px;
            border-radius: 4px;
            background: var(--doclang-kbd-bg, #f7f7f7);
            color: var(--doclang-kbd-color, inherit);
            white-space: nowrap;
        }

        .slidelang-highlight-warning {
            background: var(--doclang-highlight-warning-bg, #fef3c7);
            color: var(--doclang-highlight-warning-text, #92400e);
            padding: 0.1rem 0.2rem;
            border-radius: 3px;
        }
        .slidelang-highlight-info {
            background: var(--doclang-highlight-info-bg, #dbeafe);
            color: var(--doclang-highlight-info-text, #1e40af);
            padding: 0.1rem 0.2rem;
            border-radius: 3px;
        }
        .slidelang-highlight-success {
            background: var(--doclang-highlight-success-bg, #dcfce7);
            color: var(--doclang-highlight-success-text, #166534);
            padding: 0.1rem 0.2rem;
            border-radius: 3px;
        }

        /* Quiz and poll are deliberately static in DocLang. A quiz is
           printed already solved; a poll lists choices without inventing
           response counts. */
        .quiz, .poll {
            margin: 1.5em 0;
            padding: 1.25em;
            background: var(--doclang-quiz-bg, var(--doclang-quote-bg, #f8fafc));
            border: 1px solid var(--doclang-quiz-border, var(--doclang-table-border, #e2e8f0));
            border-radius: var(--doclang-border-radius, 6px);
        }

        .quiz .question, .poll .question {
            margin: 0 0 0.8em;
            color: var(--doclang-quiz-question-color, var(--doclang-text-color, #2c3e50));
            font-weight: 700;
        }

        .quiz .options, .poll .options {
            margin: 0;
            padding-left: 1.75em;
        }

        .quiz .option, .poll .poll-option {
            margin: 0.4em 0;
            padding: 0.35em 0.55em;
            border-radius: calc(var(--doclang-border-radius, 6px) / 2);
        }

        .quiz .option.correct {
            background: var(--doclang-quiz-correct-bg, var(--doclang-alert-success-bg, #f0fff4));
            color: var(--doclang-quiz-correct-color, var(--doclang-alert-success-color, #22543d));
            font-weight: 700;
        }

        .quiz .option.correct::after {
            content: " ✓";
            font-weight: 700;
        }

        .quiz .explanation {
            margin: 0.9em 0 0;
            padding-left: 0.8em;
            border-left: 3px solid var(--doclang-quiz-accent, var(--doclang-link-color, #3498db));
            color: var(--doclang-text-light, #718096);
        }

        /* Mermaid Diagrams */
        .mermaid-title {
            text-align: center;
            font-weight: 600;
            margin-bottom: 1em;
            color: var(--doclang-element-title-color, #2d3748);
        }

        .mermaid {
            text-align: center;
            margin: 1.5em 0;
            padding: 1.5em;
            background: var(--doclang-panel-bg, #f8fafc);
            color: var(--doclang-panel-color, inherit);
            border-radius: 8px;
            border: 1px solid var(--doclang-panel-border, #e2e8f0);
        }

        .mermaid svg` + MermaidSVGEdgeLabelSelector + ` {
            opacity: 1 !important;
        }

        /* PlantUML Diagrams */
        .plantuml-container {
            margin: 1.5em 0;
            text-align: center;
            position: relative;
            min-height: 200px; /* Reserve space for loader */
        }

        .plantuml-title {
            text-align: center;
            font-weight: 600;
            margin-bottom: 1em;
            color: var(--doclang-element-title-color, #2d3748);
        }

        .plantuml-diagram,
        .plantuml-fallback {
            max-width: 100%;
            height: auto;
            background: var(--doclang-panel-bg, #f8fafc);
            color: var(--doclang-panel-color, inherit);
            border-radius: 8px;
            border: 1px solid var(--doclang-panel-border, #e2e8f0);
            padding: 1.5em;
        }

        /* PlantUML Loader */
        .plantuml-loader {
            position: absolute;
            top: 50%;
            left: 50%;
            transform: translate(-50%, -50%);
            text-align: center;
            z-index: 1;
        }

        .plantuml-spinner {
            width: 50px;
            height: 50px;
            border: 4px solid #e2e8f0;
            border-top: 4px solid #3498db;
            border-radius: 50%;
            animation: plantuml-spin 1s linear infinite;
            margin: 0 auto 1em;
        }

        .plantuml-loader-text {
            color: var(--doclang-caption-color, #718096);
            font-size: 0.9em;
            font-weight: 500;
        }

        @keyframes plantuml-spin {
            0% { transform: rotate(0deg); }
            100% { transform: rotate(360deg); }
        }

        /* Hide loader when diagram loads */
        .plantuml-container.loaded .plantuml-loader {
            display: none;
        }

        /* Offline PlantUML (no loader needed) */
        .plantuml-offline, .plantuml-inline {
            max-width: 100%;
            height: auto;
            display: block;
            margin: 0 auto;
        }

        /* Contenido no disponible: una imagen que falta o quedó fuera de la
           raíz de assets, o un chart/mapa/diagrama/ecuación cuya captura
           falló. Lleva una nota en el idioma del documento (y el texto
           alternativo de la imagen); el detalle técnico queda en el aviso
           del build. Ver renderer/unavailable.go. */
        .image-unavailable,
        .map-error,
        .chart-error,
        .mermaid-error,
        .math-error,
        .plantuml-error {
            display: flex;
            flex-direction: column;
            align-items: center;
            justify-content: center;
            gap: 0.25em;
            min-height: 4em;
            margin: 1em auto;
            padding: 1em 1.25em;
            border: 1px dashed var(--doclang-table-border, #cbd5e0);
            border-radius: 6px;
            background: var(--doclang-table-stripe-bg, #f8fafc);
            color: var(--doclang-caption-color, #718096);
            font-size: 0.9em;
            text-align: center;
            page-break-inside: avoid;
            break-inside: avoid;
        }

        .unavailable-note {
            font-weight: 600;
        }

        .image-unavailable-inline {
            display: inline-block;
            padding: 0 0.4em;
            border: 1px dashed var(--doclang-table-border, #cbd5e0);
            border-radius: 4px;
            background: var(--doclang-table-stripe-bg, #f8fafc);
            color: var(--doclang-caption-color, #718096);
            font-size: 0.85em;
            font-style: italic;
        }

        .unavailable-title {
            font-style: italic;
        }

        /* Charts */
        .chart-title {
            text-align: center;
            font-weight: 600;
            margin-bottom: 1em;
            color: var(--doclang-element-title-color, #2d3748);
        }

        .chart-container {
            margin: 1.5em 0;
            padding: 1.5em;
            background: var(--doclang-chart-bg, white);
            border-radius: 8px;
            box-shadow: 0 2px 4px rgba(0,0,0,0.1);
            position: relative;
        }

        .chart-container canvas {
            max-height: 400px;
        }

        .chart-config {
            display: none;
        }

        /* Legacy chart class for compatibility */
        .chart {
            margin: 1.5em 0;
            padding: 1.5em;
            background: var(--doclang-chart-bg, white);
            border-radius: 8px;
            box-shadow: 0 2px 4px rgba(0,0,0,0.1);
            min-height: 300px;
            position: relative;
        }

        /* Maps */
        .map-title {
            text-align: center;
            font-weight: 600;
            margin-bottom: 1em;
            color: var(--doclang-element-title-color, #2d3748);
        }

        .map {
            margin: 1.5em 0;
            padding: 0;
            background: var(--doclang-panel-bg, #f8fafc);
            color: var(--doclang-panel-color, inherit);
            border-radius: 8px;
            border: 1px solid var(--doclang-panel-border, #e2e8f0);
            height: 500px;
            position: relative;
            overflow: hidden;
        }

        .map-marker {
            display: none; /* Hidden, used only for data */
        }

        /* Code Groups */
        .code-group {
            margin: 1.5em 0;
            border-radius: 8px;
            overflow: hidden;
            box-shadow: 0 2px 8px rgba(0,0,0,0.1);
        }

        .code-group-tabs {
            display: flex;
            background: #2d3748;
            border-bottom: 2px solid #4a5568;
        }

        .code-group-tab {
            padding: 0.8em 1.5em;
            background: transparent;
            color: #a0aec0;
            border: none;
            cursor: pointer;
            font-size: 0.9em;
            font-weight: 500;
            transition: all 0.2s ease;
        }

        .code-group-tab:hover {
            background: #4a5568;
            color: #e2e8f0;
        }

        .code-group-tab.active {
            background: var(--doclang-code-tab-active-bg, #1e1e1e);
            color: var(--doclang-code-tab-active-color, #fff);
            border-bottom: 2px solid var(--doclang-code-tab-accent, #3498db);
        }

        .code-group-content {
            position: relative;
        }

        .code-group-block {
            display: none;
        }

        .code-group-block.active {
            display: block;
        }

        .code-group-block pre {
            margin: 0;
            border-radius: 0 0 8px 8px;
        }

        /* Grid Layout */
        .grid {
            display: grid;
            gap: 1.5em;
            margin: 1.5em 0;
        }

        .grid[data-columns="2"] {
            grid-template-columns: repeat(2, 1fr);
        }

        .grid[data-columns="3"] {
            grid-template-columns: repeat(3, 1fr);
        }

        .grid[data-columns="4"] {
            grid-template-columns: repeat(4, 1fr);
        }

        .grid-column {
            padding: 1.2em;
            background: var(--doclang-panel-bg, #f8fafc);
            color: var(--doclang-panel-color, inherit);
            border-radius: 6px;
            border: 1px solid var(--doclang-panel-border, #e2e8f0);
        }

        /* Bloque de título */
        .doc-title-block {
            margin: 0 0 2.2em 0;
        }

        /* .doc-title es un <p> con el título, o el <h1> de la primera sección
           cuando se eleva: aquí pierde el borde y el relleno de h1. */
        .doc-title-block .doc-title {
            margin: 0;
            padding: 0;
            border: 0;
            text-align: left;
            font-family: var(--doclang-font-heading, inherit);
            font-size: var(--doclang-title-size, 2.5em);
            font-weight: var(--doclang-title-weight, 700);
            line-height: 1.15;
            letter-spacing: -0.01em;
            color: var(--doclang-h1-color, #1a202c);
        }

        .doc-title-block .doc-meta {
            margin: 0.6em 0 0 0;
            text-align: left;
            color: var(--doclang-title-meta-color, var(--doclang-text-light, #718096));
        }

        /* Table of Contents */
        /* Table of Contents - Themed */
        .toc {
            background: var(--doclang-toc-bg, #f8f9fa);
            padding: var(--doclang-toc-padding, 0 0 1.2em 0);
            margin: 1.5em 0 2em 0;
            border-bottom: 1px solid var(--doclang-toc-rule, var(--doclang-toc-border, var(--doclang-table-border, #e2e8f0)));
        }

        .toc h2 {
            margin-top: 0;
            margin-bottom: 0.6em;
            color: var(--doclang-toc-title-color, #1a202c);
            font-size: 1.25em;
            font-weight: 600;
            font-family: var(--doclang-font-heading, inherit);
        }

        /* Reset de listas */
        .toc ul {
            list-style-type: none;
            margin: 0;
        }

        /* Nivel 1: Secciones principales (directo bajo .toc) */
        .toc > ul {
            padding-left: 0;
        }

        .toc > ul > li {
            margin: 0.35em 0;
            line-height: 1.45;
        }

        .toc > ul > li > a {
            color: var(--doclang-toc-link-color, #1a202c);
            text-decoration: none;
            font-weight: 600;
            display: inline-block;
            transition: color 0.2s ease;
        }

        .toc > ul > li > a:hover {
            color: var(--doclang-toc-link-hover, #3498db);
        }

        .toc > ul > li > a::before {
            content: none;
        }

        /* Nivel 2+: Subsecciones anidadas (cada <ul> va dentro del <li> de
           su sección) */
        .toc li ul {
            margin-top: 0.2em;
            margin-left: 0;
            padding-left: 1.3em;
        }

        .toc li ul li {
            margin: 0.2em 0;
            line-height: 1.45;
        }

        .toc li ul li a {
            color: var(--doclang-toc-subsection-color, #4a5568);
            text-decoration: none;
            font-weight: 400;
            font-size: 0.95em;
            display: inline-block;
            transition: color 0.2s ease;
        }

        .toc li ul li a:hover {
            color: var(--doclang-toc-link-hover, #3498db);
        }

        .toc li ul li a::before {
            content: none;
        }

        /* Nivel 3+: Sub-subsecciones */
        .toc li li ul {
            padding-left: 1.3em;
        }

        .toc li li ul li a {
            font-size: 0.92em;
        }

        /* Page Breaks */
        .page-break {
            page-break-after: always;
            height: 0;
            margin: 0;
            padding: 0;
        }

        /* Page View Mode - Visual pages like Word/Google Docs */
        body.page-view-mode {
            background: var(--doclang-page-bg, #f5f5f5);
            padding: var(--doclang-page-break-margin, 40px) 20px;
            max-width: none;
        }

        body.page-view-mode .document-page {
            /* issue #58: era un literal #ffffff sin var() — el único de
               las seis propiedades de este selector. --doclang-page-bg en
               page-view mode significa "canvas gris" (el margen alrededor
               de la hoja, arriba), no "papel" — a diferencia del modo
               default, donde SÍ es la superficie. --doclang-page-surface-bg
               es la variable real de la hoja, con el mismo fallback para
               no cambiar el render de los temas embebidos. */
            background: var(--doclang-page-surface-bg, #ffffff);
            max-width: var(--doclang-page-max-width, 210mm);
            min-height: 297mm; /* A4 height */
            margin: 0 auto var(--doclang-page-break-margin, 40px) auto;
            padding: var(--doclang-page-padding, 25mm 30mm);
            box-shadow: var(--doclang-page-shadow, 0 2px 8px rgba(0,0,0,0.15));
            position: relative;
            box-sizing: border-box;
        }

        body.page-view-mode .document-page:last-child {
            margin-bottom: var(--doclang-page-break-margin, 40px);
        }

        body.page-view-mode .page-header {
            position: absolute;
            top: 0;
            left: 0;
            right: 0;
            height: var(--doclang-header-height, 15mm);
            background: var(--doclang-header-footer-bg, #fafafa);
            border-bottom: 1px solid var(--doclang-toc-border-nested, #e2e8f0);
            padding: 8px 30mm;
            font-size: 0.85em;
            color: var(--doclang-text-light, #666);
            display: flex;
            justify-content: space-between;
            align-items: center;
        }

        body.page-view-mode .page-footer {
            position: absolute;
            bottom: 0;
            left: 0;
            right: 0;
            height: var(--doclang-footer-height, 15mm);
            background: var(--doclang-header-footer-bg, #fafafa);
            border-top: 1px solid var(--doclang-toc-border-nested, #e2e8f0);
            padding: 8px 30mm;
            font-size: 0.85em;
            color: var(--doclang-text-light, #666);
            display: flex;
            justify-content: space-between;
            align-items: center;
        }

        body.page-view-mode .page-content {
            padding-top: calc(var(--doclang-header-height, 15mm) + 5mm);
            padding-bottom: calc(var(--doclang-footer-height, 15mm) + 5mm);
        }

        /* Header/Footer zones (issue #117): solo aplican a los <span>
           con clase que emite un header/footer resuelto desde front
           matter — el fallback legado (2 <span> sin clase) sigue
           dependiendo únicamente del flex + space-between de arriba. */
        body.page-view-mode .page-header-left,
        body.page-view-mode .page-header-center,
        body.page-view-mode .page-header-right,
        body.page-view-mode .page-footer-left,
        body.page-view-mode .page-footer-center,
        body.page-view-mode .page-footer-right {
            flex: 1;
        }

        body.page-view-mode .page-header-center,
        body.page-view-mode .page-footer-center {
            text-align: center;
        }

        body.page-view-mode .page-header-right,
        body.page-view-mode .page-footer-right {
            text-align: right;
        }

        body.page-view-mode .page-header-logo {
            max-height: 100%;
            margin-right: 0.8em;
        }

        body.page-view-mode .page-header-border-top,
        body.page-view-mode .page-header-border-bottom,
        body.page-view-mode .page-footer-border-top,
        body.page-view-mode .page-footer-border-bottom {
            position: absolute;
            left: 0;
            right: 0;
            height: 0;
        }

        body.page-view-mode .page-header-border-top,
        body.page-view-mode .page-footer-border-top {
            top: 0;
        }

        body.page-view-mode .page-header-border-bottom,
        body.page-view-mode .page-footer-border-bottom {
            bottom: 0;
        }

        body.page-view-mode .page-numbers {
            font-variant-numeric: tabular-nums;
        }

        /* Watermark (issue #179): color/opacity/font-size/rotation are all
           inline styles from renderer.WatermarkHTML - this block only
           supplies the STRUCTURAL rules (positioning, tiling, no pointer
           interaction). A single instance is emitted as a direct child of
           body, position: fixed, which Chromium repeats on every printed
           page — covering flow mode, page-view mode, the static TOC and
           any content that overflows a page-view .document-page onto more
           than one physical sheet, all with one <div>. */
        .doclang-watermark-fixed {
            position: fixed;
            inset: 0;
            overflow: hidden;
            pointer-events: none;
            z-index: 500;
        }

        .doclang-watermark-fixed-rotator {
            position: absolute;
            top: 50%;
            left: 50%;
            width: 200%;
            height: 200%;
            display: flex;
            flex-wrap: wrap;
            align-content: center;
            justify-content: center;
            align-items: center;
            gap: 3em;
        }

        .doclang-watermark-fixed-rotator span {
            white-space: nowrap;
            font-weight: 600;
        }

        body.page-view-mode .page-numbers-style-bold {
            font-weight: 700;
        }

        body.page-view-mode .page-numbers-style-caption {
            font-style: italic;
        }

        body.page-view-mode .toc {
            margin-left: 0;
            margin-right: 0;
        }

        /* page-view sin viewer: el bloque de título va antes de la primera
           hoja. En pantalla se alinea con la columna de las hojas en vez de
           quedar pegado al borde del lienzo; al imprimir no cambia. */
        @media screen {
            body.page-view-mode .doc-title-block {
                max-width: var(--doclang-page-max-width, 210mm);
                margin-left: auto;
                margin-right: auto;
            }
        }

        /* Print Styles */
        @media print {
            /* Un px menos que el área de impresión, pegado a la izquierda.
               Ese ancho casi nunca es un número entero de px (con márgenes
               de 22mm en A4, 629.36px) y Chromium ajusta los bordes a px
               enteros: el borde derecho de una tabla o de un bloque de
               código a todo lo ancho caía en 629-630px, fuera del recorte
               de la hoja, y se imprimía con un tercio de su grosor. */
            body.doclang-document {
                max-width: calc(100% - 1px);
                margin-left: 0;
                padding: var(--doclang-print-padding, 15mm);
                font-size: var(--doclang-print-font-size, 11pt);
            }

            h1, h2, h3, h4 {
                page-break-after: avoid;
                break-after: avoid;
            }

            p, blockquote {
                orphans: 3;
                widows: 3;
            }

            /* Un renglón de lista no se parte, salvo que lleve una sublista:
               ese se parte entre sus renglones (si no, una lista anidada
               larga se iba entera a la hoja siguiente). Una cita se parte
               como un párrafo. Un aviso es corto y no se parte; uno más alto
               que la hoja empieza en una hoja nueva y Chromium lo parte de
               todos modos, así que deja libre el final de la anterior. */
            li:not(:has(> ul, > ol)), .alert {
                break-inside: avoid;
            }

            /* Una lista de cuatro renglones o más no deja su primer ni su
               último renglón solos en otra hoja. En una más corta esas dos
               reglas encadenarían la lista entera en un bloque que no se
               parte. */
            li:first-child:nth-last-child(n+4) {
                break-after: avoid;
            }

            li:last-child:nth-child(n+4) {
                break-before: avoid;
            }

            /* Una tabla larga se parte entre hojas, repite su encabezado y
               no corta un renglón a la mitad. */
            thead {
                display: table-header-group;
            }

            tr {
                break-inside: avoid;
            }

            /* Ni el encabezado ni los dos primeros o los dos últimos
               renglones se quedan solos: una tabla de hasta cinco renglones
               no se parte. */
            thead, tbody tr:nth-child(-n+2) {
                break-after: avoid;
            }

            tbody tr:nth-last-child(-n+2) {
                break-before: avoid;
            }

            /* Una figura no se parte ni se separa de su título: el título y
               la imagen van en el mismo contenedor. */
            figure, .chart, .mermaid, .map,
            .chart-wrapper, .mermaid-container, .plantuml-container, .map-wrapper {
                page-break-inside: avoid;
                break-inside: avoid;
            }

            .chart-title, .mermaid-title, .plantuml-title, .map-title {
                page-break-after: avoid;
                break-after: avoid;
            }

            /* Una figura más alta que lo que deja la hoja se reduce para caber
               entera junto con su título o su pie, como en el DOCX. Sin esto
               se partía a la mitad o dejaba su título solo en otra hoja.
               100vh al imprimir es el alto útil de la hoja; la reserva es
               para un título o pie de unos cuatro renglones y, si la figura
               va justo después de un encabezado, que no se separa de ella,
               también para él (hasta unos tres renglones). */
            img, figure > img, .chart-wrapper img, .map-wrapper img,
            .mermaid-container svg, .mermaid-container img,
            .plantuml-container svg, .plantuml-container img {
                max-height: calc(100vh - var(--doclang-figure-reserve, 9em));
            }

            /* La hoja de page-view no es una figura: sin excluirla, todo lo
               que trae heredaría la reserva. La segunda lista repite
               .doc-title-block para tener la misma especificidad que la
               primera; si no, nunca le ganaría. */
            :is(h1, h2, h3, h4, .doc-title-block) + :not(.document-page) {
                --doclang-figure-reserve: 26em;
            }

            :is(h1, h2, h3, h4, .doc-title-block) + :is(h2, h3, h4) + :not(.document-page) {
                --doclang-figure-reserve: 33em;
            }

            pre {
                page-break-inside: avoid;
                white-space: pre-wrap;
            }

            /* En papel no hay pestañas: un grupo de código sale con todos
               sus bloques, uno tras otro, y cada uno con su etiqueta arriba
               en lugar de la barra. La etiqueta toma los colores de la
               pestaña activa y no se separa de su código. */
            .code-group {
                overflow: visible;
                box-shadow: none;
            }

            .code-group-tabs {
                display: none;
            }

            .code-group-block {
                display: block;
            }

            .code-group-block + .code-group-block {
                margin-top: 1em;
            }

            .code-group-label {
                display: block;
                padding: 0.5em 1.2em;
                border-radius: 8px 8px 0 0;
                background: var(--doclang-code-tab-active-bg, #1e1e1e);
                color: var(--doclang-code-tab-active-color, #fff);
                border-bottom: 2px solid var(--doclang-code-tab-accent, #3498db);
                font-size: 0.9em;
                font-weight: 500;
                overflow-wrap: anywhere;
                break-after: avoid;
                print-color-adjust: exact;
                -webkit-print-color-adjust: exact;
            }

            .toc {
                break-after: var(--doclang-toc-break-after, auto);
            }
        }

        /* Responsive. Solo pantalla: el área de impresión de una hoja A4
           mide menos de 768px y sin "screen" estas reglas también caían
           sobre el PDF (grids a una columna, títulos y padding de móvil). */
        @media screen and (max-width: 768px) {
            body.doclang-document {
                padding: 10mm;
            }

            h1 {
                font-size: 2em;
            }

            h2 {
                font-size: 1.6em;
            }

            .grid[data-columns="2"],
            .grid[data-columns="3"],
            .grid[data-columns="4"] {
                grid-template-columns: 1fr;
            }
        }
    </style>`)

	css.WriteString(documentTableBottomRuleCSS(opts.ThemeVariables))

	// Interactive Viewer CSS
	if opts.InteractiveViewer {
		css.WriteString(generateViewerStyles(opts))
	}

	// Custom CSS
	if opts.notes != nil {
		css.WriteString(documentFootnotesCSS)
	}

	if opts.CustomCSS != "" {
		css.WriteString("\n    <style>\n")
		css.WriteString(opts.CustomCSS)
		css.WriteString("\n    </style>")
	}

	return css.String()
}

// documentTableBottomRuleCSS es el <style> con la regla que cierra la tabla
// bajo su último renglón, o "" si el tema no la pide. --doclang-table-bottom-rule
// es el color de esa regla de 1.5px y por omisión no hay regla, así que no
// se expresa como un var() con respaldo en la hoja principal: la regla se
// escribe solo cuando el tema da un color (documentCSSColor), después de la
// hoja principal y antes del CSS del visor y del CustomCSS. Un tema sin la
// variable (los de fábrica) no recibe nada.
//
// Es una sombra sin desenfoque bajo la caja de la tabla, como la regla del
// encabezado, y no su borde inferior: Chromium deja en 1px un borde de 1.5px
// (getComputedStyle da 1px) y, empatado con el de las celdas, con
// border-collapse gana el de la celda (con la rejilla transparente la regla
// no salía). Por ser de la tabla abarca también una celda con rowspan, y en
// una tabla partida entre hojas sale una sola vez, al final. El modo oscuro
// del visor le da su propio color, como a la regla del encabezado.
func documentTableBottomRuleCSS(vars map[string]string) string {
	const name = "--doclang-table-bottom-rule"
	v, ok := vars[name]
	if !ok {
		return ""
	}
	if v, ok = SanitizeCSSCustomProperty(name, v); !ok || !documentCSSColor(v) {
		return ""
	}
	return "\n    <style>\n        table { box-shadow: 0 1.5px 0 var(" + name + "); }\n    </style>"
}

// documentColorFunctions son las funciones de color de CSS que la regla de
// cierre acepta. csscolorparser entiende además otras que CSS no tiene
// (hsv(), hsva()) y que el navegador descarta: con ellas la regla se
// escribiría sin dibujar nada, y el DOCX sí pondría borde.
var documentColorFunctions = map[string]bool{
	"rgb": true, "rgba": true, "hsl": true, "hsla": true, "hwb": true,
	"lab": true, "lch": true, "oklab": true, "oklch": true,
}

// documentCSSColor dice si value es un solo color CSS: hex con "#", un
// nombre de color (también transparent y currentcolor), una de
// documentColorFunctions, o var(--nombre) con o sin respaldo, y si lo trae, el
// respaldo es a su vez un color. Un valor vacío, una lista de sombra ("4px
// red", "red inset", "red, 0 0 9px blue") o un color con algo más detrás no
// lo son: en un box-shadow dibujarían otra cosa que la regla. Lo que valga
// --nombre al dibujar no se puede revisar aquí.
func documentCSSColor(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	switch {
	case v == "":
		return false
	case v == "currentcolor" || v == "transparent":
		return true
	case strings.HasPrefix(v, "var("):
		return documentCSSVarColor(v)
	case strings.HasPrefix(v, "#"):
		_, err := csscolorparser.Parse(v)
		return err == nil
	case strings.Contains(v, "("):
		if !cssSingleCall(v) {
			return false
		}
		open := strings.IndexByte(v, '(')
		if !documentColorFunctions[v[:open]] || !cssColorArgs(v[:open], v[open+1:len(v)-1]) {
			return false
		}
		_, err := csscolorparser.Parse(v)
		return err == nil
	default:
		_, named := csscolorparser.NamedColors[v]
		return named
	}
}

// documentCSSVarColor acepta var(--nombre) y var(--nombre, <color>). Un
// respaldo vacío ("var(--x,)") no es un color: el navegador dibuja la regla
// en currentcolor.
func documentCSSVarColor(v string) bool {
	if !cssSingleCall(v) {
		return false
	}
	name, fallback, hasFallback := strings.Cut(v[len("var("):len(v)-1], ",")
	if !cssCustomPropertyNamePattern.MatchString(strings.TrimSpace(name)) {
		return false
	}
	return !hasFallback || documentCSSColor(fallback)
}

// cssColorArgs revisa la forma de los argumentos de una función de color:
// con comas, solo rgb(), rgba(), hsl() y hsla(); sin comas, tres componentes
// antes del "/" del alfa. "rgb(0 0 0 0)" o "rgb(255 0 0 1)" las descarta el
// navegador, aunque csscolorparser las lea.
func cssColorArgs(name, args string) bool {
	if strings.Contains(args, ",") {
		return name == "rgb" || name == "rgba" || name == "hsl" || name == "hsla"
	}
	components, _, _ := strings.Cut(args, "/")
	return len(strings.Fields(components)) == 3
}

// cssSingleCall dice si v es una sola llamada name(...) cuyo paréntesis de
// cierre es el último carácter: "rgb(0 0 0)" sí, "rgb(0 0 0) inset" no.
func cssSingleCall(v string) bool {
	open := strings.IndexByte(v, '(')
	if open <= 0 || !strings.HasSuffix(v, ")") {
		return false
	}
	depth := 0
	for i := open; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != len(v)-1 {
				return false
			}
		}
	}
	return depth == 0
}

// generateDocumentScripts genera los CDN scripts en el head
func generateDocumentScripts(opts DocumentHTMLOptions) string {
	var scripts strings.Builder

	// Mermaid.js para diagramas (solo en browser mode)
	mermaidMode := opts.MermaidMode
	if mermaidMode == "" {
		mermaidMode = "browser"
	}
	if mermaidMode == "browser" {
		scripts.WriteString("    " + MermaidCDNScriptTag)
		scripts.WriteString("\n")
	}

	// Chart.js para gráficos (solo en browser mode)
	chartMode := opts.ChartMode
	if chartMode == "" {
		chartMode = "browser"
	}
	if chartMode == "browser" {
		scripts.WriteString("    " + ChartJSCDNScriptTag)
		scripts.WriteString("\n")
		// Debe ir después del bundle base: se auto-registra contra el
		// `Chart` global que aquel deja publicado.
		scripts.WriteString("    " + ChartJSTreemapCDNScriptTag)
		scripts.WriteString("\n")
	}

	// Leaflet para mapas (solo en browser mode)
	mapMode := opts.MapMode
	if mapMode == "" {
		mapMode = "browser"
	}
	if mapMode == "browser" {
		scripts.WriteString("    " + LeafletCDNCSSTag)
		scripts.WriteString("\n")
		scripts.WriteString("    " + LeafletCDNScriptTag)
		scripts.WriteString("\n")
	}

	// MathJax para ecuaciones (solo en browser mode) — issue #239-B. Sin
	// script de init separado: el bundle tex-svg tipografía \[...\]
	// automáticamente al cargar (comportamiento default del combined
	// component), no requiere configurar output:'svg' — ya es lo único que
	// ese bundle produce.
	mathMode := opts.MathMode
	if mathMode == "" {
		mathMode = "browser"
	}
	if mathMode == "browser" {
		scripts.WriteString("    " + MathCDNScriptTag)
		scripts.WriteString("\n")
	}

	return scripts.String()
}

// generateInitScripts genera el JavaScript de inicialización que va antes del </body>.
// La vista previa de Ziraflow verifica el hash exacto de este script. Los
// estilos de Mermaid en modo browser se ajustan en generateDocumentStyles.
func generateInitScripts(opts DocumentHTMLOptions, cspNonce string) string {
	var scripts strings.Builder
	scriptTag := "<script>"
	if cspNonce != "" {
		scriptTag = fmt.Sprintf("<script nonce=%q>", cspNonce)
	}

	// Inicialización
	scripts.WriteString("    " + scriptTag + `
        // Initialize Mermaid
        mermaid.initialize(` + MermaidInitConfigJSWithTheme(true, opts.DiagramThemeColors, MermaidExtra{Key: "flowchart", Value: map[string]bool{"htmlLabels": false}}) + `);

        // Initialize Charts and Code Groups
        document.addEventListener('DOMContentLoaded', function() {
            // Initialize Chart.js charts
            const chartContainers = document.querySelectorAll('.chart-container');

            chartContainers.forEach(container => {
                const canvas = container.querySelector('canvas');
                const configScript = container.querySelector('script.chart-config');

                if (canvas && configScript) {
                    try {
                        const config = JSON.parse(configScript.textContent);
                        const ctx = canvas.getContext('2d');
                        new Chart(ctx, config);
                    } catch (error) {
                        console.error('Error initializing chart:', error);
                    }
                }
            });

            // Ocultar el loader de PlantUML cuando el <object>/<img> termina
            // de cargar. Antes esto era un onload="..." inline en el propio
            // elemento — un script-src con nonce (ver csp.go) bloquea
            // atributos onXXX= igual que bloquearía un script inline sin nonce, así que se
            // asigna la propiedad .onload vía JS en su lugar (eso SÍ lo
            // permite el CSP: no es un atributo inline, es una asignación de
            // una propiedad JS normal dentro de un script ya autorizado).
            document.querySelectorAll('.plantuml-diagram').forEach(el => {
                // .plantuml-diagram (el <object>) es hijo directo de
                // .plantuml-container — mismo target que el onload= original
                // (this.parentElement.classList.add('loaded')).
                const markLoadedObj = () => el.parentElement && el.parentElement.classList.add('loaded');
                el.onload = markLoadedObj;
                // <object> no tiene un equivalente a .complete de <img> — si el
                // SVG ya estaba cacheado, 'load' pudo disparar antes de que este
                // script corriera. contentDocument no-nulo indica que el recurso
                // ya se cargó (mismo origen, por lo que es accesible).
                if (el.contentDocument) {
                    markLoadedObj();
                }
            });
            document.querySelectorAll('.plantuml-fallback').forEach(img => {
                // .plantuml-fallback (el <img>) vive DENTRO del <object>, que
                // a su vez es hijo de .plantuml-container — dos niveles, como
                // el onload= original (this.parentElement.parentElement...).
                const markLoaded = () => img.parentElement && img.parentElement.parentElement &&
                    img.parentElement.parentElement.classList.add('loaded');
                img.onload = markLoaded;
                // Si la imagen ya estaba cargada/cacheada antes de que este
                // script corriera, 'load' ya disparó y nunca lo veremos —
                // chequear .complete cubre esa carrera.
                if (img.complete && img.naturalWidth > 0) {
                    markLoaded();
                }
            });

            // Initialize maps with Leaflet
            const maps = document.querySelectorAll('.map');

            // isValidColor: allowlist estricta de hex o nombre de color CSS
            // conocido (debe reflejar exactamente cssNamedColors en
            // core/renderer/sanitizer.go). El servidor ya
            // valida/escapa color (renderer.SanitizeColor), pero se revalida
            // aquí porque dataset.* decodifica el HTML-escape y el valor se
            // interpola en un atributo style (ver docs/SECURITY_AUDIT_2026-07.md, AL-7).
            const hexColorPattern = /^#[0-9a-fA-F]{3,8}$/;
            const cssNamedColors = new Set([
                'black', 'silver', 'gray', 'white', 'maroon',
                'red', 'purple', 'fuchsia', 'green', 'lime',
                'olive', 'yellow', 'navy', 'blue', 'teal',
                'aqua', 'orange', 'pink', 'brown', 'cyan',
                'magenta', 'gold', 'indigo', 'violet', 'coral',
                'salmon', 'khaki', 'crimson', 'turquoise', 'orchid',
                'tomato', 'chocolate', 'darkgreen', 'darkblue',
                'darkred', 'lightblue', 'lightgreen', 'lightgray',
                'lightgrey', 'darkgray', 'darkgrey', 'transparent',
            ]);
            const isValidColor = (c) => typeof c === 'string' &&
                (hexColorPattern.test(c) || cssNamedColors.has(c.toLowerCase()));

            maps.forEach((mapDiv, index) => {
                const mapId = 'map-' + index;
                mapDiv.id = mapId;

                const type = mapDiv.dataset.type || 'world';
                const zoom = parseInt(mapDiv.dataset.zoom || '2');
                const heatmap = mapDiv.dataset.heatmap === 'true';

                // Initialize Leaflet map
                const map = L.map(mapId, {
                    scrollWheelZoom: true,
                    dragging: true,
                    zoomControl: true
                }).setView([20, 0], zoom);

                // Add OpenStreetMap tiles
                L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
                    attribution: '© OpenStreetMap contributors',
                    maxZoom: 19
                }).addTo(map);

                // Add markers
                const markers = mapDiv.querySelectorAll('.map-marker');
                const bounds = [];

                markers.forEach(marker => {
                    const lat = parseFloat(marker.dataset.lat);
                    const lng = parseFloat(marker.dataset.lng);
                    const label = marker.dataset.label || '';
                    // Sin data-value no hay valor; un 0 escrito sí lo es.
                    const value = parseFloat(marker.dataset.value);
                    const size = marker.dataset.size || 'medium';
                    const details = marker.dataset.details || '';

                    // dataset.* decodifica de vuelta el HTML-escape aplicado en el
                    // servidor, así que revalidamos el color aquí antes de
                    // interpolarlo en un atributo style (ver docs/SECURITY_AUDIT_2026-07.md, AL-7).
                    const rawColor = marker.dataset.color || '#2196F3';
                    const color = isValidColor(rawColor) ? rawColor : '#2196F3';

                    bounds.push([lat, lng]);

                    // Determine icon size based on size attribute
                    let iconSize = [25, 41];
                    if (size === 'small') iconSize = [20, 33];
                    if (size === 'large') iconSize = [30, 49];

                    // Create custom colored icon (color ya validado arriba)
                    const icon = L.divIcon({
                        className: 'custom-marker',
                        html: '<div style="background-color: ' + color + '; width: 20px; height: 20px; border-radius: 50%; border: 2px solid white; box-shadow: 0 2px 5px rgba(0,0,0,0.3);"></div>',
                        iconSize: [20, 20],
                        iconAnchor: [10, 10]
                    });

                    // Add marker with popup
                    const leafletMarker = L.marker([lat, lng], { icon: icon }).addTo(map);

                    // Construir el popup con nodos DOM (textContent) en vez de
                    // concatenar HTML: label/details vienen de dataset.*, que ya
                    // decodificó el escape del servidor, así que un string
                    // reabriría el XSS cerrado en Go (AL-7).
                    const popupContainer = document.createElement('div');
                    const labelEl = document.createElement('b');
                    labelEl.textContent = label;
                    popupContainer.appendChild(labelEl);
                    if (details) {
                        popupContainer.appendChild(document.createElement('br'));
                        popupContainer.appendChild(document.createTextNode(details));
                    }
                    if (!Number.isNaN(value)) {
                        popupContainer.appendChild(document.createElement('br'));
                        popupContainer.appendChild(document.createTextNode('Value: ' + value));
                    }

                    leafletMarker.bindPopup(popupContainer);
                });

                // Fit map to markers bounds if available
                if (bounds.length > 0) {
                    map.fitBounds(bounds, { padding: [50, 50] });
                }
            });

            // Initialize code group tabs
            const codeGroups = document.querySelectorAll('.code-group');

            codeGroups.forEach(group => {
                const tabs = group.querySelectorAll('.code-group-tab');
                const blocks = group.querySelectorAll('.code-group-block');

                tabs.forEach((tab, index) => {
                    tab.addEventListener('click', () => {
                        tabs.forEach(t => t.classList.remove('active'));
                        blocks.forEach(b => b.classList.remove('active'));

                        tab.classList.add('active');
                        blocks[index].classList.add('active');
                    });
                });
            });

            // ===== PLANTUML CACHE MANAGER =====
            // Cache PlantUML diagrams locally for faster subsequent loads
            if ('caches' in window) {
                const CACHE_NAME = 'doclang-plantuml-cache-v1';
                const CACHE_DURATION = 7 * 24 * 60 * 60 * 1000; // 7 days

                // Function to cache PlantUML responses
                async function cachePlantUMLDiagram(url) {
                    try {
                        const cache = await caches.open(CACHE_NAME);
                        const response = await fetch(url);

                        if (response.ok) {
                            // Clone response and add timestamp header
                            const headers = new Headers(response.headers);
                            headers.append('X-Cache-Time', Date.now().toString());

                            const cachedResponse = new Response(response.body, {
                                status: response.status,
                                statusText: response.statusText,
                                headers: headers
                            });

                            await cache.put(url, cachedResponse);
                            console.log('✅ PlantUML cached:', url.substring(0, 60) + '...');
                        }
                    } catch (error) {
                        console.warn('⚠️ Failed to cache PlantUML:', error);
                    }
                }

                // Function to load from cache or network
                async function loadPlantUMLDiagram(url) {
                    try {
                        const cache = await caches.open(CACHE_NAME);
                        const cachedResponse = await cache.match(url);

                        if (cachedResponse) {
                            const cacheTime = cachedResponse.headers.get('X-Cache-Time');
                            const now = Date.now();

                            // Check if cache is still valid
                            if (cacheTime && (now - parseInt(cacheTime)) < CACHE_DURATION) {
                                console.log('💾 PlantUML from cache:', url.substring(0, 60) + '...');
                                return cachedResponse;
                            } else {
                                console.log('⏰ Cache expired, refetching...');
                                await cache.delete(url);
                            }
                        }

                        // Fetch from network and cache
                        const response = await fetch(url);
                        if (response.ok) {
                            await cachePlantUMLDiagram(url);
                        }
                        return response;
                    } catch (error) {
                        console.warn('⚠️ Failed to load PlantUML:', error);
                        // Fallback to direct fetch
                        return fetch(url);
                    }
                }

                // Intercept PlantUML diagram loads
                const plantumlObjects = document.querySelectorAll('object[data*="plantuml.com"]');
                plantumlObjects.forEach(obj => {
                    const url = obj.getAttribute('data');

                    // Pre-cache the diagram
                    loadPlantUMLDiagram(url).then(response => {
                        // Diagram will load automatically via the object tag
                        // This just ensures it's cached for next time
                    });
                });

                console.log('🗂️ PlantUML Cache initialized (' + plantumlObjects.length + ' diagrams)');
            }
        });
    </script>`)
	scripts.WriteString("\n")

	// Custom JS
	if opts.CustomJS != "" {
		scripts.WriteString("    " + scriptTag + "\n")
		scripts.WriteString(opts.CustomJS)
		scripts.WriteString("\n    </script>\n")
	}

	return scripts.String()
}

// resolveSectionTitle es un alias local de ast.ContentBlock.SectionTitle
// (issue #52): este archivo tenía su propia copia hand-rolled de esta
// resolución antes de que el accesor compartido existiera en core/ast —
// doclang/internal/generator/markdown.go tenía la otra, en un módulo Go
// distinto, sincronizadas a mano. Se mantiene como wrapper (en vez de
// reemplazar los 4 call sites por slide.SectionTitle()) para no tocar más
// superficie de la necesaria en este cambio.
//
// Solo da el texto: si la sección lleva número lo dice NumberedSections, que
// necesita ver el documento entero.
func resolveSectionTitle(slide ast.ContentBlock) string {
	title, _ := slide.SectionTitle()
	return inline.StripComments(title, inline.Line)
}

// generateDocumentTOC genera la tabla de contenidos
func generateDocumentTOC(doc *ast.AST, opts DocumentHTMLOptions, variables map[string]interface{}, title, langAttr string) string {
	var toc strings.Builder

	fmt.Fprintf(&toc, `<div class="toc">
    <h2%s>%s</h2>
    <ul>
`, langAttr, EscapeHTML(title))

	sectionAnchors := documentSectionAnchors(doc, variables)
	numberedSections := NumberedSections(doc)
	sectionNum := 1
	for i, slide := range doc.ContentBlocks {
		title, numbered := resolveSectionTitle(slide), numberedSections[i]

		if title != "" {
			anchor := sectionAnchors[i]
			titleEscaped := documentTitleText(opts.notes.plain(title), variables)

			if opts.Numbering && numbered {
				fmt.Fprintf(&toc, `        <li><a href="#%s">%d. %s</a>`, anchor, sectionNum, titleEscaped)
			} else {
				fmt.Fprintf(&toc, `        <li><a href="#%s">%s</a>`, anchor, titleEscaped)
			}

			// Subsecciones (h2, h3, etc.) de la sección: su <ul> va dentro
			// del <li> de la sección. Antes se cerraba el <li> primero y la
			// lista quedaba como hermana (<ul> dentro de <ul>), que es HTML
			// inválido.
			var subsections []Subsection
			if opts.TOCDepth > 1 {
				subsections = extractSubsections(slide, opts.TOCDepth, variables)
			}
			if len(subsections) > 0 {
				toc.WriteString("\n")
				writeNestedTOC(&toc, subsections, 2, 0)
				toc.WriteString("        </li>\n")
			} else {
				toc.WriteString("</li>\n")
			}

			if numbered {
				sectionNum++
			}
		}
	}

	toc.WriteString(`    </ul>
</div>
`)

	return toc.String()
}

// Subsection representa una subsección extraída del contenido
type Subsection struct {
	Title  string
	Anchor string
	Level  int
}

// writeNestedTOC escribe subsecciones con anidación jerárquica basada en niveles
func writeNestedTOC(toc *strings.Builder, subsections []Subsection, currentLevel int, startIdx int) int {
	if startIdx >= len(subsections) {
		return startIdx
	}

	toc.WriteString(strings.Repeat("    ", currentLevel) + "<ul>\n")

	i := startIdx
	for i < len(subsections) {
		sub := subsections[i]

		if sub.Level < currentLevel {
			// Nivel superior - volver atrás
			break
		} else if sub.Level == currentLevel {
			// Mismo nivel - escribir item
			indent := strings.Repeat("    ", currentLevel+1)
			fmt.Fprintf(toc, "%s<li><a href=\"#%s\">%s</a>", indent, sub.Anchor, sub.Title)

			// Ver si el siguiente item es de nivel más profundo
			if i+1 < len(subsections) && subsections[i+1].Level > currentLevel {
				toc.WriteString("\n")
				i = writeNestedTOC(toc, subsections, currentLevel+1, i+1)
				toc.WriteString(indent + "</li>\n")
			} else {
				toc.WriteString("</li>\n")
				i++
			}
		} else {
			// Nivel más profundo sin padre directo - tratarlo como si fuera el nivel actual
			indent := strings.Repeat("    ", currentLevel+1)
			fmt.Fprintf(toc, "%s<li><a href=\"#%s\">%s</a></li>\n", indent, sub.Anchor, sub.Title)
			i++
		}
	}

	toc.WriteString(strings.Repeat("    ", currentLevel) + "</ul>\n")
	return i
}

// extractSubsections extrae las subsecciones (h2, h3, etc.) de un slide.
// maxDepth es el nivel de heading más profundo a incluir: el título de la
// sección misma (el <li> de nivel superior en el TOC, fuera de esta
// función) cuenta como nivel 1, así que maxDepth=1 no incluye ninguna
// subsección (de ahí el guard `opts.TOCDepth > 1` en los call sites, que
// solo tiene sentido bajo esta lectura), maxDepth=2 incluye solo h2,
// maxDepth=3 incluye h2-h3, y así hasta maxDepth=6 (h2-h6). Antes de
// issue #123 el corte era `level-1 > maxDepth`, que en cambio incluía N
// niveles de heading contados desde h2 (maxDepth=2 → h2,h3) — un
// off-by-one respecto a esta semántica.
func extractSubsections(slide ast.ContentBlock, maxDepth int, variables map[string]interface{}) []Subsection {
	subsections := make([]Subsection, 0)

	for _, elem := range slide.Elements {
		// Los subsection headers se guardan como TextElement con HTML
		// (IsRawHTML=true, construido solo por parseSubsectionHeading, que ya
		// pasó el texto por ProcessInlineMarkdownSecureLine). Un TextElement
		// normal (IsRawHTML=false, el fallback genérico de TextParser) guarda
		// texto de usuario tal cual, sin escapar — un párrafo con HTML
		// literal como `<h2>...<a href="javascript:...">...</a></h2>`
		// coincide con el mismo patrón de búsqueda de abajo y, sin este
		// filtro, se extraía crudo hacia el TOC/sidebar: XSS de cero
		// interacción independiente del bug original de ME-9 (encontrado en
		// code-review de esta misma PR). Ver docs/SECURITY_AUDIT_2026-07.md,
		// ME-9 (issue #31).
		// HeadingContentHTML resuelve las {{variables}} igual que el cuerpo
		// del documento, así que el título del TOC es el mismo HTML que el
		// <hN> y no se vuelve a sustituir abajo.
		if textElem, ok := elem.(*ast.TextElement); ok && textElem.IsRawHTML {
			subsections = append(subsections, extractHeadingsInOrder(HeadingContentHTML(textElem, variables), maxDepth)...)
		}
	}

	return subsections
}

// extractHeadingsInOrder escanea content una sola vez, de izquierda a
// derecha, devolviendo cada <h2>..<h6> en el orden en que aparece en la
// fuente. Issue #71: la versión anterior recorría los niveles en un loop
// EXTERNO (todo h2 antes que cualquier h3, ...), así que el resultado salía
// ordenado por nivel de heading, no por posición — y además perdía
// silenciosamente cualquier segundo heading del mismo nivel en el mismo
// elemento, porque siempre tomaba el primer strings.Index de ese nivel en
// todo el content y nunca avanzaba el cursor de búsqueda.
func extractHeadingsInOrder(content string, maxDepth int) []Subsection {
	subsections := make([]Subsection, 0)

	pos := 0
	for pos < len(content) {
		level, startIdx, openTagEnd, titleEnd, tagEnd, found := nextHeadingTag(content, pos)
		if !found {
			break
		}
		pos = tagEnd

		if level > maxDepth {
			continue // Seguir escaneando: no exceder la profundidad máxima
		}

		// Extraer el título (contenido entre tags). Ya llega HTML-seguro:
		// document_flex.go's parseSubsectionHeading (único lugar que
		// construye contenido <hN>) ya aplicó ProcessInlineMarkdownSecureLine
		// antes de armar el HTML — re-procesarlo aquí con la variante
		// insegura (ME-9) permitía que un link `[x](javascript:...)`
		// sobreviviera hasta el TOC sin pasar por SanitizeURL. Ver
		// docs/SECURITY_AUDIT_2026-07.md, ME-9 (issue #31).
		title := content[openTagEnd:titleEnd]

		// El título puede contener HTML interno como <strong>, <em>, <code>, etc.
		// Mantenerlo para que se renderice correctamente en el TOC. Las
		// {{variables}} ya vienen resueltas (extractSubsections le pasa el
		// resultado de HeadingContentHTML), con el valor escapado; ver
		// docs/SECURITY_AUDIT_2026-07.md, CR-2.
		titleProcessed := title

		// Para el anchor, intentar extraerlo del atributo id si existe
		anchor := ""
		openTagContent := content[startIdx:openTagEnd]
		idAttrStart := strings.Index(openTagContent, `id="`)
		if idAttrStart != -1 {
			idValueStart := idAttrStart + 4 // después de id="
			idValueEnd := strings.Index(openTagContent[idValueStart:], `"`)
			if idValueEnd != -1 {
				anchor = openTagContent[idValueStart : idValueStart+idValueEnd]
			}
		}

		// Si no hay id, generar anchor desde el título
		if anchor == "" {
			anchorText := stripHTML(titleProcessed)
			anchor = strings.ToLower(strings.ReplaceAll(anchorText, " ", "-"))
			anchor = SanitizeAnchor(anchor)
		}

		subsections = append(subsections, Subsection{
			Title:  tocHeadingHTML(titleProcessed), // Mantener HTML para renderizado
			Anchor: anchor,
			Level:  level,
		})
	}

	return subsections
}

// nextHeadingTag busca, a partir de from, la etiqueta <h2>..<h6> cuyo tag de
// apertura empieza más cerca de from — cualquiera sea su nivel — para que
// extractHeadingsInOrder pueda procesar los headings en el orden en que
// aparecen en la fuente en vez de por nivel. Devuelve el rango del tag de
// apertura (startIdx..openTagEnd), el rango del título (openTagEnd..
// titleEnd) y el punto donde continuar el escaneo (tagEnd, después del
// </hN> de cierre). found es false cuando no queda ningún heading completo
// (apertura + cierre) a partir de from.
func nextHeadingTag(content string, from int) (level, startIdx, openTagEnd, titleEnd, tagEnd int, found bool) {
	bestStart := -1

	for l := 2; l <= 6; l++ {
		openTagPrefix := fmt.Sprintf("<h%d", l)
		closeTag := fmt.Sprintf("</h%d>", l)

		idx := strings.Index(content[from:], openTagPrefix)
		if idx == -1 {
			continue
		}
		idx += from

		if bestStart != -1 && idx >= bestStart {
			continue // ya hay un candidato que empieza antes en la fuente
		}

		// Buscar el final del tag de apertura (>)
		openEnd := strings.Index(content[idx:], ">")
		if openEnd == -1 {
			continue
		}
		openEnd += idx + 1 // Posición después del >

		// Buscar el tag de cierre
		closeStart := strings.Index(content[openEnd:], closeTag)
		if closeStart == -1 {
			continue
		}
		closeStart += openEnd // Posición del </h>

		bestStart = idx
		level, startIdx, openTagEnd, titleEnd, tagEnd, found = l, idx, openEnd, closeStart, closeStart+len(closeTag), true
	}

	return
}

// stripHTML elimina todas las etiquetas HTML de un string
func stripHTML(html string) string {
	// Eliminar etiquetas HTML comunes
	result := html
	result = strings.ReplaceAll(result, "<strong>", "")
	result = strings.ReplaceAll(result, "</strong>", "")
	result = strings.ReplaceAll(result, "<em>", "")
	result = strings.ReplaceAll(result, "</em>", "")
	result = strings.ReplaceAll(result, "<code>", "")
	result = strings.ReplaceAll(result, "</code>", "")
	result = strings.ReplaceAll(result, "<b>", "")
	result = strings.ReplaceAll(result, "</b>", "")
	result = strings.ReplaceAll(result, "<i>", "")
	result = strings.ReplaceAll(result, "</i>", "")
	result = strings.ReplaceAll(result, "<u>", "")
	result = strings.ReplaceAll(result, "</u>", "")

	// Eliminar cualquier otra etiqueta HTML con regex simple
	// Buscar patrón <tag> o </tag>
	inTag := false
	var cleaned strings.Builder
	for _, r := range result {
		if r == '<' {
			inTag = true
		} else if r == '>' {
			inTag = false
		} else if !inTag {
			cleaned.WriteRune(r)
		}
	}

	return cleaned.String()
}

// DeriveAnchor convierte un texto de encabezado en su anchor: minúsculas,
// espacios a guiones y saneado. Es el algoritmo ÚNICO de derivación de
// anchors del toolchain — lo usan el renderer (para los enlaces del TOC), el
// parser (para el `id` que embebe en cada `<hN>`) y el formatter (para
// decidir si un `id:` declarado es derivable del título o hay que
// re-emitirlo). Vivían tres copias idénticas de esto en tres paquetes; que
// el round-trip funcione depende de que sean el mismo algoritmo, así que
// ahora lo son por construcción y no por coincidencia.
func DeriveAnchor(text string) string {
	return SanitizeAnchor(strings.ToLower(strings.ReplaceAll(text, " ", "-")))
}

// SanitizeAnchor limpia un anchor para usarlo en href/id.
//
// La lista de ReplaceAll es cosmética (quita puntuación que el filtro final
// borraría igual); lo que hace segura a esta función es el bucle del final,
// que construye la salida con una LISTA BLANCA de [a-z0-9_-]. Ningún
// carácter capaz de escapar del atributo HTML donde se interpola el anchor
// —comillas, `<`, `>`— sobrevive. Por eso un id provisto por el autor puede
// pasar por acá sin abrir una inyección.
func SanitizeAnchor(anchor string) string {
	anchor = strings.ReplaceAll(anchor, ".", "")
	anchor = strings.ReplaceAll(anchor, ",", "")
	anchor = strings.ReplaceAll(anchor, ":", "")
	anchor = strings.ReplaceAll(anchor, ";", "")
	anchor = strings.ReplaceAll(anchor, "!", "")
	anchor = strings.ReplaceAll(anchor, "?", "")
	anchor = strings.ReplaceAll(anchor, "(", "")
	anchor = strings.ReplaceAll(anchor, ")", "")
	anchor = strings.ReplaceAll(anchor, "[", "")
	anchor = strings.ReplaceAll(anchor, "]", "")
	anchor = strings.ReplaceAll(anchor, "{", "")
	anchor = strings.ReplaceAll(anchor, "}", "")
	anchor = strings.ReplaceAll(anchor, "/", "")
	anchor = strings.ReplaceAll(anchor, "\\", "")
	anchor = strings.ReplaceAll(anchor, "'", "")
	anchor = strings.ReplaceAll(anchor, "\"", "")
	anchor = strings.ReplaceAll(anchor, "`", "")
	// Transliterar antes de filtrar: la lista blanca de abajo borraba toda
	// letra con diacrítico, así que "Acompañar" daba "acompaar" y "Übersicht"
	// daba "bersicht". NFD separa la letra base de su marca y la marca se
	// descarta; las pocas letras que no se descomponen van por un mapa.
	anchor = transliterateAnchor(anchor)
	// Eliminar emojis y caracteres especiales (mantener solo letras, números, guiones)
	var cleaned strings.Builder
	for _, r := range anchor {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			cleaned.WriteRune(r)
		}
	}
	return cleaned.String()
}

// addIDsToHeaders agrega IDs a los headers H2/H3 que no tienen ID para navegación TOC
func addIDsToHeaders(html string) string {
	// Regex para encontrar headers H2 y H3 sin ID
	h2Regex := regexp.MustCompile(`<h2>(.*?)</h2>`)
	h3Regex := regexp.MustCompile(`<h3>(.*?)</h3>`)

	// Procesar H2
	html = h2Regex.ReplaceAllStringFunc(html, func(match string) string {
		// Extraer el contenido del header
		content := h2Regex.FindStringSubmatch(match)[1]
		// Limpiar HTML tags del contenido para generar el ID
		content = regexp.MustCompile(`<[^>]+>`).ReplaceAllString(content, "")
		// Generar ID
		id := strings.ToLower(strings.ReplaceAll(content, " ", "-"))
		id = SanitizeAnchor(id)
		return fmt.Sprintf(`<h2 id="%s">%s</h2>`, id, h2Regex.FindStringSubmatch(match)[1])
	})

	// Procesar H3
	html = h3Regex.ReplaceAllStringFunc(html, func(match string) string {
		// Extraer el contenido del header
		content := h3Regex.FindStringSubmatch(match)[1]
		// Limpiar HTML tags del contenido para generar el ID
		content = regexp.MustCompile(`<[^>]+>`).ReplaceAllString(content, "")
		// Generar ID
		id := strings.ToLower(strings.ReplaceAll(content, " ", "-"))
		id = SanitizeAnchor(id)
		return fmt.Sprintf(`<h3 id="%s">%s</h3>`, id, h3Regex.FindStringSubmatch(match)[1])
	})

	return html
}

// generateDocumentBody genera el cuerpo del documento
func generateDocumentBody(doc *ast.AST, opts DocumentHTMLOptions, variables map[string]interface{}, ctx *RenderContext) string {
	var body strings.Builder

	// Get document title for headers
	docTitle := opts.Title
	if docTitle == "" {
		docTitle = declaredDocumentTitle(doc)
	}

	// Page-view mode: wrap content in page containers
	if opts.ShowHeaders || opts.ShowFooters || headerFooterConfigured(opts.HeaderFooter) {
		return generatePageViewBody(doc, opts, variables, docTitle, ctx)
	}

	// Standard mode: continuous flow. The watermark itself is emitted once
	// by GenerateDocumentHTML, right after <body> opens — see its comment.
	sectionAnchors := documentSectionAnchors(doc, variables)
	numberedSections := NumberedSections(doc)
	hoisted := hoistedSection(doc, opts)
	sectionNum := 1
	for i, slide := range doc.ContentBlocks {
		title, numbered := resolveSectionTitle(slide), numberedSections[i]

		if title != "" {
			// La sección elevada ya salió en el bloque de título, con su
			// número: aquí solo cuenta para la numeración de las demás.
			if i != hoisted {
				body.WriteString(documentSectionHeading(opts.notes.title(title), sectionAnchors[i], sectionNumber(opts, numbered, sectionNum), "", variables))
			}
			if numbered {
				sectionNum++
			}
		}

		// Generate content for each element using the shared renderer
		for _, element := range slide.Elements {
			elementHTML := renderDocumentElement(element, variables, ctx)
			// Add IDs to H2/H3 headers for TOC navigation
			elementHTML = addIDsToHeaders(elementHTML)
			body.WriteString(elementHTML)
			body.WriteString("\n")
		}

		// Page break between sections
		if opts.PageBreaks && i < len(doc.ContentBlocks)-1 {
			body.WriteString(`<div class="page-break"></div>
`)
		}
	}

	body.WriteString(opts.notes.endMark())
	return body.String()
}

// renderDocumentElement dibuja un elemento de una sección. Es
// RenderElementToHTML, salvo en la definición de una nota con varios párrafos
// (`[^x]: texto`), que lleva cada uno en su <p>: en un solo <p> quedaban
// pegados.
func renderDocumentElement(element ast.Element, variables map[string]interface{}, ctx *RenderContext) string {
	if t, ok := element.(*ast.TextElement); ok && !t.IsRawHTML {
		if paragraphs := footnote.Paragraphs(t.Content); paragraphs != nil {
			var b strings.Builder
			for _, p := range paragraphs {
				paragraph := *t
				paragraph.Content = p
				b.WriteString(RenderElementToHTML(&paragraph, variables, ctx))
			}
			return b.String()
		}
	}
	return RenderElementToHTML(element, variables, ctx)
}

// documentSectionHeading es el <h1> de una sección del cuerpo: el título
// con sus {{variables}} y su Markdown, igual que un encabezado `##`, con su
// ancla y, si num > 0, su número.
// class, si no está vacío, se agrega como atributo (el encabezado elevado al
// bloque de título lleva "doc-title").
func documentSectionHeading(title, anchor string, num int, class string, variables map[string]interface{}) string {
	titleHTML := BlockTitleHTML(title, headingVariables(variables))
	classAttr := ""
	if class != "" {
		classAttr = ` class="` + class + `"`
	}
	if num > 0 {
		return fmt.Sprintf("<h1 id=\"%s\"%s>%d. %s</h1>\n", anchor, classAttr, num, titleHTML)
	}
	return fmt.Sprintf("<h1 id=\"%s\"%s>%s</h1>\n", anchor, classAttr, titleHTML)
}

// sectionNumber es el número que lleva el encabezado de una sección: next
// si la numeración está activa y la sección se numera, 0 si no.
func sectionNumber(opts DocumentHTMLOptions, numbered bool, next int) int {
	if opts.Numbering && numbered {
		return next
	}
	return 0
}

// hoistedSection es el índice en doc.ContentBlocks de la sección cuyo
// encabezado se eleva al bloque de título (la primera con título), o -1.
func hoistedSection(doc *ast.AST, opts DocumentHTMLOptions) int {
	if opts.TitleBlock == nil || !opts.TitleBlock.HoistFirstSection {
		return -1
	}
	for i, block := range doc.ContentBlocks {
		if resolveSectionTitle(block) != "" {
			return i
		}
	}
	return -1
}

// generateDocumentTitleBlock dibuja opts.TitleBlock (ver DocumentTitleBlock):
// un <header> con el título, o el encabezado elevado, y la línea de datos.
// Sin bloque, o con un bloque que no tiene nada que dibujar, devuelve "".
func generateDocumentTitleBlock(doc *ast.AST, opts DocumentHTMLOptions, variables map[string]interface{}) string {
	tb := opts.TitleBlock
	if tb == nil {
		return ""
	}
	title := ""
	if i := hoistedSection(doc, opts); i >= 0 {
		// El mismo <h1> que el cuerpo: ancla, número y escapado.
		sectionTitle := resolveSectionTitle(doc.ContentBlocks[i])
		numberedSections := NumberedSections(doc)
		num := sectionNumber(opts, numberedSections[i], 1+countNumbered(numberedSections[:i]))
		title = documentSectionHeading(opts.notes.title(sectionTitle), documentSectionAnchors(doc, variables)[i], num, "doc-title", variables)
	} else if !tb.HoistFirstSection && strings.TrimSpace(tb.Title) != "" {
		title = `<p class="doc-title">` + BlockTitleHTML(tb.Title, headingVariables(variables)) + "</p>\n"
	}
	var meta []string
	for _, m := range tb.Meta {
		if m = strings.TrimSpace(m); m != "" {
			meta = append(meta, EscapeHTML(m))
		}
	}
	if title == "" && len(meta) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<header class="doc-title-block">` + "\n")
	b.WriteString(title)
	if len(meta) > 0 {
		b.WriteString(`<p class="doc-meta">` + strings.Join(meta, ` <span aria-hidden="true">·</span> `) + "</p>\n")
	}
	b.WriteString("</header>\n")
	return b.String()
}

// countNumbered cuenta las secciones numeradas de sections: el número de la
// sección i es el conteo de las anteriores más uno, como en el cuerpo.
func countNumbered(sections []bool) int {
	n := 0
	for _, numbered := range sections {
		if numbered {
			n++
		}
	}
	return n
}

// generatePageViewBody genera el cuerpo con páginas visuales (Word-style).
// Sin opts.HeaderFooter (nil), el output es byte-idéntico al de antes de
// issue #117 en el único caso que doclang puede producir hoy —
// ShowHeaders == ShowFooters, ambos derivados de theme == "page-view" (ver
// generateDocumentHeader): título + "Página N" hardcodeados. (Con
// ShowHeaders y ShowFooters distintos — inalcanzable desde ningún CLI hoy,
// pero DocumentHTMLOptions es API pública — la numeración del header ahora
// avanza en cada salto de página en vez de quedarse fija en "Página 1"
// cuando ShowFooters es false; ver TestGeneratePageViewBody_
// HeaderNumberingAdvancesEvenWithoutFooters.) Con opts.HeaderFooter, el
// front matter gana sobre el gate de tema por página (decisión 1 del plan
// de #117): un header/footer resuelto con Enabled=true se dibuja aunque el
// tema no sea page-view, y Enabled=false lo suprime aunque sí lo sea — ver
// generatePageHeaderHTML/generatePageFooterHTML.
func generatePageViewBody(doc *ast.AST, opts DocumentHTMLOptions, variables map[string]interface{}, docTitle string, ctx *RenderContext) string {
	var body strings.Builder

	// El título aparece repetido en cada header/footer de página; escaparlo
	// una sola vez aquí evita duplicar EscapeHTML en cada sitio de abajo.
	docTitleEscaped := documentTitleText(opts.notes.plain(docTitle), documentOnly(variables))

	// totalPages es el número de .document-page que este método va a
	// emitir: 1 si no hay saltos de página (todo el documento cae en una
	// sola página visual), o uno por ContentBlock si los hay (ver el `if
	// opts.PageBreaks` más abajo, que corta página después de cada bloque
	// salvo el último). Alimenta {{total}} en el formato de PageNumbers —
	// exacto para estas páginas visuales HTML, pero no necesariamente
	// coincide con la paginación real de una impresión física (el
	// navegador puede partir una página visual en varias hojas si el
	// contenido desborda); limitación documentada en el PR2 de #117 junto
	// con el resto del alcance de doclang.
	totalPages := 1
	if opts.PageBreaks {
		totalPages = len(doc.ContentBlocks)
	}

	pageNum := 1
	sectionNum := 1

	currentBlockType := ""
	if len(doc.ContentBlocks) > 0 {
		currentBlockType = doc.ContentBlocks[0].BlockType
	}
	header, footer := resolveHeaderFooterConfig(opts.HeaderFooter, currentBlockType)

	// Start first page
	body.WriteString(openDocumentPageDiv(header, footer, variables))
	body.WriteString(generatePageHeaderHTML(header, opts.ShowHeaders, docTitleEscaped, pageNum, variables, ctx))
	body.WriteString(`    <div class="page-content">
`)

	// Generate content
	sectionAnchors := documentSectionAnchors(doc, variables)
	numberedSections := NumberedSections(doc)
	hoisted := hoistedSection(doc, opts)
	for i, slide := range doc.ContentBlocks {
		title, numbered := resolveSectionTitle(slide), numberedSections[i]

		if title != "" {
			if i != hoisted {
				body.WriteString(documentSectionHeading(opts.notes.title(title), sectionAnchors[i], sectionNumber(opts, numbered, sectionNum), "", variables))
			}
			if numbered {
				sectionNum++
			}
		}

		// Generate content for each element
		for _, element := range slide.Elements {
			elementHTML := renderDocumentElement(element, variables, ctx)
			// Add IDs to H2/H3 headers for TOC navigation
			elementHTML = addIDsToHeaders(elementHTML)
			body.WriteString(elementHTML)
			body.WriteString("\n")
		}

		// Insert page break after each major section in page-view
		if opts.PageBreaks && i < len(doc.ContentBlocks)-1 {
			// Close current page
			body.WriteString(`    </div>
`)
			body.WriteString(generatePageFooterHTML(footer, opts.ShowFooters, currentBlockType, docTitleEscaped, pageNum, totalPages, variables))
			body.WriteString(`</div>
`)

			// Start new page. pageNum avanza incondicionalmente (no solo
			// bajo opts.ShowFooters, a diferencia del código previo a
			// #117) para que el header de la nueva página nunca repita el
			// número de la anterior — ver el docstring de esta función.
			pageNum++
			currentBlockType = doc.ContentBlocks[i+1].BlockType
			header, footer = resolveHeaderFooterConfig(opts.HeaderFooter, currentBlockType)
			body.WriteString(openDocumentPageDiv(header, footer, variables))
			body.WriteString(generatePageHeaderHTML(header, opts.ShowHeaders, docTitleEscaped, pageNum, variables, ctx))
			body.WriteString(`    <div class="page-content">
`)
		}
	}

	body.WriteString(opts.notes.endMark())

	// Close last page
	body.WriteString(`    </div>
`)
	body.WriteString(generatePageFooterHTML(footer, opts.ShowFooters, currentBlockType, docTitleEscaped, pageNum, totalPages, variables))
	body.WriteString(`</div>
`)

	return body.String()
}

// openDocumentPageDiv abre el contenedor .document-page de una página de
// page-view. Cuando header/footer declaran Height, ese valor se emite como
// custom property (--doclang-header-height/--doclang-footer-height) en
// este ancestro común de la chrome (.page-header/.page-footer) y de
// .page-content, en vez de como height inline en el div de la chrome:
// .page-content calcula su padding-top/padding-bottom con
// `calc(var(--doclang-header-height, 15mm) + 5mm)` (ver generateDocumentStyles),
// así que si el override solo tocara el div de la chrome el contenido
// quedaría superpuesto con un header/footer más alto que el default. La
// regla `.page-header { height: var(--doclang-header-height, 15mm) }` ya
// existente recoge este mismo custom property, así que no hace falta
// además fijar height inline ahí.
func openDocumentPageDiv(header *ast.HeaderConfig, footer *ast.FooterConfig, variables map[string]interface{}) string {
	var parts []string
	if header != nil {
		if h := sanitizeStyleValue(ProcessVariables(header.Height, variables)); h != "" {
			parts = append(parts, "--doclang-header-height: "+h+";")
		}
	}
	if footer != nil {
		if h := sanitizeStyleValue(ProcessVariables(footer.Height, variables)); h != "" {
			parts = append(parts, "--doclang-footer-height: "+h+";")
		}
	}
	if len(parts) == 0 {
		return `<div class="document-page">
`
	}
	return fmt.Sprintf(`<div class="document-page" style="%s">
`, strings.Join(parts, " "))
}

// resolveHeaderFooterConfig aplica la cascada global → layout_defaults[blockType]
// de un HeaderFooterConfig para la página cuyo bloque de apertura es
// blockType ("title" o "content" — los únicos que emiten los parsers de
// documento, ver resolveSectionTitle y decisión 2 del plan de issue #117).
// Reemplazo total, no merge, por paridad con slidelang
// (template/base.go's slide-header/slide-footer).
// ContentBlock.HeaderFooterOverride no se resuelve acá: ningún dialecto del
// DSL puede producirlo hoy (fuera de alcance, issue #117).
func resolveHeaderFooterConfig(hf *ast.HeaderFooterConfig, blockType string) (header *ast.HeaderConfig, footer *ast.FooterConfig) {
	if hf == nil {
		return nil, nil
	}
	header = hf.Header
	footer = hf.Footer
	if layout, ok := hf.LayoutDefaults[blockType]; ok && layout != nil {
		if layout.Header != nil {
			header = layout.Header
		}
		if layout.Footer != nil {
			footer = layout.Footer
		}
	}
	return header, footer
}

// headerFooterConfigured reporta si algún header o footer del documento se
// habilitaría bajo cualquier blockType — global o vía layout_defaults.
// Gobierna si el documento entra en el layout de page-view por front
// matter, independientemente del tema (decisión 1 del plan de issue #117):
// antes de esto, un `header: {enabled: true}` sin `theme: page-view`
// parseaba limpio y no dibujaba nada.
func headerFooterConfigured(hf *ast.HeaderFooterConfig) bool {
	if hf == nil {
		return false
	}
	if (hf.Header != nil && hf.Header.Enabled) || (hf.Footer != nil && hf.Footer.Enabled) {
		return true
	}
	for _, layout := range hf.LayoutDefaults {
		if layout == nil {
			continue
		}
		if (layout.Header != nil && layout.Header.Enabled) || (layout.Footer != nil && layout.Footer.Enabled) {
			return true
		}
	}
	return false
}

// sanitizeStyleValue valida un valor CSS crudo (height/background de
// header/footer, width/color de border) antes de interpolarlo dentro de un
// atributo style="..." armado con fmt.Fprintf — este archivo no usa
// html/template, que escaparía esto solo (decisión 5 del plan de issue
// #117). Un valor vacío o que contenga un carácter capaz de cerrar el
// atributo o inyectar una regla CSS nueva se descarta, mismo criterio que
// SanitizeCSSCustomProperty aplica a las variables de tema.
func sanitizeStyleValue(value string) string {
	if value == "" || strings.ContainsAny(value, "{}<>;\"'\n\r") {
		return ""
	}
	return value
}

// headerFooterInlineStyle arma el atributo style="..." (sin las comillas)
// de un header/footer a partir de Background, ya sustituido por variables
// y validado por sanitizeStyleValue. "" si no sobrevive. Height NO se
// arma acá: se emite como custom property en el .document-page ancestro
// (ver openDocumentPageDiv) para que .page-content pueda leer el mismo
// valor al calcular su padding.
func headerFooterInlineStyle(background string, variables map[string]interface{}) string {
	bg := sanitizeStyleValue(ProcessVariables(background, variables))
	if bg == "" {
		return ""
	}
	return "background: " + bg + ";"
}

// renderHeaderFooterBorder emite el div de borde superior/inferior de un
// header o footer, si border.Enabled y su Position lo incluye ("top",
// "bottom" o "both"). classPrefix distingue header/footer para el CSS;
// edge es siempre un literal ("top"/"bottom") de los call sites, no dato
// de usuario.
func renderHeaderFooterBorder(classPrefix string, border *ast.BorderConfig, edge string, variables map[string]interface{}) string {
	if border == nil || !border.Enabled {
		return ""
	}
	if border.Position != "both" && border.Position != edge {
		return ""
	}
	width := sanitizeStyleValue(ProcessVariables(border.Width, variables))
	if width == "" {
		width = "1px"
	}
	// sanitizeStyleValue, no EscapeHTMLAttribute: este valor cae dentro de
	// un atributo style="...", no class="...". EscapeHTMLAttribute no
	// escapa ";", así que un Style como "solid; background: url(evil)"
	// abriría una segunda declaración CSS dentro del mismo atributo.
	style := sanitizeStyleValue(border.Style)
	if style == "" {
		style = "solid"
	}
	color := sanitizeStyleValue(ProcessVariables(border.Color, variables))
	if color == "" {
		color = "#ccc"
	}
	return fmt.Sprintf(`<div class="%s-border %s-border-%s" style="border-%s: %s %s %s;"></div>
`, classPrefix, classPrefix, edge, edge, width, style, color)
}

// renderHeaderLogo emite el <img> de logo de un header. Solo aplica a
// headers — ast.FooterConfig no tiene campo Logo.
//
// En una salida de build (el PDF, el HTML offline) el logo sigue la regla de
// las imágenes del documento: uno remoto no se pide sin
// RenderContext.AllowRemoteImages (se omite con un aviso), y uno local se
// inlinea en offline-inline, porque el PDF se imprime desde about:blank y un
// src relativo no resuelve; si falta o queda fuera de la raíz, se omite.
func renderHeaderLogo(logo *ast.LogoConfig, variables map[string]interface{}, ctx *RenderContext) string {
	if logo == nil {
		return ""
	}
	raw := ProcessVariables(logo.Source, variables)
	if remoteImageBlocked(raw, ctx) {
		reportUnavailable(ctx, unavailableImage, logo.Source)
		return ""
	}
	var src string
	switch inlined, status := inlineLocalAsset(raw, ctx, 0, "IMAGE", "header logo"); status {
	case localAssetInlined:
		src = inlined
	case localAssetUnavailable:
		reportUnavailable(ctx, unavailableImage, logo.Source)
		return ""
	default:
		reportMissingKeptAsset(raw, unavailableImage, ctx)
		src = SanitizeURL(raw)
	}
	if src == "" {
		return ""
	}
	alt := EscapeHTMLAttribute(ProcessVariables(logo.Alt, variables))
	if alt == "" {
		alt = "Logo"
	}
	position := EscapeHTMLAttribute(logo.Position)
	if position == "" {
		position = "left"
	}
	style := ""
	if h := sanitizeStyleValue(ProcessVariables(logo.Height, variables)); h != "" {
		style = fmt.Sprintf(` style="height: %s;"`, h)
	}
	return fmt.Sprintf(`<img class="page-header-logo page-header-logo-%s" src="%s" alt="%s"%s>
`, position, src, alt, style)
}

// renderHeaderFooterZoneSpans emite un <span> por cada zona no vacía
// (Left/Center/Right) de un header o footer, con clase
// classPrefix+"-left"/"-center"/"-right" para que el CSS las distribuya
// sin tocar el layout heredado de los <span> sin clase que emite el
// fallback legado (ver generatePageHeaderHTML/generatePageFooterHTML).
func renderHeaderFooterZoneSpans(classPrefix string, text *ast.HeaderFooterText, variables map[string]interface{}) string {
	if text == nil {
		return ""
	}
	var b strings.Builder
	if text.Left != "" {
		fmt.Fprintf(&b, `<span class="%s-left">%s</span>`, classPrefix, EscapeHTML(ProcessVariables(text.Left, variables)))
	}
	if text.Center != "" {
		fmt.Fprintf(&b, `<span class="%s-center">%s</span>`, classPrefix, EscapeHTML(ProcessVariables(text.Center, variables)))
	}
	if text.Right != "" {
		fmt.Fprintf(&b, `<span class="%s-right">%s</span>`, classPrefix, EscapeHTML(ProcessVariables(text.Right, variables)))
	}
	if b.Len() == 0 {
		return ""
	}
	b.WriteString("\n")
	return b.String()
}

// resolvePageNumberDisplay decide si el footer de la página pageNum debe
// mostrar numeración y, de ser así, qué número mostrar — port de
// slidelang's calculateSlideNumbering (converter.go) para el caso de
// documentos. ExcludeClosingSlides no se evalúa: ningún parser de
// documento produce un blockType "closing" (solo "title"/"content", ver
// resolveSectionTitle), así que esa exclusión nunca podría aplicar;
// documentado como limitación en el PR2 de issue #117 en vez de fingir
// soportarla.
func resolvePageNumberDisplay(pageNum int, blockType string, config *ast.PageNumbersConfig) (display int, show bool) {
	if config == nil || !config.Enabled {
		return 0, false
	}
	if config.ExcludeTitleSlides && blockType == "title" {
		return 0, false
	}
	startFrom := config.StartFrom
	if startFrom <= 0 {
		startFrom = 1
	}
	if pageNum < startFrom {
		return 0, false
	}
	display = pageNum - startFrom + 1
	if display <= 0 {
		return 0, false
	}
	return display, true
}

// renderFooterPageNumbers emite el <span> de numeración de página de un
// footer ya resuelto como visible (ver resolvePageNumberDisplay). El
// formato por defecto y el nombre de las variables ({{current}}/{{total}})
// replican ProcessPageNumberFormat de slidelang (converter.go) para que
// ambos DSLs documenten el mismo contrato de sustitución.
func renderFooterPageNumbers(config *ast.PageNumbersConfig, displayPage, totalPages int, variables map[string]interface{}) string {
	position := config.Position
	if position == "" {
		position = "right"
	}
	style := config.Style
	if style == "" {
		style = "normal"
	}
	format := config.Format
	if format == "" {
		format = "{{current}} / {{total}}"
	}
	pageVars := make(map[string]interface{}, len(variables)+2)
	for k, v := range variables {
		pageVars[k] = v
	}
	pageVars["current"] = displayPage
	pageVars["total"] = totalPages
	text := EscapeHTML(ProcessVariables(format, pageVars))
	return fmt.Sprintf(`<span class="page-numbers page-numbers-%s page-numbers-style-%s">%s</span>
`, EscapeHTMLAttribute(position), EscapeHTMLAttribute(style), text)
}

// generatePageHeaderHTML renderiza el header de una página de page-view a
// partir de un header ya resuelto (ver resolveHeaderFooterConfig, llamado
// una sola vez por página en generatePageViewBody — necesario ahí también
// para armar el custom property de Height en openDocumentPageDiv). header
// == nil (nunca hubo opts.HeaderFooter, o no hay override aplicable para
// este blockType) cae al fallback legado gateado por showHeadersLegacy —
// el output previo a issue #117. Con un header resuelto, su propio Enabled
// gobierna, sin importar showHeadersLegacy (decisión 1 del plan).
func generatePageHeaderHTML(header *ast.HeaderConfig, showHeadersLegacy bool, docTitleEscaped string, pageNum int, variables map[string]interface{}, ctx *RenderContext) string {
	if header == nil {
		if !showHeadersLegacy {
			return ""
		}
		return fmt.Sprintf(`    <div class="page-header">
        <span>%s</span>
        <span>Página %d</span>
    </div>
`, docTitleEscaped, pageNum)
	}

	if !header.Enabled {
		return ""
	}

	var b strings.Builder
	b.WriteString(`    <div class="page-header"`)
	if style := headerFooterInlineStyle(header.Background, variables); style != "" {
		fmt.Fprintf(&b, ` style="%s"`, style)
	}
	b.WriteString(">\n")
	b.WriteString(renderHeaderFooterBorder("page-header", header.Border, "top", variables))
	b.WriteString(renderHeaderLogo(header.Logo, variables, ctx))
	b.WriteString(renderHeaderFooterZoneSpans("page-header", header.Text, variables))
	b.WriteString(renderHeaderFooterBorder("page-header", header.Border, "bottom", variables))
	b.WriteString("    </div>\n")
	return b.String()
}

// generatePageFooterHTML es el análogo de generatePageHeaderHTML para el
// footer, sumando la numeración de página (ver resolvePageNumberDisplay).
// blockType solo se usa para ExcludeTitleSlides — el resto de la
// resolución ya ocurrió en el footer recibido.
func generatePageFooterHTML(footer *ast.FooterConfig, showFootersLegacy bool, blockType, docTitleEscaped string, pageNum, totalPages int, variables map[string]interface{}) string {
	if footer == nil {
		if !showFootersLegacy {
			return ""
		}
		return fmt.Sprintf(`    <div class="page-footer">
        <span>%s</span>
        <span>Página %d</span>
    </div>
`, docTitleEscaped, pageNum)
	}

	if !footer.Enabled {
		return ""
	}

	var b strings.Builder
	b.WriteString(`    <div class="page-footer"`)
	if style := headerFooterInlineStyle(footer.Background, variables); style != "" {
		fmt.Fprintf(&b, ` style="%s"`, style)
	}
	b.WriteString(">\n")
	b.WriteString(renderHeaderFooterBorder("page-footer", footer.Border, "top", variables))
	b.WriteString(renderHeaderFooterZoneSpans("page-footer", footer.Text, variables))
	if display, show := resolvePageNumberDisplay(pageNum, blockType, footer.PageNumbers); show {
		b.WriteString(renderFooterPageNumbers(footer.PageNumbers, display, totalPages, variables))
	}
	b.WriteString(renderHeaderFooterBorder("page-footer", footer.Border, "bottom", variables))
	b.WriteString("    </div>\n")
	return b.String()
}

// generateDocumentFooter genera el footer HTML
func generateDocumentFooter() string {
	return `</body>
</html>
`
}

// generateThemeVariables genera las variables CSS del tema. Una variable
// cuyo nombre/valor no pase SanitizeCSSCustomProperty se omite en vez de
// interpolarse sin validar (ver docs/SECURITY_AUDIT_2026-07.md, BA-11) —
// se reporta vía logger, el ctx.Logger que el caller de GenerateDocumentHTML
// arma explícitamente (issue #134/G1c). Antes usaba util.Warn (el logger
// global de conveniencia del CLI), lo que solo funcionaba si el caller
// había llamado util.InitDefault — cierto para slidelang, nunca cierto
// para doclang, que arma su propio *util.Logger sin cablear el global,
// así que estos warnings de seguridad se perdían en silencio ahí.
// internalCSSVariablePrefix marca las variables internas del CSS del
// documento, que un tema no puede definir.
const internalCSSVariablePrefix = "--_doclang-"

func generateThemeVariables(vars map[string]string, logger util.Logger) string {
	names := make([]string, 0, len(vars))
	for variable := range vars {
		names = append(names, variable)
	}
	sort.Strings(names)

	var css strings.Builder
	css.WriteString(":root {\n")
	for _, variable := range names {
		// --_doclang-* son copias internas del CSS del documento
		// (--_doclang-ink-<tinta>, --_doclang-table-link: ver
		// documentInkSurfaceCSS). No son contrato de temas: definidas en
		// :root taparían la tinta o el vínculo de todas las superficies.
		if strings.HasPrefix(variable, internalCSSVariablePrefix) {
			logger.Warn("theme variable %q is internal to the document CSS (%s*) and will not be applied", variable, internalCSSVariablePrefix)
			continue
		}
		safeValue, ok := SanitizeCSSCustomProperty(variable, vars[variable])
		if !ok {
			logger.Warn("theme variable %q rejected by SanitizeCSSCustomProperty (invalid name or value contains {}/<>/;/CR/LF) and will not be applied", variable)
			continue
		}
		fmt.Fprintf(&css, "  %s: %s;\n", variable, safeValue)
	}
	css.WriteString("}\n")
	return css.String()
}

// ========================================
// INTERACTIVE VIEWER FUNCTIONS
// ========================================

// generateViewerSidebar genera el sidebar interactivo con TOC
func generateViewerSidebar(doc *ast.AST, opts DocumentHTMLOptions, variables map[string]interface{}, text labels.Labels, langAttr string) string {
	var sidebar strings.Builder

	// Los anchors del autor se escriben en minúsculas. El id va en un span para
	// que el visor no lo tome como un encabezado del cuerpo al desplazarse.
	fmt.Fprintf(&sidebar, `<aside class="doclang-sidebar" id="doclang-sidebar">
    <div class="sidebar-header">
        <h2 class="sidebar-title"><span id="doclang-TOC-title"%s>%s</span></h2>
        <button type="button" class="sidebar-toggle" id="sidebar-toggle" aria-label="%s"%s>
            <span class="toggle-icon">☰</span>
        </button>
    </div>

    <nav class="sidebar-toc" id="sidebar-toc" aria-labelledby="doclang-TOC-title">
`, langAttr, EscapeHTML(text.ContentsSidebar), EscapeHTMLAttribute(text.ContentsToggle), langAttr)

	// Generate TOC items
	sectionAnchors := documentSectionAnchors(doc, variables)
	numberedSections := NumberedSections(doc)
	sectionNum := 1
	for i, slide := range doc.ContentBlocks {
		title, numbered := resolveSectionTitle(slide), numberedSections[i]

		if title != "" {
			anchor := sectionAnchors[i]
			titleEscaped := documentTitleText(opts.notes.plain(title), variables)

			if opts.Numbering && numbered {
				fmt.Fprintf(&sidebar, `        <a href="#%s" class="toc-link" data-section="%s">
            <span class="toc-number">%d.</span>
            <span class="toc-text">%s</span>
        </a>
`, anchor, anchor, sectionNum, titleEscaped)
			} else {
				fmt.Fprintf(&sidebar, `        <a href="#%s" class="toc-link" data-section="%s">
            <span class="toc-text">%s</span>
        </a>
`, anchor, anchor, titleEscaped)
			}

			// Subsecciones (si TOC depth > 1)
			if opts.TOCDepth > 1 {
				subsections := extractSubsections(slide, opts.TOCDepth, variables)
				if len(subsections) > 0 {
					sidebar.WriteString(`        <div class="toc-subsections">
`)
					for _, sub := range subsections {
						indent := strings.Repeat("    ", sub.Level-1)
						fmt.Fprintf(&sidebar, `%s<a href="#%s" class="toc-link toc-sub-link" data-section="%s">
%s    <span class="toc-text">%s</span>
%s</a>
`, indent, sub.Anchor, sub.Anchor, indent, sub.Title, indent)
					}
					sidebar.WriteString(`        </div>
`)
				}
			}

			if numbered {
				sectionNum++
			}
		}
	}

	sidebar.WriteString(`    </nav>

    <div class="sidebar-footer">
        <button type="button" class="theme-toggle" id="theme-toggle" aria-label="Toggle dark mode">
            <span class="theme-icon">🌙</span>
            <span class="theme-text">Dark Mode</span>
        </button>
    </div>
</aside>
`)

	return sidebar.String()
}

// generateViewerStyles genera los estilos CSS del viewer interactivo. Sin
// nonce: ver generateDocumentStyles.
func generateViewerStyles(opts DocumentHTMLOptions) string {
	return "    <style>" + `
        /* ========================================
           INTERACTIVE VIEWER STYLES
           ======================================== */

        /* Dark Mode Variables */
        html[data-theme="dark"] {
            --doclang-page-bg: #1a1a1a;
            /* issue #58: sin esto, page-view mode + dark renderizaba texto
               claro (--doclang-text-color de acá abajo) sobre la hoja
               hardcodeada a #ffffff — ilegible. Mismo valor que
               --doclang-page-bg porque en modo default ambas variables ya
               son iguales (ver los temas embebidos), y page-view no tiene
               ninguna razón para divergir en dark cuando no diverge en
               claro salvo por el bug que este PR arregla. */
            --doclang-page-surface-bg: #1a1a1a;
            --doclang-text-color: #e0e0e0;
            --doclang-text-light: #b0b0b0;
            --doclang-h1-color: #ffffff;
            --doclang-h2-color: #f0f0f0;
            --doclang-h3-color: #e0e0e0;
            --doclang-h4-color: #d0d0d0;
            --doclang-link-color: #6fa3ef;
            --doclang-link-hover-color: #8bb5f0;
            --doclang-code-bg: #2d2d2d;
            --doclang-code-inline-bg: #2d2d2d;
            --doclang-toc-bg: #242424;
            --doclang-toc-border: #404040;
            --doclang-toc-link-color: #e0e0e0;
            --doclang-toc-accent: #6fa3ef;
            --doclang-sidebar-bg: #1e1e1e;
            --doclang-sidebar-border: #333333;

            /* Superficies que el tema pinta con un par de fondo y texto. Este
               bloque cambiaba el fondo del código pero no su color, y no tocaba
               la tabla, la cita, la tecla ni los vínculos del cuerpo (que leen
               --doclang-body-link-color, no --doclang-link-color): con un tema
               claro el código quedaba oscuro sobre oscuro, la tabla con texto
               claro sobre blanco, la tecla con texto claro sobre su gris y una
               cita sin fondo propio con texto gris sobre la página oscura. Aquí
               va el par completo de cada una. Mínimos medidos con
               a11y.ContrastRatio: vínculos 5.58:1 (sobre el encabezado de la
               tabla), código 9.29:1, tecla 11.03:1, cita 9.57:1, texto de la
               tabla 10.87:1 (sobre hover), encabezado 12.6:1, borde de la
               casilla 5.04:1. Las tintas dentro de estas superficies vuelven a
               las del documento de este bloque (viewerDarkSurfaceInksCSS). Los
               avisos conservan su fondo claro y su texto oscuro, como antes. */
            --doclang-body-link-color: #6fa3ef;
            --doclang-blockquote-link-color: #6fa3ef;
            --doclang-table-link-color: #6fa3ef;
            --doclang-table-stripe-link-color: #6fa3ef;
            --doclang-table-header-link-color: #6fa3ef;
            --doclang-code-color: #d4d4d4;
            --doclang-code-inline-color: #e6e6e6;
            --doclang-code-border: #404040;
            --doclang-code-inline-border: #404040;
            --doclang-code-block-border: #404040;
            --doclang-kbd-bg: #2d2d2d;
            --doclang-kbd-border: #555555;
            --doclang-kbd-color: #e6e6e6;
            --doclang-blockquote-bg: transparent;
            --doclang-blockquote-color: #c0c0c0;
            --doclang-blockquote-border: #6b7280;
            --doclang-table-bg: #1a1a1a;
            --doclang-table-color: #e0e0e0;
            --doclang-table-stripe-bg: #222222;
            --doclang-table-hover-bg: #2a2a2a;
            --doclang-table-border: #404040;
            --doclang-table-header-bg: #2a2a2a;
            --doclang-table-header-color: #f0f0f0;
            --doclang-table-header-rule: #6b7280;
            --doclang-table-bottom-rule: #6b7280;
            --doclang-checklist-border: #8a8a8a;
            --doclang-checklist-checked: #6fa3ef;

            /* Inline style spans (issue #81, hallazgo de code-review sobre
               PR #158): los fallbacks hex de .slidelang-text-* y
               .slidelang-highlight-* en generateDocumentStyles están
               verificados AA contra un fondo claro (#ffffff/#fafafa/
               #f5f5f5), pero sin un override acá el CSS var(--doclang-*,
               fallback) sigue resolviendo al MISMO fallback claro sobre
               --doclang-page-bg: #1a1a1a — 3.05:1-3.60:1, por debajo de
               4.5:1. Estos valores están verificados con a11y.ContrastRatio
               contra #1a1a1a (texto) y contra su propio bg (highlights),
               todos >= 6.29:1. */
            --doclang-danger-color: #f87171;
            --doclang-info-color: #60a5fa;
            --doclang-success-color: #4ade80;
            --doclang-warning-color: #fbbf24;
            --doclang-accent-color: #c084fc;
            --doclang-highlight-warning-bg: #78350f;
            --doclang-highlight-warning-text: #fde68a;
            --doclang-highlight-info-bg: #1e3a5f;
            --doclang-highlight-info-text: #bfdbfe;
            --doclang-highlight-success-bg: #14532d;
            --doclang-highlight-success-text: #bbf7d0;
        }
` + viewerDarkSurfaceInksCSS() + `
        /* Layout con Sidebar */
        body.doclang-viewer {
            margin: 0;
            padding: 0;
            display: flex;
            min-height: 100vh;
            background: var(--doclang-page-bg, #ffffff);
            transition: background-color 0.3s ease;
        }

        /* Sidebar Sticky */
        .doclang-sidebar {
            position: fixed;
            left: 0;
            top: 0;
            bottom: 0;
            width: 280px;
            background: var(--doclang-sidebar-bg, #f8f9fa);
            border-right: 1px solid var(--doclang-sidebar-border, #e2e8f0);
            display: flex;
            flex-direction: column;
            z-index: 1000;
            overflow: hidden;
            transition: transform 0.3s ease, background-color 0.3s ease;
        }

        .doclang-sidebar.collapsed {
            transform: translateX(-280px);
        }

        /* Sidebar Header */
        .sidebar-header {
            padding: 1.5rem 1.25rem 1rem;
            border-bottom: 1px solid var(--doclang-sidebar-border, #e2e8f0);
            display: flex;
            justify-content: space-between;
            align-items: center;
        }

        .sidebar-title {
            margin: 0;
            font-size: 1.25rem;
            font-weight: 600;
            color: var(--doclang-text-color, #1a202c);
            transition: color 0.3s ease;
        }

        .sidebar-toggle {
            background: none;
            border: none;
            font-size: 1.5rem;
            cursor: pointer;
            padding: 0.25rem 0.5rem;
            color: var(--doclang-text-color, #4a5568);
            border-radius: 4px;
            transition: background-color 0.2s ease, color 0.3s ease;
        }

        .sidebar-toggle:hover {
            background: var(--doclang-toc-bg, #e2e8f0);
        }

        /* Sidebar TOC */
        .sidebar-toc {
            flex: 1;
            overflow-y: auto;
            padding: 1rem 0;
        }

        .sidebar-toc::-webkit-scrollbar {
            width: 6px;
        }

        .sidebar-toc::-webkit-scrollbar-track {
            background: transparent;
        }

        .sidebar-toc::-webkit-scrollbar-thumb {
            background: var(--doclang-toc-border, #cbd5e0);
            border-radius: 3px;
        }

        .sidebar-toc::-webkit-scrollbar-thumb:hover {
            background: var(--doclang-toc-accent, #a0aec0);
        }

        /* TOC Links */
        .toc-link {
            display: flex;
            align-items: center;
            padding: 0.5rem 1.25rem;
            color: var(--doclang-toc-link-color, #4a5568);
            text-decoration: none;
            transition: all 0.2s ease;
            border-left: 3px solid transparent;
            font-size: 0.9rem;
        }

        .toc-link:hover {
            background: var(--doclang-toc-bg, rgba(0,0,0,0.04));
            color: var(--doclang-toc-link-hover, #3498db);
        }

        .toc-link.active {
            background: var(--doclang-toc-bg, rgba(52, 152, 219, 0.1));
            color: var(--doclang-toc-accent, #3498db);
            border-left-color: var(--doclang-toc-accent, #3498db);
            font-weight: 600;
        }

        .toc-number {
            margin-right: 0.5rem;
            color: var(--doclang-toc-accent, #3498db);
            font-weight: 600;
            font-size: 0.85rem;
        }

        .toc-text {
            flex: 1;
        }

        /* Subsecciones */
        .toc-subsections {
            margin-left: 0.5rem;
        }

        .toc-sub-link {
            padding: 0.4rem 1.25rem 0.4rem 2rem;
            font-size: 0.85rem;
            opacity: 0.9;
        }

        .toc-sub-link::before {
            content: "•";
            margin-right: 0.5rem;
            color: var(--doclang-toc-accent, #a0aec0);
        }

        /* Sidebar Footer */
        .sidebar-footer {
            padding: 1rem 1.25rem;
            border-top: 1px solid var(--doclang-sidebar-border, #e2e8f0);
        }

        /* Theme Toggle Button */
        .theme-toggle {
            width: 100%;
            display: flex;
            align-items: center;
            justify-content: center;
            gap: 0.5rem;
            padding: 0.75rem 1rem;
            background: var(--doclang-toc-bg, #e2e8f0);
            border: none;
            border-radius: 6px;
            color: var(--doclang-text-color, #4a5568);
            font-size: 0.9rem;
            font-weight: 500;
            cursor: pointer;
            transition: all 0.2s ease;
        }

        .theme-toggle:hover {
            background: var(--doclang-toc-accent, #3498db);
            color: #ffffff;
            transform: translateY(-1px);
        }

        .theme-icon {
            font-size: 1.1rem;
        }

        /* Main Content Area */
        .doclang-content {
            flex: 1;
            margin-left: 280px;
            padding: 2rem 3rem;
            max-width: 1200px;
            transition: margin-left 0.3s ease;
            position: relative;
        }

        body.doclang-viewer.sidebar-collapsed .doclang-content {
            margin-left: 0;
        }

        /* Reading Progress Bar */
        .reading-progress {
            position: fixed;
            top: 0;
            left: 280px;
            right: 0;
            height: 3px;
            background: linear-gradient(
                to right,
                var(--doclang-toc-accent, #3498db) 0%,
                var(--doclang-toc-accent, #3498db) var(--scroll-progress, 0%),
                transparent var(--scroll-progress, 0%)
            );
            z-index: 999;
            transition: left 0.3s ease;
        }

        body.doclang-viewer.sidebar-collapsed .reading-progress {
            left: 0;
        }

        /* Back to Top Button */
        .back-to-top {
            position: fixed;
            bottom: 2rem;
            right: 2rem;
            width: 3rem;
            height: 3rem;
            background: var(--doclang-toc-accent, #3498db);
            color: white;
            border: none;
            border-radius: 50%;
            font-size: 1.5rem;
            cursor: pointer;
            opacity: 0;
            visibility: hidden;
            transition: all 0.3s ease;
            box-shadow: 0 4px 12px rgba(0,0,0,0.15);
            z-index: 998;
        }

        .back-to-top.visible {
            opacity: 1;
            visibility: visible;
        }

        .back-to-top:hover {
            background: var(--doclang-toc-link-hover, #2980b9);
            transform: translateY(-3px);
            box-shadow: 0 6px 16px rgba(0,0,0,0.2);
        }

        /* Mobile Responsive */
        @media (max-width: 768px) {
            .doclang-sidebar {
                transform: translateX(-280px);
            }

            .doclang-sidebar.open {
                transform: translateX(0);
            }

            .doclang-content {
                margin-left: 0 !important;
                padding: 1.5rem 1rem;
                max-width: 100%;
            }

            .reading-progress {
                left: 0 !important;
            }

            /* Overlay cuando sidebar está abierto en móvil */
            body.doclang-viewer.sidebar-open::after {
                content: '';
                position: fixed;
                top: 0;
                left: 0;
                right: 0;
                bottom: 0;
                background: rgba(0,0,0,0.5);
                z-index: 999;
            }
        }

        /* Print Styles - Ocultar viewer al imprimir */
        @media print {
            .doclang-sidebar,
            .reading-progress,
            .back-to-top {
                display: none !important;
            }

            .doclang-content {
                margin-left: 0 !important;
                max-width: 100% !important;
            }

            /* Al imprimir el HTML del viewer el fondo se fuerza a blanco
               aunque el tema sea oscuro, y el texto sigue al tema. No afecta
               al PDF de doclang, que se genera sin viewer; queda pendiente. */
            body.doclang-viewer {
                background: white !important;
            }
        }
    </style>
`
}

// generateViewerScripts genera los scripts JavaScript del viewer
func generateViewerScripts(opts DocumentHTMLOptions, cspNonce string) string {
	scriptTag := "<script>"
	if cspNonce != "" {
		scriptTag = fmt.Sprintf("<script nonce=%q>", cspNonce)
	}
	return "    " + scriptTag + `
        // ========================================
        // INTERACTIVE VIEWER SCRIPTS
        // ========================================

        document.addEventListener('DOMContentLoaded', function() {
            'use strict';

            // Elements
            const sidebar = document.getElementById('doclang-sidebar');
            const sidebarToggle = document.getElementById('sidebar-toggle');
            const themeToggle = document.getElementById('theme-toggle');
            const tocLinks = document.querySelectorAll('.toc-link');
            const progressBar = document.querySelector('.reading-progress');

            // State
            let currentSection = null;

            // ===== SIDEBAR TOGGLE =====
            if (sidebarToggle) {
                sidebarToggle.addEventListener('click', function() {
                    const isCollapsed = sidebar.classList.toggle('collapsed');
                    document.body.classList.toggle('sidebar-collapsed', isCollapsed);

                    // En móvil, usar 'open' en lugar de 'collapsed'
                    if (window.innerWidth <= 768) {
                        sidebar.classList.remove('collapsed');
                        sidebar.classList.toggle('open');
                        document.body.classList.toggle('sidebar-open');
                    }

                    // Save preference
                    localStorage.setItem('doclang-sidebar-collapsed', isCollapsed);
                });

                // Restore saved preference
                const savedState = localStorage.getItem('doclang-sidebar-collapsed');
                if (savedState === 'true') {
                    sidebar.classList.add('collapsed');
                    document.body.classList.add('sidebar-collapsed');
                }
            }

            // Cerrar sidebar al hacer click en overlay (móvil)
            if (window.innerWidth <= 768) {
                document.addEventListener('click', function(e) {
                    if (document.body.classList.contains('sidebar-open') &&
                        !sidebar.contains(e.target) &&
                        !sidebarToggle.contains(e.target)) {
                        sidebar.classList.remove('open');
                        document.body.classList.remove('sidebar-open');
                    }
                });
            }

            // ===== DARK MODE TOGGLE =====
            if (themeToggle) {
                const themeIcon = themeToggle.querySelector('.theme-icon');
                const themeText = themeToggle.querySelector('.theme-text');

                themeToggle.addEventListener('click', function() {
                    const html = document.documentElement;
                    const currentTheme = html.getAttribute('data-theme');
                    const newTheme = currentTheme === 'dark' ? 'light' : 'dark';

                    html.setAttribute('data-theme', newTheme);

                    // Update button
                    if (newTheme === 'dark') {
                        themeIcon.textContent = '☀️';
                        themeText.textContent = 'Light Mode';
                    } else {
                        themeIcon.textContent = '🌙';
                        themeText.textContent = 'Dark Mode';
                    }

                    // Save preference
                    localStorage.setItem('doclang-theme', newTheme);
                });

                // A frontmatter theme_mode is an explicit document choice;
                // only documents without it restore a viewer-local preference.
                const savedTheme = localStorage.getItem('doclang-theme');
                const declaredTheme = document.documentElement.getAttribute('data-theme-mode');
                if (!declaredTheme && savedTheme === 'dark') {
                    document.documentElement.setAttribute('data-theme', 'dark');
                    themeIcon.textContent = '☀️';
                    themeText.textContent = 'Light Mode';
                }
            }

            // ===== SMOOTH SCROLL =====
            console.log('🔗 TOC Links found:', tocLinks.length);
            tocLinks.forEach(link => {
                link.addEventListener('click', function(e) {
                    e.preventDefault();
                    const targetId = this.getAttribute('href').substring(1);
                    const targetElement = document.getElementById(targetId);

                    console.log('📍 Click on TOC link:', targetId, 'Element found:', !!targetElement);

                    if (targetElement) {
                        targetElement.scrollIntoView({
                            behavior: 'smooth',
                            block: 'start'
                        });

                        // Cerrar sidebar en móvil después de click
                        if (window.innerWidth <= 768) {
                            sidebar.classList.remove('open');
                            document.body.classList.remove('sidebar-open');
                        }
                    } else {
                        console.error('❌ Target element not found:', targetId);
                    }
                });
            });

            // ===== SCROLL SPY (Active Section Highlight) =====
            function updateActiveSection() {
                const scrollPosition = window.scrollY + 100;

                // Encontrar la sección actual
                const sections = document.querySelectorAll('h1[id], h2[id], h3[id]');
                let activeSection = null;

                sections.forEach(section => {
                    if (section.offsetTop <= scrollPosition) {
                        activeSection = section.getAttribute('id');
                    }
                });

                // Actualizar TOC links
                if (activeSection && activeSection !== currentSection) {
                    currentSection = activeSection;

                    tocLinks.forEach(link => {
                        const linkSection = link.getAttribute('data-section');
                        if (linkSection === activeSection) {
                            link.classList.add('active');

                            // Scroll into view if needed
                            const tocNav = link.closest('.sidebar-toc');
                            if (tocNav) {
                                const linkTop = link.offsetTop;
                                const navHeight = tocNav.clientHeight;
                                const scrollTop = tocNav.scrollTop;

                                if (linkTop < scrollTop || linkTop > scrollTop + navHeight - 50) {
                                    link.scrollIntoView({
                                        behavior: 'smooth',
                                        block: 'center'
                                    });
                                }
                            }
                        } else {
                            link.classList.remove('active');
                        }
                    });
                }
            }

            // ===== READING PROGRESS =====
            function updateProgress() {
                if (!progressBar) return;

                const winScroll = document.documentElement.scrollTop || document.body.scrollTop;
                const height = document.documentElement.scrollHeight - document.documentElement.clientHeight;
                const scrolled = (winScroll / height) * 100;

                progressBar.style.setProperty('--scroll-progress', scrolled + '%');
            }

            // ===== BACK TO TOP BUTTON =====
            let backToTopBtn = document.createElement('button');
            backToTopBtn.className = 'back-to-top';
            backToTopBtn.innerHTML = '↑';
            backToTopBtn.setAttribute('aria-label', 'Back to top');
            document.body.appendChild(backToTopBtn);

            backToTopBtn.addEventListener('click', function() {
                window.scrollTo({
                    top: 0,
                    behavior: 'smooth'
                });
            });

            function updateBackToTop() {
                if (window.scrollY > 300) {
                    backToTopBtn.classList.add('visible');
                } else {
                    backToTopBtn.classList.remove('visible');
                }
            }

            // ===== EVENT LISTENERS =====
            let scrollTimeout;
            window.addEventListener('scroll', function() {
                clearTimeout(scrollTimeout);
                scrollTimeout = setTimeout(function() {
                    updateActiveSection();
                    updateProgress();
                    updateBackToTop();
                }, 50);
            }, { passive: true });

            // Initial update
            updateActiveSection();
            updateProgress();
            updateBackToTop();

            // ===== KEYBOARD NAVIGATION =====
            document.addEventListener('keydown', function(e) {
                // 'B' para toggle sidebar
                if (e.key === 'b' || e.key === 'B') {
                    if (!e.ctrlKey && !e.metaKey && document.activeElement.tagName !== 'INPUT') {
                        sidebarToggle?.click();
                    }
                }

                // 'D' para toggle dark mode
                if (e.key === 'd' || e.key === 'D') {
                    if (!e.ctrlKey && !e.metaKey && document.activeElement.tagName !== 'INPUT') {
                        themeToggle?.click();
                    }
                }
            });

            console.log('📚 DocLang Interactive Viewer initialized');
        });
    </script>
`
}

// anchorLetterMap cubre las letras latinas que NFD no descompone en letra base
// más marca.
var anchorLetterMap = map[rune]string{
	'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'đ': "d", 'ł': "l", 'þ': "th", 'ð': "d",
}

// transliterateAnchor quita los diacríticos de s conservando la letra base
// (á→a, ñ→n, ü→u, ç→c) y reemplaza las letras de anchorLetterMap. Lo que no
// es latino (emoji, otros alfabetos) pasa igual y lo filtra SanitizeAnchor.
func transliterateAnchor(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if rep, ok := anchorLetterMap[r]; ok {
			b.WriteString(rep)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// documentInkSurfaces son las superficies con fondo propio (opaco) donde
// puede ir texto con tinta de estado ([x]{.danger}, .info, .success,
// .warning, .accent). El nombre de cada una forma la variable pública
// --doclang-<nombre>-ink-<tinta>.
var documentInkSurfaces = []struct{ selector, name string }{
	{"table", "table"},
	{"table tr:nth-child(even)", "table-stripe"},
	{"table th", "table-header"},
	{".grid-column, .mermaid, .plantuml-diagram, .plantuml-fallback, .map", "panel"},
	{"blockquote", "blockquote"},
	{".alert-info", "callout-info"},
	{".alert-warning", "callout-warning"},
	{".alert-error, .alert-danger", "callout-danger"},
	{".alert-success", "callout-success"},
	{".alert-tip", "callout-tip"},
	{".quiz, .poll", "quiz"},
}

// viewerDarkSurfaceInks son las superficies que el modo oscuro del viewer
// repinta con su propio par (tabla, fila alterna, encabezado y cita).
var viewerDarkSurfaceInks = []string{"table", "table-stripe", "table-header", "blockquote"}

// viewerDarkGridColumn es el par de las columnas de una cuadrícula, y de las
// preguntas y encuestas, en el modo oscuro del viewer (fondo, texto y borde).
// Medido con a11y.ContrastRatio: texto 12.05:1, texto secundario 7.34:1,
// vínculo del cuerpo 6.18:1, tintas 5.75:1 o más.
var viewerDarkGridColumn = struct{ bg, color, border string }{"#222222", "#e0e0e0", "#404040"}

// viewerDarkTextContainers son los contenedores de texto con fondo claro
// propio que el modo oscuro del viewer repinta con viewerDarkGridColumn: el
// selector y la superficie de sus tintas (ver documentInkSurfaces).
var viewerDarkTextContainers = []struct{ selector, inks string }{
	{".grid-column", "panel"},
	{".quiz, .poll", "quiz"},
}

// viewerDarkSurfaceInksCSS devuelve las tintas de esas superficies en el
// modo oscuro: las del documento de ese modo (--doclang-danger-color, ...,
// claras, 5.19:1 o más sobre #2a2a2a). Una tinta de superficie que un tema
// fija, o que doclang deriva, se midió contra el fondo claro de esa
// superficie; sobre el fondo oscuro que le pone este modo dejaría de leerse.
// Los avisos conservan las suyas, y una cita dentro de un aviso toma el
// texto y las tintas del aviso: no tiene fondo propio en este modo.
//
// Las columnas de una cuadrícula y las preguntas y encuestas
// (viewerDarkTextContainers) se repintan con reglas sobre el elemento y no
// con --doclang-panel-bg: los diagramas, mapas y PlantUML comparten esa
// variable y se dibujan con colores de tema claro, así que conservan su
// fondo claro. Las tintas de cada contenedor se redirigen en su regla. La
// respuesta correcta de una pregunta conserva su par verde claro.
func viewerDarkSurfaceInksCSS() string {
	var b strings.Builder
	b.WriteString("        html[data-theme=\"dark\"] {\n")
	for _, s := range viewerDarkSurfaceInks {
		for _, ink := range documentInks {
			fmt.Fprintf(&b, "            --doclang-%s-ink-%s: var(--doclang-%s-color);\n", s, ink, ink)
		}
	}
	b.WriteString("        }\n")
	b.WriteString("\n        /* Columnas de una cuadrícula, preguntas y encuestas en el modo\n")
	b.WriteString("           oscuro: su fondo era claro con el texto claro de este modo\n")
	b.WriteString("           (1.26:1). */\n")
	for _, c := range viewerDarkTextContainers {
		var sel []string
		for _, one := range strings.Split(c.selector, ",") {
			sel = append(sel, "html[data-theme=\"dark\"] "+strings.TrimSpace(one))
		}
		fmt.Fprintf(&b, "        %s {\n", strings.Join(sel, ", "))
		fmt.Fprintf(&b, "            background: %s;\n            color: %s;\n            border-color: %s;\n",
			viewerDarkGridColumn.bg, viewerDarkGridColumn.color, viewerDarkGridColumn.border)
		if c.inks == "quiz" {
			b.WriteString("            --doclang-quiz-question-color: var(--doclang-text-color);\n")
		}
		for _, ink := range documentInks {
			fmt.Fprintf(&b, "            --doclang-%s-ink-%s: var(--doclang-%s-color);\n", c.inks, ink, ink)
		}
		b.WriteString("        }\n")
	}
	b.WriteString("\n        /* Cita dentro de un aviso. El aviso conserva su par (fondo claro\n")
	b.WriteString("           y texto oscuro, o el que le dé el tema) y la cita no tiene\n")
	b.WriteString("           fondo: con el color de cita de este modo quedaba clara sobre\n")
	b.WriteString("           el fondo claro del aviso (1.68:1). Toma el texto y las tintas\n")
	b.WriteString("           del aviso; sus vínculos ya usan los del aviso. */\n")
	b.WriteString("        " + viewerDarkCalloutQuoteSelector + " {\n            color: inherit;\n")
	for _, ink := range documentInks {
		fmt.Fprintf(&b, "            --_doclang-ink-%s: inherit;\n", ink)
	}
	b.WriteString("        }\n")
	return b.String()
}

// viewerDarkCalloutQuoteSelector es la cita dentro de un aviso en el modo
// oscuro del viewer (ver viewerDarkSurfaceInksCSS).
const viewerDarkCalloutQuoteSelector = `html[data-theme="dark"] .alert blockquote`

// documentInks son las tintas de estado, en el orden de las reglas
// .slidelang-text-<tinta>.
var documentInks = []string{"danger", "info", "success", "warning", "accent"}

// documentInkSurfaceCSS genera las reglas que dejan a cada superficie fijar
// sus propias tintas de estado.
//
// Las tintas (--doclang-danger-color, ...) son del documento entero, pero
// las superficies tienen fondo propio: una alerta conserva su fondo claro
// literal con un tema oscuro, el encabezado de una tabla tiene el fondo
// que el tema le dé. Una tinta pensada para la página puede no leerse ahí.
// Cada superficie copia su --doclang-<superficie>-ink-<tinta> (la variable
// pública, que un tema puede definir) en --_doclang-ink-<tinta>, que
// .slidelang-text-<tinta> lee antes que la tinta del documento.
//
// --_doclang-ink-<tinta> es un detalle interno del CSS, no parte del
// contrato de temas: el guion bajo lo marca así y un tema no debe
// definirla (en :root taparía la tinta de todas las superficies). La copia
// se hereda, así que gana la superficie más interna (una tabla dentro de
// una alerta usa las tintas de la tabla). Sin la variable de la
// superficie, la copia es una referencia a una variable inexistente:
// inválida, la tinta cae a la del documento, igual que antes. Por eso estas
// reglas van solo en elementos con fondo propio: en un elemento
// transparente, ese reinicio taparía la tinta de la superficie de abajo.
// Ningún tema embebido define estas variables, así que su render no
// cambia; doclang las deriva para temas externos, solo donde la tinta del
// documento no se lee sobre el fondo de la superficie.
func documentInkSurfaceCSS() string {
	var b strings.Builder
	for _, s := range documentInkSurfaces {
		b.WriteString("        " + s.selector + " {")
		for _, ink := range documentInks {
			b.WriteString(" --_doclang-ink-" + ink + ": var(--doclang-" + s.name + "-ink-" + ink + ");")
		}
		b.WriteString(" }\n")
	}
	return b.String()
}
