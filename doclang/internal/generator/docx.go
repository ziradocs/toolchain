// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // image.DecodeConfig de imágenes GIF
	_ "image/jpeg" // image.DecodeConfig de imágenes JPEG
	"image/png"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/a11y"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/labels"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/renderer/chromium"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// DOCXGenerator genera documentos Word (.docx) usando docxgo v2
type DOCXGenerator struct {
	logger           util.Logger
	chromiumRenderer *chromium.ChromiumRenderer
	tempDir          string
	style            DOCXStyle
	diagramTheme     renderer.DiagramThemeColors
	// watermarkPNG es la última marca de agua dibujada y watermarkKey, lo que
	// la define (ver renderWatermark).
	watermarkPNG []byte
	watermarkKey string
	// pendingLabel es la etiqueta de un aviso sin título ("Advertencia"),
	// que va en negritas al principio de su primer párrafo (ver
	// renderSpecialBlock); nil cuando no hay ninguna pendiente.
	pendingLabel *docxCalloutLabel
	// assetRoot confina las fuentes de imagen locales (elem.Source) a este
	// directorio. Ver docs/SECURITY_AUDIT_2026-07.md, AL-4.
	assetRoot string
	// contentWidthIn/contentHeightIn: caja de texto de la página (tamaño
	// menos márgenes) en pulgadas, leída de la sección por defecto del
	// documento. Las figuras rasterizadas se ajustan a ella.
	contentWidthIn  float64
	contentHeightIn float64
	// sourceDir es el directorio del archivo fuente, contra el que se
	// resuelve una fuente relativa antes de confinarla a assetRoot. Vacío
	// resuelve contra assetRoot. Ver GeneratorOptions.SourceDir.
	sourceDir string
	// ctx es GeneratorOptions.Ctx de la generación en curso; ver runCtx.
	ctx context.Context
	// lang es el lang: del front matter o, si no lo declara, --default-lang
	// (documentLang); decide el idioma de los marcadores de contenido no
	// disponible (docx_unavailable.go), de las etiquetas Figura/Tabla, del
	// título del índice y el idioma que declara el DOCX.
	lang string
	// inlineImageMaxWidthIn, si es > 0, es el ancho máximo de una imagen
	// inline mientras se escribe una celda de tabla: el de su columna menos
	// los márgenes. Sin esto una imagen inline grande en una celda se
	// ajustaba a la caja de texto de la página y desbordaba la columna.
	inlineImageMaxWidthIn float64
	// numbering junta las listas escritas para el numbering.xml (ver
	// docx_lists.go).
	numbering *docxNumbering
	// variables son las del front matter de la generación en curso; las
	// leyendas de tabla e imagen las sustituyen como el HTML de core.
	variables map[string]interface{}
	// headingInner es el HTML interior de cada encabezado que
	// textWithVariables volvió a armar (ver docx_variables.go).
	headingInner map[*ast.TextElement]string
	// opts son las opciones de la generación en curso (servidor de
	// diagramas, NoNetwork, servidor de tiles).
	opts GeneratorOptions
	// renderLine es la línea del elemento que renderElement está
	// escribiendo; acompaña a lo que quede como marcador de no disponible.
	renderLine int
	// lastTableSpacer identifica el último párrafo vacío agregado por renderTable.
	lastTableSpacer domain.Paragraph
	// codeSpacers son los separadores de después del código (addCodeSpacer)
	// y blockSpacers los párrafos vacíos que cierran una sección o un grid,
	// para compactCodeSpacers.
	codeSpacers, blockSpacers map[domain.Paragraph]bool
	// unavailable junta lo que quedó como marcador (docx_unavailable.go).
	unavailable unavailableCollector
	// anchorLinks son los runs de links internos (#ancla) y anchorTargets
	// las anclas de los encabezados y de los objetos etiquetados escritos,
	// en orden de documento, para resolveAnchorLinks (ver
	// docx_hyperlinks.go).
	anchorLinks   []docxAnchorLink
	anchorTargets []docxAnchorTarget
	// codeMarks son los bloques de código escritos, en orden de documento,
	// para markCodeBlocks (ver docx_code_marks.go).
	codeMarks []docxCodeMark
	// tocEntries son las entradas del índice escrito, que finishDOCXPackage
	// reparte en un párrafo por entrada (ver renderTOC); nil sin índice.
	tocEntries []TOCEntry
	// tocBreakAfter pide el salto de página después del índice (ver
	// renderTOC y addTOCPageBreak).
	tocBreakAfter bool
	// styleSizes es el tamaño (medios puntos) que applyDocumentStyles dio a
	// cada estilo; finishDOCXPackage lo escribe cuando docxgo lo omite (ver
	// restoreDefaultSizes).
	styleSizes map[string]int
	// styleLines es el interlineado mínimo (twips) de cada estilo que lo
	// lleva (los niveles del índice); finishDOCXPackage lo escribe, porque
	// docxgo no escribe el interlineado de un estilo.
	styleLines map[string]int
	// borderFixes es lo que finishDOCXPackage le agrega a cada juego de
	// bordes de párrafo escrito (w:space y w:between), porque docxgo no lo
	// escribe (ver docx_borders.go).
	borderFixes map[string]docxBorderFix
}

// runCtx es el contexto de la generación en curso, o Background fuera de
// Generate (tests que llaman a un render suelto).
func (g *DOCXGenerator) runCtx() context.Context {
	if g.ctx != nil {
		return g.ctx
	}
	return context.Background()
}

// TOCEntry representa una entrada en la tabla de contenidos
type TOCEntry struct {
	Title      string
	Level      int // 1 = H1, 2 = H2, 3 = H3, 4 = H4
	BookmarkID string
}

// NewDOCXGenerator crea un nuevo generador DOCX. Si assetRoot está vacío
// (p. ej. un consumidor de la librería que construye GeneratorOptions{} sin
// configurarlo explícitamente), se confina al directorio de trabajo actual
// en vez de desactivar la confinación por completo — un opt-out silencioso
// habría revivido AL-4 para cualquier llamador que no pase por build.go
// (que sí siempre resuelve un AssetRoot concreto).
func NewDOCXGenerator(logger util.Logger, assetRoot string) *DOCXGenerator {
	if assetRoot == "" {
		if cwd, err := os.Getwd(); err == nil {
			assetRoot = cwd
		}
	}
	return &DOCXGenerator{
		logger:    logger,
		assetRoot: assetRoot,
	}
}

// Helper: Convertir twips string a int
func (g *DOCXGenerator) parseTwips(s string) int {
	var value int
	_, _ = fmt.Sscanf(s, "%d", &value)
	return value
}

// Helper: Convertir half-points string a int
func (g *DOCXGenerator) parseSize(s string) int {
	var value int
	_, _ = fmt.Sscanf(s, "%d", &value)
	return value
}

// Helper: Convertir hex string a domain.Color RGB
func (g *DOCXGenerator) parseColor(hex string) domain.Color {
	if len(hex) != 6 {
		return domain.Color{R: 0, G: 0, B: 0}
	}
	var r, gb, b uint8
	_, _ = fmt.Sscanf(hex, "%02x%02x%02x", &r, &gb, &b)
	return domain.Color{R: r, G: gb, B: b}
}

// Helper: Sanitizar string para bookmark ID
// bookmarkIDDisallowedChars es la whitelist inversa para sanitizeBookmarkID:
// cualquier carácter que no sea alfanumérico, "_" o "-" se elimina. El valor
// sanitizado se usa tanto como bookmark ID de OOXML como interpolado en un
// nombre de archivo temporal (mermaid_%s.png, chart_%s.png, map_%s.png) —
// la lista previa de reemplazos no cubría "/" ni "\", que sobrevivían intactos
// y podían redirigir esa escritura a un subdirectorio (ver
// docs/SECURITY_AUDIT_2026-07.md, BA-12).
var bookmarkIDDisallowedChars = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// accentTransliterator descompone runas acentuadas (NFD), descarta las
// marcas diacríticas combinantes (categoría Unicode Mn) y vuelve a componer
// (NFC) — dejando el carácter base más cercano: "á"→"a", "ñ"→"n", "Ü"→"U",
// etc. Es el idioma canónico de golang.org/x/text/runes para este trabajo
// (en vez de un loop manual repitiendo NFD+filtro Mn a mano), y no agrega
// una dependencia nueva: golang.org/x/text ya se sumó a go.mod para esto.
//
// Sin esto, sanitizeBookmarkID borraba directamente cualquier carácter
// fuera de la whitelist [A-Za-z0-9_-], incluyendo vocales acentuadas y
// "ñ"/"ü" (comunes en contenido en español, ver CLAUDE.md). Eso hacía que
// dos encabezados que sólo difirieran en acentos — p.ej. "Sección" vs
// "Seccion", "Publicación" vs "Publicacion" — sanitizaran al MISMO
// bookmark ID ("Seccion"/"Publicacion"), una colisión de bookmark ID
// inválida en OOXML si/cuando este campo se conecte a generación real de
// w:bookmarkStart (issues #112, #116). Transliterar antes de aplicar la
// whitelist no elimina toda posibilidad de colisión (un documento aún
// podría tener la versión acentuada y la no acentuada de la misma
// palabra), pero hace que las colisiones sean predecibles por contenido
// en vez de un accidente del orden de strip de caracteres.
var accentTransliterator = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

func transliterateToASCII(s string) string {
	result, _, err := transform.String(accentTransliterator, s)
	if err != nil {
		// No se espera que transform.String falle para NFD/NFC + un
		// filtro de runas — pero si pasara, es más seguro devolver el
		// string original (que igual pasará por la whitelist ASCII de
		// sanitizeBookmarkID) que perder el contenido por completo.
		return s
	}
	return result
}

func sanitizeBookmarkID(s string) string {
	s = transliterateToASCII(s)
	s = strings.ReplaceAll(s, " ", "_")
	return bookmarkIDDisallowedChars.ReplaceAllString(s, "")
}

// Generate genera un documento DOCX desde el AST
func (g *DOCXGenerator) Generate(astDoc *ast.AST, outputFile string, opts GeneratorOptions) error {
	g.ctx = opts.runContext()
	g.opts = opts
	g.unavailable = unavailableCollector{}
	g.anchorLinks, g.anchorTargets = nil, nil
	g.codeMarks = nil
	g.headingInner = nil
	g.lastTableSpacer = nil
	g.codeSpacers = map[domain.Paragraph]bool{}
	g.blockSpacers = map[domain.Paragraph]bool{}
	g.logger.Info("DOCX", "Building DOCX document...")
	// Listas nativas (docx_lists.go): un numbering.xml por documento.
	g.numbering = &docxNumbering{}
	g.variables = astDoc.FrontMatter.BuildVariables()

	// Crear directorio temporal para imágenes renderizadas
	tempDir, err := os.MkdirTemp("", "doclang-docx-*")
	if err != nil {
		return fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()
	g.tempDir = tempDir
	// El lang: del front matter o, sin él, --default-lang (ver documentLang).
	g.lang = documentLang(astDoc, opts.DefaultLang)

	themeName := resolveDOCXThemeName(astDoc, opts)
	g.logger.Info("DOCX", "Using theme: %s", themeName)
	g.style = resolveDOCXStyle(themeName, opts, g.logger)
	g.diagramTheme = resolveDiagramThemeColors(opts.ThemeVariables)

	// Inicializar Chromium solo si queda algún elemento que no pueda seguir
	// la ruta nativa. Charts y mapas son candidatos nativos; Mermaid y Math
	// aún necesitan Chromium para un DOCX rasterizado.
	if g.needsChromiumRendering(astDoc) {
		// "" (nunca "kroki"): a diferencia de HTML/PDF, el renderer de DOCX no
		// cablea KrokiFetcher para mermaid en ningún punto de este archivo —
		// un mermaid en DOCX SIEMPRE pasa por g.chromiumRenderer más abajo, sin
		// importar --diagram-backend. Pasar opts.DiagramBackend acá sería un
		// falso "sin Chromium" para un documento con mermaid+chart nativo.
		if g.canRenderWithoutChromium(astDoc) {
			g.logger.Info("DOCX", "✅ Chart/map rendering habilitado sin Chromium (todos los elementos ricos son nativo-capaces)")
		} else {
			g.logger.Info("DOCX", "Initializing Chromium renderer...")
			chromiumLogger := &renderer.ChromiumLoggerAdapter{Logger: g.logger}
			chromiumRenderer, err := chromium.NewChromiumRenderer(opts.runContext(), opts.ChromiumPath, opts.InstallChromium, chromiumLogger)
			if err != nil {
				g.logger.Warn("DOCX: Failed to initialize Chromium: %v", err)
			} else {
				defer chromiumRenderer.Close()
				if err := restrictNetworkFn(chromiumRenderer, opts); err != nil {
					return err
				}
				g.chromiumRenderer = chromiumRenderer
			}
		}
	}

	// Crear documento con docxgo v2
	doc := docx.NewDocument()
	g.borderFixes = nil
	if err := g.applyPageGeometry(doc); err != nil {
		return err
	}
	g.contentWidthIn, g.contentHeightIn = docxContentBoxInches(doc)
	g.applyDocumentStyles(doc)

	// Configurar metadata. El dc:title sigue la misma regla que el <title>
	// del HTML y el /Title del PDF (ver DocumentTitle).
	if metaTitle := outputTitle(astDoc, opts.Title); metaTitle != "" || astDoc.FrontMatter != nil {
		meta := &domain.Metadata{Title: metaTitle}
		if astDoc.FrontMatter != nil && astDoc.FrontMatter.Author != "" {
			meta.Creator = astDoc.FrontMatter.Author
		}
		_ = doc.SetMetadata(meta)
	}
	if g.lang != "" {
		// Idioma de revisión del documento (issue #62/#63 prerequisito): sin
		// esto, un .doclang con `lang: fr` producía un .docx sin idioma
		// declarado — Word usa el idioma del sistema para ortografía/lectura
		// de pantalla, no el del contenido. SetLanguage solo falla en un
		// documento abierto vía OpenDocument con styles.xml/settings.xml
		// preservados; docx.NewDocument() nunca cae en ese caso.
		//
		// Val/EastAsia/Bidi los tres al mismo valor (code review): Word solo
		// consulta Val para runs de script latino — EastAsia gobierna CJK y
		// Bidi gobierna RTL, y dejarlos sin poner (como antes) significaba
		// que un documento íntegramente en japonés o árabe con `lang: ja`/
		// `lang: ar` seguía corrigiéndose con el idioma del sistema en esos
		// runs, justo el defecto que este cambio existe para arreglar. El
		// AST solo tiene UN idioma declarado por documento (no por script),
		// así que replicarlo en los tres slots es lo mejor que se puede
		// hacer sin un campo de idioma por-run (issue #63, aparte); para un
		// documento de un solo script no cambia nada — Word solo aplica el
		// slot que corresponde al script real presente.
		//
		// g.lang es el lang: del front matter o, si no lo declara,
		// --default-lang (documentLang): sin ninguno de los dos el documento
		// sigue sin idioma declarado, como siempre.
		lang := g.lang
		if err := doc.SetLanguage(&domain.Language{Val: lang, EastAsia: lang, Bidi: lang}); err != nil {
			g.logger.Warn("DOCX: failed to set document language %q: %v", lang, err)
		}
	}

	// Título duplicado: ver planDocumentTitle.
	// sectionAnchors es el id de cada encabezado de sección, el mismo que
	// le da el HTML (renderer.DocumentSectionAnchors, issue #267): el
	// destino de un link #ancla. Con el código literal de doclang, como el
	// HTML y el PDF, para que los tres repartan igual.
	sectionAnchors := renderer.DocumentSectionAnchors(astDoc, true)
	titlePlan := planDocumentTitle(astDoc, opts.Numbering, sectionAnchors, g.variables)

	// Renderizar frontmatter (título del documento)
	if err := g.renderFrontMatter(doc, astDoc.FrontMatter, titlePlan); err != nil {
		return fmt.Errorf("error rendering frontmatter: %w", err)
	}

	// header:/footer: nativos de Word (issue #117) y watermark (issue #179)
	// de la primera sección, que es también la del título y el índice. A
	// diferencia de HTML/PDF, DOCX nunca tuvo chrome propio, así que
	// opts.HeaderFooter == nil no necesita ningún fallback legado.
	chromes, chromeOf := planChromes(astDoc, opts.HeaderFooter, chromeSettings{variables: g.variables, logoAlt: true}, g.loadHeaderLogo)
	firstSection, err := doc.DefaultSection()
	if err != nil {
		return fmt.Errorf("failed to get default section: %w", err)
	}
	if err := g.renderSectionChrome(firstSection, chromes[0], opts.Watermark, len(chromes) > 1); err != nil {
		return err
	}

	// Renderizar TOC (opts.TOC, issue #115 follow-up: antes se emitía
	// incondicionalmente, así que `--toc=false`/`toc: false` no tenían
	// ningún efecto en DOCX).
	g.tocEntries = nil
	g.tocBreakAfter = false
	if opts.TOC {
		tocEntries := docxTOCEntriesToDepth(g.collectHeadings(astDoc, opts.Numbering), docxTOCDepth(opts.TOCDepth))
		if err := g.renderTOC(doc, tocEntries, g.lang, g.style.TOCBreakAfter && len(astDoc.ContentBlocks) > 0); err != nil {
			return fmt.Errorf("error rendering TOC: %w", err)
		}
	}

	// Renderizar secciones del documento. sectionNum replica el loop de
	// markdown.go's Generate (mismo ast.ContentBlock.SectionTitle
	// compartido): el contador solo avanza en las secciones que se numeran
	// (renderer.NumberedSections, la misma regla del HTML y el Markdown), así
	// que el título del documento no corre la numeración del resto (#100).
	numberedSections := renderer.NumberedSections(astDoc)
	sectionNum := 1
	for i := range astDoc.ContentBlocks {
		block := &astDoc.ContentBlocks[i]
		title, _ := block.SectionTitle()
		numbered := numberedSections[i]
		// El título de la sección con sus {{variables}}, como el <h1> del
		// HTML (sin Markdown, fuera de sus code spans).
		title = fieldVariables(title, flatVariables(g.variables))
		num := 0
		if opts.Numbering && numbered {
			num = sectionNum
		}
		if i == titlePlan.hoistedBlock {
			// El encabezado ya salió arriba, en el lugar del título.
			title = ""
		}
		if err := g.renderSection(doc, block, title, num, sectionAnchors[i], i == len(astDoc.ContentBlocks)-1); err != nil {
			return fmt.Errorf("error rendering section: %w", err)
		}
		if numbered {
			sectionNum++
		}

		// La sección que sigue lleva otro encabezado: sección de Word nueva,
		// que ya empieza hoja.
		if i < len(astDoc.ContentBlocks)-1 && chromeOf[i+1] != chromeOf[i] {
			if err := g.startChromeSection(doc, chromes[chromeOf[i+1]], opts.Watermark); err != nil {
				return err
			}
			continue
		}

		// Page break entre secciones (opts.PageBreaks), mismo punto del
		// loop que HTML/Markdown: nunca después de la última sección.
		if opts.PageBreaks && i < len(astDoc.ContentBlocks)-1 {
			if err := doc.AddPageBreak(); err != nil {
				return fmt.Errorf("error adding page break: %w", err)
			}
		}
	}

	if err := g.compactTrailingTableSpacer(doc); err != nil {
		return fmt.Errorf("error formatting final table spacer: %w", err)
	}
	if err := g.compactCodeSpacers(doc); err != nil {
		return fmt.Errorf("error formatting code spacers: %w", err)
	}
	if err := g.attachNumbering(doc); err != nil {
		return err
	}

	if opts.FailOnUnavailable {
		if err := g.unavailable.err(); err != nil {
			return err
		}
	}

	// Los links internos apuntan al marcador de su encabezado, que docxgo
	// asigna al guardar (ver docx_hyperlinks.go).
	g.markCodeBlocks(g.resolveAnchorLinks(doc))

	// Guardar documento. docxgo arma el paquete en memoria y
	// finishDOCXPackage le agrega lo que docxgo no escribe (interlineado
	// por defecto, índice por niveles, tabla de fuentes y fuentes
	// incrustadas; ver docx_package.go) antes de escribirlo.
	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		return fmt.Errorf("failed to save DOCX: %w", err)
	}
	pkg, err := g.finishDOCXPackage(buf.Bytes())
	if err != nil {
		return fmt.Errorf("failed to save DOCX: %w", err)
	}
	if err := os.WriteFile(outputFile, pkg, 0o666); err != nil {
		return fmt.Errorf("failed to save DOCX: %w", err)
	}

	g.logger.Info("DOCX", "✅ DOCX document generated successfully")
	return nil
}

// documentTitlePlan dice cómo sale el título del front matter cuando el
// primer encabezado de sección dice lo mismo (un .md con "# Proyecto" y
// title: Proyecto). Antes salían los dos en el DOCX: el título centrado y,
// debajo, el mismo texto como Heading1. La misma regla decide el bloque de
// título del HTML sin viewer y del PDF (documentTitleBlock).
//
// Se conserva el encabezado y se descarta el título aparte, porque en el
// DOCX el Heading1 es lo único que ven el panel de navegación de Word y el
// campo TOC (el título centrado es texto con formato directo, sin nivel de
// esquema), y porque en el HTML y el PDF es el destino de su entrada del
// índice. La numeración tampoco cambia: si la sección se numera, el
// encabezado elevado conserva su número, y el TOC estático (collectHeadings)
// sigue coincidiendo con lo que se renderiza.
//
//   - hoistedBlock >= 0: no hay contenido antes de ese encabezado, así que
//     se pinta en el lugar del título (arriba de autor, fecha y TOC) y la
//     sección se renderiza sin él.
//   - omitTitle: hay contenido antes, así que el encabezado se queda en su
//     lugar y solo se omite el título aparte.
type documentTitlePlan struct {
	hoistedBlock int
	headingText  string
	// headingAnchor es el ancla de ese encabezado (ver renderSection).
	headingAnchor string
	omitTitle     bool
}

// El título y el encabezado se comparan con sus {{variables}} sustituidas,
// y el encabezado se escribe así, como sale en el HTML: `# {{title}}` con
// title: Proyecto es el mismo encabezado que `# Proyecto`, y `# Informe
// {{author}}` con title: "Informe {{author}}" también se eleva.
func planDocumentTitle(astDoc *ast.AST, numbering bool, sectionAnchors []string, variables map[string]interface{}) documentTitlePlan {
	plan := documentTitlePlan{hoistedBlock: -1}
	if !declaredTitle(astDoc.FrontMatter) {
		return plan
	}
	flat := flatVariables(variables)
	want := normalizeTitle(fieldVariables(astDoc.FrontMatter.Title, flat))
	numberedSections := renderer.NumberedSections(astDoc)
	contentBefore := false
	for i := range astDoc.ContentBlocks {
		block := &astDoc.ContentBlocks[i]
		title, _ := block.SectionTitle()
		title = fieldVariables(title, flat)
		if title == "" {
			if len(block.Elements) > 0 {
				contentBefore = true
			}
			continue
		}
		// Solo cuenta el primer encabezado de sección: un título que se
		// repite más abajo es otra cosa.
		if normalizeTitle(title) != want {
			return plan
		}
		if contentBefore {
			plan.omitTitle = true
			return plan
		}
		// Es el primer encabezado: si se numera, es el 1.
		num := 0
		if numbering && numberedSections[i] {
			num = 1
		}
		plan.hoistedBlock = i
		plan.headingText = sectionHeadingText(title, num)
		plan.headingAnchor = sectionAnchors[i]
		return plan
	}
	return plan
}

// normalizeTitle compara títulos sin distinguir mayúsculas, espacios
// repetidos ni marcas de énfasis Markdown (**, _, `).
func normalizeTitle(s string) string {
	return renderer.TitleKey(s)
}

// resolveDOCXThemeName aplica la misma precedencia que HTML y PDF: el theme
// que ya resolvió el CLI (opts.Theme: --theme > front matter > default, ver
// pipeline.ThemeName), luego el del front matter para un llamador
// de librería que no lo resolvió, y por último "professional". Antes DOCX
// leía solo FrontMatter.Theme, así que `--theme academic` no cambiaba nada.
func resolveDOCXThemeName(astDoc *ast.AST, opts GeneratorOptions) string {
	if opts.Theme != "" {
		return opts.Theme
	}
	if astDoc.FrontMatter != nil && astDoc.FrontMatter.Theme != "" {
		return astDoc.FrontMatter.Theme
	}
	return "professional"
}

// renderFrontMatter escribe el bloque de título, como el del HTML y el PDF
// (documentTitleBlock): el título alineado a la izquierda y debajo una sola
// línea con el autor y la fecha ("Autor · Fecha") en el color del texto
// secundario. Cuándo sale el título lo decide planDocumentTitle.
func (g *DOCXGenerator) renderFrontMatter(doc domain.Document, fm *ast.FrontMatterNode, plan documentTitlePlan) error {
	if fm == nil {
		return nil
	}

	// Título principal
	switch {
	case plan.hoistedBlock >= 0:
		// Sigue siendo el Heading1 de su sección (el panel de navegación y
		// el TOC lo leen), con el tamaño y el peso del título.
		// Sin la regla de h1: en el HTML el título elevado la pierde
		// (.doc-title-block .doc-title).
		if _, err := g.renderHeadingParagraph(doc, plan.headingText, plan.headingAnchor, g.style.TitleSize, cssTitleLineHeight, g.style.TitleBold, 0, g.parseTwips(g.style.H1SpaceAfter)/2); err != nil {
			return err
		}
	case plan.omitTitle:
		// El mismo texto sale más abajo como Heading1 de su sección.
	case declaredTitle(fm):
		// Un title: de puros espacios no se pinta: sería un párrafo en
		// blanco (ver declaredTitle).
		p, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := p.SetSpacingAfter(g.parseTwips(g.style.H1SpaceAfter) / 2); err != nil {
			return fmt.Errorf("invalid spacing after: %w", err)
		}
		if err := g.setHeadingLineSpacing(p, cssTitleLineHeight, g.style.TitleSize); err != nil {
			return err
		}
		// Markdown en línea y {{variables}}, como el <p class="doc-title">
		// del HTML (BlockTitleHTML); los saltos de línea de un valor son un
		// espacio, como en los encabezados (flatVariables).
		html := renderer.BlockTitleHTML(fm.Title, flatVariables(g.variables))
		if err := g.renderHeadingInline(p, html, nil, g.style.TitleSize, g.style.H1Color, g.style.TitleBold); err != nil {
			return err
		}
	}

	// Autor y fecha en una línea, sin {{variables}} ni Markdown, como en el
	// HTML.
	var meta []string
	for _, m := range []string{fm.Author, fm.Date} {
		if m = strings.TrimSpace(m); m != "" {
			meta = append(meta, m)
		}
	}
	if len(meta) > 0 {
		p, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := p.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter)); err != nil {
			return fmt.Errorf("invalid spacing after: %w", err)
		}
		r, err := p.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(strings.Join(meta, " · "))
		if err := r.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
			return fmt.Errorf("invalid font size: %w", err)
		}
		_ = r.SetColor(g.parseColor(g.titleMetaColor()))
		_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
	}

	// Espacio después del frontmatter
	if declaredTitle(fm) || fm.Author != "" || fm.Date != "" {
		p, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := p.SetSpacingAfter(240); err != nil {
			return fmt.Errorf("invalid spacing after: %w", err)
		}
	}

	return nil
}

// titleMetaColor es el color de la línea de autor y fecha: el texto
// secundario si se lee como texto de cuerpo sobre el papel (4.5:1) y, si no,
// el del cuerpo, como --doclang-title-meta-color en el HTML.
func (g *DOCXGenerator) titleMetaColor() string {
	if contrastAtLeast(g.style.TextLightColor, docxPaperColor, docxMinBodyRatio) {
		return g.style.TextLightColor
	}
	return g.style.TextColor
}

// docxParagraphAdder es el subconjunto común de domain.Header/domain.Footer
// que renderHeaderFooterZones necesita — ambas interfaces solo exponen
// AddParagraph()/Paragraphs(), sin un tipo compartido en docxgo, así que
// esta interfaz local deja pasar cualquiera de las dos sin duplicar la
// función por header/footer.
type docxParagraphAdder interface {
	AddParagraph() (domain.Paragraph, error)
}

