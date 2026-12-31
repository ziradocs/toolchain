// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package data

import (
	htmltemplate "html/template"

	"go.ziradocs.com/slidelang/v2/internal/generator/css/themes"
)

// PresentationData contiene todos los datos para el template HTML
type PresentationData struct {
	Title  string
	Author string
	Date   string
	Lang   string // Idioma BCP 47 declarado en frontmatter (issue #62/#63); "" si no se declaró
	// ThemeMode is the validated visual scheme selected in front matter. It is
	// empty when the document leaves scheme selection to the system preference.
	ThemeMode     string
	ContentBlocks []SlideData `json:"content_blocks"` // Bloques de contenido de la presentación
	HasTitle      bool
	HeaderFooter  *HeaderFooterData `json:"header_footer,omitempty"`
	// Watermark is the pre-rendered HTML for a repeating overlay from
	// frontmatter `watermark:` (issue #179) — renderer.WatermarkHTML's
	// output, already escaped/sanitized, marked safe via htmltemplate.HTML
	// so the presentation template can insert it verbatim without
	// html/template re-escaping it. Empty when unset/disabled. Unlike
	// HeaderFooter this has no per-slide/per-layout cascade — one global
	// value applies to every slide, so there's no need for a richer
	// *WatermarkData struct the way header/footer needs one.
	Watermark htmltemplate.HTML `json:"-"`

	// NUEVOS CAMPOS PARA VISUALIZADOR AVANZADO
	Version           string                `json:"version"` // "2.0.0"
	TotalSlides       int                   `json:"total_slides"`
	EstimatedDuration int                   `json:"estimated_duration"` // en segundos
	Features          *PresentationFeatures `json:"features"`
	RequiredLibraries []string              `json:"required_libraries"`
	Theme             string                `json:"theme"`    // Tema efectivo usado en la presentación
	Charts            []ChartMetadata       `json:"charts"`   // Charts metadata for JavaScript rendering
	Diagrams          []MermaidMetadata     `json:"diagrams"` // Mermaid diagrams metadata for JavaScript rendering
	Maps              []MapMetadata         `json:"maps"`     // Maps metadata for JavaScript rendering
	// ThemeTokens carries the motor-temas-v2.md §2.2 extension tokens
	// (diagram-*/chart-*/map-*), already resolved to literal CSS values —
	// see themes.ResolveThemeTokens. Zero-value (all fields empty) for
	// every theme in the repo today, since none declares these tokens
	// yet; mermaid.js/charts.js/maps.js fall back to their existing
	// hardcoded defaults whenever a specific token is absent. Populated
	// only in the browser render path (renderHTML) — offline/PDF modes
	// never load this client-side JS at all (issue #92), so there's
	// nothing for it to reach there.
	ThemeTokens themes.ThemeTokens `json:"themeTokens"`
	// ThemeFontMain is the theme's resolved font-main value (already
	// flattened through any var() chain via themes.ResolveFontMain),
	// threaded separately from ThemeTokens because font-main is an
	// ordinary theme variable every theme already declares, not one of
	// the new §2.2 extension tokens. Empty when it didn't resolve to a
	// literal.
	ThemeFontMain string `json:"themeFontMain"`
}

// PresentationFeatures contiene flags de características detectadas
type PresentationFeatures struct {
	HasMermaid bool `json:"has_mermaid"`
	HasCharts  bool `json:"has_charts"`
	HasMaps    bool `json:"has_maps"`
	HasCode    bool `json:"has_code"`
	HasQuotes  bool `json:"has_quotes"`
	HasNotes   bool `json:"has_notes"` // true si hay notas del presentador
}

// HeaderFooterData contiene la configuración procesada para headers y footers
type HeaderFooterData struct {
	GlobalHeader    *HeaderData                        `json:"global_header,omitempty"`
	GlobalFooter    *FooterData                        `json:"global_footer,omitempty"`
	LayoutDefaults  map[string]*LayoutHeaderFooterData `json:"layout_defaults,omitempty"`
	TotalSlides     int                                `json:"total_slides"`
	CountableSlides int                                `json:"countable_slides"` // Slides que cuentan para numeración
}

