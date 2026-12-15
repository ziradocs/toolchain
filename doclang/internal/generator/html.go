// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"os"
	"path/filepath"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/renderer/chromium"
	"go.ziradocs.com/core/v2/util"
)

// HTMLGenerator genera documentos HTML
type HTMLGenerator struct {
	logger util.Logger
}

// NewHTMLGenerator crea un nuevo generador HTML
func NewHTMLGenerator(log util.Logger) *HTMLGenerator {
	return &HTMLGenerator{
		logger: log,
	}
}

// Generate genera un documento HTML usando el renderer compartido de core
func (h *HTMLGenerator) Generate(doc *ast.AST, outputFile string, opts GeneratorOptions) error {
	h.logger.Info("HTML", "Building HTML document...")

	// El <title> y el encabezado y el pie de vista de página (ver
	// DocumentTitle).
	title := outputTitle(doc, opts.Title)

	// Determinar outputDir (directorio donde se guarda el HTML)
	outputDir := filepath.Dir(outputFile)

	// 🆕 Inicializar Chromium renderer si algún modo offline está habilitado
	var chromiumRenderer *chromium.ChromiumRenderer
	var nativeChartFetcher *renderer.NativeChartFetcher

	// needsBrowser por elemento exige DOS cosas: el modo pedido Y que el
	// documento realmente traiga ese tipo de elemento (issue "quitar Chrome
	// del pipeline") — --render-mode aplica el mismo modo a mermaid/chart/
	// map/math a la vez, sin importar qué elementos tenga el documento; sin
	// el segundo chequeo, un documento de solo texto+mermaid con
	// --render-mode offline-inline igual pedía Chromium para chart/map/math
	// que nunca aparecen. Mismo criterio que slidelang's hasChromiumOnlyElements.
	mermaidNeedsBrowser := (opts.MermaidMode == "offline-assets" || opts.MermaidMode == "offline-inline") &&
		opts.DiagramBackend != "kroki" && // KrokiFetcher no depende de Chromium
		renderer.HasMermaidElements(doc)
	chartNeedsBrowser := (opts.ChartMode == "offline-assets" || opts.ChartMode == "offline-inline") &&
		renderer.HasChartElements(doc)
	mapNeedsBrowser := (opts.MapMode == "offline-assets" || opts.MapMode == "offline-inline") &&
		renderer.HasMapElements(doc)
	// Una fórmula con render previo (math-image-v1) no se compone: solo
	// cuentan las que no lo traen.
	mathNeedsBrowser := (opts.MathMode == "offline-assets" || opts.MathMode == "offline-inline") &&
		HasUnrenderedMath(doc)

	needsChromium := mermaidNeedsBrowser || chartNeedsBrowser || mapNeedsBrowser || mathNeedsBrowser

	// issue "quitar Chrome del pipeline": si lo ÚNICO que pide navegador es
	// el chart (nada de mermaid/map/math en modo offline), y TODOS los
	// charts del documento rasterizan nativo con éxito, evitar instanciar
	// Chromium por completo — mismo patrón que
	// slidelang/internal/generator/offline.go's tryBuildNativeContext
	// (issue #164), extraído a renderer.TryAllChartsNative para que ambos
	// CLIs lo reusen.
	if needsChromium && chartNeedsBrowser && !mermaidNeedsBrowser && !mapNeedsBrowser && !mathNeedsBrowser {
		if fetcher, ok := renderer.TryAllChartsNative(doc, opts.ImageFormat, opts.DiagramBackend); ok {
			nativeChartFetcher = fetcher
			needsChromium = false
			h.logger.Info("HTML", "✅ Chart rendering habilitado sin Chromium (todos los charts son nativo-capaces)")
		}
	}

	if needsChromium {
		h.logger.Info("HTML", "Initializing Chromium renderer for offline mode...")

		// Crear adaptador de logger
		logAdapter := &renderer.ChromiumLoggerAdapter{Logger: h.logger}

		// Inicializar ChromiumRenderer
		chromiumR, err := chromium.NewChromiumRenderer(opts.runContext(), opts.ChromiumPath, opts.InstallChromium, logAdapter)
		if err != nil {
			return fmt.Errorf("failed to initialize Chromium renderer: %w", err)
		}
		defer chromiumR.Close()
		if err := restrictNetworkFn(chromiumR, opts); err != nil {
			return err
		}

		chromiumRenderer = chromiumR

		h.logger.Info("HTML", "✅ Offline rendering enabled (Mermaid: %s, Charts: %s, Maps: %s)",
			opts.MermaidMode, opts.ChartMode, opts.MapMode)
	}

	// Configurar opciones de renderizado usando el renderer del core
	renderOpts := renderer.DocumentHTMLOptions{
		Title:              title,
		TOC:                opts.TOC,
		TOCDepth:           opts.TOCDepth,
		Numbering:          opts.Numbering,
		PageBreaks:         opts.PageBreaks,
		Theme:              opts.Theme,
		ThemeVariables:     htmlThemeVariables(opts.ThemeVariables, opts.ThemeExternal), // variables del tema (+ superficies derivadas si es externo)
		DiagramThemeColors: resolveDiagramThemeColors(opts.ThemeVariables),
		ShowHeaders:        opts.ShowHeaders,       // 🆕 Para page-view
		ShowFooters:        opts.ShowFooters,       // 🆕 Para page-view
		InteractiveViewer:  opts.InteractiveViewer, // 🆕 Viewer interactivo
		HeaderFooter:       opts.HeaderFooter,      // 🆕 header:/footer:/layout_defaults: (issue #117)
		Watermark:          opts.Watermark,         // watermark: front matter (issue #179)
		EmbedAssets:        true,
		// PlantUML/Mermaid/Chart/Map modes: DocumentHTMLOptions.GenerateDocumentHTML
		// no las usa para construir fetchers (eso es ctx, abajo — issue #134/G1b),
		// pero generateDocumentScripts (document_html.go) sigue leyendo estos
		// mismos campos de opts, independientemente de ctx, para decidir si emitir
		// los <script>/<link> CDN de mermaid/chart.js/leaflet — dejarlos en "" acá
		// haría que un render offline-inline/offline-assets igual cargara los CDN.
		PlantUMLMode:   opts.PlantUMLMode,
		PlantUMLServer: opts.PlantUMLServer,
		PlantUMLFormat: opts.PlantUMLFormat,
		MermaidMode:    opts.MermaidMode,
		ChartMode:      opts.ChartMode,
		MapMode:        opts.MapMode,
		MathMode:       opts.MathMode,
		// Image format options (for charts and maps in offline modes)
		ImageFormat: opts.ImageFormat, // 🆕 "png" o "webp"
		WebPQuality: opts.WebPQuality, // 🆕 Calidad WebP (1-100)
	}

	// Bloque de título (documentTitleBlock): solo en la página sin viewer,
	// la misma que se imprime a PDF. El viewer interactivo (que doclang
	// build usa cuando hay índice) no cambia: su barra lateral es el índice
	// y el cuerpo empieza en la primera sección, como antes.
	if !opts.InteractiveViewer {
		renderOpts.TitleBlock = documentTitleBlock(doc, opts)
	}

	// ctx controla el rendering offline de mermaid/chart/map/plantuml (issue
	// #92); se arma explícitamente acá (issue #134/G1b) en vez de que
	// GenerateDocumentHTML lo construya internamente a partir de
	// ChromiumRenderer — ver renderer/chromium/render_context.go.
	ctx := chromium.NewRenderContext(chromiumRenderer, chromium.RenderContextOptions{
		PlantUMLMode:       opts.PlantUMLMode,
		PlantUMLServer:     opts.PlantUMLServer,
		PlantUMLFormat:     opts.PlantUMLFormat,
		MermaidMode:        opts.MermaidMode,
		ChartMode:          opts.ChartMode,
		MapMode:            opts.MapMode,
		MathMode:           opts.MathMode,
		ImageMode:          opts.ImageMode, // issue #167
		AssetRoot:          opts.AssetRoot, // issue #167 — antes solo llegaba a DOCX
		AssetBaseDir:       opts.SourceDir, // fuentes relativas contra el archivo fuente
		OutputDir:          outputDir,
		ImageFormat:        opts.ImageFormat,
		WebPQuality:        opts.WebPQuality,
		DiagramBackend:     opts.DiagramBackend,
		KrokiServer:        opts.KrokiServer,
		DiagramThemeColors: resolveDiagramThemeColors(opts.ThemeVariables),
		Ctx:                opts.runContext(),
		Logger:             h.logger,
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
	if nativeChartFetcher != nil {
		// chromiumRenderer es nil acá (needsChromium se apagó arriba), así
		// que NewRenderContext dejó ctx.ChartFetcher sin asignar — el
		// fetcher nativo, ya con los bytes de cada chart sembrados, lo
		// reemplaza directamente.
		ctx.ChartFetcher = nativeChartFetcher
	}

	// Generar HTML usando el renderer compartido
	// El idioma de --default-lang llega al renderer de core por el front
	// matter de una copia (ver withRenderLang).
	html := renderer.GenerateDocumentHTML(withRenderLang(doc, opts.DefaultLang), renderOpts, ctx)
	if err := unavailable.err(); err != nil {
		return err
	}

	// Write to file
	if err := os.WriteFile(outputFile, []byte(html), 0644); err != nil {
		return fmt.Errorf("failed to write HTML file: %w", err)
	}

	h.logger.Info("HTML", "HTML document generated successfully: %s", outputFile)
	return nil
}