// renderHeaderFooter escribe el header/footer nativo de Word (issue #117)
// de una sección, vía section.Header(domain.HeaderDefault)/
// Footer(domain.FooterDefault). Sin `header:`/`footer:` en el front matter no
// escribe nada — a diferencia de HTML/PDF, DOCX nunca tuvo chrome propio, así
// que no hay ningún fallback legado que preservar acá.
//
// Se traducen Text, PageNumbers y Logo (renderLogoHeader). Border/Height/
// Background no tienen equivalente en la superficie que expone domain.Section
// (PageSize/Margins/Orientation/Columns/Header/Footer, ver
// github.com/mmonterroca/docxgo/v2/domain/section.go), así que se omiten en
// vez de fingir soportarlos. El alto del encabezado lo pone su contenido: uno
// más alto que el margen empuja al cuerpo.
func (g *DOCXGenerator) renderHeaderFooter(section domain.Section, chrome docxChrome, variables map[string]interface{}) error {
	if chrome.Header != nil && chrome.Header.Enabled {
		header, err := section.Header(domain.HeaderDefault)
		if err != nil {
			return fmt.Errorf("failed to get header: %w", err)
		}
		if chrome.logo != nil {
			if err := g.renderLogoHeader(header, chrome.Header, chrome.logo, variables); err != nil {
				return fmt.Errorf("failed to render header logo: %w", err)
			}
		} else {
			if err := renderHeaderFooterZones(header, chrome.Header.Text, variables); err != nil {
				return fmt.Errorf("failed to render header text: %w", err)
			}
			g.setRunsFont(header.Paragraphs(), domain.StyleIDHeader)
		}
	}

	if chrome.Footer != nil && chrome.Footer.Enabled {
		footer, err := section.Footer(domain.FooterDefault)
		if err != nil {
			return fmt.Errorf("failed to get footer: %w", err)
		}
		if err := renderHeaderFooterZones(footer, chrome.Footer.Text, variables); err != nil {
			return fmt.Errorf("failed to render footer text: %w", err)
		}
		if chrome.Footer.PageNumbers != nil && chrome.Footer.PageNumbers.Enabled {
			if err := renderFooterPageNumbers(footer, chrome.Footer.PageNumbers, variables, g.opts.SkipFieldUpdateOnOpen); err != nil {
				return fmt.Errorf("failed to render footer page numbers: %w", err)
			}
		}
		g.setRunsFont(footer.Paragraphs(), domain.StyleIDFooter)
	}

	return nil
}

// setRunsFont pone la fuente del cuerpo y el tamaño del encabezado y el pie
// del PDF (docxChromeHalfPoints) en cada run de paragraphs: el texto del
// encabezado, del pie y de la numeración va en la fuente del tema, como el
// resto del documento (antes sus runs no llevaban fuente y Word ponía la
// suya), y al tamaño del PDF (sin tamaño propio tomaban el del cuerpo).
//
// Cada párrafo lleva además el estilo styleID (Header o Footer, a ese mismo
// tamaño en applyDocumentStyles): el código de un campo (PAGE, NUMPAGES) no
// lleva tamaño propio y toma el del estilo de su párrafo, y es el que Word le
// da al resultado al actualizarlo.
func (g *DOCXGenerator) setRunsFont(paragraphs []domain.Paragraph, styleID string) {
	size := docxChromeHalfPoints()
	for _, p := range paragraphs {
		_ = p.SetStyle(styleID)
		for _, r := range p.Runs() {
			_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
			_ = r.SetSize(size)
		}
	}
}

// docxChromeHalfPoints es el tamaño del encabezado y el pie en medios
// puntos: el del PDF (pdfChromeFontSize, 10px = 7.5pt), que no depende del
// tema.
func docxChromeHalfPoints() int {
	pt, ok := cssFontSizePt(pdfChromeFontSize, cssRootFontPt)
	if !ok {
		return docxHalfPoints(7.5)
	}
	return docxHalfPoints(pt)
}

// renderWatermarkPNG se cambia en las pruebas para contar cuántas veces se
// dibuja la marca de agua.
var renderWatermarkPNG = renderer.RenderWatermarkPNG

// renderWatermark rasteriza cfg (issue #179) a un PNG a tamaño de página
// completo y lo ancla como imagen flotante DETRÁS del texto, en el header
// de la sección — docxgo no expone w:pict/VML (el mecanismo nativo de
// Word para un watermark de texto vectorial), así que rasterizar es la
// única forma de llegar a un resultado visualmente equivalente. La
// tipografía sale de la fuente Go Regular embebida (ver
// renderer.RenderWatermarkPNG), no de la del tema — limitación
// documentada en llm-kit/reference/frontmatter.md, no un descuido.
//
// El tamaño sale de section.PageSize() (twips), la misma geometría
// que usa Word y que se resuelve al crear el documento.
//
// Va en el header de cada sección del documento: uno propio no hereda la
// marca del de la sección anterior.
func (g *DOCXGenerator) renderWatermark(section domain.Section, cfg *ast.WatermarkConfig, variables map[string]interface{}) error {
	rw, ok := renderer.ResolveWatermark(cfg, variables)
	if !ok {
		return nil
	}

	// dpi es la resolución de RASTERIZADO (independiente del tamaño de
	// visualización, que fija ImageSize.Width/HeightEMU abajo) — 150 da
	// texto nítido sin inflar el .docx: sobre A4 (~8.27x11.69in) produce
	// ~1240x1754px, un único PNG por documento (vive en el header part,
	// Word lo repite en cada página).
	const dpi = 150
	const twipsPerInch = 1440
	const emuPerTwip = 635 // 914400 EMU/inch ÷ 1440 twips/inch

	pageSize := section.PageSize()
	widthPx := pageSize.Width * dpi / twipsPerInch
	heightPx := pageSize.Height * dpi / twipsPerInch

	// Todas las secciones llevan la misma: se dibuja una vez por documento.
	key := fmt.Sprintf("%+v|%dx%d", rw, widthPx, heightPx)
	if g.watermarkKey != key {
		png, err := renderWatermarkPNG(rw, widthPx, heightPx, dpi)
		if err != nil {
			return fmt.Errorf("failed to rasterize watermark: %w", err)
		}
		g.watermarkKey, g.watermarkPNG = key, png
	}

	header, err := section.Header(domain.HeaderDefault)
	if err != nil {
		return fmt.Errorf("failed to get header for watermark: %w", err)
	}
	para, err := header.AddParagraph()
	if err != nil {
		return fmt.Errorf("failed to add watermark paragraph: %w", err)
	}

	size := domain.ImageSize{
		WidthPx:   widthPx,
		HeightPx:  heightPx,
		WidthEMU:  pageSize.Width * emuPerTwip,
		HeightEMU: pageSize.Height * emuPerTwip,
	}
	position := domain.ImagePosition{
		Type:       domain.ImagePositionFloating,
		BehindText: true,
		WrapText:   domain.WrapNone,
		HAlign:     domain.HAlignCenter,
		VAlign:     domain.VAlignCenter,
	}
	img, err := para.AddImageFromBytesWithPosition(g.watermarkPNG, domain.ImageFormatPNG, size, position)
	if err != nil {
		return fmt.Errorf("failed to embed watermark image: %w", err)
	}
	setDOCXImageDescription(img, rw.Text)
	return nil
}

// renderHeaderFooterZones escribe cada zona no vacía (Left/Center/Right)
// como su propio párrafo alineado. docxgo no expone una API de tab stops
// (ver domain/paragraph.go) — sin eso no hay forma de poner las tres zonas
// en una sola línea como hacen HTML/PDF, así que cada una ocupa su propia
// línea; limitación documentada del backend DOCX, no un recorte de este PR.
// Un encabezado con logo sí las pone en una fila (ver renderLogoHeader).
func renderHeaderFooterZones(target docxParagraphAdder, text *ast.HeaderFooterText, variables map[string]interface{}) error {
	if text == nil {
		return nil
	}

	zones := []struct {
		value string
		align domain.Alignment
	}{
		{text.Left, domain.AlignmentLeft},
		{text.Center, domain.AlignmentCenter},
		{text.Right, domain.AlignmentRight},
	}

	for _, zone := range zones {
		processed := renderer.ProcessVariables(zone.value, variables)
		if processed == "" {
			continue
		}
		para, err := target.AddParagraph()
		if err != nil {
			return err
		}
		if err := para.SetAlignment(zone.align); err != nil {
			return err
		}
		run, err := para.AddRun()
		if err != nil {
			return err
		}
		if err := run.AddText(processed); err != nil {
			return err
		}
	}

	return nil
}

// renderFooterPageNumbers escribe un párrafo de numeración de página en el
// footer usando los campos nativos de Word (docx.NewPageNumberField/
// NewPageCountField) — a diferencia de HTML/PDF, este es el único backend
// donde {{current}}/{{total}} pueden mostrar la paginación REAL del
// documento (Word la recalcula al abrir/imprimir), no un conteo de
// ContentBlocks. Ver splitPageNumberFormat para la tokenización del
// formato.
//
// variables resuelve las variables del documento del autor dentro de
// Format (p. ej. `{{company}}`) ANTES de tokenizar — code review sobre
// este PR: Format es texto de front matter como cualquier otro, así que
// debe pasar por el mismo ProcessVariables que renderHeaderFooterZones ya
// aplica a header.text/footer.text. splitPageNumberFormat solo tokeniza
// literalmente "{{current}}"/"{{total}}", que ProcessVariables deja
// intactos porque no son claves del mapa de variables del documento.
//
// skipFieldUpdate escribe PAGE y NUMPAGES sin w:dirty para que Word abra sin
// el aviso de actualizar campos (ver GeneratorOptions.SkipFieldUpdateOnOpen).
// Word sigue numerando las hojas: la marca solo pide recalcular al abrir.
func renderFooterPageNumbers(footer domain.Footer, config *ast.PageNumbersConfig, variables map[string]interface{}, skipFieldUpdate bool) error {
	format := config.Format
	if format == "" {
		format = "{{current}} / {{total}}"
	}
	format = renderer.ProcessVariables(format, variables)

	para, err := footer.AddParagraph()
	if err != nil {
		return err
	}
	align := domain.AlignmentRight
	switch config.Position {
	case "left":
		align = domain.AlignmentLeft
	case "center":
		align = domain.AlignmentCenter
	}
	if err := para.SetAlignment(align); err != nil {
		return err
	}

	for _, part := range splitPageNumberFormat(format) {
		run, err := para.AddRun()
		if err != nil {
			return err
		}
		switch part.kind {
		case pageNumberPartText:
			if err := run.AddText(part.text); err != nil {
				return err
			}
		case pageNumberPartCurrent:
			if err := run.AddField(cleanFieldResult(docx.NewPageNumberField(), skipFieldUpdate)); err != nil {
				return err
			}
		case pageNumberPartTotal:
			if err := run.AddField(cleanFieldResult(docx.NewPageCountField(), skipFieldUpdate)); err != nil {
				return err
			}
		}
		switch config.Style {
		case "bold":
			_ = run.SetBold(true)
		case "caption":
			_ = run.SetItalic(true)
		}
	}

	return nil
}

// cleanFieldResult quita la marca w:dirty de un campo recién creado cuando
// clean es true. docxgo crea PAGE y NUMPAGES ya marcados y no expone un
// método para desmarcarlos; SetResult limpia la marca, así que se le pasa el
// mismo resultado provisional ("1") con el que se escriben estando marcados.
// La aserción va sobre el tipo concreto de docxgo: si una versión futura
// quita SetResult, las pruebas de DOCX lo detectan porque w:dirty reaparece.
func cleanFieldResult(f domain.Field, clean bool) domain.Field {
	if !clean {
		return f
	}
	if s, ok := f.(interface{ SetResult(string) }); ok {
		s.SetResult("1")
	}
	return f
}

type pageNumberPartKind int

const (
	pageNumberPartText pageNumberPartKind = iota
	pageNumberPartCurrent
	pageNumberPartTotal
)

type pageNumberPart struct {
	kind pageNumberPartKind
	text string
}

// splitPageNumberFormat tokeniza un PageNumbersConfig.Format en runs de
// texto literal intercalados con los tokens {{current}}/{{total}} — mismo
// contrato de sustitución que documentan core/renderer/document_html.go
// (renderFooterPageNumbers) y el backend de PDF de este paquete
// (pdfPageNumberHTML), pero acá cada token se materializa como un campo
// nativo de Word en vez de texto o una clase especial de Chromium.
func splitPageNumberFormat(format string) []pageNumberPart {
	const (
		tokenCurrent = "{{current}}"
		tokenTotal   = "{{total}}"
	)

	var parts []pageNumberPart
	rest := format
	for rest != "" {
		iCurrent := strings.Index(rest, tokenCurrent)
		iTotal := strings.Index(rest, tokenTotal)

		next := -1
		var kind pageNumberPartKind
		var tokenLen int
		switch {
		case iCurrent != -1 && (iTotal == -1 || iCurrent < iTotal):
			next, kind, tokenLen = iCurrent, pageNumberPartCurrent, len(tokenCurrent)
		case iTotal != -1:
			next, kind, tokenLen = iTotal, pageNumberPartTotal, len(tokenTotal)
		}

		if next == -1 {
			parts = append(parts, pageNumberPart{kind: pageNumberPartText, text: rest})
			break
		}
		if next > 0 {
			parts = append(parts, pageNumberPart{kind: pageNumberPartText, text: rest[:next]})
		}
		parts = append(parts, pageNumberPart{kind: kind})
		rest = rest[next+tokenLen:]
	}

	return parts
}

// gridColumnHeading{HTML,MD}{2,3,4}Pattern replican exactamente los patrones
// que renderText usa (en orden: HTML primero, luego Markdown) para decidir
// si un encabezado de una columna tipada de grid (un TextElement con Level o
// con HTML crudo, ver columnTextIsProse) se renderiza con un estilo
// Heading2/3/4 real de Word. Deben permanecer en sync con renderText; de lo
// contrario el TOC estático (collectHeadings) y el campo TOC real de Word (que
// autodetecta cualquier párrafo Heading1-3 al refrescar el campo con F9)
// divergen (issue #88).
var (
	gridColumnHeadingHTML2Pattern = regexp.MustCompile(`^<h2[^>]*>(.+?)</h2>`)
	gridColumnHeadingHTML3Pattern = regexp.MustCompile(`^<h3[^>]*>(.+?)</h3>`)
	gridColumnHeadingHTML4Pattern = regexp.MustCompile(`^<h4[^>]*>(.+?)</h4>`)
	gridColumnHeadingMD2Pattern   = regexp.MustCompile(`^## (.+)`)
	gridColumnHeadingMD3Pattern   = regexp.MustCompile(`^### (.+)`)
	gridColumnHeadingMD4Pattern   = regexp.MustCompile(`^#### (.+)`)

	// gridColumnHeadingPatterns ordena los patrones anteriores (HTML antes
	// que Markdown, igual que renderText) para poder recorrerlos en un
	// loop en vez de un if/else-if de 6 ramas casi idénticas.
	gridColumnHeadingPatterns = []struct {
		pattern *regexp.Regexp
		level   int
	}{
		{gridColumnHeadingHTML2Pattern, 2},
		{gridColumnHeadingHTML3Pattern, 3},
		{gridColumnHeadingHTML4Pattern, 4},
		{gridColumnHeadingMD2Pattern, 2},
		{gridColumnHeadingMD3Pattern, 3},
		{gridColumnHeadingMD4Pattern, 4},
	}
)

// collectHeadings recolecta todos los encabezados del documento para el TOC.
// El H1 de cada bloque usa ast.ContentBlock.SectionTitle y el mismo contador
// sectionNum que el loop de sección en Generate (issue #115 follow-up code
// review: antes leía block.Title directo, así que el preámbulo —cuyo texto
// vive en block.Heading, ver SectionTitle— quedaba fuera del TOC, y el
// prefijo numérico del TOC podía divergir del que realmente escribe
// renderSection en el cuerpo cuando opts.Numbering estaba activo).
func (g *DOCXGenerator) collectHeadings(astDoc *ast.AST, numbering bool) []TOCEntry {
	var entries []TOCEntry

	g.logger.Info("DOCX", "📋 Collecting headings from %d content blocks", len(astDoc.ContentBlocks))

	numberedSections := renderer.NumberedSections(astDoc)
	sectionNum := 1
	for i, block := range astDoc.ContentBlocks {
		// H1 (section title, o Heading si es el bloque de preámbulo)
		title, _ := block.SectionTitle()
		numbered := numberedSections[i]
		title = fieldVariables(title, flatVariables(g.variables))
		if title != "" {
			entryTitle := title
			if numbering && numbered {
				entryTitle = fmt.Sprintf("%d. %s", sectionNum, title)
			}
			entries = append(entries, TOCEntry{
				Title:      entryTitle,
				Level:      1,
				BookmarkID: sanitizeBookmarkID(title),
			})
			g.logger.Info("DOCX", "  ➜ H1: %s", entryTitle)
		}
		if numbered {
			sectionNum++
		}

		// H1-H6 (text elements with raw HTML or markdown headers)
		for _, elem := range block.Elements {
			entries = append(entries, g.elementHeadingEntries(elem)...)
		}
	}

	g.logger.Info("DOCX", "📋 Found %d TOC entries", len(entries))
	return entries
}

// elementHeadingEntries son las entradas del TOC estático de elem (un
// encabezado, o los de las columnas de un grid), con el texto que escribe
// renderElement. Qué es un encabezado y de qué nivel lo dice la fuente sin
// sustituir (headingEntriesOf sobre elem, como renderElement y renderGrid
// deciden sobre la fuente); el texto sale del elemento con sus {{variables}}
// sustituidas, y un salto de línea de un valor es un espacio: cada entrada
// es una línea del TOC.
func (g *DOCXGenerator) elementHeadingEntries(elem ast.Element) []TOCEntry {
	entries := g.headingEntriesOf(elem)
	defer func() {
		for _, e := range entries {
			g.logger.Info("DOCX", "  ➜ H%d: %s", e.Level, e.Title)
		}
	}()
	if len(entries) == 0 || len(g.variables) == 0 {
		return entries
	}
	var substituted ast.Element
	switch e := elem.(type) {
	case *ast.TextElement:
		substituted = g.textWithVariables(e)
	case *ast.GridElement:
		c := *e
		c.Columns = make([]ast.ColumnElement, len(e.Columns))
		for i, column := range e.Columns {
			if column.Elements != nil {
				nested := make([]ast.Element, len(column.Elements))
				for k, n := range column.Elements {
					nested[k] = g.withVariables(n)
				}
				column.Elements = nested
			}
			c.Columns[i] = column
		}
		substituted = &c
	default:
		return entries
	}
	after := g.headingEntriesOf(substituted)
	if len(after) != len(entries) {
		return entries
	}
	for i := range entries {
		if after[i].Level == entries[i].Level {
			title := docxFlatten(after[i].Title)
			entries[i].Title = title
			entries[i].BookmarkID = sanitizeBookmarkID(title)
		}
	}
	return entries
}

// headingEntriesOf son las entradas del TOC estático de elem tal como está.
func (g *DOCXGenerator) headingEntriesOf(elem ast.Element) []TOCEntry {
	var entries []TOCEntry
	switch typedElem := elem.(type) {
	case *ast.TextElement:
		content := typedElem.Content

		// Level (issue #22) es la fuente de verdad cuando está
		// poblado — mismo criterio que renderText/renderHeading,
		// que hoy cubren niveles 1 y 5/6 además de 2/3/4. Sin este
		// caso, un heading de nivel 5/6 (o un nivel 1 que llegó vía
		// --filter externo, no del título de bloque) se renderiza
		// como un heading real de Word pero nunca aparece en este
		// TOC estático, porque el bloque de regexes de abajo solo
		// reconoce h2/h3/h4 (issue detectado en code review de #40).
		if typedElem.Level > 0 {
			title := content
			if inner, ok := g.headingInner[typedElem]; ok {
				title = inner
			} else if m := headingHTMLPattern.FindStringSubmatch(content); m != nil {
				title = m[1]
			} else if m := markdownHeadingPattern.FindStringSubmatch(content); m != nil {
				title = m[1]
			}
			// docxStripHeadingMarkup (issue #63 code review finding
			// #1): title puede traer markup ya renderizado
			// (<span lang="xx">, <strong>, ...) — el TOC estático
			// solo escribe texto plano (entryRun.SetText más abajo)
			// y sanitizeBookmarkID necesita texto plano para no
			// corromper el bookmark ID con el markup.
			title = docxStripHeadingMarkup(title)
			entries = append(entries, TOCEntry{
				Title:      title,
				Level:      typedElem.Level,
				BookmarkID: sanitizeBookmarkID(title),
			})
			return entries
		}

		// Check for raw HTML headers (IsRawHTML=true)
		//
		// docxStripHeadingMarkup en las 6 ramas de abajo (issue #63
		// code review finding #1, mismo criterio que la rama
		// Level > 0 arriba): el grupo capturado puede traer markup
		// ya renderizado (<span lang="xx">, <strong>, ...) que
		// corrompería el TOC estático y sanitizeBookmarkID si se
		// usara tal cual.
		if typedElem.IsRawHTML {
			if h2Match := regexp.MustCompile(`<h2[^>]*>(.+?)</h2>`).FindStringSubmatch(content); h2Match != nil {
				title := docxStripHeadingMarkup(h2Match[1])
				entries = append(entries, TOCEntry{
					Title:      title,
					Level:      2,
					BookmarkID: sanitizeBookmarkID(title),
				})
			} else if h3Match := regexp.MustCompile(`<h3[^>]*>(.+?)</h3>`).FindStringSubmatch(content); h3Match != nil {
				title := docxStripHeadingMarkup(h3Match[1])
				entries = append(entries, TOCEntry{
					Title:      title,
					Level:      3,
					BookmarkID: sanitizeBookmarkID(title),
				})
			} else if h4Match := regexp.MustCompile(`<h4[^>]*>(.+?)</h4>`).FindStringSubmatch(content); h4Match != nil {
				title := docxStripHeadingMarkup(h4Match[1])
				entries = append(entries, TOCEntry{
					Title:      title,
					Level:      4,
					BookmarkID: sanitizeBookmarkID(title),
				})
			}
		} else {
			// Check for markdown headers (## text)
			if h2Match := regexp.MustCompile(`^## (.+)`).FindStringSubmatch(content); h2Match != nil {
				title := docxStripHeadingMarkup(h2Match[1])
				entries = append(entries, TOCEntry{
					Title:      title,
					Level:      2,
					BookmarkID: sanitizeBookmarkID(title),
				})
			} else if h3Match := regexp.MustCompile(`^### (.+)`).FindStringSubmatch(content); h3Match != nil {
				title := docxStripHeadingMarkup(h3Match[1])
				entries = append(entries, TOCEntry{
					Title:      title,
					Level:      3,
					BookmarkID: sanitizeBookmarkID(title),
				})
			} else if h4Match := regexp.MustCompile(`^#### (.+)`).FindStringSubmatch(content); h4Match != nil {
				title := docxStripHeadingMarkup(h4Match[1])
				entries = append(entries, TOCEntry{
					Title:      title,
					Level:      4,
					BookmarkID: sanitizeBookmarkID(title),
				})
			}
		}

	case *ast.GridElement:
		// Solo un encabezado de verdad de una columna tipada entra al TOC
		// estático: renderGrid escribe cada línea de una columna cruda y
		// cada texto sin Level de una tipada como párrafo (un "### x", como
		// subtítulo de columna sin nivel de esquema: issue #562,
		// columnTextIsProse, renderColumnLine), y el TOC no puede
		// listar lo que el cuerpo no escribe como encabezado (issue #88).
		// Lo que queda es un TextElement con Level o con HTML crudo, como
		// el que arma un --filter, que renderColumnElement sigue
		// escribiendo como encabezado.
		for _, column := range typedElem.Columns {
			for _, nested := range column.Elements {
				textElem, ok := nested.(*ast.TextElement)
				if !ok {
					continue
				}
				if _, prose := columnTextIsProse(textElem); prose {
					continue
				}
				line := textElem.Content
				if strings.TrimSpace(line) == "" {
					continue
				}
				for _, hp := range gridColumnHeadingPatterns {
					m := hp.pattern.FindStringSubmatch(line)
					if m == nil {
						continue
					}
					title := docxStripHeadingMarkup(m[1])
					entries = append(entries, TOCEntry{
						Title:      title,
						Level:      hp.level,
						BookmarkID: sanitizeBookmarkID(title),
					})
					break
				}
			}
		}
	}
	return entries
}

// docxTOCDepth es el nivel más profundo del índice: el de --toc-depth/
// toc.depth, que el pipeline siempre pasa (3 por defecto). 0 es un llamador
// de librería que no lo fijó y toma el mismo 3.
func docxTOCDepth(depth int) int {
	if depth <= 0 {
		return 3
	}
	return min(depth, 6)
}

// docxTOCEntriesToDepth deja las entradas del índice hasta el nivel depth,
// las mismas que el índice del HTML y del PDF (extractSubsections en core:
// el título de la sección es el nivel 1 y depth es el encabezado más
// profundo). Antes el DOCX listaba hasta h4 con cualquier profundidad.
func docxTOCEntriesToDepth(entries []TOCEntry, depth int) []TOCEntry {
	out := entries[:0:0]
	for _, e := range entries {
		if e.Level <= depth {
			out = append(out, e)
		}
	}
	return out
}

// renderTOC escribe el índice: su título y un campo TOC de Word cuyo
// resultado guardado son las entradas, un párrafo por entrada con el estilo
// TOC1 a TOC6 de su nivel (sangría, peso y color por nivel, como el índice
// del PDF). Word lo reconstruye con esos mismos estilos al actualizarlo.
//
// docxgo escribe el resultado de un campo dentro de un solo párrafo, así que
// aquí el campo lleva las entradas separadas por saltos de línea y
// finishDOCXPackage las reparte en un párrafo cada una (expandTOCField, con
// g.tocEntries).
//
// breakAfter (DOCXStyle.TOCBreakAfter: sí por defecto, o lo que diga
// --doclang-toc-break-after) hace que la primera sección empiece en una
// hoja nueva: finishDOCXPackage le pone
// w:pageBreakBefore al primer párrafo después del índice (ver
// addTOCPageBreak).
func (g *DOCXGenerator) renderTOC(doc domain.Document, entries []TOCEntry, lang string, breakAfter bool) error {
	if len(entries) == 0 {
		return nil
	}

	// Un solo título, tomado del catálogo de etiquetas. Antes
	// salía "Tabla de Contenidos" y, debajo, el resultado provisional del
	// campo de docxgo, "Table of Contents": dos títulos, uno en inglés.
	// Como el h2 del índice del HTML: 1.25em, seminegrita, en la fuente de
	// los títulos y el color de --doclang-toc-title-color.
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetSpacingBefore(240); err != nil {
		return fmt.Errorf("invalid spacing before: %w", err)
	}
	if err := p.SetSpacingAfter(120); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}

	r, err := p.AddRun()
	if err != nil {
		return err
	}
	_ = r.SetText(labels.ForLanguage(lang).ContentsTitle)
	if err := r.SetSize(docxHalfPoints(cssTOCTitleSize * g.style.BodySizePt)); err != nil {
		return fmt.Errorf("invalid font size: %w", err)
	}
	_ = r.SetColor(g.parseColor(g.style.TOCTitleColor))
	_ = r.SetFont(domain.Font{Name: g.style.HeadingFontFamily})
	_ = r.SetBold(true)

	// Campo de TOC real (Word generará el TOC automáticamente)
	tocPara, err := doc.AddParagraph()
	if err != nil {
		return err
	}

	// Crear run para el field
	tocRun, err := tocPara.AddRun()
	if err != nil {
		return err
	}

	// Crear field TOC usando el constructor con switches. OJO: docxgo's
	// NewTOCField/buildTOCCode (internal/core/field.go en el módulo
	// vendido) NO lee las claves "o"/"h"/"z"/"u" que este código tenía
	// antes (los caracteres del switch de Word) — lee "levels" para el
	// \o, y \h/\z/\u salen SIEMPRE hardcodeados sin importar qué se pase.
	// "levels" es la única clave que buildTOCCode efectivamente consulta.
	//
	// El valor: los niveles del índice estático (docxTOCEntriesToDepth),
	// para que Word, al actualizar el campo, liste lo mismo. Cada nivel de
	// título tiene su estilo, de Heading1 a Heading6 (renderHeading).
	levels := 1
	for _, e := range entries {
		levels = max(levels, min(e.Level, 6))
	}
	tocSwitches := map[string]string{
		"levels": fmt.Sprintf("1-%d", levels),
	}
	tocField := docx.NewTOCField(tocSwitches)

	// Resultado provisional del campo: las entradas, una por línea, hasta
	// que finishDOCXPackage las reparte en párrafos (ver arriba). Por
	// defecto el campo sigue sucio, así que Word ofrece actualizarlo al
	// abrir; con SkipFieldUpdateOnOpen no se marca y Word abre sin
	// preguntar; en ambos casos F9 o "Actualizar campo" lo reconstruyen.
	lines := make([]string, len(entries))
	for i, entry := range entries {
		lines[i] = entry.Title
	}
	if f, ok := tocField.(interface{ SetResult(string) }); ok {
		f.SetResult(strings.Join(lines, "\n"))
	}
	if !g.opts.SkipFieldUpdateOnOpen {
		if f, ok := tocField.(interface{ MarkDirty() }); ok {
			f.MarkDirty()
		}
	}
	if err := tocRun.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
		return fmt.Errorf("invalid font size: %w", err)
	}
	_ = tocRun.SetFont(domain.Font{Name: g.style.FontFamily})
	_ = tocRun.SetColor(g.parseColor(g.style.TOCLinkColor))

	if err := tocRun.AddField(tocField); err != nil {
		return err
	}
	g.tocEntries = entries
	g.logger.Info("DOCX", "📑 TOC field added - Word rebuilds it on open (or press F9)")

	g.tocBreakAfter = breakAfter
	if breakAfter {
		return nil
	}

	// Espacio después del TOC
	spacer, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := spacer.SetSpacingAfter(240); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}

	return nil
}