// HeaderData representa datos procesados del header
type HeaderData struct {
	Enabled    bool                  `json:"enabled"`
	Height     string                `json:"height,omitempty"`
	Background string                `json:"background,omitempty"`
	Text       *HeaderFooterTextData `json:"text,omitempty"`
	Logo       *LogoData             `json:"logo,omitempty"`
	Border     *BorderData           `json:"border,omitempty"`
}

// FooterData representa datos procesados del footer
type FooterData struct {
	Enabled     bool                  `json:"enabled"`
	Height      string                `json:"height,omitempty"`
	Background  string                `json:"background,omitempty"`
	Text        *HeaderFooterTextData `json:"text,omitempty"`
	PageNumbers *PageNumbersData      `json:"page_numbers,omitempty"`
	Border      *BorderData           `json:"border,omitempty"`
}

// HeaderFooterTextData contiene texto procesado con variables
type HeaderFooterTextData struct {
	Left   string `json:"left,omitempty"`
	Center string `json:"center,omitempty"`
	Right  string `json:"right,omitempty"`
}

// PageNumbersData contiene configuración de numeración procesada
type PageNumbersData struct {
	Enabled              bool   `json:"enabled"`
	Format               string `json:"format,omitempty"`
	Position             string `json:"position,omitempty"`
	ExcludeTitleSlides   bool   `json:"exclude_title_slides,omitempty"`
	ExcludeClosingSlides bool   `json:"exclude_closing_slides,omitempty"`
	StartFrom            int    `json:"start_from,omitempty"`
	Style                string `json:"style,omitempty"`
}

// LogoData contiene configuración de logo procesada
type LogoData struct {
	Source   string `json:"source,omitempty"`
	Alt      string `json:"alt,omitempty"`
	Height   string `json:"height,omitempty"`
	Position string `json:"position,omitempty"`
}

// BorderData contiene configuración de borde procesada
type BorderData struct {
	Enabled  bool   `json:"enabled"`
	Color    string `json:"color,omitempty"`
	Width    string `json:"width,omitempty"`
	Style    string `json:"style,omitempty"`
	Position string `json:"position,omitempty"`
}

// LayoutHeaderFooterData contiene overrides por layout
type LayoutHeaderFooterData struct {
	Header *HeaderData `json:"header,omitempty"`
	Footer *FooterData `json:"footer,omitempty"`
}

// SlideData representa una slide para el template
type SlideData struct {
	Type string
	// Title, Heading, Subtitle y Kicker son el texto plano del campo (sin
	// marcas Markdown ni etiquetas), para condiciones y metadatos; sus pares
	// *HTML son el Markdown inline de una línea ya saneado, que es lo que la
	// plantilla escribe en el encabezado del slide. Ver slideHeaderLine.
	Title     string
	TitleHTML htmltemplate.HTML
	// Propiedades específicas para slides tipo "title"
	Heading      string
	HeadingHTML  htmltemplate.HTML
	Subtitle     string
	SubtitleHTML htmltemplate.HTML
	Kicker       string
	KickerHTML   htmltemplate.HTML
	// Background contiene CSS ya validado de @background. El tipo CSS evita
	// que html/template vuelva a rechazar url(...) después de que el parser
	// validó y escapó su origen.
	Background htmltemplate.CSS
	Logo       string
	Elements   []ElementData
	// BleedImages son capas visuales del slide: se emiten como hijos directos
	// para que ocupen el canvas completo detrás del encabezado y del cuerpo.
	BleedImages []ElementData `json:"-"`
	// BleedCaptions conserva los captions de esas capas en primer plano.
	BleedCaptions []string `json:"-"`
	IsTitle       bool
	IsContent     bool
	// ChromeClassType es el nombre que va en la clase
	// `slidelang-<nombre>-slide`: el tipo mismo, salvo para los alias
	// (`title_slide`, `cover`, `intro`, `chapter`), donde es el canónico de su
	// familia. Ver config.ChromeClassType. `data-slide-type` sigue llevando el
	// tipo verbatim.
	ChromeClassType string
	// DisplayTitle es el texto que identifica al slide para quien lo lee de
	// afuera: el atributo `data-slide-title`, el índice del JSON embebido, un
	// visor externo que consuma cualquiera de los dos.
	//
	// Existe porque el título de un slide vive en DOS campos según su tipo:
	// `Heading` en los de título, `Title` en el resto. Elegir entre ellos con un
	// `eq .Type "title"` en la plantilla dejaba fuera a `title_slide`, `cover` e
	// `intro` —que son slides de título por todos lados menos por esa
	// comparación—, así que salían con `data-slide-title=""` teniendo un título
	// bien puesto. Resolverlo una vez acá, con la familia canónica, evita repetir
	// la misma condición en cada consumidor y que cada copia se equivoque
	// distinto.
	DisplayTitle string
	// UsesContentChrome indica que el slide lleva también la clase
	// `slidelang-content-slide` (issue #254). Ver config.UsesContentChrome.
	UsesContentChrome bool
	// LayoutColumns y LayoutAlign son las opciones del layout (issue #255).
	// El template las emite como atributos `data-layout-*` y el CSS las honra
	// sin JavaScript: una variante de layout es puro CSS.
	LayoutColumns int
	LayoutAlign   string
	// Numeración específica del slide
	SlideNumber    int  `json:"slide_number"`            // Número absoluto (1, 2, 3...)
	SectionIndex   *int `json:"section_index,omitempty"` // nil antes de la primera sección explícita
	DisplayNumber  int  `json:"display_number"`          // Número para mostrar (puede empezar en start_from)
	ShowPageNumber bool `json:"show_page_number"`        // Si debe mostrar numeración en este slide
	// Header/Footer específico del slide
	HeaderFooterOverride *SlideHeaderFooterData `json:"header_footer_override,omitempty"`

	// NUEVOS CAMPOS PARA VISUALIZADOR AVANZADO
	Duration            int      `json:"duration"`             // Duración estimada en segundos
	Transition          string   `json:"transition"`           // "fade", "slide", "zoom"
	HasInteractive      bool     `json:"has_interactive"`      // true si tiene elementos interactivos
	InteractiveElements []string `json:"interactive_elements"` // ["mermaid", "chart", "map"]
	Notes               []string `json:"notes"`                // Presenter notes for this slide
}

// SlideHeaderFooterData contiene overrides específicos del slide
type SlideHeaderFooterData struct {
	Header *HeaderData `json:"header,omitempty"`
	Footer *FooterData `json:"footer,omitempty"`
}