// sectionHeadingText antepone el número de sección cuando num > 0.
func sectionHeadingText(title string, num int) string {
	if num > 0 {
		return fmt.Sprintf("%d. %s", num, title)
	}
	return title
}

// renderSectionHeading escribe el encabezado de una sección como Heading1
// nativo de Word: es lo que lee el panel de navegación y el campo TOC.
// anchor es su id en el HTML, el destino de un link #anchor.
func (g *DOCXGenerator) renderSectionHeading(doc domain.Document, text, anchor string) error {
	p, err := g.renderHeadingParagraph(doc, text, anchor, g.style.H1Size, cssH1LineHeight, g.style.H1Bold, g.parseTwips(g.style.H1SpaceBefore), g.parseTwips(g.style.H1SpaceAfter))
	if err != nil {
		return err
	}
	return g.setH1Rule(p)
}

// setH1Rule pone bajo el h1 p la regla del tema (H1Rule), como el
// border-bottom de h1 en el CSS, con el aire de su padding-bottom. Va como
// formato del párrafo y no en el estilo Heading1, porque el título elevado
// al bloque de título también es Heading1 y en el HTML no lleva regla.
func (g *DOCXGenerator) setH1Rule(p domain.Paragraph) error {
	rule := g.style.H1Rule
	if rule.Sz <= 0 {
		return nil
	}
	b := domain.ParagraphBorders{Bottom: domain.BorderStyle{Style: rule.Style, Width: rule.Sz, Color: g.parseColor(rule.Color)}}
	// El w:between igual: dos h1 seguidos quedan en una caja y sin él el
	// primero perdería su regla.
	if err := g.setParagraphBorders(p, b, docxBorderFix{space: docxBorderSpace{"bottom": rule.SpacePt}, betweenLikeBottom: true}); err != nil {
		return fmt.Errorf("invalid heading rule: %w", err)
	}
	return nil
}

// renderHeadingParagraph es renderSectionHeading con el tamaño, la negrita y
// el espacio antes y después dados: el encabezado elevado al bloque de título
// lleva el tamaño y el peso del título.
func (g *DOCXGenerator) renderHeadingParagraph(doc domain.Document, text, anchor, size string, lineHeight float64, bold bool, before, after int) (domain.Paragraph, error) {
	p, err := doc.AddParagraph()
	if err != nil {
		return nil, err
	}
	g.recordHeadingAnchor(p, anchor)

	_ = p.SetStyle(domain.StyleIDHeading1)
	if err := p.SetSpacingBefore(before); err != nil {
		return nil, fmt.Errorf("invalid spacing before: %w", err)
	}
	if err := p.SetSpacingAfter(after); err != nil {
		return nil, fmt.Errorf("invalid spacing after: %w", err)
	}
	if err := g.setHeadingLineSpacing(p, lineHeight, size); err != nil {
		return nil, err
	}

	r, err := p.AddRun()
	if err != nil {
		return nil, err
	}
	_ = r.SetText(text)
	if err := r.SetSize(g.parseSize(size)); err != nil {
		return nil, fmt.Errorf("invalid font size: %w", err)
	}
	_ = r.SetColor(g.parseColor(g.style.H1Color))
	_ = r.SetFont(domain.Font{Name: g.style.HeadingFontFamily})
	_ = r.SetBold(bold)

	// TODO: Agregar bookmark para TOC
	return p, nil
}

// setHeadingLineSpacing da a un título el interlineado de su nivel en el CSS
// (lineHeight, en veces su tamaño size en medios puntos) como mínimo: sin
// esto heredaba el del cuerpo, que es más abierto.
func (g *DOCXGenerator) setHeadingLineSpacing(p domain.Paragraph, lineHeight float64, size string) error {
	pt := float64(g.parseSize(size)) / 2
	if pt <= 0 {
		return nil
	}
	if err := p.SetLineSpacing(domain.LineSpacing{Rule: domain.LineSpacingAtLeast, Value: docxLineTwips(lineHeight, pt)}); err != nil {
		return fmt.Errorf("invalid line spacing: %w", err)
	}
	return nil
}

// renderSection renderiza una sección del documento (H1 + elementos). title
// y num vienen ya resueltos por el caller (ast.ContentBlock.SectionTitle +
// el contador de sectionNum de Generate) en vez de leer section.Title
// directamente: eso es lo que hace que un ContentBlock de preámbulo (Title
// vacío, Heading poblado — ver SectionTitle) también reciba su encabezado,
// igual que ya hacían los generadores HTML y Markdown; num == 0 significa
// "sin numerar" (numbering deshabilitado, o el encabezado es el título del
// documento, ver renderer.NumberedSections).
func (g *DOCXGenerator) renderSection(doc domain.Document, section *ast.ContentBlock, title string, num int, anchor string, last bool) error {
	// Título de la sección (H1)
	if title != "" {
		// El ancla es la del HTML (renderer.DocumentSectionAnchors).
		if err := g.renderSectionHeading(doc, sectionHeadingText(title, num), anchor); err != nil {
			return err
		}
	}

	// Renderizar elementos de la sección
	for _, elem := range section.Elements {
		if err := g.renderElement(doc, elem); err != nil {
			return err
		}
	}

	// Espacio entre secciones. Después de la última no hace falta, y un
	// párrafo vacío al final, cuando la página ya va llena (una figura que
	// ocupa todo el alto), abría una página en blanco al final del documento.
	if last {
		return nil
	}
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	g.blockSpacers[p] = true

	return nil
}

// renderElement dispatcher para diferentes tipos de elementos
func (g *DOCXGenerator) renderElement(doc domain.Document, elem ast.Element) error {
	// La línea del elemento acompaña a lo que quede como marcador de no
	// disponible; un grid o un bloque especial vuelve a pasar por acá con
	// cada hijo, así que gana el más interno.
	prevLine := g.renderLine
	g.renderLine = elem.GetPosition().Line
	defer func() { g.renderLine = prevLine }()
	// Las {{variables}} de la prosa, sustituidas como en el HTML (ver
	// docx_variables.go). Si un texto es un párrafo o un encabezado lo dice
	// la fuente sin sustituir: un valor "## x" no vuelve encabezado un
	// párrafo.
	if text, ok := elem.(*ast.TextElement); ok && text.Level == 0 && !text.IsRawHTML && !docxTextIsHeading(text.Content) {
		return g.renderParagraph(doc, g.textWithVariables(text).Content)
	}
	elem = g.withVariables(elem)
	switch e := elem.(type) {
	case *ast.HeadingElement:
		// Ver markdown.go: Generate ya baja los encabezados tipados a su forma
		// legada, que el DOCX escribe como encabezado nativo de Word.
		return g.renderText(doc, g.textWithVariables(renderer.LegacyHeadingElement(e)))
	case *ast.TextElement:
		return g.renderText(doc, e)
	case *ast.PointsElement:
		return g.renderPoints(doc, e)
	case *ast.CodeElement:
		return g.renderCode(doc, e)
	case *ast.TableElement:
		return g.withLabelAnchor(doc, e.Label, e.Number, func() error { return g.renderTable(doc, e) })
	case *ast.ImageElement:
		return g.withLabelAnchor(doc, e.Label, e.Number, func() error { return g.renderImage(doc, e) })
	case *ast.MediaElement:
		return g.renderMedia(doc, e)
	case *ast.MermaidElement:
		return g.renderMermaid(doc, e)
	case *ast.ChartElement:
		return g.renderChart(doc, e)
	case *ast.MapElement:
		return g.renderMap(doc, e)
	case *ast.QuoteElement:
		return g.renderQuote(doc, e)
	case *ast.ChecklistElement:
		return g.renderChecklist(doc, e)
	case *ast.QuizElement:
		return g.renderQuiz(doc, e)
	case *ast.PollElement:
		return g.renderPoll(doc, e)
	case *ast.MetricElement:
		return g.renderMetric(doc, e)
	case *ast.SpecialBlockElement:
		return g.renderSpecialBlock(doc, e)
	case *ast.CodeGroupElement:
		return g.renderCodeGroup(doc, e)
	case *ast.PlantUMLElement:
		return g.renderPlantUML(doc, e)
	case *ast.GridElement:
		return g.renderGrid(doc, e)
	case *ast.MathElement:
		return g.withLabelAnchor(doc, e.Label, e.Number, func() error { return g.renderMath(doc, e) })
	case *ast.DirectiveNode:
		// Same rationale as markdown.go's case: a directive (@notes,
		// @timer, …) is slidelang presenter-notes metadata with no
		// document equivalent, so its content is not rendered — but the
		// warning names it instead of falling through to the generic
		// "Unknown element type", which would misleadingly imply the type
		// itself is unrecognized.
		g.logger.Warn("DOCX: la directiva @%s (%s) no tiene efecto en un documento y se omite; usá un blockquote si querés que su contenido se vea",
			e.Name, g.opts.where("línea", e.GetPosition().Line))
		return nil
	default:
		g.logger.Warn("DOCX: Unknown element type: %T", elem)
		return nil
	}
}

// renderText renderiza texto/párrafos/headings
// headingHTMLPattern extrae el texto interno de un <hN id="...">texto</hN>
// ya renderizado — usado solo cuando Level (issue #22) YA nos dijo qué
// nivel es; a diferencia del bloque de regexes de abajo, esto no ADIVINA el
// nivel probando h2/h3/h4 en secuencia, solo despoja el wrapper del payload
// cuyo nivel ya conocemos. `\s*$` en vez de `$` a secas: los seis regexes
// que reemplaza más abajo no tenían ningún anchor final, y una versión
// anclada con `$` no toleraba contenido/espacio colgante después del
// `</hN>` (p. ej. un salto de línea), lo que hacía que no matcheara nada y
// se renderizara la marca cruda como texto del heading. Pero un `$` sin
// `\s*` delante tampoco sirve: sin ÉL, Content que combina un heading con
// contenido real después (`<h2>Título</h2><p>Contenido importante</p>`,
// alcanzable vía un --filter externo o un TextElement mal formado) SÍ
// matchea igual — el heading matchea como prefijo del string y el resto
// de Content (el párrafo) se pierde en silencio, sin ni siquiera quedar
// como texto crudo. `\s*$` exige que después del cierre solo quede
// whitespace: tolera el salto de línea colgante (el caso real que este
// pattern debe cubrir) pero rechaza contenido genuino, que entonces cae
// al fallback de "texto crudo" (visible, no perdido).
var headingHTMLPattern = regexp.MustCompile(`^<h[0-9]+[^>]*>(.+?)</h[0-9]+>\s*$`)

// markdownHeadingPattern despoja un prefijo Markdown `#`..`######` — el
// sibling de headingHTMLPattern para Content que llegó como Markdown crudo
// en vez de HTML ya renderizado (un AST externo vía --filter, o un
// TextElement cuyo Level se pobló antes de que corriera la normalización
// HTML). `\s*$`, misma razón que headingHTMLPattern: `.` no matchea `\n`
// en Go regexp, así que un Content de dos líneas ("## Título\nContenido")
// ya paraba de capturar en el salto de línea sin necesidad del anchor —
// pero sin `\s*$` esa segunda línea igual se perdía en silencio (el
// código solo usa el grupo capturado, descarta el resto de Content). Con
// `\s*$`, ese caso deja de matchear del todo y cae al fallback de texto
// crudo en vez de perder la línea.
var markdownHeadingPattern = regexp.MustCompile(`^#{1,6}\s+(.+?)\s*$`)

// headingIDPattern extrae el id="..." de un <hN id="...">...</hN> ya
// renderizado, cuando existe — usado por el generador de Markdown para
// preservar el anchor explícito (ver markdown.go).
var headingIDPattern = regexp.MustCompile(`^<h[0-9]+[^>]*\bid="([^"]*)"`)

func (g *DOCXGenerator) renderText(doc domain.Document, elem *ast.TextElement) error {
	content := elem.Content

	// Level (issue #22) es la fuente de verdad cuando está poblado — evita
	// el acoplamiento frágil de re-derivar el NIVEL re-parseando el <hN> ya
	// renderizado, que es justo lo que Level se agregó para eliminar (ver
	// core/ast/nodes.go). Level == 0 cubre DOS casos legítimos, no solo
	// "dato faltante": un TextElement que simplemente no es un heading
	// declarado (un párrafo normal — la inmensa mayoría), y un AST que
	// llegó sin Level (un --filter externo, un JSON viejo). Los regexes de
	// abajo siguen siendo el camino real para ESE segundo caso — no un
	// fallback deprecado a borrar: si se eliminan, todo heading de un AST
	// sin Level se degrada a párrafo en silencio.
	if elem.Level > 0 {
		text := content
		if inner, ok := g.headingInner[elem]; ok {
			text = inner
		} else if m := headingHTMLPattern.FindStringSubmatch(content); m != nil {
			text = m[1]
		} else if m := markdownHeadingPattern.FindStringSubmatch(content); m != nil {
			text = m[1]
		}
		return g.renderHeadingWithImageAlts(doc, text, elem.Level, g.headingImageAlts(elem, text), headingAnchorFor(content, text))
	}

	// Detectar headings HTML (del FlexParser, para un AST sin Level)
	if h2HTMLMatch := regexp.MustCompile(`^<h2[^>]*>(.+?)</h2>`).FindStringSubmatch(content); h2HTMLMatch != nil {
		return g.renderHeading(doc, h2HTMLMatch[1], 2, headingAnchorFor(content, h2HTMLMatch[1]))
	}
	if h3HTMLMatch := regexp.MustCompile(`^<h3[^>]*>(.+?)</h3>`).FindStringSubmatch(content); h3HTMLMatch != nil {
		return g.renderHeading(doc, h3HTMLMatch[1], 3, headingAnchorFor(content, h3HTMLMatch[1]))
	}
	if h4HTMLMatch := regexp.MustCompile(`^<h4[^>]*>(.+?)</h4>`).FindStringSubmatch(content); h4HTMLMatch != nil {
		return g.renderHeading(doc, h4HTMLMatch[1], 4, headingAnchorFor(content, h4HTMLMatch[1]))
	}

	// Detectar headings Markdown (##)
	if h2Match := regexp.MustCompile(`^## (.+)`).FindStringSubmatch(content); h2Match != nil {
		return g.renderHeading(doc, h2Match[1], 2, headingAnchorFor(content, h2Match[1]))
	}
	if h3Match := regexp.MustCompile(`^### (.+)`).FindStringSubmatch(content); h3Match != nil {
		return g.renderHeading(doc, h3Match[1], 3, headingAnchorFor(content, h3Match[1]))
	}
	if h4Match := regexp.MustCompile(`^#### (.+)`).FindStringSubmatch(content); h4Match != nil {
		return g.renderHeading(doc, h4Match[1], 4, headingAnchorFor(content, h4Match[1]))
	}

	// Párrafo normal
	return g.renderParagraph(doc, content)
}

// renderHeading renderiza un encabezado H2/H3/H4; anchor es su id en el
// HTML.
func (g *DOCXGenerator) renderHeading(doc domain.Document, text string, level int, anchor string) error {
	return g.renderHeadingWithImageAlts(doc, text, level, nil, anchor)
}

// headingImageAlts son los alt de las imágenes del encabezado elem tal como
// los escribe el HTML, en orden, para el marcador de imagen no disponible.
// Salen de la fuente del encabezado (HeadingSource) con docxInlineImageAlt,
// la misma regla que una imagen de párrafo: text es el HTML del encabezado
// que recorre renderHeadingInline, y ahí un code span del alt ya perdió sus
// backticks, así que sustituir sobre ese alt cambiaba un `{{w}}` literal por
// su valor. Sin fuente, con una fuente que ya no es la de Content (un
// --filter externo) o si no salen las mismas imágenes que en text, devuelve
// nil y el marcador usa el alt de text tal cual.
func (g *DOCXGenerator) headingImageAlts(elem *ast.TextElement, text string) []string {
	source := elem.HeadingSource
	if source == "" || !strings.Contains(text, "<img") ||
		(elem.Content != elem.HeadingContent && elem.Content != renderer.HeadingHTML(elem.Level, source, elem.HeadingAnchor)) {
		return nil
	}
	// Un "![" dentro de un code span es código, no una imagen.
	masked := []byte(source)
	for _, sp := range markdownCodeSpans(source) {
		for i := sp[0]; i < sp[1]; i++ {
			masked[i] = 'x'
		}
	}
	var alts []string
	next := docxScanInlineImages(string(masked))
	for pos := 0; pos < len(masked); {
		loc := next(pos)
		if loc == nil {
			break
		}
		alts = append(alts, g.docxInlineImageAlt(source[loc[2]:loc[3]]))
		pos = loc[1]
	}
	if len(alts) != len(docxHeadingImgTag.FindAllStringIndex(text, -1)) {
		return nil
	}
	return alts
}

// docxHeadingImgTag es una etiqueta <img ...> del HTML de un encabezado.
var docxHeadingImgTag = regexp.MustCompile(`<img\b[^>]*>`)

// renderHeadingWithImageAlts es renderHeading con los alt que el HTML da a
// las imágenes del encabezado (headingImageAlts), o nil sin ellos.
func (g *DOCXGenerator) renderHeadingWithImageAlts(doc domain.Document, text string, level int, imageAlts []string, anchor string) error {
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	g.recordHeadingAnchor(p, anchor)

	var styleID string
	var size, color string
	var bold bool
	var spaceBefore, spaceAfter string
	lineHeight := cssH4LineHeight // h4, y los niveles 5 y 6 con su estilo

	switch level {
	case 1:
		// H1 nunca llegaba acá vía los regexes de arriba (que solo
		// intentaban h2/h3/h4) aunque docx_styles.go define H1Size/H1Color/
		// etc. en los 4 temas — datos poblados y nunca usados. Level (issue
		// #22) sí puede traer un 1 real (un TextElement con un único `#`
		// fuera del título de sección), así que ahora se usa.
		styleID = string(domain.StyleIDHeading1)
		size = g.style.H1Size
		lineHeight = cssH1LineHeight
		color = g.style.H1Color
		bold = g.style.H1Bold
		spaceBefore = g.style.H1SpaceBefore
		spaceAfter = g.style.H1SpaceAfter
	case 2:
		styleID = string(domain.StyleIDHeading2)
		size = g.style.H2Size
		lineHeight = cssH2LineHeight
		color = g.style.H2Color
		bold = g.style.H2Bold
		spaceBefore = g.style.H2SpaceBefore
		spaceAfter = g.style.H2SpaceAfter
	case 3:
		styleID = string(domain.StyleIDHeading3)
		size = g.style.H3Size
		lineHeight = cssH3LineHeight
		color = g.style.H3Color
		bold = g.style.H3Bold
		spaceBefore = g.style.H3SpaceBefore
		spaceAfter = g.style.H3SpaceAfter
	case 4:
		styleID = string(domain.StyleIDHeading4)
		size = g.style.H4Size
		color = g.style.H4Color
		bold = g.style.H4Bold
		spaceBefore = g.style.H4SpaceBefore
		spaceAfter = g.style.H4SpaceAfter
	default:
		// level 5/6 (Level tope en 6, ver document_flex.go's parseSubsectionHeader):
		// docx_styles.go no define un H5/H6 propio en ningún tema, así que
		// llevan el formato de H4 (el más profundo definido), pero con su
		// propio estilo, Heading5 o Heading6 (niveles de esquema 4 y 5): el
		// índice y el panel de navegación de Word los ponen debajo de un h4.
		styleID = string(domain.StyleIDHeading5)
		if level >= 6 {
			styleID = string(domain.StyleIDHeading6)
		}
		size = g.style.H4Size
		color = g.style.H4Color
		bold = g.style.H4Bold
		spaceBefore = g.style.H4SpaceBefore
		spaceAfter = g.style.H4SpaceAfter
	}

	_ = p.SetStyle(styleID)
	if err := p.SetSpacingBefore(g.parseTwips(spaceBefore)); err != nil {
		return fmt.Errorf("invalid spacing before: %w", err)
	}
	if err := p.SetSpacingAfter(g.parseTwips(spaceAfter)); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	if err := g.setHeadingLineSpacing(p, lineHeight, size); err != nil {
		return err
	}

	if err := g.renderHeadingInline(p, text, imageAlts, size, color, bold); err != nil {
		return err
	}
	if level == 1 {
		if err := g.setH1Rule(p); err != nil {
			return err
		}
	}

	// TODO: Agregar bookmark

	return nil
}

// docxHeadingTagPattern matches every open/close tag core's inline pipeline
// can emit for a single line — <strong>, <em>, <code>, <span lang="xx">, and
// (as a catch-all so this parses as MARKUP rather than falling through to
// literal text) any other tag the pipeline's other single-line passes can
// also produce for a heading (<mark>, <del>, <span class="...">,
// <a href="...">). Issue #63 code review finding #1: text is already-
// rendered HTML by the time a heading reaches the DOCX generator
// (parser.parseSubsectionHeader runs the full inline pipeline at parse
// time), so renderInlineMarkdown (which expects unrendered markdown SOURCE)
// cannot be reused here.
var docxHeadingTagPattern = regexp.MustCompile(`<(/?)(strong|em|code|mark|del|a|span|u|sub|sup|kbd|small|img)([^>]*)>`)

// docxHeadingImgAttr lee src, alt y title del <img> que el pipeline inline
// deja en el HTML de un encabezado (`## Título ![a](a.png)`).
var docxHeadingImgAttr = regexp.MustCompile(`\b(src|alt|title)="([^"]*)"`)

// renderHeadingImage inserta en p la imagen de un <img> de encabezado (attrs
// es el resto de la etiqueta), con el mismo confinamiento y la misma medida
// que una imagen inline de un párrafo. Una remota, faltante o fuera de la raíz
// deja su alt (o el marcador de imagen no disponible). htmlAlt, si no es nil,
// es el alt que el HTML le da (headingImageAlts) y va en el marcador.
func (g *DOCXGenerator) renderHeadingImage(p domain.Paragraph, attrs string, htmlAlt *string, size, color string) error {
	var src, alt, title string
	for _, m := range docxHeadingImgAttr.FindAllStringSubmatch(attrs, -1) {
		switch m[1] {
		case "src":
			src = renderer.UnescapeHTML(m[2])
		case "alt":
			alt = renderer.UnescapeHTML(m[2])
		default:
			title = renderer.UnescapeHTML(m[2])
		}
	}
	text := alt
	if path, local := docxLocalImageSource(src); local {
		if insert, imgSize, ok := g.prepareLocalImage(path, 0, false); ok {
			imgSize = capImageWidth(imgSize, g.inlineImageMaxWidthIn)
			if img, err := p.AddImageWithSize(insert, imgSize); err == nil {
				setDOCXImageDescription(img, firstNonBlank(alt, title))
				return nil
			}
		}
		markerAlt := alt
		if htmlAlt != nil {
			markerAlt = *htmlAlt
		}
		text = g.docxImageUnavailableText(markerAlt, path)
	} else if strings.TrimSpace(src) != "" {
		// Una imagen remota no se descarga: queda su alt.
		g.recordUnavailable(docxUnavailableImage, src)
	}
	if text == "" {
		return nil
	}
	r, err := p.AddRun()
	if err != nil {
		return err
	}
	_ = r.SetText(text)
	if err := r.SetSize(g.parseSize(size)); err != nil {
		return fmt.Errorf("invalid font size: %w", err)
	}
	_ = r.SetColor(g.parseColor(color))
	_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
	return nil
}

// docxHeadingSpanLangAttr extracts lang="xx" from a <span ...> open tag's
// attribute string.
var docxHeadingSpanLangAttr = regexp.MustCompile(`\blang="([^"]*)"`)

// renderHeadingInline parses html into one or more domain.Run, applying
// size/color/baseBold to every run plus bold/italic/code/language for
// whichever of the recognized tags (see docxHeadingTagPattern) each run of
// text is nested inside, and strike for <del>. mark/a and a <span> with no lang attribute
// (e.g. a class-styled span) are recognized as markup — so their contents
// don't show up as literal "<tag>" text (finding #1's original bug) — but
// carry no DOCX formatting of their own: out of scope for this fix, their
// text renders with whatever formatting is already active around them.
//
// Assumes well-nested tags, same posture as the rest of this codebase
// today: core's own inline pipeline has a separate, tracked cross-nesting
// defect (issue #63 code review findings #7/#8, fixed in its own PR) that
// this function does not attempt to work around.
//
// html with no recognized tags at all (e.g. raw Markdown source reaching
// here via the Level-less/markdownHeadingPattern fallback in renderText,
// an AST from an external filter) degrades to exactly one run with the
// literal string — identical to this function's pre-#1-fix behavior, so
// routing that path through here too is not a regression.
func (g *DOCXGenerator) renderHeadingInline(p domain.Paragraph, html string, imageAlts []string, size, color string, baseBold bool) error {
	type activeState struct {
		bold, italic, code, underline bool
		strike                        bool
		lang                          string
	}
	stack := []activeState{{bold: baseBold}}

	emit := func(text string) error {
		if text == "" {
			return nil
		}
		top := stack[len(stack)-1]
		r, err := p.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(renderer.UnescapeHTML(text))
		if err := r.SetSize(g.parseSize(size)); err != nil {
			return fmt.Errorf("invalid font size: %w", err)
		}
		_ = r.SetColor(g.parseColor(color))
		_ = r.SetFont(domain.Font{Name: g.style.HeadingFontFamily})
		if top.bold {
			_ = r.SetBold(true)
		}
		if top.italic {
			_ = r.SetItalic(true)
		}
		if top.code {
			_ = r.SetFont(domain.Font{Name: g.style.CodeFontFamily})
		}
		if top.underline {
			_ = r.SetUnderline(domain.UnderlineStyle(1))
		}
		if top.strike {
			_ = r.SetStrike(true)
		}
		if top.lang != "" && a11y.IsValidLangTag(top.lang) {
			if err := r.SetLanguage(&domain.Language{Val: top.lang}); err != nil {
				return err
			}
		}
		return nil
	}

	pos, image := 0, 0
	for pos < len(html) {
		loc := docxHeadingTagPattern.FindStringSubmatchIndex(html[pos:])
		if loc == nil {
			if err := emit(html[pos:]); err != nil {
				return err
			}
			break
		}
		tagStart, tagEnd := pos+loc[0], pos+loc[1]
		if tagStart > pos {
			if err := emit(html[pos:tagStart]); err != nil {
				return err
			}
		}
		closing := html[pos+loc[2]:pos+loc[3]] == "/"
		tagName := html[pos+loc[4] : pos+loc[5]]
		attrs := html[pos+loc[6] : pos+loc[7]]

		if tagName == "img" {
			// Una imagen del encabezado (también dentro de un enlace) se
			// inserta como en un párrafo; antes salía el <img> literal.
			var htmlAlt *string
			if image < len(imageAlts) {
				htmlAlt = &imageAlts[image]
			}
			image++
			if err := g.renderHeadingImage(p, attrs, htmlAlt, size, color); err != nil {
				return err
			}
		} else if closing {
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		} else {
			next := stack[len(stack)-1] // hereda el estado activo
			switch tagName {
			case "strong":
				next.bold = true
			case "em":
				next.italic = true
			case "code", "kbd":
				// kbd es una tecla: la fuente monoespaciada es lo más cercano
				// que DOCX ofrece, y es lo mismo que hace el HTML.
				next.code = true
			case "u":
				next.underline = true
			case "del":
				next.strike = true
			case "sub", "sup", "small":
				// Reconocidos como MARKUP para que su contenido no salga con
				// las tags literales, pero sin formato propio: la librería de
				// DOCX (docxgo v2.12.0) no expone vertAlign, así que subíndice
				// y superíndice no se pueden representar. El texto se conserva;
				// lo que se pierde es la posición.
			case "span":
				if m := docxHeadingSpanLangAttr.FindStringSubmatch(attrs); m != nil {
					next.lang = m[1]
				}
			}
			stack = append(stack, next)
		}
		pos = tagEnd
	}

	return nil
}