// ElementData representa un elemento para el template
type ElementData struct {
	Type string
	// HeadingHTML lleva el `<hN id="…">…</hN>` ya construido de un
	// encabezado de subsección (`###`..`######` en flex, issue #194).
	// Vacío para cualquier otro TextElement.
	//
	// Es htmltemplate.HTML —o sea, se interpola sin escapar— porque el
	// contenido NO viene del autor en crudo: parser.buildHeadingElement ya
	// escapó el texto y solo dejó las tags inline que él mismo generó, y
	// acá encima se pasa por renderer.ProcessVariablesEscapeValues, que
	// escapa el valor de cada {{variable}} sustituida sin tocar el HTML
	// que lo rodea. Es la misma ruta que usa populateElementHTML en core
	// para el mismo elemento (renderer/populate_inline_html.go).
	//
	// Va en su propio campo en vez de reusar Content porque el template
	// tiene que decidir entre envolver en <p> (texto) o no (encabezado):
	// un <h3> dentro de un <p> es HTML inválido.
	HeadingHTML htmltemplate.HTML
	// Los campos Quiz* llevan un quiz o un poll (issue #198). Van prefijados
	// porque `Options` ya existe en este struct, con otro tipo y otro dueño:
	// es la config de Chart.js.
	//
	// QuizAnswer es 0-based y -1 significa "no declarado"; el template no
	// ramifica sobre eso, simplemente ninguna opción matchea.
	Question        string
	QuizOptions     []string
	QuizAnswer      int
	QuizExplanation string
	QuizMultiple    bool
	// QuizResults es la etiqueta de porcentaje por opción ("40%" o ""),
	// paralela a QuizOptions (quiz-poll-results-v1).
	QuizResults []string
	// QuizResponses is the localized count. QuizResponsesLang is set only
	// when the count's language differs from the presentation language.
	QuizResponses, QuizResponsesLang string
	// FigureLabel names an untitled figure for assistive technology.
	FigureLabel, FigureLabelLang string
	// UnavailableLabel is shown when an image or media source cannot be used.
	UnavailableLabel, UnavailableLabelLang string
	MetricLabel                            string
	MetricValue                            string
	MetricDelta                            string
	MetricTrend                            string
	MetricCaption                          string
	// HeadingLevel es el nivel 3-6 del encabezado, para que un tema pueda
	// distinguirlos sin re-parsear el HTML (mismo motivo que ast.
	// TextElement.Level, issue #22).
	HeadingLevel int
	Content      string
	Language     string
	Source       string
	// InlinedSource (issue #167) lleva la fuente LOCAL de una imagen ya
	// inlineada como data: URI, cuando aplica — separado de Source
	// deliberadamente: Source es un string plano porque QuoteElement
	// reusa este mismo campo para su texto de atribución (converter.go,
	// case *ast.QuoteElement), no una URL, y html/template solo deja
	// pasar un data: URI sin neutrearlo a "#ZgotmplZ" cuando el valor
	// Go es del tipo con nombre htmltemplate.URL — marcar TODO Source
	// así habría afectado esa cita sin necesidad (verificado que el tipo
	// no cambia el escapado en un nodo de texto plano, pero mezclar los
	// dos usos en un campo con ese nombre confunde al próximo lector más
	// de lo que ahorra). El template usa InlinedSource cuando está
	// presente y cae a Source si no.
	InlinedSource htmltemplate.URL
	// SkipLazyLoad (issue #167, hallazgo encontrado verificando el fix de
	// arriba con Chromium real): el template SIEMPRE emitía
	// loading="lazy" en <img> — correcto para el viewer interactivo
	// (difiere la carga hasta que el usuario navega a ese slide), pero
	// bajo offline-inline (PDF) rompe CUALQUIER imagen (local o remota)
	// que no esté en el slide inicial: sin scroll/IntersectionObserver
	// real en la página inyectada por Page.SetDocumentContent, el
	// navegador nunca dispara la carga diferida — confirmado con
	// chromedp real: la imagen queda con naturalWidth=0/complete=false
	// indefinidamente, sin importar cuánto se espere. Bajo
	// ctx.ImageMode == "offline-inline" no hay ninguna razón para diferir
	// la carga (el documento entero se imprime de una vez, no se navega),
	// así que se omite el atributo — independiente de si esta imagen en
	// particular se inlineó con éxito (InlinedSource) o es remota.
	SkipLazyLoad bool
	Alt          string
	Caption      string
	Items        []PointItemData
	ListType     string // "ordered" para <ol>, "unordered" para <ul>
	TypedList    bool
	// Checklist data
	ChecklistItems []ChecklistItemData
	// Grid data
	Columns []ColumnData
	// Table data
	Headers []string
	Rows    [][]string
	// Cells: estructura de celda real de un TableElement (colspan/rowspan/
	// scope, issue #20) — solo se puebla cuando el AST declara merges reales
	// (ver populateTableCells en converter.go); Headers/Rows arriba se
	// mantienen siempre (grilla plana derivada), así que una tabla simple
	// no cambia su HTML por este campo estar presente.
	Cells [][]TableCellData
	// CellsLeadIsHeader reporta si TODAS las celdas de Cells[0] son
	// IsHeader — mismo criterio que core/renderer/html.go's
	// renderTableCells para decidir si esa fila va envuelta en <thead> o si
	// toda la tabla cae en un único <tbody> (issue detectado en code
	// review de #41: el template emitía Cells siempre dentro de un único
	// <tbody>, sin <thead>, divergiendo del HTML que doclang genera para la
	// misma tabla). Calculado acá, en Go, en vez de en el template, porque
	// html/template no tiene un "all()" para evaluarlo inline.
	CellsLeadIsHeader bool
	// CodeFilename (code-filename-v1): nombre de archivo del bloque de código.
	CodeFilename string
	// Media data (issue #21)
	MediaType string // "video" o "audio"
	Autoplay  bool
	Controls  bool
	Loop      bool
	Muted     bool
	// Poster (media-figure-v1): URL validada con ValidateURLScheme;
	// InlinedPoster es su forma data: bajo offline-inline, igual que
	// InlinedSource. El pie de media reutiliza Caption (el de imágenes).
	Poster        string
	InlinedPoster htmltemplate.URL
	// Special block data
	BlockType string
	Title     string
	Icon      string
	// Code group data
	CodeBlocks []CodeBlockData
	// Mermaid data (DiagramType is shared with PlantUML below, same shape)
	DiagramType string
	// PlantUML data (issue #38) — SVG/PNG URLs precomputed in converter.go
	// via core's exported SanitizePlantUMLContent +
	// GeneratePlantUMLSVGURL/PNGURL, so the template only interpolates
	// already-safe URLs instead of re-deriving the PlantUML request.
	PlantUMLSVGURL string
	PlantUMLPNGURL string
	// Chart data
	ChartType   string
	SeriesTypes []string
	ChartData   [][]interface{}
	Series      []string
	Labels      []string
	Options     map[string]interface{}
	IsJSONMode  bool // Indica si usa JSON directo
	// Map data
	MapType    string
	Markers    []MapMarkerData
	Heatmap    bool
	Zoom       int
	MapOptions map[string]interface{}
	// Math data (issue #38) — Content (shared field above) is raw LaTeX,
	// same convention as MermaidElement/PlantUMLElement's Content. Caption
	// (shared field above) is the caption text; MathLabel/MathNumber are
	// the xref mechanism, mirroring core/renderer/html.go's
	// renderMathElement ("(N)" only emitted when both are set).
	MathLabel  string
	MathNumber int
	// LabelAnchor es el id que lleva una figura, una tabla o una ecuación
	// con label: numerada (el mismo xref.AnchorID que el HTML de documentos
	// y que el href="#…" de un \ref a ese label), y HasLabelAnchor dice si
	// lo lleva. Sin él, un \ref de un deck llevaba a un #id que no existía.
	// Un label sin caracteres para un id no lleva id.
	LabelAnchor    string
	HasLabelAnchor bool
	// Quote data
	Author string // Autor de la cita
	// Image context data
	Context    string `json:"context,omitempty"` // hero, gallery, content, standalone
	ImageFit   string `json:"image_fit,omitempty"`
	ImageFocus string `json:"image_focus,omitempty"`
	// ImageTitle es el título del destino Markdown de una imagen
	// (image-title-v1), para el atributo title del <img>.
	ImageTitle string `json:"image_title,omitempty"`
	ImageBleed bool   `json:"image_bleed,omitempty"`
	// Directive data
	DirectiveName   string                 `json:"directive_name,omitempty"`
	DirectiveParams map[string]interface{} `json:"directive_params,omitempty"`
	CSSClasses      []string               `json:"css_classes,omitempty"`

	// NUEVOS CAMPOS PARA VISUALIZADOR AVANZADO
	ElementID  string `json:"element_id,omitempty"` // ID único del elemento
	SlideIndex int    `json:"slide_index"`          // Índice del slide contenedor

	// PreRenderedHTML contiene el HTML pre-renderizado de un elemento
	// interactivo (mermaid/chart/map) cuando se construye en modo offline
	// (issue #92): un <img src="assets/..."> (offline-assets) o un SVG/data-URI
	// inline (offline-inline), producido por renderer.RenderElementToHTML. Vacío
	// en modo browser (el template cae al placeholder client-side). Es
	// template.HTML porque el contenido ya viene escapado por el core; json:"-"
	// porque solo alimenta el template HTML, no la serialización JSON del AST.
	PreRenderedHTML htmltemplate.HTML `json:"-"`

	// BreakHTML es el HTML inline de un párrafo con saltos duros
	// (hard-breaks-v1); el template lo escribe en lugar de Content. Vacío en
	// un párrafo sin saltos o en un deck que no usa la capability.
	BreakHTML htmltemplate.HTML `json:"-"`
}

// CodeBlockData representa un bloque de código en un grupo
type CodeBlockData struct {
	Language string
	Label    string
	Content  string
}

// MapMarkerData representa un marcador en un mapa
type MapMarkerData struct {
	Lat     float64
	Lng     float64
	Label   string
	Value   float64
	Color   string
	Size    string
	Details string
}

// PointItemData representa un item de lista
type PointItemData struct {
	Content string
	// BreakHTML es ElementData.BreakHTML para el texto del punto.
	BreakHTML   htmltemplate.HTML
	SubPoints   []PointItemData
	SubListType string
	// SubListMarker carries ast.PointItem.SubListMarker to the template.
	SubListMarker string
	// SubListKind is the list type the template draws for SubPoints when the
	// list is not typed (nested-list-types-v1): SubListMarker, or the type of
	// this item's own list when the marker is unknown (an AST read from JSON).
	// It is what the template needs from the third level down, where the
	// parent's type is no longer in scope.
	SubListKind string
}

// ChecklistItemData representa un item de checklist
type ChecklistItemData struct {
	Content  string
	Checked  bool
	SubItems []ChecklistItemData
}

// ChartMetadata representa metadatos de charts para renderizado JavaScript
type ChartMetadata struct {
	ID     string                 `json:"id"`     // ID único del elemento canvas
	Type   string                 `json:"type"`   // Tipo Chart.js
	Config map[string]interface{} `json:"config"` // Configuración completa Chart.js
}