// docxStripHeadingMarkup reduces a heading source string — which may still
// contain markup emitted by core's inline pipeline (<span lang="xx">,
// <strong>, <em>, <code>, ...) — to plain text, for the two uses that can't
// render markup: the static TOC entry (renderTOC only writes plain text
// runs, see entryRun.SetText below) and sanitizeBookmarkID's ASCII
// allowlist. Issue #63 code review finding #1: before this, a lang span in
// a heading corrupted the bookmark ID into "Hola_spanlangfrmondespan"
// instead of "Hola_monde" (bookmarkIDDisallowedChars strips the markup's
// punctuation but not the tag names/attribute values it leaves behind).
func docxStripHeadingMarkup(s string) string {
	s = docxHeadingTagPattern.ReplaceAllString(s, "")
	return renderer.UnescapeHTML(s)
}

// renderParagraph renderiza un párrafo normal con markdown inline
func (g *DOCXGenerator) renderParagraph(doc domain.Document, content string) error {
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter)); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}

	return g.renderInlineMarkdown(p, content)
}

// renderInlineMarkdown procesa markdown inline (**bold**, *italic*, ~~strike~~,
// `code`, [links])
func (g *DOCXGenerator) renderInlineMarkdown(p domain.Paragraph, content string) error {
	return g.renderInlineSource(p, content, nil)
}

// renderInlineSource es renderInlineMarkdown con postRun sobre cada run. Es la
// entrada para un texto fuente: marca sus tachados una sola vez (ver
// docxMarkStrike) antes de partirlo.
func (g *DOCXGenerator) renderInlineSource(p domain.Paragraph, content string, postRun func(r domain.Run) error) error {
	return g.walkDocxInlinePatterns(p, docxMarkStrike(content), g.docxInlinePatterns(), postRun)
}

// docxInlinePattern es un par regex+apply del parser de markdown inline del
// DOCX generator. apply recibe el paragraph (no un run ya creado — issue
// #63 code review finding #2: el patrón de idioma puede necesitar producir
// MÁS de un run, uno por cada tramo de negrita/cursiva/código dentro del
// span, así que cada apply crea sus propios runs), el texto interno (grupo
// de captura 1), el segundo grupo de captura si el patrón lo tiene (hoy
// solo el de idioma; el resto lo ignora), el texto completo matcheado (con
// delimitadores — el patrón de idioma lo usa para degradar a texto literal
// cuando el tag no valida, finding #5), y postRun: un hook opcional que
// corre sobre cada run creado — el patrón de idioma lo usa para propagar
// SetLanguage a cada run que produzca su recursión sobre el texto interno.
//
// scan, cuando no es nil, reemplaza a regex para ubicar el match: recibe el
// texto completo que recorre el walker y devuelve una función que da el
// primer match que empieza en from o después, en índices absolutos con la
// misma forma que regexp.FindStringSubmatchIndex (nil si no hay). Existe
// para los patterns que un regex no puede describir: el de links necesita
// leer el destino hasta el ")" que balancea los paréntesis abiertos adentro.
// La función se llama con from creciente, y puede (debe) aprovecharlo para
// no recorrer el texto más de una vez.
//
// emphasis marca la negrita y la cursiva: su regex se busca sobre el texto
// con los destinos y títulos de imágenes y enlaces tapados (ver
// docxMaskLinkDestinations), que el walker arma una vez por texto.
type docxInlinePattern struct {
	regex    *regexp.Regexp
	scan     func(content string) func(from int) []int
	emphasis bool
	apply    func(p domain.Paragraph, text string, extra string, matchedText string, postRun func(r domain.Run) error) error
}

// matcher devuelve la búsqueda del pattern sobre content (ver scan); masked
// es content con los destinos tapados, del mismo largo.
func (pt *docxInlinePattern) matcher(content, masked string) func(from int) []int {
	if pt.scan != nil {
		return pt.scan(content)
	}
	hay := content
	if pt.emphasis {
		hay = masked
	}
	return func(from int) []int {
		loc := pt.regex.FindStringSubmatchIndex(hay[from:])
		for i := range loc {
			if loc[i] >= 0 {
				loc[i] += from
			}
		}
		return loc
	}
}

// docxSimpleRunApply factoriza el patrón de los patterns "de un solo run"
// (hoy solo code; bold/italic recursan con docxEmphasisRunApply y link usa
// docxApplyLink porque su estilo depende del destino): crear un run,
// aplicarle style, y propagar postRun si esta llamada viene de una
// recursión (finding #2).
func docxSimpleRunApply(style func(r domain.Run) error) func(p domain.Paragraph, text string, extra string, matchedText string, postRun func(r domain.Run) error) error {
	return func(p domain.Paragraph, text string, _ string, _ string, postRun func(r domain.Run) error) error {
		r, err := p.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(docxStrikeMarkRestorer.Replace(text))
		if err := style(r); err != nil {
			return err
		}
		if postRun != nil {
			return postRun(r)
		}
		return nil
	}
}

// docxEmphasisRunApply es docxSimpleRunApply para los patterns que SÍ pueden
// llevar un token de span adentro: `**[Ctrl]{.kbd}**` y `*[x]{.underline}*`.
//
// Sin esto la composición funcionaba en una sola dirección. `[**Ctrl**]{.kbd}`
// —token afuera— quedó resuelto al hacer que el token recursara por
// code/bold/italic; pero `**[Ctrl]{.kbd}**` —énfasis afuera— matchea primero el
// patrón de negrita, cuyo apply escribía el interior con un SetText crudo, así
// que el token salía LITERAL al .docx. La asimetría estaba anotada en el
// comentario del pattern y no cubierta por ningún test.
//
// Recursa por docxEmphasisInnerPatterns(): TODO lo que puede vivir adentro de
// un énfasis. Cada vez que dejé un pattern afuera de esa lista reprodujo la
// misma fuga —el delimitador saliendo literal al .docx mientras el HTML del
// mismo documento sí componía—, así que la lista se nombra completa en un solo
// lugar en vez de enumerarse acá.
//
// La recursión termina por el mismo argumento de siempre: el interior es
// estrictamente más corto que el match en cada nivel —la negrita se lleva los
// cuatro asteriscos, el token los corchetes y las llaves.
// docxEmphasisInnerPatterns es lo que puede aparecer adentro de un `**…**` o un
// `*…*`: tachado, token de span, idioma, código, imagen y link. Es el set completo
// menos los propios bold/italic, que ya matchearon afuera.
//
// La lista se fue armando a los tropezones, y cada omisión costó una ronda:
// primero solo el token (`**[bonjour]{lang=fr}**` salía literal), después el
// idioma (`**`codigo`**` y `**[texto](url)**` seguían derramando los
// delimitadores). En los tres casos el HTML del mismo documento sí componía
// —`<strong><code>codigo</code></strong>`—, así que el .docx contradecía a la
// página. Por eso ahora es una lista con nombre y no un slice armado en el
// lugar de uso: agregar un pattern inline nuevo obliga a mirar acá.
//
// Meter `code` acá NO afloja la regla de que un token adentro de código queda
// literal: el apply del pattern de código escribe su contenido con un SetText,
// sin recursión, así que `**`[c]{.success}`**` sigue mostrando el token tal
// cual. Lo único que habilita es que un código o un link VÁLIDOS puedan estar
// adentro de negrita o cursiva.
//
// La recursión termina por el argumento de siempre: el interior es
// estrictamente más corto que el match en cada nivel.
func (g *DOCXGenerator) docxEmphasisInnerPatterns() []docxInlinePattern {
	return []docxInlinePattern{
		g.docxStrikePattern(),
		g.docxSpanTokenPattern(),
		g.docxLangPattern(),
		g.docxCodePattern(),
		g.docxImagePattern(),
		g.docxLinkPattern(),
	}
}

func (g *DOCXGenerator) docxEmphasisRunApply(style func(r domain.Run) error) func(p domain.Paragraph, text string, extra string, matchedText string, postRun func(r domain.Run) error) error {
	return func(p domain.Paragraph, text string, _ string, _ string, postRun func(r domain.Run) error) error {
		stamp := func(r domain.Run) error {
			if err := style(r); err != nil {
				return err
			}
			if postRun != nil {
				return postRun(r)
			}
			return nil
		}
		return g.walkDocxInlinePatterns(p, text, g.docxEmphasisInnerPatterns(), stamp)
	}
}

// docxCodePattern, docxBoldPattern, docxItalicPattern, docxLinkPattern,
// docxLangPattern construyen cada uno de los 5 patterns por separado (issue
// #63 code review advisor follow-up on finding #2): docxInlinePatterns() y
// docxLangInnerPatterns() antes compartían este set via un slice de índice
// posicional ([:3]) — un invariante de ORDEN implícito y no verificado por
// ningún test; reordenar o insertar un pattern en docxInlinePatterns()
// habría hecho que la recursión de docxLangInnerPatterns() empezara a
// matchear links o lang-dentro-de-lang en silencio. Nombrarlos hace que
// docxLangInnerPatterns() elija por identidad, no por posición.

func (g *DOCXGenerator) docxCodePattern() docxInlinePattern {
	return docxInlinePattern{
		// `code` - código inline, emparejado como en el HTML
		// (markdownCodeSpans).
		scan: docxScanCodeSpans,
		apply: docxSimpleRunApply(func(r domain.Run) error {
			if err := r.SetSize(g.parseSize(g.style.FontSizeCode)); err != nil {
				return err
			}
			_ = r.SetColor(g.parseColor(g.style.CodeInlineColor))
			_ = r.SetFont(domain.Font{Name: g.style.CodeFontFamily})
			return nil
		}),
	}
}

// docxMaskLinkDestinations es maskLinkDestinations con los code spans del
// DOCX (markdownCodeSpans): lo que la negrita y la cursiva no pueden ver. En el HTML
// el destino y el título son literales, como en CommonMark, y el walker se
// queda con el match que empieza primero: sin esto, en `*x ![a](a*b.png) y*`
// ganaba la cursiva `*x ![a](a*` y la imagen salía como Markdown partido.
func docxMaskLinkDestinations(s string) string {
	return maskLinkDestinations(s, markdownCodeSpans)
}

// docxScanCodeSpans es el scan del patrón de código: el primer code span de
// content (markdownCodeSpans) que empieza en from o después, con el grupo 1
// en su contenido.
func docxScanCodeSpans(content string) func(from int) []int {
	spans := markdownCodeSpans(content)
	k := 0
	return func(from int) []int {
		if k > 0 && spans[k-1][0] >= from {
			k = 0
		}
		for k < len(spans) && spans[k][0] < from {
			k++
		}
		if k == len(spans) {
			return nil
		}
		a, b := codeSpanContentBounds(content, spans[k][0], spans[k][1])
		return []int{spans[k][0], spans[k][1], a, b}
	}
}

func (g *DOCXGenerator) docxBoldPattern() docxInlinePattern {
	return docxInlinePattern{
		// **bold** - negrita
		// Misma regla que core (inlineOpenEdgeNoStar en
		// core/renderer/sanitizer.go): abre solo si lo sigue algo que no es
		// espacio, separador de Unicode ni "*"; al cerrar no se exige nada.
		// Ver TestDOCXInline_MatchesCoreDelimiterTable.
		regex:    regexp.MustCompile(`\*\*([^*\s\p{Zs}][^*]*)\*\*`),
		emphasis: true,
		// El estilo SOLO agrega: tamaño, color y fuente base ya los pone
		// walkDocxInlinePatterns en el run de relleno, y volver a ponerlos acá
		// le pisaría la Consolas a un `[x]{.kbd}` anidado. Es la misma trampa
		// que del lado del token, en la dirección contraria —medido:
		// `**[Ctrl]{.kbd}**` salía en negrita pero con la fuente del cuerpo.
		apply: g.docxEmphasisRunApply(func(r domain.Run) error {
			_ = r.SetBold(true)
			return nil
		}),
	}
}

func (g *DOCXGenerator) docxItalicPattern() docxInlinePattern {
	return docxInlinePattern{
		// *italic* - cursiva
		// Misma regla de apertura que la negrita, de arriba.
		regex:    regexp.MustCompile(`\*([^*\s\p{Zs}][^*]*)\*`),
		emphasis: true,
		// El estilo SOLO agrega: tamaño, color y fuente base ya los pone
		// walkDocxInlinePatterns en el run de relleno, y volver a ponerlos acá
		// le pisaría la Consolas a un `[x]{.kbd}` anidado. Es la misma trampa
		// que del lado del token, en la dirección contraria —medido:
		// `**[Ctrl]{.kbd}**` salía en negrita pero con la fuente del cuerpo.
		apply: g.docxEmphasisRunApply(func(r domain.Run) error {
			_ = r.SetItalic(true)
			return nil
		}),
	}
}

func (g *DOCXGenerator) docxLinkPattern() docxInlinePattern {
	return docxInlinePattern{
		// [text](url) - links. El destino se lee con el mismo escáner que
		// el renderer HTML (renderer.FindInlineLinkIndex): termina en el ")"
		// que balancea los paréntesis abiertos adentro. Con el regex local
		// `\(([^)]+)\)` el destino se cortaba en el primer ")", así que
		// [Wiki](https://es.wikipedia.org/wiki/Foo_(bar)) y
		// [x](javascript:alert(1)) dejaban un ")" suelto en el .docx que el
		// HTML del mismo documento no tiene. Un destino sin cierre
		// balanceado no es un link y queda literal, igual que en HTML.
		scan:  docxScanInlineLinks,
		apply: g.docxApplyLink,
	}
}

// docxScanInlineLinks busca los links de content con las imágenes inline
// enmascaradas: es renderer.FindInlineLinkIndex (con el linkScanner local,
// que lee lo mismo) sobre el texto con cada imagen reemplazada por relleno
// del mismo largo, sin corchetes ni paréntesis. El HTML resuelve las imágenes
// en una pasada ANTES que los links, así que una imagen es atómica para el
// link: en [![alt](img.png)](url) la etiqueta es la imagen entera y el
// destino es url. Sin esa pasada, el patrón de link tomaba "![alt" como
// etiqueta e "img.png" como destino, y el destino de afuera quedaba como
// texto en el .docx.
//
// Las imágenes se enmascaran una vez, desde el principio de content, como en
// el HTML. Antes se enmascaraban en cada paso del walker desde la posición
// actual, recorriendo todo lo que quedaba (cuadrático con muchos tramos en un
// párrafo). Las imágenes se buscan con los code spans tapados
// (markdownCodeSpans, el mismo emparejamiento que el HTML y que el patrón de
// código del walker), como en maskLinkDestinations y en el HTML:
// en "`![` abre una imagen; ver [la guía](u)" el "![" es código y no abre una
// imagen que se trague el link. El walker viejo llegaba a lo mismo porque
// volvía a enmascarar después de saltar el código. La única diferencia con
// antes es cuando una negrita o una cursiva corta una imagen por la mitad,
// como en "**x ![a**](b)": antes se volvían a buscar links en lo que quedaba
// de esa imagen y ahora no.
func docxScanInlineLinks(content string) func(from int) []int {
	masked := content
	if strings.Contains(content, "![") {
		b := []byte(content)
		mask := func(text string, keep func(start, end int) bool) {
			next := docxScanInlineImages(text)
			for pos := 0; pos < len(text); {
				loc := next(pos)
				if loc == nil {
					break
				}
				if keep(loc[0], loc[1]) {
					for i := loc[0]; i < loc[1]; i++ {
						b[i] = 'x'
					}
				}
				pos = loc[1]
			}
		}
		var spans [][]int
		if strings.Contains(content, "`") {
			spans = markdownCodeSpans(content)
		}
		if len(spans) == 0 {
			mask(content, func(int, int) bool { return true })
		} else {
			c := []byte(content)
			for _, sp := range spans {
				for i := sp[0]; i < sp[1]; i++ {
					c[i] = 'x'
				}
			}
			mask(string(c), func(int, int) bool { return true })
			k := 0
			mask(content, func(start, end int) bool {
				for k < len(spans) && spans[k][1] <= start {
					k++
				}
				return k < len(spans) && spans[k][0] < start && end <= spans[k][1]
			})
		}
		masked = string(b)
	}
	links := newLinkScanner(masked, false)
	return func(from int) []int {
		loc, _ := links.find(from)
		return loc
	}
}

// docxScanInlineImages busca las imágenes ![alt](src) de content con destino
// balanceado y devuelve, para la primera desde from, los índices con la forma
// de regexp.FindStringSubmatchIndex (grupo 1 el alt, grupo 2 el destino
// crudo, el de renderer.ScanLinkDestination). Una apertura sin destino válido
// se salta, igual que en el renderer HTML. La apertura y el destino los lee
// el linkScanner local, que lee lo mismo que core.
func docxScanInlineImages(content string) func(from int) []int {
	images := newLinkScanner(content, true)
	attrs := attrsScanner{text: content, quote: `"`}
	return func(from int) []int {
		loc, _ := images.find(from)
		if loc == nil {
			return nil
		}
		end := loc[1]
		// Atributos {width=30%} pegados a la imagen: no se representan en
		// el DOCX y se consumen, igual que en el HTML, para que no salgan
		// como texto.
		if e, ok := attrs.blockEnd(end); ok {
			end = e
		}
		openEnd := loc[3] + 2
		return []int{loc[0], end, loc[2], loc[3], openEnd, loc[1] - 1}
	}
}

// docxImagePattern inserta una imagen inline ![alt](src) de un párrafo, un
// ítem de lista o una celda. Antes salía solo el alt como texto, aunque el
// archivo existiera, mientras el HTML la mostraba. Una fuente local pasa por
// el mismo confinamiento y la misma medida que una imagen de bloque
// (prepareLocalImage): tamaño natural, reducido al ancho de la caja de
// texto. Una que falta o queda fuera de la raíz deja el marcador localizado
// con su alt, como la de bloque. Una fuente remota sigue saliendo como su
// alt (el DOCX no descarga nada), y un alt vacío no deja nada.
func (g *DOCXGenerator) docxImagePattern() docxInlinePattern {
	return docxInlinePattern{
		scan: docxScanInlineImages,
		apply: func(p domain.Paragraph, alt string, dest string, _ string, postRun func(r domain.Run) error) error {
			// El HTML deja en el alt el texto sin el <del>.
			alt = docxStrikeMarkRemover.Replace(alt)
			text := alt
			if src, local := docxLocalImageSource(dest); local {
				if path, size, ok := g.prepareLocalImage(src, 0, false); ok {
					size = capImageWidth(size, g.inlineImageMaxWidthIn)
					img, err := p.AddImageWithSize(path, size)
					if err == nil {
						setDOCXImageDescription(img, firstNonBlank(alt, docxInlineImageTitle(dest)))
						return nil
					}
					g.logger.Warn("DOCX: inline image %q could not be inserted: %v", src, err)
				}
				text = g.docxImageUnavailableText(g.docxInlineImageAlt(alt), src)
			} else if remote := docxImageDestPath(dest); remote != "" {
				// Una imagen remota no se descarga: queda su alt.
				g.recordUnavailable(docxUnavailableImage, remote)
			}
			if text == "" {
				return nil
			}
			r, err := p.AddRun()
			if err != nil {
				return err
			}
			_ = r.SetText(text)
			if err := r.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
				return err
			}
			if text != alt {
				_ = r.SetColor(g.parseColor(g.style.TextLightColor))
				_ = r.SetItalic(true)
			} else {
				_ = r.SetColor(g.parseColor(g.style.TextColor))
			}
			_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
			if postRun != nil {
				return postRun(r)
			}
			return nil
		},
	}
}

// capImageWidth reduce size, conservando la proporción, para que no pase de
// maxWidthIn pulgadas; maxWidthIn <= 0 no acota nada.
func capImageWidth(size domain.ImageSize, maxWidthIn float64) domain.ImageSize {
	const emuPerInch = 914400.0
	w := float64(size.WidthEMU) / emuPerInch
	if maxWidthIn <= 0 || w <= maxWidthIn {
		return size
	}
	h := float64(size.HeightEMU) / emuPerInch
	return imageSizeFromInches(maxWidthIn, h*maxWidthIn/w)
}

// docxLocalImageSource devuelve la ruta de un destino de imagen inline si es
// un archivo local (sin esquema): sin los <> opcionales, sin título y con las
// referencias de carácter decodificadas. Remoto, data: o vacío no cuenta.
// La ruta y el título se separan como los lee el renderer HTML
// (SplitMarkdownDestination): `![](cap uno/a.png)` es la imagen
// "cap uno/a.png", no "cap" (core la acepta con un aviso LINK001), y
// `![](fotos/a (1).png)` es "fotos/a (1).png", no "fotos/a".
//
// Algunos llamadores pasan una ruta ya limpia (el Destination de
// renderer.FindInlineLinks, el src de un <img> de encabezado): una que core
// no lee como destino, como "a)b.png" (escrita <a)b.png>), se usa tal cual.
func docxLocalImageSource(dest string) (string, bool) {
	path := dest
	if parts, ok := SplitMarkdownDestination(dest); ok {
		path = parts.Path
	}
	d := strings.TrimSpace(renderer.DecodeLinkDestination(path))
	if d == "" {
		return "", false
	}
	u, err := url.Parse(d)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return "", false
	}
	if unescaped, err := url.PathUnescape(u.Path); err == nil {
		return unescaped, unescaped != ""
	}
	return u.Path, u.Path != ""
}

// docxImageDestPath es la ruta de un destino Markdown inline sin el título,
// tal como la escribió el autor.
func docxImageDestPath(dest string) string {
	if parts, ok := SplitMarkdownDestination(dest); ok {
		return strings.TrimSpace(parts.Path)
	}
	return strings.TrimSpace(dest)
}

// docxBlockImagePath devuelve la ruta de archivo de la fuente de una imagen
// de bloque. La fuente es una URL, como en el HTML: "mi%20carpeta/a.png" es
// el archivo "mi carpeta/a.png". Una remota o con un "%" que no se puede
// decodificar se devuelve tal cual (prepareLocalImage decide qué hacer).
func docxBlockImagePath(source string) string {
	u, err := url.Parse(strings.TrimSpace(source))
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.Contains(source, "%") {
		return source
	}
	if unescaped, err := url.PathUnescape(source); err == nil {
		return unescaped
	}
	return source
}

// docxApplyLink escribe la etiqueta de un link con color y subrayado, y cada
// run de la etiqueta como hipervínculo de Word a dest (ver
// docx_hyperlinks.go). La etiqueta puede llevar imágenes
// ([![alt](img)](url)), que salen como su alt con el mismo estilo que el
// resto de la etiqueta.
//
// Un destino que el renderer HTML descarta sale como texto plano: en HTML esa
// etiqueta tampoco es un link, y subrayarla en el .docx haría pasar por enlace
// algo que el documento bloqueó. El criterio es el del HTML, que emite el
// enlace solo si SanitizeURL (ValidateURLScheme) devuelve algo no vacío: así
// cuentan como bloqueados tanto un esquema no permitido como un destino de
// puro espacio ("[x]( )", "&#32;", "&nbsp;"), que ClassifyURL solo daría por
// una URL relativa válida. Igual que en HTML, las referencias de carácter se
// decodifican antes de validar, para que &#106;avascript: no pase.
func (g *DOCXGenerator) docxApplyLink(p domain.Paragraph, text string, dest string, _ string, postRun func(r domain.Run) error) error {
	blocked := renderer.ValidateURLScheme(renderer.DecodeLinkDestination(dest)) == ""
	stamp := func(r domain.Run) error {
		if !blocked {
			_ = r.SetColor(g.parseColor(g.style.LinkColor))
			// Links con subrayado (usar UnderlineNone + 1 = single)
			_ = r.SetUnderline(domain.UnderlineStyle(1))
			g.linkRun(r, dest)
		}
		if postRun != nil {
			return postRun(r)
		}
		return nil
	}
	return g.walkDocxInlinePatterns(p, text, []docxInlinePattern{g.docxStrikePattern(), g.docxImagePattern()}, stamp)
}

// docxSpanTokenTextPattern reconoce un token de span `[texto]{.clase}`.
//
// Es una COPIA de inlineSpanPattern (core/renderer/sanitizer.go), que no está
// exportado. Exportarlo obligaría a un tag de core nuevo antes de poder
// consumirlo acá, y la forma del delimitador no ha cambiado nunca; lo que sí
// vive local es qué hace DOCX con cada clase, más abajo. Si core cambia el
// delimitador, este patrón deja de matchear y los tokens vuelven a salir
// literales — que es exactamente lo que este código arregla, así que el
// síntoma sería visible.
var docxSpanTokenTextPattern = regexp.MustCompile(`\[([^\[\]]+)\]\{\.([a-zA-Z0-9-]+)\}`)

// docxSpanTokenPattern representa en DOCX los tokens de span del issue #243.
//
// Sin esto, el texto salía con el token LITERAL —"[Ctrl]{.kbd}"— porque el
// pipeline inline de DOCX lee Markdown y no conocía esta forma. Y desde que el
// normalizador reescribe `<kbd>` a su token, ese literal es lo que vería
// cualquiera que escriba la tag.
//
// Hoy se representan dos: `underline` subraya y `kbd`/`code` pasan a fuente
// monoespaciada. Las demás clases conservan el TEXTO y pierden el formato.
// Perder el formato es aceptable; mostrar la sintaxis del token no lo es.
//
// De esas que se pierden, las únicas que son un límite de la LIBRERÍA son
// `sub`/`sup`: docxgo v2.12.0 no expone vertAlign. Los cinco colores y los tres
// `highlight-*` son un hueco por hacer, no una imposibilidad —`domain.Run` tiene
// `SetColor` (este archivo lo usa para el color base) y `SetHighlight`—, y van
// con el `==mark==` que sale literal, en #283. Este comentario los daba por
// imposibles y era falso.
//
// El contenido interno se procesa RECURSIVAMENTE por code/bold/italic, no con
// un SetText único. La primera versión sí escribía un run pelado, y por eso
// `[**Ctrl**]{.kbd}` llegaba al DOCX con los asteriscos a la vista —justo la
// composición que el sitio documenta con `[**combine**]{.danger}`, y que en
// HTML sale como `<kbd><strong>Ctrl</strong></kbd>`. Es el mismo arreglo que
// docxApplyLangSpan ya tenía (finding #2 del review de #63) y el que PPTX hace
// con applySpanTokens.
//
// El subset es docxLangInnerPatterns() y no el set completo, igual que hace
// docxApplyLangSpan. La diferencia es INOBSERVABLE —el regex del token captura
// `[^\[\]]+`, y link, idioma y el propio token exigen un "[", así que ninguno
// puede matchear ahí adentro—, o sea que es una elección defensiva, no un
// cambio de comportamiento: pasar el set completo deja la suite igual de verde.
// El interior es además estrictamente más corto que el match —se lleva los
// "[", "]", "{", "." y "}"— así que la recursión termina.
//
// El estilo del token se estampa como postRun, o sea DESPUÉS del estilo del
// pattern interno, y solo AGREGA: si pusiera tamaño, color o fuente base le
// pisaría la Consolas al patrón de code, que es la trampa que ya está
// documentada del lado de PPTX. Ese mismo postRun propaga el estilo BASE del
// contexto —la cursiva de una explicación de quiz, la negrita de una
// pregunta—; sin propagarlo, el tramo del token se ve MENOS marcado que el
// texto que lo rodea.
//
// La forma inversa `**[Ctrl]{.kbd}**` —énfasis afuera, token adentro— la
// resuelve docxEmphasisRunApply, que hace el camino simétrico: negrita y
// cursiva recursan por ESTE pattern. Adentro de un span de código no, a
// propósito.
func (g *DOCXGenerator) docxSpanTokenPattern() docxInlinePattern {
	return docxInlinePattern{
		regex: docxSpanTokenTextPattern,
		apply: func(p domain.Paragraph, text string, class string, matchedText string, postRun func(r domain.Run) error) error {
			stampClass := func(r domain.Run) error {
				switch class {
				case "underline":
					_ = r.SetUnderline(domain.UnderlineStyle(1))
				case "kbd", "code":
					_ = r.SetFont(domain.Font{Name: g.style.CodeFontFamily})
				}
				if postRun != nil {
					return postRun(r)
				}
				return nil
			}
			return g.walkDocxInlinePatterns(p, text, g.docxLangInnerPatterns(), stampClass)
		},
	}
}

func (g *DOCXGenerator) docxLangPattern() docxInlinePattern {
	return docxInlinePattern{
		// [text]{lang=xx} - idioma inline (issue #63). Regex compartido con
		// core y pptx.go (renderer.InlineLangSpanPattern) en vez de una
		// copia textual propia (hallazgo de regex triplicado del review).
		regex: renderer.InlineLangSpanPattern,
		apply: g.docxApplyLangSpan,
	}
}

// docxInlinePatterns es el set completo usado en prosa de cuerpo: code,
// bold, italic, imágenes, links, idioma (issue #63), span y tachado (code
// primero para evitar procesar ** dentro de `). Imagen y link no dependen
// del orden: el walker se queda con el match que empieza primero, un link
// que contiene una imagen empieza en su "[" (antes que la imagen), y
// docxScanInlineLinks enmascara las imágenes, así que nunca devuelve un link
// que empiece adentro de una.
func (g *DOCXGenerator) docxInlinePatterns() []docxInlinePattern {
	return []docxInlinePattern{
		g.docxCodePattern(),
		g.docxBoldPattern(),
		g.docxItalicPattern(),
		g.docxImagePattern(),
		g.docxLinkPattern(),
		g.docxLangPattern(),
		g.docxSpanTokenPattern(),
		g.docxStrikePattern(),
	}
}

// docxLangInnerPatterns es el subconjunto usado para procesar el texto
// INTERNO de un [texto]{lang=xx} ya validado (finding #2): tachado y
// code/bold/italic solamente, nunca links ni otro span de idioma anidado — el content-class
// de InlineLangSpanPattern excluye "[", así que ninguno de los dos puede
// aparecer ahí adentro para empezar (mismo razonamiento que
// core/renderer/sanitizer.go's inlineSpanPattern doc comment sobre por qué
// excluir "[" evita el straddle).
func (g *DOCXGenerator) docxLangInnerPatterns() []docxInlinePattern {
	return []docxInlinePattern{g.docxStrikePattern(), g.docxCodePattern(), g.docxBoldPattern(), g.docxItalicPattern()}
}

// docxApplyLangSpan es el apply del patrón de idioma. Un tag inválido
// degrada a texto LITERAL (matchedText completo, con corchetes/llaves —
// finding #5) en vez de quedarse silenciosamente solo con el texto interno,
// que escondería el error de tipeo del autor en el documento final. Un tag
// válido procesa el texto interno recursivamente por code/bold/italic
// (finding #2) en vez de emitirlo verbatim con los asteriscos/backticks
// literales, y estampa el idioma en cada run que esa recursión produzca.
func (g *DOCXGenerator) docxApplyLangSpan(p domain.Paragraph, text string, lang string, matchedText string, postRun func(r domain.Run) error) error {
	if !a11y.IsValidLangTag(lang) {
		// El HTML aplica el tachado antes de rechazar el tag.
		if docxStrikeMarkRemover.Replace(matchedText) != matchedText {
			return g.walkDocxInlinePatterns(p, matchedText, []docxInlinePattern{g.docxStrikePattern()}, postRun)
		}
		r, err := p.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(matchedText)
		if err := r.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
			return err
		}
		_ = r.SetColor(g.parseColor(g.style.TextColor))
		_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
		if postRun != nil {
			return postRun(r)
		}
		return nil
	}
	setLang := func(r domain.Run) error {
		if err := r.SetLanguage(&domain.Language{Val: lang}); err != nil {
			return err
		}
		if postRun != nil {
			return postRun(r)
		}
		return nil
	}
	return g.walkDocxInlinePatterns(p, text, g.docxLangInnerPatterns(), setLang)
}

// walkDocxInlinePatterns es el parser de segmento-por-segmento compartido
// por renderInlineMarkdown (todo el set de patterns, postRun nil) y
// docxApplyLangSpan (subset restringido sobre el texto interno de un span
// de idioma ya validado, postRun = estampar el idioma). postRun corre sobre
// cada run que este walk crea directamente para el texto "de relleno" entre
// matches; los runs que crea un pattern.apply anidado (p.ej. bold dentro de
// un span de idioma) lo reciben porque cada apply lo recibe como argumento
// y decide propagarlo, no porque este walk los toque directamente.
func (g *DOCXGenerator) walkDocxInlinePatterns(p domain.Paragraph, content string, patterns []docxInlinePattern, postRun func(r domain.Run) error) error {
	for _, seg := range docxInlineSegments(content, patterns) {
		if seg.pattern >= 0 {
			if err := patterns[seg.pattern].apply(p, seg.inner, seg.extra, content[seg.start:seg.end], postRun); err != nil {
				return err
			}
			continue
		}
		r, err := p.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(docxStrikeMarkRestorer.Replace(docxUnescapeDelimiters(content[seg.start:seg.end])))
		if err := r.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
			return err
		}
		_ = r.SetColor(g.parseColor(g.style.TextColor))
		_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
		if postRun != nil {
			if err := postRun(r); err != nil {
				return err
			}
		}
	}
	return nil
}

// docxMaskEscapes devuelve s, del mismo largo, con el carácter de cada escape
// de delimitador (`\*`, `\=`, `\~`) cambiado por un byte de control que
// ningún patrón reconoce: ahí se buscan la negrita y la cursiva, y el texto
// de cada run sigue saliendo de s. Es la regla de core
// (escapeInlineDelimiters en core/renderer/sanitizer.go): `\\` es una barra
// escrita a mano y se deja con el carácter que la sigue, y `\_` no es un
// escape porque `_` no es delimitador en este dialecto.
func docxMaskEscapes(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	b := []byte(s)
	for i := 0; i+1 < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		switch b[i+1] {
		case '*', '=', '~':
			b[i+1] = 0x1a
			i++
		case '\\':
			i++
		}
	}
	return string(b)
}

// docxUnescapeDelimiters quita la barra de cada escape de delimitador en el
// texto de una run de relleno, con la misma lectura que docxMaskEscapes. Un
// code span no pasa por acá: ahí la barra se ve, como en el HTML.
func docxUnescapeDelimiters(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case '*', '=', '~':
				b.WriteByte(s[i+1])
				i++
				continue
			case '\\':
				b.WriteString(`\\`)
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// docxInlineSegment es un tramo de content: texto de relleno (pattern -1) o
// el match de patterns[pattern], con su texto interno (grupo 1) y el segundo
// grupo (extra), si el pattern lo tiene.
type docxInlineSegment struct {
	pattern    int
	start, end int
	inner      string
	extra      string
}

// docxInlineSegments parte content en tramos: en cada posición gana el
// pattern cuyo próximo match empieza primero (a igualdad, el que va antes en
// patterns), lo de antes es relleno y se sigue después del match.
//
// El próximo match de cada pattern se guarda y solo se vuelve a buscar
// cuando la posición lo pasa: antes cada paso volvía a buscar todos los
// patterns sobre todo lo que quedaba, y un párrafo con muchos tramos (o un
// pattern sin ningún match) era cuadrático. Es el mismo resultado, porque
// ningún pattern mira lo que hay antes de donde empieza su match: el primer
// match desde una posición anterior que empieza en esta o después es también
// el primero desde esta, y si desde antes no había ninguno, tampoco ahora.
func docxInlineSegments(content string, patterns []docxInlinePattern) []docxInlineSegment {
	masked := docxMaskEscapes(docxMaskLinkDestinations(content))
	type cursor struct {
		next   func(from int) []int
		loc    []int
		search bool
	}
	cursors := make([]cursor, len(patterns))
	marks := docxStrikeMarks(content)
	var codeSpans [][]int
	if len(marks) > 0 {
		codeSpans = markdownCodeSpans(content)
	}
	for i := range patterns {
		cursors[i].next = patterns[i].matcher(content, masked)
		if len(marks) > 0 {
			cursors[i].next = docxStrikeBound(marks, codeSpans, cursors[i].next)
		}
		cursors[i].search = true
	}
	var segs []docxInlineSegment
	for pos := 0; pos < len(content); {
		best, bestLoc := -1, []int(nil)
		for i := range cursors {
			c := &cursors[i]
			if c.search || c.loc != nil && c.loc[0] < pos {
				c.loc, c.search = c.next(pos), false
			}
			if c.loc != nil && (bestLoc == nil || c.loc[0] < bestLoc[0]) {
				best, bestLoc = i, c.loc
			}
		}
		if bestLoc == nil {
			segs = append(segs, docxInlineSegment{pattern: -1, start: pos, end: len(content)})
			break
		}
		if bestLoc[0] > pos {
			segs = append(segs, docxInlineSegment{pattern: -1, start: pos, end: bestLoc[0]})
		}
		seg := docxInlineSegment{pattern: best, start: bestLoc[0], end: bestLoc[1]}
		if len(bestLoc) >= 4 {
			seg.inner = content[bestLoc[2]:bestLoc[3]]
		}
		if len(bestLoc) >= 6 {
			// Es un destino, una clase o un tag: se usa tal cual.
			seg.extra = docxStrikeMarkRestorer.Replace(content[bestLoc[4]:bestLoc[5]])
		}
		segs = append(segs, seg)
		pos = bestLoc[1]
	}
	return segs
}

func (g *DOCXGenerator) renderCode(doc domain.Document, elem *ast.CodeElement) error {
	// Nombre de archivo (code-filename-v1) en negrita sobre el bloque.
	if elem.Filename != "" {
		p, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := p.SetSpacingAfter(0); err != nil {
			return fmt.Errorf("invalid spacing after: %w", err)
		}
		if err := p.SetKeepNext(true); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}
		r, err := p.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(elem.Filename)
		_ = r.SetBold(true)
		if err := r.SetSize(g.parseSize(g.style.FontSizeCode)); err != nil {
			return fmt.Errorf("invalid font size: %w", err)
		}
		_ = r.SetFont(domain.Font{Name: g.style.CodeFontFamily})
	}

	if err := g.renderCodeLines(doc, elem.Language, elem.Content); err != nil {
		return err
	}

	return g.addCodeSpacer(doc)
}

// addCodeSpacer escribe el párrafo vacío que va después de un bloque de
// código suelto o del último de un grupo. Además del aire, corta la banda:
// Word junta en una sola caja los párrafos seguidos con bordes y sangrías
// iguales, así que dos bloques sin un párrafo en medio se verían, y se
// leerían, como uno. Al final de una hoja, compactCodeSpacers lo deja en un
// punto.
func (g *DOCXGenerator) addCodeSpacer(doc domain.Document) error {
	spacer, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := spacer.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter)); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	g.codeSpacers[spacer] = true
	return nil
}

// compactCodeSpacers deja en un punto el separador de un bloque de código
// cuando después ya no hay contenido en la hoja: cierra el cuerpo o le sigue
// un salto de página o de sección. Con su altura normal, un bloque que llena
// la hoja mandaba el separador a la siguiente y dejaba una en blanco. Los
// párrafos vacíos que cierran la sección o el grid, si van entre el separador
// y el salto, también quedan en un punto, y la última línea del código pierde
// su margen de abajo: con ellos a su altura, el separador todavía podía abrir
// una hoja.
func (g *DOCXGenerator) compactCodeSpacers(doc domain.Document) error {
	if len(g.codeSpacers) == 0 {
		return nil
	}
	// Los separadores de dentro de una celda no están en Blocks.
	blocks := doc.Blocks()
	for i := 1; i < len(blocks); i++ {
		if !g.codeSpacers[blocks[i].Paragraph] {
			continue
		}
		end := i + 1
		for end < len(blocks) && g.blockSpacers[blocks[end].Paragraph] {
			end++
		}
		if end < len(blocks) && blocks[end].SectionBreak == nil && !docxPageBreak(blocks[end].Paragraph) {
			continue
		}
		if err := blocks[i-1].Paragraph.SetSpacingAfter(0); err != nil {
			return err
		}
		for _, b := range blocks[i:end] {
			if err := compactSpacer(b.Paragraph); err != nil {
				return err
			}
		}
	}
	return nil
}

// docxPageBreak dice si p empieza con un salto de página (AddPageBreak).
func docxPageBreak(p domain.Paragraph) bool {
	if p == nil {
		return false
	}
	runs := p.Runs()
	return len(runs) > 0 && runs[0].Text() == "" && slices.Contains(runs[0].Breaks(), domain.BreakTypePage)
}

// compactSpacer deja un párrafo vacío en un punto de alto.
func compactSpacer(spacer domain.Paragraph) error {
	if err := spacer.SetSpacingBefore(0); err != nil {
		return err
	}
	if err := spacer.SetSpacingAfter(0); err != nil {
		return err
	}
	return spacer.SetLineSpacing(domain.LineSpacing{Rule: domain.LineSpacingExact, Value: 20})
}

// codeBlockKeepTogetherMaxLines: un bloque de hasta este número de líneas se
// mantiene en una sola página (keepNext en cada línea menos la última). Uno
// más largo se deja partir, porque forzarlo dejaría media página en blanco.
const codeBlockKeepTogetherMaxLines = 20

// codeBlockMarginTwips es el espacio antes de la primera línea y después de
// la última, afuera del fondo: Word no sombrea el espaciado de un párrafo
// (antes de que el bloque llevara aire arriba y abajo, este espaciado era
// lo único que lo separaba de lo de alrededor, y la banda gris quedaba
// pegada al texto).
const codeBlockMarginTwips = 80

// codeBlockSidePadTwips es el aire a los lados, dentro del fondo. El
// sombreado de un párrafo empieza donde empieza su texto, así que el aire
// es un borde del color del fondo, de ese ancho, a cada lado: el texto
// queda a codeBlockSidePadTwips del margen, que es donde empieza la banda.
const codeBlockSidePadTwips = 160

// El aire arriba y abajo de pre en el CSS de core: padding de 0.9em sobre
// su font-size de 0.92em del cuerpo (padding: 0.9em 1.1em; font-size:
// 0.92em).
const (
	cssPreFontSizeEm = 0.92
	cssPrePaddingVEm = 0.9
)

// codeBlockVerticalPad es el aire arriba y abajo de un bloque de código
// sobre un cuerpo de bodyPt puntos (el padding de pre), como un borde
// arriba y otro abajo del color del fondo: w:space (puntos enteros, hasta
// 31) más el grosor del borde (octavos de punto, de 2 a 96), que se suman.
// Con el cuerpo de professional (10.5pt) el padding es de 8.69pt: w:space
// de 8 y un borde de 6 octavos, 8.75pt.
func codeBlockVerticalPad(bodyPt float64) (spacePt, sz int) {
	pad := cssPrePaddingVEm * cssPreFontSizeEm * bodyPt
	spacePt = min(int(math.Floor(pad)), docxMaxBorderSpacePt)
	sz = min(max(int(math.Round((pad-float64(spacePt))*8)), 2), 96)
	return spacePt, sz
}

// renderCodeLines escribe un bloque de código como un párrafo por línea,
// todos con el fondo CodeBlockBg del tema y sin espacio entre ellos, para
// que se lean como una sola banda. Sin el fondo, el texto claro del tema
// professional (D4D4D4, pensado para un fondo 1E1E1E) quedaba gris sobre
// blanco.
//
// Cada línea lleva los mismos cuatro bordes, todos del color del fondo: a
// los lados el aire horizontal (codeBlockSidePadTwips) y arriba y abajo el
// vertical (codeBlockVerticalPad), con w:space. Word junta los párrafos
// seguidos con bordes y sangrías iguales en una sola caja: dibuja el borde
// de arriba sobre la primera línea y el de abajo bajo la última, sin nada
// entre líneas, y el sombreado llega hasta los bordes, w:space incluido. Las
// esquinas redondeadas y el borde fino del HTML (border-radius y border de
// pre) no tienen equivalente en el sombreado y los bordes de un párrafo de
// Word: el bloque sale como banda de esquinas rectas, y el código sigue
// siendo texto editable (una tabla o un dibujo lo darían a costa de eso).
//
// language no se ve: queda en un marcador (ver docx_code_marks.go).
func (g *DOCXGenerator) renderCodeLines(doc domain.Document, language, content string) error {
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	bg := g.parseColor(g.style.CodeBlockBg)
	keepTogether := len(lines) <= codeBlockKeepTogetherMaxLines
	padSpace, padSz := codeBlockVerticalPad(g.style.BodySizePt)

	for i, line := range lines {
		p, err := doc.AddParagraph()
		if err != nil {
			return err
		}

		if err := p.SetIndent(domain.Indentation{Left: codeBlockSidePadTwips, Right: codeBlockSidePadTwips}); err != nil {
			return fmt.Errorf("invalid indent: %w", err)
		}
		side := domain.BorderStyle{Style: domain.BorderSingle, Width: codeBlockSidePadTwips * 8 / 20, Color: bg}
		edge := domain.BorderStyle{Style: domain.BorderSingle, Width: padSz, Color: bg}
		borders := domain.ParagraphBorders{Top: edge, Left: side, Bottom: edge, Right: side}
		if err := g.setParagraphBorders(p, borders, docxBorderFix{space: docxBorderSpace{"top": padSpace, "bottom": padSpace}}); err != nil {
			return fmt.Errorf("invalid code block padding: %w", err)
		}
		before, after := 0, 0
		if i == 0 {
			g.codeMarks = append(g.codeMarks, docxCodeMark{para: p, language: language})
			before = codeBlockMarginTwips
		}
		if i == len(lines)-1 {
			after = codeBlockMarginTwips
		}
		if err := p.SetSpacingBefore(before); err != nil {
			return fmt.Errorf("invalid spacing before: %w", err)
		}
		if err := p.SetSpacingAfter(after); err != nil {
			return fmt.Errorf("invalid spacing after: %w", err)
		}
		if err := p.SetShading(bg); err != nil {
			return fmt.Errorf("invalid code block shading: %w", err)
		}
		// El line-height de pre en el CSS (1.5) sobre el tamaño del código.
		if err := p.SetLineSpacing(domain.LineSpacing{Rule: domain.LineSpacingAtLeast, Value: docxLineTwips(cssCodeLineHeight, float64(g.parseSize(g.style.FontSizeCode))/2)}); err != nil {
			return fmt.Errorf("invalid line spacing: %w", err)
		}
		if keepTogether && i < len(lines)-1 {
			if err := p.SetKeepNext(true); err != nil {
				return fmt.Errorf("invalid keepNext: %w", err)
			}
		}

		for _, segment := range codeLineSegments(line) {
			r, err := p.AddRun()
			if err != nil {
				return err
			}

			// Monospace font
			_ = r.SetText(segment)
			if err := r.SetSize(g.parseSize(g.style.FontSizeCode)); err != nil {
				return fmt.Errorf("invalid font size: %w", err)
			}
			_ = r.SetColor(g.parseColor(g.style.CodeBlockColor))
			_ = r.SetFont(domain.Font{Name: g.style.CodeFontFamily})
		}
	}

	return nil
}

func (g *DOCXGenerator) renderTable(doc domain.Document, elem *ast.TableElement) error {
	// Crear tabla: headers + rows. Una tabla sin encabezados (un AST externo,
	// o cells: cuya primera fila no es toda de encabezado) antes se descartaba
	// entera; ahora sale sin fila de encabezado. Las columnas son las de la
	// fila más ancha: una celda de más tampoco se descarta (el HTML de core la
	// escribe igual).
	numCols := len(elem.Headers)
	for _, row := range elem.Rows {
		numCols = max(numCols, len(row))
	}
	if numCols == 0 {
		return g.renderTableCaption(doc, elem)
	}
	headerRows := 0
	if len(elem.Headers) > 0 {
		headerRows = 1
	}
	totalRows := headerRows + len(elem.Rows)
	table, err := doc.AddTable(totalRows, numCols)
	if err != nil {
		return err
	}

	// Antes la tabla salía sin bordes ni fondo de encabezado (se veía rota
	// en Word) y con el ancho que Word decidiera. Ahora lleva bordes finos
	// del tema, el ancho de la caja de texto repartido según el contenido
	// de cada columna, y un encabezado con fondo que se repite en cada
	// página.
	//
	// Una tabla se queda en autoajuste, con esos anchos como preferencia,
	// salvo que rebasaría el ancho del área de texto con seguridad (ver
	// docx_table_layout.go): entonces va con ancho fijo y un reparto que
	// protege primero las palabras que sí caben.
	//
	// Dentro de un aviso o una cita la tabla se escribe al ancho de
	// contentWidthIn, que ya descuenta el relleno del bloque (docxBoxPadH
	// por lado), pero con autoajuste Word la deja crecer hasta los márgenes
	// de la celda sin que se salga de la caja: ese es su espacio de verdad.
	available := int(g.contentWidthIn * 1440)
	room := available
	if docxBoxHost(doc) != nil {
		room += 2 * docxBoxPadH
	}
	colWidths := docxTableColumnWidths(elem, numCols, available, g.parseSize(g.style.FontSizeBase))
	meter := g.docxTableMeter()
	if meter.tableOverflows(elem, numCols, room, colWidths) {
		colWidths = meter.fixedColumnWidths(elem, numCols, available)
		if err := table.SetLayout(domain.TableLayoutFixed); err != nil {
			return fmt.Errorf("invalid table layout: %w", err)
		}
	} else {
		colWidths = meter.wholeWordWidths(elem, numCols, available, colWidths)
	}
	total := 0
	for _, w := range colWidths {
		total += w
	}
	if err := table.SetWidth(domain.TableWidth{Type: domain.WidthDXA, Value: total}); err != nil {
		return fmt.Errorf("invalid table width: %w", err)
	}
	border := domain.BorderStyle{Style: domain.BorderSingle, Width: 4, Color: g.parseColor(g.style.TableBorderColor)}
	// La regla que cierra la tabla (--doclang-table-bottom-rule) es su borde
	// de abajo, del grueso de la regla del encabezado.
	bottom := border
	if g.style.TableBottomRule != "" {
		bottom = domain.BorderStyle{Style: domain.BorderSingle, Width: 12, Color: g.parseColor(g.style.TableBottomRule)}
	}
	if err := table.SetBorders(domain.TableLevelBorders{
		Top: border, Left: border, Bottom: bottom, Right: border, InsideH: border, InsideV: border,
	}); err != nil {
		return fmt.Errorf("invalid table borders: %w", err)
	}

	// Header row
	var headerRow domain.TableRow
	if headerRows > 0 {
		headerRow, err = table.Row(0)
		if err != nil {
			return err
		}
		_ = headerRow.SetRepeatAsHeader(true)
		_ = headerRow.SetCantSplit(true)
	}

	// La fila de encabezado va alineada abajo y con una regla más marcada
	// que el borde debajo, como el <thead> del HTML.
	headerRule := domain.BorderStyle{Style: domain.BorderSingle, Width: 12, Color: g.parseColor(g.style.TableHeaderRule)}
	for j, header := range elem.Headers {
		cell, err := headerRow.Cell(j)
		if err != nil {
			continue
		}
		_ = cell.SetWidth(colWidths[j])
		_ = cell.SetShading(g.parseColor(g.style.TableHeaderBg))
		_ = cell.SetVerticalAlignment(domain.VerticalAlignBottom)
		if g.style.TableHeaderRule != "" {
			_ = cell.SetBorders(domain.TableBorders{Bottom: headerRule})
		}

		p, err := g.addTableCellParagraph(cell, elem.ColumnAlign, j, colWidths[j])
		if err != nil {
			continue
		}

		// El encabezado lleva Markdown en línea, como las celdas y como el
		// <th> del HTML: antes "**Nombre**" salía con los asteriscos. La
		// negrita y el color del encabezado se ponen al final en cada run,
		// también en la de un enlace o de código, porque los colores de esos
		// estilos están pensados para el fondo de la página y no para el del
		// encabezado.
		g.inlineImageMaxWidthIn = docxCellImageWidthIn(colWidths[j])
		err = g.renderInlineSource(p, header, func(r domain.Run) error {
			_ = r.SetBold(true)
			return r.SetColor(g.parseColor(g.style.TableHeaderColor))
		})
		g.inlineImageMaxWidthIn = 0
		if err != nil {
			return err
		}
	}

	// Data rows
	for i, row := range elem.Rows {
		dataRow, err := table.Row(i + headerRows)
		if err != nil {
			continue
		}
		_ = dataRow.SetCantSplit(true)
		striped := g.style.TableStripeEnabled && g.style.TableStripeBg != "" && i%2 == 1

		for j := 0; j < numCols; j++ {
			cell, err := dataRow.Cell(j)
			if err != nil {
				continue
			}
			_ = cell.SetWidth(colWidths[j])
			if striped {
				_ = cell.SetShading(g.parseColor(g.style.TableStripeBg))
			}
			if j >= len(row) {
				continue
			}

			p, err := g.addTableCellParagraph(cell, elem.ColumnAlign, j, colWidths[j])
			if err != nil {
				continue
			}

			g.inlineImageMaxWidthIn = docxCellImageWidthIn(colWidths[j])
			err = g.renderInlineMarkdown(p, row[j])
			g.inlineImageMaxWidthIn = 0
			if err != nil {
				return err
			}
		}
	}

	if elem.Caption != "" {
		return g.renderTableCaption(doc, elem)
	}

	// Espacio después
	spacer, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := spacer.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter)); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	g.lastTableSpacer = spacer

	return nil
}

// compactTrailingTableSpacer deja el espaciador final en un punto para que
// Word no abra una página vacía cuando la tabla llena la última hoja.
func (g *DOCXGenerator) compactTrailingTableSpacer(doc domain.Document) error {
	spacer := g.lastTableSpacer
	if spacer == nil {
		return nil
	}
	// Solo cuenta el párrafo que creó renderTable y que cierra el cuerpo,
	// justo después de la tabla. Los de dentro de celdas no están en Blocks.
	blocks := doc.Blocks()
	last := len(blocks) - 1
	if last < 1 || blocks[last].Paragraph != spacer || blocks[last-1].Table == nil {
		return nil
	}
	return compactSpacer(spacer)
}

// renderTableCaption escribe el pie de una tabla, que antes no salía en el
// DOCX. Mismo texto que el <p class="table-caption"> del HTML de core: con
// \label numerado, "Tabla N: " (o "Table N: " según lang) delante, y con las
// {{variables}} del front matter sustituidas.
func (g *DOCXGenerator) renderTableCaption(doc domain.Document, elem *ast.TableElement) error {
	if elem.Caption == "" {
		return nil
	}
	text := fieldVariables(elem.Caption, g.variables)
	if elem.Label != "" && elem.Number > 0 {
		text = fmt.Sprintf("%s %d: %s", xref.Labels(g.lang)[xref.KindTable], elem.Number, text)
	}
	return g.renderFigureCaption(doc, text)
}

// docxCellPadV y docxCellPadH son el aire de una celda de tabla, además de
// sus márgenes por omisión (docxgo no escribe márgenes de celda): arriba y
// abajo como espacio del párrafo, y a los lados como sangría. Con ellos la
// celda se acerca al relleno del HTML (0.5em por 0.8em).
//
// La sangría solo va en una columna de docxCellPadMinWidth o más: en una
// más angosta (40 columnas miden 216 twips cada una) los márgenes de Word
// ya se comen el ancho y la sangría lo dejaría negativo, así que ahí la
// celda queda como antes, sin ella.
const (
	docxCellPadV        = 80
	docxCellPadH        = 60
	docxCellPadMinWidth = 2*docxBoxCellMargin + 2*docxCellPadH + 720
)

// addTableCellParagraph abre el párrafo de una celda con la alineación que
// declara la columna en la tabla Markdown (ColumnAlign) y el aire de la
// celda.
func (g *DOCXGenerator) addTableCellParagraph(cell domain.TableCell, columnAlign []string, col, width int) (domain.Paragraph, error) {
	p, err := cell.AddParagraph()
	if err != nil {
		return nil, err
	}
	_ = p.SetSpacingBefore(docxCellPadV)
	_ = p.SetSpacingAfter(docxCellPadV)
	if width >= docxCellPadMinWidth {
		_ = p.SetIndent(domain.Indentation{Left: docxCellPadH, Right: docxCellPadH})
	}
	if col < len(columnAlign) {
		switch columnAlign[col] {
		case "center":
			_ = p.SetAlignment(domain.AlignmentCenter)
		case "right":
			_ = p.SetAlignment(domain.AlignmentRight)
		}
	}
	return p, nil
}

// docxCellImageWidthIn es el ancho, en pulgadas, que una imagen en línea
// puede ocupar en una celda de width twips: el de la columna menos el
// relleno de la celda.
func docxCellImageWidthIn(width int) float64 {
	pad := docxCellPaddingTwips
	if width < docxCellPadMinWidth {
		pad -= 2 * docxCellPadH
	}
	return float64(width-pad) / 1440
}