// MermaidMetadata representa metadatos de diagramas Mermaid para renderizado JavaScript
type MermaidMetadata struct {
	ID          string `json:"id"`          // ID único del elemento div
	DiagramType string `json:"diagramType"` // Tipo de diagrama (graph, sequence, class, etc.)
	Content     string `json:"content"`     // Definición del diagrama en sintaxis Mermaid
	Title       string `json:"title"`       // Título opcional del diagrama
}

// MapMetadata representa metadatos de mapas para renderizado JavaScript
type MapMetadata struct {
	ID      string                 `json:"id"`      // ID único del elemento div
	MapType string                 `json:"mapType"` // Tipo de mapa (world, country, region)
	Markers []MapMarkerData        `json:"markers"` // Marcadores del mapa
	Options map[string]interface{} `json:"options"` // Configuración del mapa
	Title   string                 `json:"title"`   // Título opcional del mapa
	Heatmap bool                   `json:"heatmap,omitempty"`
	Zoom    int                    `json:"zoom,omitempty"`
}

// ColumnData representa una columna en un grid layout. Una columna cruda
// (`<<column>>`/`::: column`) solo trae Content; una columna tipada
// (`<<column typed>>`/`::: column typed`, issue #373) deja Content vacío y
// trae Elements con cada elemento anidado ya convertido (mismo ElementData
// que un elemento de slide, ver convertElement/convertColumns en
// converter.go). `omitempty` en Elements: --format json no debe cambiar la
// forma de una columna cruda, que nunca tuvo este campo.
type ColumnData struct {
	Content  string        `json:"content"`
	Elements []ElementData `json:"elements,omitempty"`
}

// TableCellData representa una celda con estructura real (colspan/rowspan/
// scope), espejo de ast.TableCell (core/ast/nodes.go) — issue #20.
type TableCellData struct {
	Content  string
	IsHeader bool
	Scope    string
	ColSpan  int
	RowSpan  int
}