// docxTableColumnWidths reparte el ancho de la caja de texto (twips) entre
// las columnas según el texto más largo de cada una, acotado para que una
// columna de una celda larguísima no deje a las demás sin espacio ni una
// columna corta quede ilegible. La suma es siempre el ancho disponible, así
// que la tabla nunca se sale de la página.
//
// Además ninguna columna queda más angosta que la palabra más larga de su
// encabezado en negrita a headerHalfPoints (ver docxHeaderMinWidth). El
// reparto proporcional solo no alcanzaba: los pesos se cuentan en
// caracteres, pero cuando la suma de pesos supera los caracteres que caben
// en la página cada "carácter" vale menos que uno real. En la tabla de
// endpoints de backend.md "Método" recibía 837 twips y necesita unos 1000,
// así que salía "Méto/do".
func docxTableColumnWidths(elem *ast.TableElement, numCols, available, headerHalfPoints int) []int {
	weights := docxColumnWeights(elem, numCols)

	mins := make([]int, numCols)
	for j := 0; j < numCols && j < len(elem.Headers); j++ {
		mins[j] = docxHeaderMinWidth(docxHeaderText(elem.Headers[j]), headerHalfPoints)
	}
	// Una celda que es un ID corto ("RF-12", "NFR-SEG-3") tampoco se puede
	// partir: Word corta en el guion igual que Chromium, y con cinco
	// columnas de texto largo la columna de ID quedaba en 640 twips y salía
	// "NFR" / "-SEG" / "-3". Mismo criterio que la clase cell-token del HTML
	// (core/renderer, tableTokenCellClass).
	for _, row := range elem.Rows {
		for j := 0; j < numCols && j < len(row); j++ {
			if docxIsShortToken(row[j]) {
				mins[j] = max(mins[j], docxHeaderMinWidth(docxDropStrike(row[j]), headerHalfPoints))
			}
		}
	}
	// Ninguna palabra de una celda se parte mientras quepa: en la tabla de
	// 26 renglones de un informe, "Administración" y "Pendiente" salían
	// "Administració/n" y "Pendient/e". Las columnas que menos necesitan
	// crecer para no partir su palabra más larga crecen primero, mientras la
	// suma quepa en la página; las que ya no caben se quedan con el mínimo de
	// arriba (el encabezado y los ID) y Word parte lo que no quepa.
	//
	// Una palabra de más de media página (una URL, un identificador de
	// código largo) no cuenta: de todos modos se parte en casi cualquier
	// tabla, y protegerla dejaba sin ancho a las demás (en una tabla
	// Link|Code el código se llevaba 6643 de 9026 twips y la URL salía en
	// seis renglones).
	words := slices.Clone(mins)
	for _, row := range elem.Rows {
		for j := 0; j < numCols && j < len(row); j++ {
			if w := docxWordMinWidth(docxCellWords(row[j]), headerHalfPoints, docxBodyCharEm); w <= available/2 {
				words[j] = max(words[j], w)
			}
		}
	}
	order := make([]int, numCols)
	for j := range order {
		order[j] = j
	}
	slices.SortStableFunc(order, func(a, b int) int { return (words[a] - mins[a]) - (words[b] - mins[b]) })
	total := sumInts(mins)
	for _, j := range order {
		if extra := words[j] - mins[j]; extra > 0 && total+extra <= available {
			mins[j] = words[j]
			total += extra
		}
	}
	return docxSpreadColumns(weights, mins, available)
}

// docxColumnWeights es el peso de cada columna para el reparto proporcional:
// los caracteres de su texto más largo, acotados.
func docxColumnWeights(elem *ast.TableElement, numCols int) []int {
	const minWeight, maxWeight = 6, 40
	weights := make([]int, numCols)
	measure := func(col int, text string) {
		n := utf8.RuneCountInString(docxStripHeadingMarkup(text))
		if n > weights[col] {
			weights[col] = n
		}
	}
	for j, h := range elem.Headers {
		measure(j, docxHeaderText(h))
	}
	for _, row := range elem.Rows {
		for j := 0; j < numCols && j < len(row); j++ {
			measure(j, docxDropStrike(row[j]))
		}
	}
	for j := range weights {
		// +3: el margen interno de la celda y la negrita del encabezado
		// ocupan unos tres caracteres; sin ellos una columna angosta
		// ("Monto") partía su propio encabezado en dos líneas.
		weights[j] = max(minWeight, min(maxWeight, weights[j]+3))
	}
	return weights
}

// docxSpreadColumns reparte available según weights sin bajar ninguna
// columna de su mínimo (mins). La suma es siempre available.
func docxSpreadColumns(weights, mins []int, available int) []int {
	numCols := len(weights)
	// Reparto proporcional; la columna que queda bajo su mínimo se fija en
	// él y el resto se vuelve a repartir entre las demás, hasta que ninguna
	// quede corta. Si los mínimos juntos no caben, se escalan.
	widths := make([]int, numCols)
	fixed := make([]bool, numCols)
	for {
		free, freeWeight := available, 0
		for j := range widths {
			if fixed[j] {
				free -= widths[j]
			} else {
				freeWeight += weights[j]
			}
		}
		if freeWeight == 0 || free <= 0 {
			break
		}
		changed := false
		for j := range widths {
			if fixed[j] {
				continue
			}
			widths[j] = free * weights[j] / freeWeight
			if widths[j] < mins[j] {
				widths[j], fixed[j], changed = mins[j], true, true
			}
		}
		if !changed {
			break
		}
	}
	sum := 0
	for _, w := range widths {
		sum += w
	}
	if sum > available { // los mínimos no caben: se escalan todos
		for j := range widths {
			widths[j] = widths[j] * available / sum
		}
	}
	used := 0
	for _, w := range widths {
		used += w
	}
	widths[numCols-1] += available - used
	return widths
}

// docxCellLinkDest es el destino de un vínculo o una imagen Markdown de una
// celda: "](destino)". No es texto de la celda, así que no cuenta como
// palabra.
var docxCellLinkDest = regexp.MustCompile(`\]\([^)]*\)`)

// docxCellWords es el texto de una celda que se mide para no partir sus
// palabras: sin destinos de vínculos ni marcas de énfasis o código.
func docxCellWords(cell string) string {
	cell = docxCellLinkDest.ReplaceAllString(docxDropStrike(cell), "]")
	return strings.NewReplacer("**", "", "`", "", "[", "", "]", "", "!", "").Replace(cell)
}

func sumInts(xs []int) int {
	n := 0
	for _, x := range xs {
		n += x
	}
	return n
}

// docxIDTokenPattern y docxIsShortToken espejan tableIDToken de
// core/renderer (no exportada): un ID de dos a cuatro grupos en mayúsculas y
// dígitos separados por guion ("RF-12", "NFR-SEG-3"), de hasta 12
// caracteres. Los tests de los dos lados usan los mismos casos.
var docxIDTokenPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]*(-[A-Z0-9]+){1,3}$`)

func docxIsShortToken(cell string) bool {
	t := strings.Trim(strings.TrimSpace(docxStripHeadingMarkup(docxDropStrike(cell))), "*_`")
	return utf8.RuneCountInString(t) <= 12 && docxIDTokenPattern.MatchString(t)
}

// Estimación del ancho de texto de un encabezado, sin métricas de fuente:
// docxHeaderCharEm es el ancho medio de un carácter en negrita, en em, del
// lado holgado para las serif y sans de los temas (una minúscula en negrita
// ronda 0.55 em; una acentuada mide lo mismo que su base, así que el acento
// no cambia nada). docxCellPaddingTwips son los márgenes izquierdo y derecho
// por defecto de una celda (108 twips cada uno), la sangría de su párrafo
// (docxCellPadH a cada lado) y los bordes.
//
// docxBodyCharEm es lo mismo para el texto de una celda, sin negrita.
const (
	docxHeaderCharEm     = 0.62
	docxBodyCharEm       = 0.56
	docxCellPaddingTwips = 240 + 2*docxCellPadH
)

// docxHeaderMinWidth es el ancho, en twips, que necesita la palabra más
// larga de un encabezado en negrita a halfPoints para no partirse. Entre
// palabras sí se puede cortar, así que manda la más larga, no el total.
func docxHeaderMinWidth(header string, halfPoints int) int {
	return docxWordMinWidth(header, halfPoints, docxHeaderCharEm)
}

// docxWordMinWidth es docxHeaderMinWidth con charEm em por carácter.
func docxWordMinWidth(header string, halfPoints int, charEm float64) int {
	if halfPoints <= 0 {
		return 0
	}
	longest := 0
	for _, word := range strings.Fields(docxStripHeadingMarkup(header)) {
		longest = max(longest, utf8.RuneCountInString(word))
	}
	if longest == 0 {
		return 0
	}
	// 1 pt = 20 twips; un em mide lo mismo que el cuerpo (halfPoints/2 pt).
	emTwips := float64(halfPoints) / 2 * 20
	return int(float64(longest)*charEm*emTwips+0.5) + docxCellPaddingTwips
}

// renderImagePlaceholder inserta el texto itálico placeholder que reemplaza
// una imagen no insertada (no encontrada o bloqueada por confinamiento).
func (g *DOCXGenerator) renderImagePlaceholder(p domain.Paragraph, text string) error {
	r, err := p.AddRun()
	if err != nil {
		return err
	}
	_ = r.SetText(text)
	if err := r.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
		return fmt.Errorf("invalid font size: %w", err)
	}
	_ = r.SetColor(g.parseColor(g.style.TextLightColor))
	_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
	_ = r.SetItalic(true)
	return nil
}

func (g *DOCXGenerator) renderImage(doc domain.Document, elem *ast.ImageElement) error {
	// Agregar párrafo para la imagen
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}

	// La leyenda es texto del autor: sale también debajo del marcador de
	// imagen no disponible (antes se perdía con la imagen).
	unavailable := func() error {
		if err := g.renderImagePlaceholder(p, g.docxImageUnavailableText(fieldVariables(elem.Alt, g.variables), elem.Source)); err != nil {
			return err
		}
		return g.renderImageCaption(doc, elem)
	}

	insertPath, imageSize, ok := g.prepareLocalImage(docxBlockImagePath(elem.Source), elem.Position.Line, elem.Caption != "")
	if !ok {
		return unavailable()
	}

	// La leyenda va en la misma página que su imagen.
	if elem.Caption != "" {
		if err := p.SetKeepNext(true); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}
	}

	// Agregar imagen
	img, err := p.AddImageWithSize(insertPath, imageSize)
	if err != nil {
		g.logger.Warn("DOCX: %s: image %q could not be inserted: %v", g.opts.where("line", elem.Position.Line), elem.Source, err)
		return unavailable()
	}

	setDOCXImageDescription(img, firstNonBlank(fieldVariables(elem.Alt, g.variables), fieldVariables(elem.Title, g.variables)))
	g.logger.Info("DOCX", "✅ Image inserted: %s", insertPath)

	return g.renderImageCaption(doc, elem)
}

// renderImageCaption escribe la leyenda de una imagen, si tiene.
func (g *DOCXGenerator) renderImageCaption(doc domain.Document, elem *ast.ImageElement) error {
	if elem.Caption == "" {
		return nil
	}
	// issue #239: Number lo asigna xref.Transform (built-in de #240)
	// antes de renderizar; sin Label nunca corrió y Number es 0.
	// Mismo texto que el HTML de core: {{variables}} sustituidas y el prefijo
	// en el idioma del documento ("Figure" con lang en*), no siempre "Figura".
	captionText := fieldVariables(elem.Caption, g.variables)
	if elem.Label != "" && elem.Number > 0 {
		captionText = fmt.Sprintf("%s %d: %s", xref.Labels(g.lang)[xref.KindFigure], elem.Number, captionText)
	}
	return g.renderFigureCaption(doc, captionText)
}

// prepareLocalImage resuelve una fuente de imagen local para insertarla en el
// DOCX: la confina a assetRoot, comprueba que exista y calcula su tamaño
// (natural, reducido para caber en la caja de texto; un SVG se rasteriza con
// Chromium). Devuelve la ruta a insertar y el tamaño, u ok=false después de
// dejar el aviso en el log. line 0 es una imagen inline, sin línea propia en
// el AST. La usan la imagen de bloque (renderImage) y la inline de un
// párrafo, ítem de lista o celda (docxImagePattern).
func (g *DOCXGenerator) prepareLocalImage(source string, line int, hasCaption bool) (string, domain.ImageSize, bool) {
	where := "inline image"
	if line > 0 {
		where = g.opts.where("line", line) + ": image"
	}
	// Una imagen remota nunca se descarga: el DOCX se arma en la máquina que
	// compila y un documento no confiable le haría pedir cualquier URL.
	if u, err := url.Parse(strings.TrimSpace(source)); err == nil && (u.Scheme != "" && u.Scheme != "file" || u.Host != "") {
		g.logger.Warn("DOCX: %s %q was not downloaded: DOCX output never fetches remote images", where, source)
		return "", domain.ImageSize{}, false
	}
	// elem.Source es contenido del documento (no confiable): docxgo lee el
	// path directo con os.ReadFile sin ninguna sanitización propia, a
	// diferencia del path HTML (que sí aplica SanitizeURL) — sin confinar
	// aquí, una ruta absoluta o con ".." copiaría un archivo local
	// arbitrario a word/media/ del .docx generado (ver
	// docs/SECURITY_AUDIT_2026-07.md, AL-4).
	imagePath := source
	if g.assetRoot != "" {
		confined, err := util.ResolveConfinedPathFrom(g.assetRoot, g.sourceDir, imagePath)
		if err != nil {
			g.logger.Warn("DOCX: Image source blocked (outside asset root): %s: %v", imagePath, err)
			return "", domain.ImageSize{}, false
		}
		imagePath = confined
	}

	// Los avisos citan la fuente tal como la escribió el autor y no
	// imagePath (tras ResolveConfinedPath es la ruta absoluta de la máquina
	// que compiló). "not found" es solo para un archivo que no existe; uno
	// que existe pero no se puede medir o insertar (dañado, 0x0, formato no
	// soportado) es otro error.
	if _, statErr := os.Stat(imagePath); statErr != nil {
		g.logger.Warn("DOCX: %s %q not found", where, source)
		return "", domain.ImageSize{}, false
	}

	// Tamaño natural, reducido si no cabe en la caja de texto. Un SVG entra
	// como PNG rasterizado con Chromium (ver rasterizeSVGImage) y un WebP
	// convertido a JPEG o PNG (ver convertWebP). Un SVG guardado con otra
	// extensión se reconoce por su contenido cuando los decoders de imagen no
	// lo leen.
	insertPath := imagePath
	var imageSize domain.ImageSize
	var err error
	isSVG := isSVGImageSource(imagePath)
	if !isSVG && fileIsWebP(imagePath) {
		// Un WebP entra como JPEG o PNG (Word no inserta WebP), con el
		// tamaño del archivo convertido, que es el del WebP.
		insertPath, err = g.convertWebP(imagePath)
		if err == nil {
			imageSize, err = g.fittedImageSize(insertPath, hasCaption)
		}
	} else if !isSVG {
		imageSize, err = g.fittedImageSize(imagePath, hasCaption)
		if err != nil && fileLooksLikeSVG(imagePath) {
			isSVG, err = true, nil
		}
	}
	if isSVG {
		var w, h float64
		insertPath, w, h, err = g.rasterizeSVGImage(imagePath, hasCaption)
		imageSize = imageSizeFromInches(w, h)
	}
	if err != nil {
		g.logger.Warn("DOCX: %s %q could not be inserted: %v", where, source, err)
		return "", domain.ImageSize{}, false
	}
	return insertPath, imageSize, true
}

// docxImageMinSideIn es el lado mínimo con que se muestra una imagen: un
// ícono de pocos píxeles o una franja de 1 px de alto quedan visibles en vez
// de reducirse a nada.
const docxImageMinSideIn = 0.1

// fittedImageSize da el tamaño de inserción de una imagen local: su tamaño
// natural (píxeles entre los DPI que declara el archivo, o 96 si no declara
// o declara algo fuera de 50-4800), sin agrandarla nunca, y reducida como una
// figura de mermaid para caber en la caja de texto (ver fitFigure). Antes se
// insertaba siempre a 6" de ancho, así que un ícono de 32 px ocupaba media
// página. El AST de imagen no trae ancho ni alto explícitos, así que no hay
// otra fuente de tamaño. Ver imageSizeFromInches para el lado mínimo.
//
// Devuelve error si no puede leer las dimensiones o alguna es 0. No hay
// tamaño de respaldo: docxgo decodifica con los mismos decoders, así que no
// podría insertarla de todos modos, y un ancho fijo con alto 0 le pide a
// docxgo derivar el alto de las dimensiones de la imagen, que con 0x0 da un
// cy negativo.
func (g *DOCXGenerator) fittedImageSize(path string, hasCaption bool) (domain.ImageSize, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return domain.ImageSize{}, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return domain.ImageSize{}, fmt.Errorf("cannot read image dimensions: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return domain.ImageSize{}, fmt.Errorf("image has no pixels (%dx%d)", cfg.Width, cfg.Height)
	}
	dpiX, dpiY := imageDPI(data)
	w, h := g.fitFigure(float64(cfg.Width)/dpiX, float64(cfg.Height)/dpiY, hasCaption)
	w, h = g.enforceMinSide(w, h, hasCaption)
	return imageSizeFromInches(w, h), nil
}

// widthOnlyImageSize es el tamaño de una figura generada (ecuación, mapa)
// que se inserta a un ancho fijo: el alto sale de la proporción de sus
// píxeles acá, no en docxgo, para que un PNG de 0x0 sea un error y no un
// extent negativo.
func widthOnlyImageSize(path string, widthIn float64) (domain.ImageSize, error) {
	f, err := os.Open(path)
	if err != nil {
		return domain.ImageSize{}, err
	}
	defer func() { _ = f.Close() }()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return domain.ImageSize{}, fmt.Errorf("cannot read image dimensions: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return domain.ImageSize{}, fmt.Errorf("image has no pixels (%dx%d)", cfg.Width, cfg.Height)
	}
	return imageSizeFromInches(widthIn, widthIn*float64(cfg.Height)/float64(cfg.Width)), nil
}

// enforceMinSide lleva el lado corto a docxImageMinSideIn conservando la
// proporción si así el lado largo todavía cabe en la caja; si no cabe (una
// franja de 3000x1 px), el lado largo se queda en la caja y el corto sube al
// mínimo por su cuenta, perdiendo la proporción antes que desaparecer.
func (g *DOCXGenerator) enforceMinSide(w, h float64, hasCaption bool) (float64, float64) {
	short := min(w, h)
	if short >= docxImageMinSideIn || short <= 0 {
		return max(w, docxImageMinSideIn), max(h, docxImageMinSideIn)
	}
	scale := docxImageMinSideIn / short
	if fw, fh := g.fitFigure(w*scale, h*scale, hasCaption); near2(fw, w*scale) && near2(fh, h*scale) {
		return fw, fh
	}
	return max(w, docxImageMinSideIn), max(h, docxImageMinSideIn)
}

func near2(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

// imageSizeFromInches arma el domain.ImageSize sin pasar por
// domain.NewImageSizeInches, que trunca a píxeles enteros: un lado de menos
// de 1 px quedaba en 0, y con los dos en 0 docxgo fallaba (y doclang lo
// reportaba como "Image not found"), o con uno solo en 0 salía cy="0". Los
// EMU se redondean desde las pulgadas y los píxeles nunca bajan de 1.
func imageSizeFromInches(w, h float64) domain.ImageSize {
	const emuPerInch, pxPerInch = 914400.0, 96.0
	return domain.ImageSize{
		WidthPx:   max(1, int(w*pxPerInch+0.5)),
		HeightPx:  max(1, int(h*pxPerInch+0.5)),
		WidthEMU:  max(1, int(w*emuPerInch+0.5)),
		HeightEMU: max(1, int(h*emuPerInch+0.5)),
	}
}

func (g *DOCXGenerator) renderMermaid(doc domain.Document, elem *ast.MermaidElement) error {
	if g.chromiumRenderer == nil {
		// Antes el diagrama desaparecía del documento sin más rastro que un
		// log genérico. Ahora queda un marcador en su lugar y un aviso que
		// dice cuál diagrama faltó y cómo arreglarlo.
		g.logger.Warn("DOCX: mermaid diagram (%s) at %s was not rendered: Chromium is not available. Install Chrome/Chromium/Edge, pass --chromium-path, or use --install-chromium", elem.DiagramType, g.opts.where("line", elem.Position.Line))
		return g.renderUnavailableCaptioned(doc, docxUnavailableDiagram, fieldVariables(elem.Title, g.variables))
	}

	g.logger.Info("DOCX", "Rendering Mermaid diagram (%s)...", elem.DiagramType)

	content := renderer.PrepareMermaidContent(elem.Content, elem.DiagramType)
	// 1600 es solo el alto inicial de la ventana en el core nuevo (la
	// captura es la caja del <svg>); con un core anterior es el alto del
	// contenedor fijo, así que no lo bajamos de lo que ya era.
	pngBytes, err := g.chromiumRenderer.RenderMermaidToPNGWithTheme(g.runCtx(), content, g.mermaidLayoutWidthPx(), 1600, g.diagramTheme)
	if err != nil {
		g.logger.Warn("DOCX: Failed to render mermaid: %v", err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableDiagram, fieldVariables(elem.Title, g.variables))
	}

	// Nombre por contenido: antes era mermaid_<tipo>.png, así que dos
	// diagramas del mismo tipo escribían el mismo archivo temporal.
	pngPath := filepath.Join(g.tempDir, "mermaid_"+diagramFileHash(elem.DiagramType, content, g.diagramTheme)+".png")
	if err := os.WriteFile(pngPath, pngBytes, 0o644); err != nil {
		return err
	}

	widthIn, heightIn, err := g.fitMermaidPNG(pngBytes, elem.Title != "")
	if err != nil {
		g.logger.Warn("DOCX: Failed to read mermaid PNG size: %v", err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableDiagram, fieldVariables(elem.Title, g.variables))
	}

	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}
	if elem.Title != "" {
		// La leyenda va en la misma página que su diagrama.
		if err := p.SetKeepNext(true); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}
	}

	img, err := p.AddImageWithSize(pngPath, imageSizeFromInches(widthIn, heightIn))
	if err != nil {
		g.logger.Warn("DOCX: Failed to insert mermaid image: %v", err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableDiagram, fieldVariables(elem.Title, g.variables))
	}
	setDOCXImageDescription(img, firstNonBlank(fieldVariables(elem.Title, g.variables), g.docxFigureAlt(docxUnavailableDiagram, elem.DiagramType)))

	if elem.Title != "" {
		if err := g.renderFigureCaption(doc, fieldVariables(elem.Title, g.variables)); err != nil {
			return err
		}
	}

	g.logger.Info("DOCX", "✅ Mermaid inserted (%.1f KB, %.2fx%.2f in)", float64(len(pngBytes))/1024, widthIn, heightIn)
	return nil
}

// Reglas de tamaño de las figuras rasterizadas (mermaid).
const (
	// cssPxPerInch: un px CSS mide 1/96 de pulgada, así que un diagrama a su
	// tamaño natural tiene texto del mismo cuerpo que el que mermaid dibuja
	// (16 px = 12 pt), parejo con el cuerpo del documento.
	cssPxPerInch = 96.0
	// mermaidPNGDeviceScale replica chromium.mermaidPNGDeviceScale (core):
	// el PNG trae 2 px por px CSS.
	mermaidPNGDeviceScale = 2.0
	// mermaidLayoutWidthFactor: el ancho de layout que ve mermaid antes de
	// dibujar es el ancho de la caja de texto por este factor. Un diagrama
	// que llena ese ancho se encoge un poco al insertarlo, en vez de que
	// mermaid lo comprima hasta que las etiquetas no quepan.
	mermaidLayoutWidthFactor = 1.5
	// figureCaptionReserveIn: alto que se le deja a la leyenda y al espaciado
	// del párrafo, para que figura y leyenda quepan juntas en una página.
	figureCaptionReserveIn = 0.6
	// figureSpacingReserveIn: margen para el espaciado del párrafo de la
	// figura aunque no tenga leyenda; sin él, una figura de alto exacto de
	// página empuja el párrafo siguiente y deja una página casi vacía.
	figureSpacingReserveIn = 0.3
)

// docxContentBoxInches devuelve el ancho y alto de la caja de texto (página
// menos márgenes) de la sección por defecto, en pulgadas.
func docxContentBoxInches(doc domain.Document) (float64, float64) {
	const twipsPerInch = 1440.0
	section, err := doc.DefaultSection()
	if err != nil || section == nil {
		// A4 con márgenes de 1", el default de docxgo.
		return 6.27, 9.69
	}
	size, margins := section.PageSize(), section.Margins()
	w := float64(size.Width-margins.Left-margins.Right) / twipsPerInch
	h := float64(size.Height-margins.Top-margins.Bottom) / twipsPerInch
	return w, h
}

func (g *DOCXGenerator) mermaidLayoutWidthPx() int {
	return int(g.contentWidthIn * cssPxPerInch * mermaidLayoutWidthFactor)
}

// fitMermaidPNG calcula el tamaño de inserción de un PNG de mermaid: su
// tamaño natural (px CSS a 96 por pulgada), sin agrandarlo nunca, y
// reducido para caber a lo ancho de la caja de texto y a lo alto de la
// página, menos lo que ocupe la leyenda. Antes se insertaba siempre a 6.5"
// de ancho: un diagrama alto se salía de la página, y el PNG de contenedor
// fijo dejaba el diagrama chico en medio de mucho blanco.
func (g *DOCXGenerator) fitMermaidPNG(pngBytes []byte, hasCaption bool) (float64, float64, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil {
		return 0, 0, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, fmt.Errorf("empty PNG (%dx%d)", cfg.Width, cfg.Height)
	}
	naturalW := float64(cfg.Width) / mermaidPNGDeviceScale / cssPxPerInch
	naturalH := float64(cfg.Height) / mermaidPNGDeviceScale / cssPxPerInch
	w, h := g.fitFigure(naturalW, naturalH, hasCaption)
	return w, h, nil
}

// fitFigure reduce (nunca agranda) una figura de tamaño natural w×h, en
// pulgadas, para que quepa a lo ancho de la caja de texto y a lo alto de la
// página, menos el espaciado del párrafo y, si la hay, la leyenda. Es la
// regla de mermaid y de las imágenes.
func (g *DOCXGenerator) fitFigure(w, h float64, hasCaption bool) (float64, float64) {
	maxH := g.contentHeightIn - figureSpacingReserveIn
	if hasCaption {
		maxH -= figureCaptionReserveIn
	}
	return fitInBox(w, h, g.contentWidthIn, maxH)
}

// fitInBox reduce (nunca agranda) w×h para que quepa en maxW×maxH,
// conservando la proporción.
func fitInBox(w, h, maxW, maxH float64) (float64, float64) {
	scale := 1.0
	if maxW > 0 && w*scale > maxW {
		scale = maxW / w
	}
	if maxH > 0 && h*scale > maxH {
		scale = maxH / h
	}
	return w * scale, h * scale
}

// fittedMathRenderer es RenderMathToFittedPNGWithTheme de core (PNG
// recortado a la ecuación, a 2 px por px CSS). Se pide por interfaz y no por
// nombre porque este módulo compila también contra el core publicado, que
// puede no tenerlo todavía; con ese core se cae al PNG de contenedor fijo.
type fittedMathRenderer interface {
	RenderMathToFittedPNGWithTheme(ctx context.Context, latex string, theme renderer.DiagramThemeColors) ([]byte, error)
}

// mathPNGDeviceScale es chromium.MathPNGDeviceScale (ver fittedMathRenderer
// sobre por qué no se nombra).
const mathPNGDeviceScale = 2.0

// rasterizeMath devuelve el PNG de la ecuación y el tamaño al que va en la
// página: el natural (el mismo cuerpo de letra que el HTML), reducido solo si
// no cabe. Antes era siempre un contenedor de 1600x400 px insertado a 4" de
// ancho, con la ecuación chica en medio de mucho blanco; ese camino queda
// solo para un core que todavía no tenga la captura recortada.
func (g *DOCXGenerator) rasterizeMath(elem *ast.MathElement) ([]byte, float64, float64, error) {
	if fr, ok := any(g.chromiumRenderer).(fittedMathRenderer); ok {
		pngBytes, err := fr.RenderMathToFittedPNGWithTheme(g.runCtx(), elem.Content, g.diagramTheme)
		if err != nil {
			return nil, 0, 0, err
		}
		w, h, err := pngNaturalInches(pngBytes, mathPNGDeviceScale)
		if err != nil {
			return nil, 0, 0, err
		}
		w, h = g.fitFigure(w, h, elem.Caption != "")
		return pngBytes, w, h, nil
	}
	pngBytes, err := g.chromiumRenderer.RenderMathToPNGWithTheme(g.runCtx(), elem.Content, 1600, 400, g.diagramTheme)
	if err != nil {
		return nil, 0, 0, err
	}
	w, h, err := pngNaturalInches(pngBytes, 1)
	if err != nil {
		return nil, 0, 0, err
	}
	return pngBytes, 4.0, 4.0 * h / w, nil
}

// pngNaturalInches es el tamaño en pulgadas de un PNG capturado a scale px
// por px CSS (96 px CSS por pulgada).
func pngNaturalInches(pngBytes []byte, scale float64) (float64, float64, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil {
		return 0, 0, fmt.Errorf("cannot read image dimensions: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, fmt.Errorf("image has no pixels (%dx%d)", cfg.Width, cfg.Height)
	}
	return float64(cfg.Width) / scale / cssPxPerInch, float64(cfg.Height) / scale / cssPxPerInch, nil
}

// diagramFileHash identifica un diagrama rasterizado por lo que lo
// determina: tipo, fuente y tema. Dos diagramas iguales comparten archivo
// (es el mismo PNG); dos distintos nunca.
func diagramFileHash(diagramType, content string, theme renderer.DiagramThemeColors) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00%+v", diagramType, content, theme)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// renderFigureCaption escribe la leyenda centrada en cursiva de una figura.
func (g *DOCXGenerator) renderFigureCaption(doc domain.Document, text string) error {
	captionPara, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := captionPara.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}
	if err := captionPara.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter)); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}

	r, err := captionPara.AddRun()
	if err != nil {
		return err
	}
	_ = r.SetText(text)
	if err := r.SetSize(g.parseSize(g.style.FontSizeBase) - 2); err != nil {
		return fmt.Errorf("invalid font size: %w", err)
	}
	_ = r.SetColor(g.parseColor(g.style.TextLightColor))
	_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
	_ = r.SetItalic(true)
	return nil
}

// renderMath rasteriza una ecuación LaTeX a PNG e la inserta (issue #239-B)
// — mismo patrón que renderMermaid: DOCX no puede embeber SVG/MathML, así
// que MathJax→SVG→PNG vía Chromium es la ruta pragmática. Fidelidad
// LaTeX→OMML nativa queda fuera de alcance (limitación documentada, misma
// clase que las ya conocidas de docx.go: bookmarks/hyperlinks reales).
func (g *DOCXGenerator) renderMath(doc domain.Document, elem *ast.MathElement) error {
	if image := MathImage(elem); image != "" {
		return g.renderMathImage(doc, elem, image)
	}
	if g.chromiumRenderer == nil {
		// Antes la ecuación desaparecía sin dejar marca y el aviso no decía
		// cuál era. Como mermaid: un marcador en su lugar y la línea.
		g.logger.Warn("DOCX: equation at %s was not rendered: Chromium is not available. Install Chrome/Chromium/Edge, pass --chromium-path, or use --install-chromium", g.opts.where("line", elem.Position.Line))
		return g.renderUnavailableCaptioned(doc, docxUnavailableEquation, fieldVariables(elem.Caption, g.variables))
	}

	g.logger.Info("DOCX", "Rendering equation...")

	pngBytes, widthIn, heightIn, err := g.rasterizeMath(elem)
	if err != nil {
		g.logger.Warn("DOCX: %s: failed to render equation: %v", g.opts.where("line", elem.Position.Line), err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableEquation, fieldVariables(elem.Caption, g.variables))
	}

	pngPath := fmt.Sprintf("%s/math_%s.png", g.tempDir, chromium.GenerateContentHash(elem.Content)[:12])
	if err := os.WriteFile(pngPath, pngBytes, 0644); err != nil {
		return err
	}

	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}

	img, err := p.AddImageWithSize(pngPath, imageSizeFromInches(widthIn, heightIn))
	if err != nil {
		g.logger.Warn("DOCX: Failed to insert equation image: %v", err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableEquation, fieldVariables(elem.Caption, g.variables))
	}
	setDOCXImageDescription(img, g.docxMathAlt(elem))
	if img == nil {
		g.logger.Warn("DOCX: ⚠️  Equation image object is nil after insertion")
	}

	if err := g.renderMathNumberAndCaption(doc, elem); err != nil {
		return err
	}

	sizeKB := float64(len(pngBytes)) / 1024
	g.logger.Info("DOCX", "✅ Equation inserted (%.1f KB)", sizeKB)

	return nil
}

// renderMathImage inserta el render previo de una ecuación (math-image-v1)
// sin Chromium, salvo que sea un SVG. La fuente pasa por prepareLocalImage,
// igual que una imagen de bloque: confinada a assetRoot, nunca descargada si
// es remota, a tamaño natural (su pHYs, si lo trae) reducido para caber.
// Número y leyenda son los de cualquier ecuación, y se conservan también
// debajo del marcador de no disponible, como en el HTML: un \ref del texto
// dice "Ecuación N" y el número tiene que verse.
func (g *DOCXGenerator) renderMathImage(doc domain.Document, elem *ast.MathElement, image string) error {
	unavailable := func() error {
		if err := g.renderUnavailable(doc, docxUnavailableEquation); err != nil {
			return err
		}
		return g.renderMathNumberAndCaption(doc, elem)
	}
	insertPath, imageSize, ok := g.prepareLocalImage(docxBlockImagePath(image), elem.Position.Line, elem.Caption != "")
	if !ok {
		return unavailable()
	}
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}
	// La ecuación va en la misma página que su número y su leyenda.
	if (elem.Label != "" && elem.Number > 0) || elem.Caption != "" {
		if err := p.SetKeepNext(true); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}
	}
	img, err := p.AddImageWithSize(insertPath, imageSize)
	if err != nil {
		g.logger.Warn("DOCX: %s: equation image %q could not be inserted: %v", g.opts.where("line", elem.Position.Line), image, err)
		return unavailable()
	}
	setDOCXImageDescription(img, g.docxMathAlt(elem))
	if err := g.renderMathNumberAndCaption(doc, elem); err != nil {
		return err
	}
	g.logger.Info("DOCX", "✅ Pre-rendered equation inserted: %s", image)
	return nil
}

// renderMathNumberAndCaption escribe, debajo de la ecuación, su "(N)" y su
// leyenda.
func (g *DOCXGenerator) renderMathNumberAndCaption(doc domain.Document, elem *ast.MathElement) error {
	// issue #239: Number lo asigna xref.Transform (built-in de #240) antes
	// de renderizar; sin Label nunca corrió y Number es 0. "(N)" es su
	// propia línea, separado del caption — mismo convenio que renderMathElement
	// (renderer/html.go).
	if elem.Label != "" && elem.Number > 0 {
		numPara, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := numPara.SetAlignment(domain.AlignmentCenter); err != nil {
			return fmt.Errorf("invalid alignment: %w", err)
		}
		r, err := numPara.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(fmt.Sprintf("(%d)", elem.Number))
		_ = r.SetColor(g.parseColor(g.style.TextLightColor))
		_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
	}

	if elem.Caption != "" {
		captionPara, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := captionPara.SetAlignment(domain.AlignmentCenter); err != nil {
			return fmt.Errorf("invalid alignment: %w", err)
		}
		r, err := captionPara.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(fieldVariables(elem.Caption, g.variables))
		if err := r.SetSize(g.parseSize(g.style.FontSizeBase) - 2); err != nil {
			return fmt.Errorf("invalid font size: %w", err)
		}
		_ = r.SetColor(g.parseColor(g.style.TextLightColor))
		_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
		_ = r.SetItalic(true)
	}
	return nil
}

func (g *DOCXGenerator) renderChart(doc domain.Document, elem *ast.ChartElement) error {
	// Intenta el render nativo (go-analyze/charts, sin Chromium) primero —
	// mismo criterio que chromium.ChartFetcher.renderFunc (chart_fetcher.go)
	// usa cuando SÍ hay un ChromiumRenderer disponible. Acá, además, cubre
	// el caso en que needsChromiumRendering nunca instanció uno porque
	// TryAllChartsNative ya había aprobado todo el documento (issue "quitar
	// Chrome del pipeline") — sin este intento, ese camino dejaría
	// g.chromiumRenderer en nil y el chart desaparecería en silencio.
	var pngBytes []byte
	// La imagen va sin título: sale abajo, como leyenda.
	bare := renderer.ChartWithoutTitle(elem)
	if data, ok, err := renderer.RenderChartNativePNG(bare, 2400, 1500); ok && err == nil {
		g.logger.Info("DOCX", "Rendering chart (%s) natively (no Chromium)...", elem.ChartType)
		pngBytes = data
	} else {
		if g.chromiumRenderer == nil {
			// Antes el chart se omitía sin dejar nada en su lugar; ahora
			// queda el mismo marcador que un mermaid o un mapa sin Chromium.
			g.logger.Warn("DOCX: chart (%s) at %s was not rendered: Chromium is not available. Install Chrome/Chromium/Edge, pass --chromium-path, or use --install-chromium", elem.ChartType, g.opts.where("line", elem.Position.Line))
			return g.renderUnavailableCaptioned(doc, docxUnavailableChart, fieldVariables(elem.Title, g.variables))
		}

		g.logger.Info("DOCX", "Rendering Chart.js chart (%s)...", elem.ChartType)

		// Generar configuración de Chart.js optimizada para exportación a PNG
		chartConfig := renderer.GenerateChartConfigForExport(bare)

		// Renderizar a PNG usando ChromiumRenderer con alta resolución para mejor calidad en Word
		// 2400x1500 pixels = buena calidad para impresión y pantalla
		chromiumBytes, chromiumErr := g.chromiumRenderer.RenderChartToPNG(g.runCtx(), chartConfig, 2400, 1500)
		if chromiumErr != nil {
			g.logger.Warn("DOCX: Failed to render chart: %v", chromiumErr)
			return g.renderUnavailableCaptioned(doc, docxUnavailableChart, fieldVariables(elem.Title, g.variables))
		}
		pngBytes = chromiumBytes
	}

	// Guardar PNG temporalmente
	pngPath := fmt.Sprintf("%s/chart_%s.png", g.tempDir, sanitizeBookmarkID(elem.ChartType))
	if err := os.WriteFile(pngPath, pngBytes, 0644); err != nil {
		return err
	}

	// Insertar imagen en documento
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}
	if elem.Title != "" {
		// La leyenda va en la misma página que su gráfica.
		if err := p.SetKeepNext(true); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}
	}

	// 6.5" de ancho y el alto de la proporción del PNG. Antes el alto era
	// fijo (4.1", la proporción 1.6:1 del contenedor de captura), pero core
	// recorta la captura al canvas: un chart que Chart.js dibuja a 2:1 sale
	// de 2400x1200 y a 4.1" quedaba estirado.
	imageSize, err := widthOnlyImageSize(pngPath, 6.5)
	if err != nil {
		g.logger.Warn("DOCX: Failed to read chart image size: %v", err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableChart, fieldVariables(elem.Title, g.variables))
	}
	img, err := p.AddImageWithSize(pngPath, imageSize)
	if err != nil {
		g.logger.Warn("DOCX: Failed to insert chart image: %v", err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableChart, fieldVariables(elem.Title, g.variables))
	}
	setDOCXImageDescription(img, firstNonBlank(fieldVariables(elem.Title, g.variables), chartOptionsTitle(elem), g.docxFigureAlt(docxUnavailableChart, elem.ChartType)))

	if img == nil {
		g.logger.Warn("DOCX: ⚠️  Image object is nil after insertion")
	} else {
		g.logger.Debug("DOCX", "Image object created successfully")
	}

	// El título va como leyenda, igual que el de un mermaid o un mapa. Antes
	// iba dentro del PNG del dibujo nativo, encimado con la leyenda de las
	// series, y una gráfica dibujada con Chromium salía sin título.
	if elem.Title != "" {
		if err := g.renderFigureCaption(doc, fieldVariables(elem.Title, g.variables)); err != nil {
			return err
		}
	}

	sizeKB := float64(len(pngBytes)) / 1024
	g.logger.Info("DOCX", "✅ Chart inserted (%.1f KB)", sizeKB)

	return nil
}

func (g *DOCXGenerator) renderMap(doc domain.Document, elem *ast.MapElement) error {
	g.logger.Info("DOCX", "Rendering Leaflet map (%s, zoom=%d)...", elem.MapType, elem.Zoom)

	// El mapa nativo cubre los datos vectoriales habituales (markers, rutas,
	// áreas y heatmap) sin proceso de navegador. Compartir BuildMapConfig con
	// HTML/PPTX evita que cada exportador traduzca el AST de forma distinta.
	// Los tiles salen de la red (OpenStreetMap, ArcGIS o --tile-server):
	// con --no-network el mapa queda como marcador sin intentarlo (issue
	// #472).
	if g.opts.NoNetwork {
		g.logger.Warn("DOCX: %s: map not rendered: --no-network forbids downloading map tiles", g.opts.where("line", elem.Position.Line))
		return g.renderUnavailableCaptioned(doc, docxUnavailableMap, fieldVariables(elem.Title, g.variables))
	}
	mapConfig, err := withTileServer(renderer.BuildMapConfig(elem, nil), g.opts.TileServer, g.opts.TileUserAgent, g.opts.TileAttribution)
	if err != nil {
		return err
	}
	pngBytes, err := renderer.RenderMapNativePNG(g.runCtx(), mapConfig, 1200, 800)
	if err != nil {
		// El navegador sigue siendo un respaldo para cualquier variante que el
		// renderer nativo aún no soporte, pero ya no es una precondición para
		// que un DOCX con mapas se genere.
		if g.chromiumRenderer == nil {
			g.logger.Warn("DOCX: Native map render failed and Chromium is unavailable: %v", err)
			return g.renderUnavailableCaptioned(doc, docxUnavailableMap, fieldVariables(elem.Title, g.variables))
		}
		g.logger.Warn("DOCX: Native map render failed; falling back to Chromium: %v", err)
		pngBytes, err = g.chromiumRenderer.RenderMapToPNG(g.runCtx(), mapConfig, 1200, 800)
		if err != nil {
			g.logger.Warn("DOCX: Failed to render map: %v", err)
			return g.renderUnavailableCaptioned(doc, docxUnavailableMap, fieldVariables(elem.Title, g.variables))
		}
	}

	// Guardar PNG temporalmente
	pngPath := fmt.Sprintf("%s/map_%s.png", g.tempDir, sanitizeBookmarkID(elem.MapType))
	if err := os.WriteFile(pngPath, pngBytes, 0644); err != nil {
		return err
	}

	// Insertar imagen en documento
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}

	if elem.Title != "" {
		// La leyenda va en la misma página que su mapa.
		if err := p.SetKeepNext(true); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}
	}

	imageSize, err := widthOnlyImageSize(pngPath, 6.0)
	if err != nil {
		g.logger.Warn("DOCX: %s: map image could not be inserted: %v", g.opts.where("line", elem.Position.Line), err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableMap, fieldVariables(elem.Title, g.variables))
	}
	img, err := p.AddImageWithSize(pngPath, imageSize)
	if err != nil {
		g.logger.Warn("DOCX: Failed to insert map image: %v", err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableMap, fieldVariables(elem.Title, g.variables))
	}
	setDOCXImageDescription(img, g.docxMapAlt(elem))

	if img == nil {
		g.logger.Warn("DOCX: ⚠️  Map image object is nil after insertion")
	}

	sizeKB := float64(len(pngBytes)) / 1024
	g.logger.Info("DOCX", "✅ Map inserted (%.1f KB)", sizeKB)

	// El título no va dentro de la imagen (MapConfig no lo lleva) y antes no
	// se escribía; el HTML de core sí lo muestra.
	if elem.Title != "" {
		return g.renderFigureCaption(doc, fieldVariables(elem.Title, g.variables))
	}
	return nil
}

func (g *DOCXGenerator) renderQuote(doc domain.Document, elem *ast.QuoteElement) error {
	// Un bloque con la barra del color de borde de cita, el texto en el
	// color de cita y en cursiva, y el fondo del tema si lo tiene
	// (professional no), como el <blockquote> del HTML y el PDF (ver
	// docx_box.go). Antes era solo una sangría.
	//
	// Una cita sin texto ni autor ("> " sola) no se dibuja, como antes: no
	// queda un bloque vacío con su barra.
	if g.quoteIsEmpty(elem) {
		return nil
	}
	if err := docxSpacer(doc, docxBoxSpaceBefore, true); err != nil {
		return err
	}
	restore := g.boxInks(g.style.QuoteBg, g.style.QuoteColor)
	err := g.renderBox(doc, docxBoxStyle{bar: g.style.QuoteBorderColor, bg: g.style.QuoteBg}, func(box domain.Document) error {
		if err := g.renderQuoteBody(box, elem); err != nil {
			return err
		}
		for _, p := range box.Paragraphs() {
			for _, r := range p.Runs() {
				_ = r.SetItalic(true)
			}
		}
		return g.renderQuoteFooter(box, elem)
	})
	restore()
	if err != nil {
		return err
	}
	return docxSpacer(doc, docxBoxSpaceAfter, false)
}

// quoteIsEmpty dice si una cita no tiene texto, autor ni fuente.
func (g *DOCXGenerator) quoteIsEmpty(elem *ast.QuoteElement) bool {
	if strings.TrimSpace(elem.Author) != "" || strings.TrimSpace(elem.Source) != "" {
		return false
	}
	for _, part := range g.bodyPartsWithVariables(elem.Content) {
		if part.items != nil {
			return false
		}
		for _, line := range part.lines {
			if strings.TrimSpace(line) != "" {
				return false
			}
		}
	}
	return true
}

// renderQuoteBody escribe el contenido de una cita con markdown inline. Una
// lista dentro de la cita sale como lista nativa y la prosa de alrededor en
// párrafos; sin listas, el párrafo de siempre. Las listas y los párrafos
// salen de la fuente sin sustituir; las {{variables}} se sustituyen en cada
// línea y cada item.
func (g *DOCXGenerator) renderQuoteBody(doc domain.Document, elem *ast.QuoteElement) error {
	quotePara := func() (domain.Paragraph, error) {
		p, err := doc.AddParagraph()
		if err != nil {
			return nil, err
		}
		if err := p.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter)); err != nil {
			return nil, fmt.Errorf("invalid spacing after: %w", err)
		}
		return p, nil
	}

	parts := g.bodyPartsWithVariables(elem.Content)
	if len(parts) == 1 && parts[0].items == nil {
		p, err := quotePara()
		if err != nil {
			return err
		}
		return g.renderInlineMarkdown(p, strings.Join(parts[0].lines, "\n"))
	}
	for _, part := range parts {
		if part.items != nil {
			if err := g.renderBodyListItems(doc, part.items, 0); err != nil {
				return err
			}
			continue
		}
		text := strings.TrimSpace(strings.Join(part.lines, " "))
		if strings.TrimSpace(text) == "" {
			continue
		}
		p, err := quotePara()
		if err != nil {
			return err
		}
		if err := g.renderInlineMarkdown(p, text); err != nil {
			return err
		}
	}
	return nil
}

// renderQuoteFooter escribe el autor y la fuente de una cita (AUTHOR:/SOURCE:
// en strict, "— Autor" en flex): antes no se escribían. Mismo formato que el
// <footer> del HTML de core, sin cursiva salvo la fuente.
func (g *DOCXGenerator) renderQuoteFooter(doc domain.Document, elem *ast.QuoteElement) error {
	if elem.Author == "" && elem.Source == "" {
		return nil
	}
	ap, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := ap.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter)); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	// Texto literal, sin markdown inline: el HTML tampoco lo interpreta en
	// autor y fuente (ProcessVariablesSecure).
	addRun := func(text string, italic bool) error {
		r, err := ap.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(text)
		if err := r.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
			return fmt.Errorf("invalid font size: %w", err)
		}
		_ = r.SetColor(g.parseColor(g.style.TextColor))
		_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
		return r.SetItalic(italic)
	}
	if elem.Author != "" {
		if err := addRun("— "+elem.Author, false); err != nil {
			return err
		}
	}
	if elem.Source != "" {
		if elem.Author != "" {
			if err := addRun(", ", false); err != nil {
				return err
			}
		}
		if err := addRun(elem.Source, true); err != nil {
			return err
		}
	}
	return nil
}

func (g *DOCXGenerator) renderMetric(doc domain.Document, elem *ast.MetricElement) error {
	if elem.Label != "" {
		if err := g.renderQuizPollQuestion(doc, elem.Label); err != nil {
			return err
		}
	}
	if err := g.renderQuizPollLine(doc, "", elem.Value, true, false); err != nil {
		return err
	}
	if elem.Delta != "" {
		if err := g.renderQuizPollLine(doc, "", elem.Delta, false, false); err != nil {
			return err
		}
	}
	if elem.Caption != "" {
		return g.renderQuizPollLine(doc, "", elem.Caption, false, true)
	}
	return nil
}

// renderQuiz y renderPoll escriben un quiz o un poll en el DOCX (issue #198).
//
// Un .docx no tiene interacción, así que el quiz sale RESUELTO: la opción
// correcta marcada y la explicación visible. Mismo criterio que el HTML
// estático de core, que PPTX y que la salida Markdown — un quiz que no se
// puede responder tiene que al menos enseñar la respuesta.
func (g *DOCXGenerator) renderQuiz(doc domain.Document, elem *ast.QuizElement) error {
	if err := g.renderQuizPollQuestion(doc, elem.Question); err != nil {
		return err
	}
	for i, option := range elem.Options {
		prefix := fmt.Sprintf("%d. ", i+1)
		if i == elem.Answer {
			prefix = "✅ " + prefix
		}
		if err := g.renderQuizPollLine(doc, prefix, option+quizPollResultSuffix(elem.Results, i), i == elem.Answer, false); err != nil {
			return err
		}
	}
	if label := labels.ForLanguage(g.lang).ResponseCount(elem.Responses); label != "" {
		if err := g.renderQuizPollLine(doc, "", label, false, true); err != nil {
			return err
		}
	}
	if elem.Explanation != "" {
		return g.renderQuizPollLine(doc, "", elem.Explanation, false, true)
	}
	return nil
}

func (g *DOCXGenerator) renderPoll(doc domain.Document, elem *ast.PollElement) error {
	if err := g.renderQuizPollQuestion(doc, elem.Question); err != nil {
		return err
	}
	for i, option := range elem.Options {
		if err := g.renderQuizPollLine(doc, fmt.Sprintf("%d. ", i+1), option+quizPollResultSuffix(elem.Results, i), false, false); err != nil {
			return err
		}
	}
	if label := labels.ForLanguage(g.lang).ResponseCount(elem.Responses); label != "" {
		return g.renderQuizPollLine(doc, "", label, false, true)
	}
	return nil
}

// quizPollResultSuffix agrega " — 40%" a una opción que trae results
// (quiz-poll-results-v1); vacío si no.
func quizPollResultSuffix(results []float64, i int) string {
	if label := renderer.QuizPollResultLabel(results, i); label != "" {
		return " — " + label
	}
	return ""
}

func (g *DOCXGenerator) renderQuizPollQuestion(doc domain.Document, question string) error {
	if question == "" {
		return nil
	}
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter) / 2); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	return g.renderQuizPollContent(p, question, true, false)
}

// renderQuizPollLine escribe una opción o la explicación, sangradas bajo la
// pregunta igual que los items de un checklist.
//
// prefix es el numerador ("1. ", "✅ 2. ") y va en su PROPIO run, separado del
// texto del autor: concatenarlos y mandar la cadena entera al renderer inline
// haría que el markdown del numerador —hoy ninguno, mañana cualquiera— se
// interpretara, y sobre todo desplaza los offsets de los patterns respecto del
// texto que el autor escribió.
func (g *DOCXGenerator) renderQuizPollLine(doc domain.Document, prefix, text string, bold, italic bool) error {
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetIndent(domain.Indentation{Left: 360}); err != nil {
		return fmt.Errorf("invalid indent: %w", err)
	}
	if err := p.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter) / 2); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	if prefix != "" {
		r, err := p.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(prefix)
		if err := r.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
			return fmt.Errorf("invalid font size: %w", err)
		}
		_ = r.SetColor(g.parseColor(g.style.TextColor))
		_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
		if bold {
			_ = r.SetBold(true)
		}
		if italic {
			_ = r.SetItalic(true)
		}
	}
	return g.renderQuizPollContent(p, text, bold, italic)
}

// renderQuizPollContent manda el texto del autor por el mismo renderer inline
// que usan párrafos, celdas de tabla y checklists, con el estilo del quiz
// (negrita en la pregunta y en la opción correcta, cursiva en la explicación)
// como base sobre CADA run que ese renderer produzca.
//
// Antes las tres cosas se escribían con un `SetText` directo, así que el
// contenido salía crudo: una pregunta `¿Cuál usa **negrita** y [Ctrl]{.kbd}?`
// llegaba al .docx con los asteriscos y las llaves a la vista. Es el único
// lugar del generador DOCX que se saltaba `walkDocxInlinePatterns`; párrafos,
// tablas y checklists ya pasaban por él.
//
// El estilo base va como postRun y no como un `SetText` previo porque
// walkDocxInlinePatterns crea un run por tramo: uno por el texto de relleno y
// uno por cada match de un pattern. postRun corre sobre todos, así que
// `**negrita**` dentro de la pregunta sale negrita-dentro-de-negrita en vez de
// perder el énfasis base en ese tramo. Corre DESPUÉS del style del pattern, y
// por eso solo estampa bold/italic: agregar acá tamaño, color o fuente pisaría
// la fuente monoespaciada que el pattern de código acaba de poner.
func (g *DOCXGenerator) renderQuizPollContent(p domain.Paragraph, text string, bold, italic bool) error {
	if text == "" {
		return nil
	}
	var base func(r domain.Run) error
	if bold || italic {
		base = func(r domain.Run) error {
			if bold {
				_ = r.SetBold(true)
			}
			if italic {
				_ = r.SetItalic(true)
			}
			return nil
		}
	}
	return g.renderInlineSource(p, text, base)
}

// renderSpecialBlock renderiza bloques especiales (info, warning, danger, success, tip)
func (g *DOCXGenerator) renderSpecialBlock(doc domain.Document, elem *ast.SpecialBlockElement) error {
	// Un bloque con barra en el color del tipo, el fondo del tipo y el texto
	// en su tinta (ver docx_box.go), como los avisos del HTML y el PDF. Word
	// no tiene la marca que el PDF dibuja con CSS y el tipo no puede
	// depender solo del color, así que el aviso lo nombra: su título en
	// negritas como primer renglón o, sin título, la etiqueta del tipo
	// ("Advertencia") en negritas al principio de su primer párrafo. Antes
	// salía un emoji con el título en un color fijo sobre el papel.
	colors := g.style.callout(elem.BlockType)
	label := docxCalloutLabel{text: strings.TrimSpace(elem.Title), color: colors.Label}
	ownLine := label.text != ""
	if !ownLine {
		// Un tipo desconocido no tiene etiqueta: sale con los colores de
		// info y su texto.
		label.text = labels.ForLanguage(g.lang).Callout.Title(elem.BlockType)
		ownLine = !g.specialBlockStartsWithProse(elem)
	}

	if err := docxSpacer(doc, docxBoxSpaceBefore, true); err != nil {
		return err
	}
	prevLabel := g.pendingLabel
	restore := g.boxInks(colors.Bg, colors.Ink)
	err := g.renderBox(doc, docxBoxStyle{bar: colors.Bar, bg: colors.Bg}, func(box domain.Document) error {
		g.pendingLabel = nil
		if inline, ok := box.(*docxBoxInline); ok {
			// Sin tabla propia, la etiqueta va sobre el fondo del bloque de
			// afuera (ver renderBox).
			label.color = inline.readable(label.color)
		}
		switch {
		case label.text == "":
		case ownLine:
			if err := g.renderCalloutTitle(box, label); err != nil {
				return err
			}
		default:
			g.pendingLabel = &label
		}
		return g.renderSpecialBlockBody(box, elem)
	})
	restore()
	g.pendingLabel = prevLabel
	if err != nil {
		return err
	}
	return docxSpacer(doc, docxBoxSpaceAfter, false)
}

// renderSpecialBlockBody escribe el contenido de un bloque especial. Con
// Elements (contenido anidado ya parseado: una lista, una tabla, otro
// ":::"), Elements es la fuente estructural, como en el HTML de core: la
// prosa suelta llega ahí como TextElement y lo demás se escribe con el mismo
// dispatcher que una sección. Antes se escribía Content línea por línea y
// una sublista perdía su nivel (o una tabla salía como texto con barras).
//
// Las listas y los párrafos de la prosa salen de la fuente sin sustituir;
// las {{variables}} se sustituyen en cada línea y cada item, como las arma
// el HTML (renderLiteralProse).
func (g *DOCXGenerator) renderSpecialBlockBody(doc domain.Document, elem *ast.SpecialBlockElement) error {
	if len(elem.Elements) == 0 {
		return g.renderSpecialBlockLines(doc, g.bodyPartsWithVariables(elem.Content))
	}
	for _, nested := range elem.Elements {
		if text, ok := nested.(*ast.TextElement); ok && text.Level == 0 {
			if err := g.renderSpecialBlockLines(doc, g.specialBlockTextParts(text)); err != nil {
				return err
			}
			continue
		}
		if err := g.renderElement(doc, nested); err != nil {
			return err
		}
	}
	return nil
}

// specialBlockTextParts son los tramos de un texto suelto de un bloque
// especial (ver renderSpecialBlockBody).
func (g *DOCXGenerator) specialBlockTextParts(text *ast.TextElement) []bodyPart {
	if text.IsRawHTML {
		return splitBody(docxHTMLVariables(text.Content, g.variables))
	}
	return g.bodyPartsWithVariables(text.Content)
}

// specialBlockStartsWithProse dice si el contenido de un bloque especial
// abre con un párrafo de prosa (no con una lista, una tabla, código u otro
// bloque): ahí va la etiqueta de un aviso sin título. Si no, la etiqueta va
// en su propio renglón.
func (g *DOCXGenerator) specialBlockStartsWithProse(elem *ast.SpecialBlockElement) bool {
	var parts []bodyPart
	if len(elem.Elements) > 0 {
		text, ok := elem.Elements[0].(*ast.TextElement)
		if !ok || text.Level != 0 {
			return false
		}
		parts = g.specialBlockTextParts(text)
	} else {
		parts = g.bodyPartsWithVariables(elem.Content)
	}
	if len(parts) == 0 || parts[0].items != nil {
		return false
	}
	for _, line := range parts[0].lines {
		if strings.TrimSpace(line) != "" {
			return true
		}
	}
	return false
}

// docxCalloutLabel es el título o la etiqueta de un aviso y su color.
type docxCalloutLabel struct {
	text, color string
}

// Aire antes y después de un aviso o una cita, fuera de su fondo (el 1.3em
// del HTML, contando el espacio del párrafo de al lado).
const (
	docxBoxSpaceBefore = 100
	docxBoxSpaceAfter  = 160
)

// docxSpacer es un párrafo vacío de twips de alto, para separar un bloque
// de lo que lo rodea (una tabla no tiene espacio antes ni después).
//
// El de antes del bloque va pegado a él (keepNext): sin eso corta el amarre
// de un encabezado con el bloque que le sigue, y el encabezado se queda solo
// al final de la hoja cuando el bloque ya no cabe.
func docxSpacer(doc domain.Document, twips int, keepNext bool) error {
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if keepNext {
		if err := p.SetKeepNext(true); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}
	}
	if err := p.SetSpacingAfter(0); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	if err := p.SetLineSpacing(domain.LineSpacing{Rule: domain.LineSpacingExact, Value: twips}); err != nil {
		return fmt.Errorf("invalid line spacing: %w", err)
	}
	return nil
}

// renderCalloutTitle escribe el título de un aviso (o su etiqueta, si el
// aviso no abre con prosa) en negritas como primer renglón.
//
// No lleva keepNext. Es el primer párrafo de la celda del bloque, y ahí
// Word y LibreOffice no lo leen como "este párrafo va con el siguiente" sino
// como "esta fila va con lo que sigue": un aviso que no cabía con lo que
// sigue en lo que restaba de la hoja se iba entero a la siguiente, y uno de
// varias hojas dejaba media hoja vacía después de su encabezado. En un aviso
// corto la fila no se parte (cantSplit), así que el título no se separa de
// su texto.
func (g *DOCXGenerator) renderCalloutTitle(doc domain.Document, label docxCalloutLabel) error {
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetSpacingAfter(40); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	return g.addLabelRun(p, label.text, label.color)
}

// addLabelRun agrega a p el texto de una etiqueta de aviso, en negritas.
func (g *DOCXGenerator) addLabelRun(p domain.Paragraph, text, color string) error {
	r, err := p.AddRun()
	if err != nil {
		return err
	}
	_ = r.SetText(text)
	if err := r.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
		return fmt.Errorf("invalid font size: %w", err)
	}
	_ = r.SetColor(g.parseColor(color))
	_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
	return r.SetBold(true)
}

// renderSpecialBlockLines escribe la prosa de un bloque especial (sus tramos,
// splitBody), un párrafo por línea.
func (g *DOCXGenerator) renderSpecialBlockLines(doc domain.Document, parts []bodyPart) error {
	// Una lista del bloque sale como lista nativa, no como líneas sueltas.
	for _, part := range parts {
		var err error
		if part.items != nil {
			err = g.renderBodyListItems(doc, part.items, 0)
		} else {
			err = g.renderSpecialBlockProse(doc, part.lines)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// renderSpecialBlockProse escribe prosa de un bloque, un párrafo por línea
// de la fuente (un salto de línea de un valor queda dentro de su párrafo,
// como un salto de línea de Word). El primero lleva la etiqueta pendiente de
// un aviso sin título (g.pendingLabel).
func (g *DOCXGenerator) renderSpecialBlockProse(doc domain.Document, lines []string) error {
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		contentPara, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := contentPara.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter) / 2); err != nil {
			return fmt.Errorf("invalid spacing after: %w", err)
		}
		if label := g.pendingLabel; label != nil {
			g.pendingLabel = nil
			if err := g.addLabelRun(contentPara, label.text+": ", label.color); err != nil {
				return err
			}
		}

		// Renderizar con soporte de inline markdown
		if err := g.renderInlineMarkdown(contentPara, line); err != nil {
			return err
		}
	}
	return nil
}

// renderCodeGroup renderiza un grupo de código con múltiples pestañas/lenguajes
func (g *DOCXGenerator) renderCodeGroup(doc domain.Document, elem *ast.CodeGroupElement) error {
	// Renderizar cada bloque de código con su etiqueta
	code := labels.ForLanguage(g.lang).Code
	for i, block := range elem.CodeBlocks {
		// Etiqueta del lenguaje/pestaña
		labelPara, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := labelPara.SetSpacingBefore(120); err != nil {
			return fmt.Errorf("invalid spacing before: %w", err)
		}
		if err := labelPara.SetSpacingAfter(30); err != nil {
			return fmt.Errorf("invalid spacing after: %w", err)
		}

		labelRun, err := labelPara.AddRun()
		if err != nil {
			return err
		}

		// La etiqueta no es código: sus {{variables}} se sustituyen fuera
		// de sus code spans, como en el HTML y el labelHTML de get_ast.
		label := fieldVariables(block.Label, g.variables)
		if label == "" {
			label = block.Language
		}
		if label == "" {
			label = fmt.Sprintf("%s %d", code, i+1)
		}

		_ = labelRun.SetText(fmt.Sprintf("▸ %s", label))
		if err := labelRun.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
			return fmt.Errorf("invalid font size: %w", err)
		}
		_ = labelRun.SetColor(domain.Color{R: 100, G: 100, B: 100})
		_ = labelRun.SetFont(domain.Font{Name: g.style.FontFamily})
		_ = labelRun.SetBold(true)

		// La etiqueta va con su bloque.
		if err := labelPara.SetKeepNext(true); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}

		// Bloque de código, con el mismo fondo que un bloque suelto.
		if err := g.renderCodeLines(doc, block.Language, block.Content); err != nil {
			return err
		}
	}
	if len(elem.CodeBlocks) == 0 {
		return nil
	}

	// Entre bloques los separa la etiqueta; después del último, lo mismo que
	// después de un bloque suelto.
	return g.addCodeSpacer(doc)
}

// renderPlantUML renderiza diagramas PlantUML descargando un PNG del mismo
// servidor que usan el HTML y el PDF: --plantuml-server (por defecto
// www.plantuml.com) o, con --diagram-backend=kroki, --kroki-server. Antes el
// DOCX tenía fijo www.plantuml.com y no respetaba ninguna de las dos
// (issue #472). Con --no-network no se pide nada y queda el marcador.
func (g *DOCXGenerator) renderPlantUML(doc domain.Document, elem *ast.PlantUMLElement) error {
	g.logger.Info("DOCX", "Rendering PlantUML diagram (%s)...", elem.DiagramType)

	if g.opts.NoNetwork {
		g.logger.Warn("DOCX: %s: PlantUML diagram not rendered: --no-network forbids contacting the diagram server", g.opts.where("line", elem.Position.Line))
		return g.renderUnavailableCaptioned(doc, docxUnavailableDiagram, fieldVariables(elem.Title, g.variables))
	}
	var fetcher renderer.PlantUMLFetcher
	if g.opts.DiagramBackend == "kroki" {
		fetcher = chromium.NewKrokiFetcher(g.opts.KrokiServer, "plantuml", "png", g.tempDir)
	} else {
		fetcher = chromium.NewPlantUMLFetcher(g.opts.PlantUMLServer, "png", g.tempDir)
	}

	// Descargar diagrama a archivo PNG
	content := renderer.ApplyPlantUMLTheme(renderer.SanitizePlantUMLContent(elem.Content), g.diagramTheme)
	assetPath, err := fetcher.FetchDiagramToAssets(g.runCtx(), content)
	if err != nil {
		g.logger.Warn("DOCX: Failed to fetch PlantUML diagram: %v", err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableDiagram, fieldVariables(elem.Title, g.variables))
	}

	// Construir path completo
	pngPath := fmt.Sprintf("%s/%s", g.tempDir, assetPath)

	// Insertar imagen
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}

	if elem.Title != "" {
		if err := p.SetKeepNext(true); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}
	}

	imageSize, err := g.fittedImageSize(pngPath, elem.Title != "")
	var img domain.Image
	if err == nil {
		img, err = p.AddImageWithSize(pngPath, imageSize)
	}
	if err != nil {
		g.logger.Warn("DOCX: Failed to insert PlantUML image: %v", err)
		return g.renderUnavailableCaptioned(doc, docxUnavailableDiagram, fieldVariables(elem.Title, g.variables))
	}
	setDOCXImageDescription(img, firstNonBlank(fieldVariables(elem.Title, g.variables), g.docxFigureAlt(docxUnavailableDiagram, "PlantUML "+elem.DiagramType)))

	// Obtener tamaño del archivo
	fileInfo, _ := os.Stat(pngPath)
	sizeKB := 0.0
	if fileInfo != nil {
		sizeKB = float64(fileInfo.Size()) / 1024.0
	}

	g.logger.Info("DOCX", "✅ PlantUML inserted (%.1f KB)", sizeKB)

	// Título si existe
	if elem.Title != "" {
		captionPara, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := captionPara.SetAlignment(domain.AlignmentCenter); err != nil {
			return fmt.Errorf("invalid alignment: %w", err)
		}
		if err := captionPara.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter)); err != nil {
			return fmt.Errorf("invalid spacing after: %w", err)
		}

		captionRun, err := captionPara.AddRun()
		if err != nil {
			return err
		}
		_ = captionRun.SetText(fieldVariables(elem.Title, g.variables))
		if err := captionRun.SetSize(g.parseSize(g.style.FontSizeBase) - 2); err != nil {
			return fmt.Errorf("invalid font size: %w", err)
		}
		_ = captionRun.SetColor(g.parseColor(g.style.TextLightColor))
		_ = captionRun.SetFont(domain.Font{Name: g.style.FontFamily})
		_ = captionRun.SetItalic(true)
	}

	return nil
}

// renderGrid renderiza un layout de grid con columnas
func (g *DOCXGenerator) renderGrid(doc domain.Document, elem *ast.GridElement) error {
	// En DOCX, no tenemos grids verdaderos, así que renderizamos cada columna
	// secuencialmente con un separador visual

	// Prosa suelta dentro del grid pero fuera de cualquier columna (issue #9)
	if elem.Content != "" {
		if err := g.renderParagraph(doc, elem.Content); err != nil {
			return err
		}
	}

	for i, column := range elem.Columns {
		// Título de columna (opcional, basado en el número)
		if len(elem.Columns) > 1 {
			headerPara, err := doc.AddParagraph()
			if err != nil {
				return err
			}
			if err := headerPara.SetSpacingBefore(120); err != nil {
				return fmt.Errorf("invalid spacing before: %w", err)
			}
			if err := headerPara.SetSpacingAfter(60); err != nil {
				return fmt.Errorf("invalid spacing after: %w", err)
			}

			headerRun, err := headerPara.AddRun()
			if err != nil {
				return err
			}
			_ = headerRun.SetText(fmt.Sprintf("• Columna %d", i+1))
			if err := headerRun.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
				return fmt.Errorf("invalid font size: %w", err)
			}
			_ = headerRun.SetColor(domain.Color{R: 120, G: 120, B: 120})
			_ = headerRun.SetFont(domain.Font{Name: g.style.FontFamily})
			_ = headerRun.SetItalic(true)
		}

		// Renderizar el contenido de la columna con indentación. Una columna
		// cruda (<<column>>/::: column, parseColumn en core/elements/grid.go)
		// solo puebla column.Content, y cada línea no vacía es un párrafo
		// (renderColumnLine). Una línea "## x" o "### x" no es un
		// encabezado: el HTML escribe la columna como prosa y en el AST no
		// lleva id (issue #562). Sale como subtítulo de columna, en negritas
		// y sin nivel de esquema ni marcador. Antes el DOCX la volvía un
		// encabezado de Word con su marcador, y ese marcador tomaba el id
		// derivado del texto sin pasar por la cuenta de ids únicos: un
		// vínculo #notas llegaba a la columna en el Word y al encabezado de
		// afuera en el HTML.
		originalSpacing := g.style.TextSpaceAfter
		g.style.TextSpaceAfter = fmt.Sprintf("%dpt", g.parseSize(g.style.TextSpaceAfter)/2)

		// Las {{variables}} se sustituyen en cada línea (docxProseLines), así
		// que un valor con un salto de línea no parte la línea.
		// Una línea dentro de una cerca de código nunca es un subtítulo
		// (columnFenceLines): el "## comentario" de un ```bash es código.
		prose := docxProseLines(column.Content, g.variables, docxLayoutLines)
		columnLines := strings.Split(column.Content, "\n")
		code := columnFenceLines(columnLines)
		for i, line := range columnLines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if code[i] {
				if err := g.renderParagraph(doc, prose[i]); err != nil {
					g.style.TextSpaceAfter = originalSpacing
					return err
				}
				continue
			}
			if err := g.renderColumnLine(doc, line, prose[i]); err != nil {
				g.style.TextSpaceAfter = originalSpacing
				return err
			}
		}

		// Columna tipada (issue #373, docs/portable-typed-columns.md):
		// column.Content viene vacío y column.Elements trae cada elemento ya
		// parseado (TEXT, POINTS, CODE, IMAGE, TABLE, QUOTE, CHECKLIST,
		// <<chart>>, etc.), en el orden en que aparecen en la fuente. Se
		// renderiza cada uno con el MISMO dispatcher que un elemento de
		// sección (g.renderElement), para que una tabla/imagen/chart dentro
		// de una columna salga igual que fuera de ella — algo que una
		// columna cruda, por ser texto sin parsear, nunca pudo representar.
		// Un TextElement sin Level no es un encabezado aunque diga "### x"
		// (renderColumnElement).
		for _, nested := range column.Elements {
			if err := g.renderColumnElement(doc, nested); err != nil {
				g.style.TextSpaceAfter = originalSpacing
				return err
			}
		}

		g.style.TextSpaceAfter = originalSpacing

		// Separador entre columnas (excepto la última)
		if i < len(elem.Columns)-1 {
			sepPara, err := doc.AddParagraph()
			if err != nil {
				return err
			}
			if err := sepPara.SetSpacingAfter(120); err != nil {
				return fmt.Errorf("invalid spacing after: %w", err)
			}

			sepRun, err := sepPara.AddRun()
			if err != nil {
				return err
			}
			_ = sepRun.SetText("─────────────────────")
			if err := sepRun.SetSize(g.parseSize(g.style.FontSizeBase) - 2); err != nil {
				return fmt.Errorf("invalid font size: %w", err)
			}
			_ = sepRun.SetColor(domain.Color{R: 200, G: 200, B: 200})
			_ = sepRun.SetFont(domain.Font{Name: g.style.FontFamily})
		}
	}

	// Espacio después del grid
	spacer, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := spacer.SetSpacingAfter(240); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	g.blockSpacers[spacer] = true

	return nil
}

// columnTextIsProse dice si elem, un elemento de una columna tipada de grid,
// es un TextElement que el HTML escribe como párrafo: sin Level y sin HTML
// crudo. En una columna un "### x" no es un encabezado tipado (ver "Typed
// columns" en core/spec/language-specification.md): el parser lo deja como
// texto, el HTML lo escribe como <p>### x</p> y no entra a la cuenta de ids
// únicos. Un encabezado de verdad (Level > 0, como el de un bloque ::: dentro
// de la columna) sigue siendo encabezado.
func columnTextIsProse(elem ast.Element) (*ast.TextElement, bool) {
	text, ok := elem.(*ast.TextElement)
	return text, ok && text.Level == 0 && !text.IsRawHTML
}

// renderColumnElement es renderElement para un elemento de una columna
// tipada de grid: un texto sin Level no es un encabezado aunque diga
// "### x" (columnTextIsProse), y sale con sus {{variables}} sustituidas como
// prosa. Si empieza con un subtítulo ("### x", ver renderColumnLine), sale
// como subtítulo de columna el texto entero: la línea más lo que el parser
// le unió (en flex, las líneas que siguen hasta una línea en blanco; en
// strict, todo el TEXT, aunque tenga líneas en blanco). El parser une esas
// líneas con espacio, así que el texto nunca trae un salto de línea; solo
// uno que llega por un --filter puede traerlo, y entonces la primera línea
// sale como subtítulo y el resto como párrafo. Fuera de una columna,
// renderElement sigue escribiendo ese texto como encabezado, que es lo que
// deja un --filter que arma un "### x" sin Level.
func (g *DOCXGenerator) renderColumnElement(doc domain.Document, elem ast.Element) error {
	text, ok := columnTextIsProse(elem)
	if !ok {
		return g.renderElement(doc, elem)
	}
	prevLine := g.renderLine
	g.renderLine = text.GetPosition().Line
	defer func() { g.renderLine = prevLine }()
	source := text.Content
	if first, _, _ := strings.Cut(source, "\n"); columnSubtitlePattern.MatchString(first) {
		lines := docxProseLines(source, g.variables, docxLayoutLines)
		if err := g.renderColumnLine(doc, first, lines[0]); err != nil {
			return err
		}
		if rest := strings.Join(lines[1:], "\n"); strings.TrimSpace(rest) != "" {
			return g.renderParagraph(doc, rest)
		}
		return nil
	}
	content := source
	if len(g.variables) > 0 && strings.Contains(content, "{{") {
		content = docxProseVariables(content, g.variables, docxLayoutLines)
	}
	return g.renderParagraph(doc, content)
}

// columnSubtitlePattern es una línea "## x", "### x" o "#### x" de una
// columna de grid, con texto que no es solo espacios ("###   " es un párrafo
// tal cual, como en el HTML): las mismas formas que el DOCX escribía antes como
// encabezado de Word (docxLevelessHeadingPatterns, sin las de HTML). El grupo
// 1 es el texto del subtítulo.
var columnSubtitlePattern = regexp.MustCompile(`^#{2,4} (.*\S.*)`)

// renderColumnLine escribe una línea de una columna de grid. source es la
// línea de la fuente, que decide qué es, y text la misma línea con sus
// {{variables}} sustituidas, que es lo que se escribe. Una línea "### x"
// (columnSubtitlePattern) es un subtítulo de columna: un párrafo con el texto
// sin los "#", todo en negritas y pegado al párrafo que sigue (keepNext),
// pero sin estilo de encabezado, sin nivel de esquema y sin marcador (issue
// #562). Así no entra al campo TOC (que lleva \u y toma los párrafos con
// nivel de esquema), ni al panel de navegación de Word, ni a la cuenta de
// ids: en el HTML la línea no es un encabezado ni tiene id, y un vínculo
// interno tiene que llegar al mismo lugar en los dos. Cualquier otra línea,
// también un <h3>x</h3> escrito en la fuente (que el HTML escapa), es un
// párrafo con su texto tal cual.
func (g *DOCXGenerator) renderColumnLine(doc domain.Document, source, text string) error {
	m := columnSubtitlePattern.FindStringSubmatchIndex(source)
	if m == nil || !strings.HasPrefix(text, source[:m[2]]) {
		return g.renderParagraph(doc, text)
	}
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetSpacingAfter(g.parseTwips(g.style.TextSpaceAfter)); err != nil {
		return fmt.Errorf("invalid spacing after: %w", err)
	}
	if err := p.SetKeepNext(true); err != nil {
		return fmt.Errorf("invalid keepNext: %w", err)
	}
	return g.renderInlineSource(p, text[m[2]:], func(r domain.Run) error {
		return r.SetBold(true)
	})
}

// renderPlaceholder renderiza un placeholder de texto para elementos que fallaron
func (g *DOCXGenerator) renderPlaceholder(doc domain.Document, text string) error {
	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}

	r, err := p.AddRun()
	if err != nil {
		return err
	}
	_ = r.SetText(fmt.Sprintf("[%s]", text))
	if err := r.SetSize(g.parseSize(g.style.FontSizeBase)); err != nil {
		return fmt.Errorf("invalid font size: %w", err)
	}
	_ = r.SetColor(g.parseColor(g.style.TextLightColor))
	_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
	_ = r.SetItalic(true)

	return nil
}

// renderMedia renderiza un MediaElement vía AddHyperlink (issue #36) —
// docxgo no soporta embeber audio/video real (ni <p:pic> con videoFile ni
// p:media, ver github.com/mmonterroca/pptxgo para el mismo límite del lado
// PPTX). NOTA: en docxgo v2.1.1, AddHyperlink registra la relación
// (relManager.AddHyperlink) pero NO envuelve el run en un <w:hyperlink
// r:id="...">  — solo aplica el estilo visual (azul + subrayado) al texto
// (ver internal/core/paragraph.go:100-132 del módulo vendido). El resultado
// es texto con apariencia de link, NO un link clickeable real — un bug de
// la librería, no de este código. Se usa igual, en vez de armar el estilo a
// mano, porque (a) muestra la URL real como texto visible en vez de un
// placeholder genérico, que sigue siendo estrictamente mejor que perder el
// dato, y (b) si docxgo corrige AddHyperlink en una versión futura, este
// código empieza a producir un link real sin cambios. Mismas reglas de
// seguridad que el path HTML (core/renderer/html.go renderMediaElement),
// con una diferencia importante: acá se usa renderer.ValidateURLScheme, NO
// SanitizeURL. SanitizeURL aplica EscapeHTMLAttribute encima del allowlist
// de esquema — correcto para interpolar en un atributo HTML, pero el
// target del hyperlink de DOCX y el texto visible no son HTML, así que esa
// escapada solo mete entidades (`&amp;`) literales en una URL con query
// string. Un source vacío se distingue de uno bloqueado con mensajes
// distintos.
func (g *DOCXGenerator) renderMedia(doc domain.Document, elem *ast.MediaElement) error {
	text := labels.ForLanguage(g.lang).Media
	label := text.Type(elem.MediaType)

	source := strings.TrimSpace(elem.Source)
	if source == "" {
		return g.renderPlaceholder(doc, fmt.Sprintf(text.MissingSource, label))
	}
	safeSource := renderer.ValidateURLScheme(source)
	if safeSource == "" {
		g.logger.Warn("DOCX: Media source blocked (dangerous scheme): %s", source)
		return g.renderPlaceholder(doc, fmt.Sprintf(text.BlockedSource, label))
	}

	p, err := doc.AddParagraph()
	if err != nil {
		return err
	}
	if err := p.SetAlignment(domain.AlignmentCenter); err != nil {
		return fmt.Errorf("invalid alignment: %w", err)
	}

	displayText := fmt.Sprintf("[%s: %s]", label, safeSource)
	if _, err := p.AddHyperlink(safeSource, displayText); err != nil {
		g.logger.Warn("DOCX: Failed to insert media hyperlink %s: %v", safeSource, err)
		g.unavailable.add("media", g.renderLine, source)
		return g.renderPlaceholder(doc, fmt.Sprintf(text.UnavailableSource, label, safeSource))
	}

	// Pie de la figura (media-figure-v1): mismo estilo que el pie de una
	// ecuación o una imagen. El poster no tiene representación en DOCX: el
	// documento enlaza el video, no lo incrusta.
	if elem.Caption != "" {
		captionPara, err := doc.AddParagraph()
		if err != nil {
			return err
		}
		if err := captionPara.SetAlignment(domain.AlignmentCenter); err != nil {
			return fmt.Errorf("invalid alignment: %w", err)
		}
		r, err := captionPara.AddRun()
		if err != nil {
			return err
		}
		_ = r.SetText(fieldVariables(elem.Caption, g.variables))
		if err := r.SetSize(g.parseSize(g.style.FontSizeBase) - 2); err != nil {
			return fmt.Errorf("invalid font size: %w", err)
		}
		_ = r.SetColor(g.parseColor(g.style.TextLightColor))
		_ = r.SetFont(domain.Font{Name: g.style.FontFamily})
		_ = r.SetItalic(true)
	}

	return nil
}

// WalkElements recorre con ast.Walk todos los elementos del documento,
// también los de una columna tipada o de un bloque especial con Elements,
// hasta que visit devuelva false. Antes el DOCX solo miraba block.Elements,
// así que un mermaid o una ecuación dentro de un ":::" (o de una columna) no
// inicializaba Chromium y el elemento salía como marcador de no disponible.
// pipeline.ChromiumRequirements usa el mismo recorrido para que su chequeo
// previo y el generador no difieran.
func WalkElements(astDoc *ast.AST, visit func(ast.Element) bool) {
	if astDoc == nil {
		return
	}
	stop := errors.New("stop")
	_ = ast.Walk(astDoc, func(n ast.Node) error {
		if elem, ok := n.(ast.Element); ok && !visit(elem) {
			return stop
		}
		return nil
	})
}

// needsChromiumRendering verifica si necesitamos Chromium
func (g *DOCXGenerator) needsChromiumRendering(astDoc *ast.AST) bool {
	// Un SVG local, en cualquier lugar del documento, se rasteriza con
	// Chromium (rasterizeSVGImage).
	if HasSVGImages(astDoc) {
		return true
	}
	needs := false
	WalkElements(astDoc, func(elem ast.Element) bool {
		switch e := elem.(type) {
		// MathElement faltaba acá: renderMath ya usa chromiumRenderer
		// (RenderMathToPNG) pero, sin este case, un documento cuyo
		// único elemento rico es una ecuación nunca inicializa
		// chromiumRenderer, así que renderMath cae en su guarda de nil
		// y la ecuación desaparece del DOCX en silencio — math estaba
		// soportado solo nominalmente.
		// MapElement no está aquí: renderMap intenta primero el renderer
		// nativo y solo usa Chromium como respaldo si ya fue necesario por
		// algún otro elemento. Así un DOCX con solo mapas no arranca un
		// navegador de forma implícita.
		case *ast.ChartElement, *ast.MermaidElement:
			needs = true
		case *ast.MathElement:
			// Un render previo (math-image-v1) se inserta sin Chromium,
			// salvo que sea SVG.
			needs = MathNeedsChromiumDOCX(e)
		case *ast.ImageElement:
			// Un SVG local se rasteriza con Chromium (rasterizeSVGImage).
			if isSVGImageSource(e.Source) {
				needs = true
			}
		}
		return !needs
	})
	return needs
}

// canRenderWithoutChromium recognizes the subset the DOCX writer can render
// natively. Maps have their own native renderer and charts already expose a
// capability gate; Mermaid and Math deliberately return false because their
// DOCX paths rasterize through Chromium.
func (g *DOCXGenerator) canRenderWithoutChromium(astDoc *ast.AST) bool {
	// Un SVG local, en cualquier lugar del documento, se rasteriza con
	// Chromium (rasterizeSVGImage).
	if HasSVGImages(astDoc) {
		return false
	}
	native := true
	WalkElements(astDoc, func(elem ast.Element) bool {
		switch e := elem.(type) {
		case *ast.ChartElement:
			// Elegibilidad no basta: un chart de tipo soportado con datos
			// malformados fallará al rasterizar. Si no comprobamos el render
			// real acá, renderChart se quedaría sin Chromium y lo omitiría.
			width, height := renderer.ChartDimensions(e)
			_, ok, err := renderer.RenderChartNativePNG(e, width, height)
			if !ok || err != nil {
				native = false
			}
		case *ast.MermaidElement:
			native = false
		case *ast.MathElement:
			native = !MathNeedsChromiumDOCX(e)
		case *ast.ImageElement:
			if isSVGImageSource(e.Source) {
				native = false
			}
		}
		return native
	})
	return native
}
