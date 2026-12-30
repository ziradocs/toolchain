// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/linter"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/doclang/v2/internal/generator"
	"go.ziradocs.com/doclang/v2/internal/pipeline"
)

// maxInputSizeEnvVar permite ajustar el límite de tamaño de entrada sin
// recompilar (prioridad: --max-size > env var > util.DefaultMaxInputBytes).
// Nombre distinto del de slidelang (SLIDELANG_MAX_SIZE): son binarios
// independientes y compartir el mismo nombre de env var confundiría a un
// operador que solo usa uno de los dos CLIs.
const maxInputSizeEnvVar = pipeline.MaxInputSizeEnvVar

func NewBuildCommand(customRules []linter.Rule, rulePacks []linter.RulePack, externalRulepacks []string,
	policyResolver func(flagPath string, fm *ast.FrontMatterNode) (*linter.PolicyConfig, error),
	postLint func(doc *ast.AST, active []diagnostics.Diagnostic, waived []linter.WaivedDiagnostic) error) *cobra.Command {
	var (
		format             string
		output             string
		toc                bool
		numbering          bool
		pageBreaks         bool
		updateFieldsOnOpen bool
		embedFonts         bool
		title              string // --title: el título del documento, diga lo que diga la fuente
		defaultLang        string // --default-lang: idioma de un documento que no declara lang:
		defaultPageSize    string // --default-page-size: papel de un documento sin page.size válido
		houseStylePath     string // --house-style: JSON con el encabezado, el pie y la portada de la organización
		logLevel           string
		renderMode         string   // Global: "browser", "offline-assets", "offline-inline" (applies to all: PlantUML, Mermaid, Charts, Maps)
		imageFormat        string   // "png" or "webp" (for offline modes)
		webpQuality        int      // WebP quality: 1-100 (default 85)
		plantumlServer     string   // Custom PlantUML server URL
		plantumlFormat     string   // "svg" or "png"
		diagramBackend     string   // "chromium" (default) or "kroki" (no Chromium needed for mermaid/plantuml)
		krokiServer        string   // Custom Kroki server URL (default: public https://kroki.io)
		chromiumPath       string   // Custom Chromium/Chrome path
		installChromium    bool     // Auto-install Chromium if not found
		maxSizeMB          int      // Maximum input file size in MB (0 = use default/env)
		assetRoot          string   // Confinement root for local image sources (default: --base-dir, else the input file's directory)
		baseDir            string   // Directory relative image sources and @include paths resolve from (default: input file's directory)
		allowRemoteImages  bool     // Let build-time outputs fetch http(s) images from the document (default off)
		failOnUnavailable  bool     // Fail (no output) if anything would be left as a "not available" marker
		noNetwork          bool     // No network requests during the build (PlantUML/Kroki, map tiles)
		tileServer         string   // Map tile URL template for build-time maps
		tileUserAgent      string   // User-Agent for map tile requests
		tileAttribution    string   // Credit drawn on maps from --tile-server
		lintOnly           bool     // Only run the linter, don't generate output
		lintConfig         string   // Path to a YAML linter policy file (flag > frontmatter lint_policy: > default, ver linter.ResolvePolicyConfig)
		reportFormat       string   // Formato de reporte de linter (json, sarif)
		reportOut          string   // Archivo de salida para el reporte
		filters            []string // Rutas a binarios de filtro externo (issue #240, decisión C) — ver core/transform
		includeRoot        string   // Confinement root for @include (issue #238, decisión 3) — default: --base-dir, else the input file's directory
	)

	cmd := &cobra.Command{
		Use:   "build [file]",
		Short: "Build a document from a doclang file",
		Long: `Build generates a document from a .doclang DSL file.

Supported formats:
  - html: Single-page HTML document (default)
  - pdf: PDF document
  - docx: Microsoft Word document
  - markdown: Markdown output

Examples:
  # Basic build (browser mode, uses CDN)
  doclang build document.doclang
  
  # Offline mode with external assets
  doclang build doc.doclang --render-mode=offline-assets
  
  # Offline mode with everything embedded
  doclang build doc.doclang --render-mode=offline-inline
  
  # PDF with custom theme
  doclang build spec.doclang --format pdf --theme technical
  
  # Document with TOC and numbering
  doclang build report.doclang --toc --numbering

  # Word file titled "Q3 report", whatever the source's title is
  doclang build report.md --format docx --title "Q3 report"

  # English labels and lang for a file that declares no lang:
  doclang build notes.md --format pdf --default-lang en

  # Letter paper for a file that declares no page size
  doclang build notes.md --format docx --default-page-size Letter

  # Logo, header and footer of an organization on every page
  doclang build report.md --format docx --house-style acme.json

  # Temporary copy of docs/guide.md: images and @include resolve from docs/
  doclang build /tmp/guide-unsaved.md --base-dir docs --format docx`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			inputFile := filepath.ToSlash(filepath.Clean(args[0]))

			// --title pasado explícitamente tiene que decir algo (`--title ""`
			// es un error de uso, no "sin título") y no va con Markdown. Se
			// revisa antes que nada, también con --lint-only: un error de uso
			// no lee la fuente, no escribe --report-out ni crea --output.
			if cmd.Flags().Changed("title") {
				var err error
				if title, err = pipeline.NormalizeTitle(title); err != nil {
					return fmt.Errorf("--title: %w", err)
				}
				if err := pipeline.ValidateTitle(title, format); err != nil {
					return err
				}
			}

			// --default-lang se valida igual de pronto: un tag mal formado es
			// un error de uso, también con --lint-only.
			if err := pipeline.ValidateDefaultLang(defaultLang); err != nil {
				return fmt.Errorf("--default-lang: %w", err)
			}
			// --default-page-size, igual: un nombre que no es A4 ni Letter
			// es un error de uso, también con --lint-only.
			pageSize, err := pipeline.ValidateDefaultPageSize(defaultPageSize)
			if err != nil {
				return fmt.Errorf("--default-page-size: %w", err)
			}
			// --house-style, igual: el archivo se lee y se valida también con
			// --lint-only. El formato no, porque con --lint-only nadie lo elige.
			var houseStyle *generator.HouseStyle
			if cmd.Flags().Changed("house-style") {
				if houseStylePath == "" {
					return fmt.Errorf("--house-style: the path of the JSON file is empty")
				}
				if !lintOnly {
					if err := pipeline.ValidateHouseStyleFormat(format); err != nil {
						return err
					}
				}
				if houseStyle, err = generator.ReadHouseStyle(houseStylePath); err != nil {
					return fmt.Errorf("--house-style: %w", err)
				}
			}

			// Validate input file
			if !fileExists(inputFile) {
				return fmt.Errorf("input file not found: %s", inputFile)
			}

			// Setup logger
			log := util.NewConsoleLogger(util.LevelInfo, false)

			if level, err := parseLogLevel(logLevel); err != nil {
				return err
			} else {
				log.SetLevel(level)
			}

			log.Info("DOCLANG", "Building document: %s", inputFile)

			// Read input file
			content, err := os.ReadFile(inputFile)
			if err != nil {
				return fmt.Errorf("failed to read file: %w", err)
			}

			maxInputBytes := util.ResolveMaxInputBytes(maxSizeMB, maxInputSizeEnvVar)
			if err := util.CheckInputSize(len(content), maxInputBytes); err != nil {
				return err
			}

			// Directorios de resolución y confinamiento: el ancla es
			// --base-dir o, sin él, el directorio del archivo de entrada;
			// las imágenes relativas se resuelven desde ella y
			// --asset-root/--include-root valen el ancla si no se pasan
			// (ver pipeline.ResolveRoots). Se valida antes de parsear para
			// que un --base-dir inválido falle también con --lint-only.
			roots, err := pipeline.ResolveRoots(inputFile, baseDir, assetRoot, includeRoot)
			if err != nil {
				return err
			}

			// include → parse → transform → tema → lint: el mismo pipeline
			// que usa el tool `export` del servidor MCP (internal/pipeline).
			themeFlag, _ := cmd.Flags().GetString("theme")
			prepared, err := pipeline.Prepare(log, content, pipeline.PrepareOptions{
				InputFile:         inputFile,
				MaxInputBytes:     maxInputBytes,
				IncludeRoot:       roots.IncludeRoot,
				DocDir:            pipeline.DocumentDir(inputFile),
				SourceDir:         roots.SourceDir,
				Filters:           filters,
				ThemeName:         themeFlag,
				ThemeTrusted:      true, // --theme es el operador en su propia terminal
				DefaultLang:       defaultLang,
				CustomRules:       customRules,
				RulePacks:         rulePacks,
				ExternalRulepacks: externalRulepacks,
				LintConfig:        lintConfig,
				PolicyResolver:    policyResolver,
				PostLint:          postLint,
				ReportFormat:      reportFormat,
				ReportOut:         reportOut,
			})
			if err != nil {
				return err
			}
			if lintOnly {
				return nil
			}

			// Setup output directory
			if output == "" {
				output = "./output"
			}
			if err := os.MkdirAll(output, 0755); err != nil {
				return fmt.Errorf("failed to create output directory: %w", err)
			}

			// Generate output filename
			outputFile, err := OutputFileName(output, inputFile, format)
			if err != nil {
				return err
			}

			// Un flag no pasado explícitamente deja que mande el
			// frontmatter (ver pipeline.ResolveTOCAndNumbering).
			var tocOpt, numberingOpt *bool
			if cmd.Flags().Changed("toc") {
				tocOpt = &toc
			}
			if cmd.Flags().Changed("numbering") {
				numberingOpt = &numbering
			}

			// Confinamiento de fuentes de imagen (ver docs/SECURITY_AUDIT_2026-07.md,
			// AL-4): roots.AssetRoot es el ancla por defecto; --asset-root
			// permite ampliarlo explícitamente (p. ej. a un directorio de
			// assets compartido) sin dejar de rechazar rutas absolutas/"..".
			// Las fuentes relativas se resuelven contra roots.SourceDir, no
			// contra la raíz: la raíz solo dice hasta dónde se puede leer.
			if err := pipeline.ValidateRenderOptions(renderMode, diagramBackend); err != nil {
				return err
			}
			if err := pipeline.ValidateNetworkOptions(noNetwork, allowRemoteImages, installChromium, tileServer, tileUserAgent, tileAttribution); err != nil {
				return err
			}
			if err := pipeline.ValidateFailOnUnavailable(failOnUnavailable, format); err != nil {
				return err
			}
			if err := pipeline.Generate(log, prepared, inputFile, pipeline.GenerateOptions{
				Format:                format,
				OutputFile:            outputFile,
				TOC:                   tocOpt,
				Numbering:             numberingOpt,
				PageBreaks:            pageBreaks,
				SkipFieldUpdateOnOpen: !updateFieldsOnOpen,
				EmbedFonts:            embedFonts,
				DefaultPageSize:       pageSize,
				HouseStyle:            houseStyle,
				Title:                 title,
				RenderMode:            renderMode,
				ImageFormat:           imageFormat,
				WebPQuality:           webpQuality,
				PlantUMLServer:        plantumlServer,
				PlantUMLFormat:        plantumlFormat,
				DiagramBackend:        diagramBackend,
				KrokiServer:           krokiServer,
				ChromiumPath:          chromiumPath,
				InstallChromium:       installChromium,
				AssetRoot:             roots.AssetRoot,
				SourceDir:             roots.SourceDir,
				AllowRemoteImages:     allowRemoteImages,
				FailOnUnavailable:     failOnUnavailable,
				NoNetwork:             noNetwork,
				TileServer:            tileServer,
				TileUserAgent:         tileUserAgent,
				TileAttribution:       tileAttribution,
			}); err != nil {
				return err
			}

			log.Info("SUCCESS", "Document generated: %s", outputFile)
			return nil
		},
	}

	// Flags
	cmd.Flags().StringVarP(&format, "format", "f", "html", "Output format (html, pdf, docx, markdown)")
	cmd.Flags().StringVarP(&output, "output", "o", "./output", "Output directory")
	cmd.Flags().StringP("theme", "t", "", "Theme to use (professional, academic, technical, page-view)") // 🆕
	cmd.Flags().BoolVar(&toc, "toc", false, "Generate table of contents")
	cmd.Flags().BoolVar(&numbering, "numbering", false, "Enable section numbering")
	cmd.Flags().BoolVar(&pageBreaks, "page-breaks", false, "Insert page breaks between sections")
	cmd.Flags().BoolVar(&updateFieldsOnOpen, "update-fields-on-open", true, "DOCX only: mark the table of contents and the footer page number fields (PAGE, NUMPAGES) as pending update. With true (default) Word offers to update the document's fields when it opens the file, which fills in the table of contents page numbers. With false Word opens without asking, the footer keeps numbering the pages, and the table of contents shows the headings without page numbers until it is updated by hand (right click, Update Field). Has no effect on html, pdf or markdown")
	cmd.Flags().BoolVar(&embedFonts, "embed-fonts", false, "DOCX only: embed the document's fonts in the file, so Word shows them on machines that do not have them installed. Only the faces the document uses (regular, bold, italic, bold italic) are embedded, found with fontconfig (fc-list) on the machine that builds. A font that is not installed, or that cannot be embedded (CFF outlines, variable font, license that forbids it), is left out with a warning and the build goes on. Default false: the output does not depend on the fonts installed where it is built, and the file stays small (each face adds its whole font file). Without it the font table still describes each font so Word picks a similar substitute. Has no effect on html, pdf or markdown")
	cmd.Flags().StringVar(&title, "title", "", fmt.Sprintf("Document title, whatever the source declares. It goes where a front matter title: goes: the <title> and page-view header in HTML, the title and running header in PDF, the title property and title paragraph in DOCX, and {{title}} in the body, the header and the footer, read the same way as a front matter title:. Turns nothing else on (no TOC or numbering for a file without front matter) and leaves the parsed document as is. One line: line breaks and control characters become spaces, bidi controls are removed. Empty, invisible-only or over %d characters is an error. Not valid with --format markdown. Heading ids are assigned with the source's title and not reassigned: a section whose title contains {{title}} takes the id of the flag's value, so another heading whose id matched the source's title gets a suffix (with title: Notas, ## Notas becomes #notas-2, and a link to #notas no longer reaches it), and a later section whose id matches the flag's value loses it (with --title Otra, a later # Otra becomes #otra-2, and a link to #otra reaches the {{title}} section) (see the README)", pipeline.MaxTitleRunes))
	cmd.Flags().StringVar(&defaultLang, "default-lang", "", "Language of a document that declares no lang: in its front matter, as a BCP 47 tag (en, en-US, pt-br, zh-cn). "+
		"A lang: in the front matter wins over it. Without it such a document is treated as Spanish (es), as always. "+
		"It sets the <html lang> of HTML and PDF (and the PDF's /Lang) and the language DOCX declares. "+
		"Generated labels such as the table of contents, cross-references, equation captions and quiz and poll response counts support es, en, pt, fr, de, it, ca and nl. They match the primary language subtag (pt in pt-BR) and fall back to Spanish. "+
		"Markdown output includes a lang: field only when the source declares one. "+
		"The flag leaves the AST language field unchanged for filters. Its resolved \\ref text follows the language")
	cmd.Flags().StringVar(&defaultPageSize, "default-page-size", "", "PDF and DOCX only: paper size of a document that declares no page size in its front matter: A4 or Letter (case-insensitive). "+
		"A recognized page: size in the front matter (page: Letter, page: {size: Letter}) wins over it; an unrecognized one falls back to this value with a warning. "+
		"Without it such a document is A4, as always. Has no effect on html or markdown")
	cmd.Flags().StringVar(&houseStylePath, "house-style", "", "PDF and DOCX only: JSON file with the page header, footer and cover of an organization. The header and the footer are combined with the document's own in every section. "+
		"Its logo and its notice are on every page, even where the document declares another logo or a disabled header. "+
		"Its texts, page numbers and borders are used where the document declares none. "+
		"The cover is drawn only in a document whose variables: give a value to one that the cover uses. "+
		"The logo follows the rules of the document's images (relative to the document, inside --asset-root), but a missing one is only a warning, also with --fail-on-unavailable. "+
		"The JSON file itself can be anywhere. An unknown key, a wrong type or an unreadable file is an error. Not valid with --format html or markdown (see the README for the keys)")
	cmd.Flags().StringVar(&logLevel, "log-level", "info", "Log level (debug, info, warn, error)")

	// Rendering mode (applies globally to all interactive elements)
	cmd.Flags().StringVar(&renderMode, "render-mode", "browser", "Rendering mode for all interactive elements (diagrams, charts, maps):\n"+
		"  - browser: Use CDN, render in browser (default, smallest files, requires internet)\n"+
		"  - offline-assets: Render at build time, save to assets/ folder (portable with folder)\n"+
		"  - offline-inline: Render at build time, embed in HTML (single file, largest)")

	// PlantUML-specific flags
	cmd.Flags().StringVar(&plantumlServer, "plantuml-server", "", "Custom PlantUML server URL (default: https://www.plantuml.com/plantuml)")
	cmd.Flags().StringVar(&plantumlFormat, "plantuml-format", "svg", "PlantUML image format: svg or png")

	// Diagram backend flags: an alternative to Chromium for mermaid/plantuml
	// in offline-* render modes (Chromium stays required for chart/map/math
	// and for --format pdf itself).
	cmd.Flags().StringVar(&diagramBackend, "diagram-backend", "chromium", "Backend for mermaid/plantuml diagrams in offline-* render modes: chromium (default) or kroki (no Chromium needed; requires a Kroki server, see --kroki-server)")
	cmd.Flags().StringVar(&krokiServer, "kroki-server", "", "Custom Kroki server URL (default: public https://kroki.io); only used when --diagram-backend=kroki")

	// Image format flags (for charts and maps in offline modes)
	cmd.Flags().StringVar(&imageFormat, "image-format", "png", "Image format for charts and maps: png or webp (only affects offline modes)")
	cmd.Flags().IntVar(&webpQuality, "webp-quality", 85, "WebP quality: 1-100 (higher = better quality, larger file)")

	// Chromium flags (for PDF generation and offline rendering)
	cmd.Flags().StringVar(&chromiumPath, "chromium-path", "", "Custom path to Chromium/Chrome/Edge executable")
	cmd.Flags().BoolVar(&installChromium, "install-chromium", false, "Auto-install Chromium if not found")
	cmd.Flags().IntVar(&maxSizeMB, "max-size", 0, "Maximum input file size in MB (default: 10MB, override via DOCLANG_MAX_SIZE env var)")
	cmd.Flags().BoolVar(&allowRemoteImages, "allow-remote-images", false, "Let pdf and --render-mode offline-* HTML show http(s) images from the document. Off by default: those outputs are rendered on this machine, so a remote image would make it fetch that URL; without the flag such images are left as a marker with a warning. Browser-mode HTML is unaffected, and docx never downloads images")
	cmd.Flags().StringVar(&assetRoot, "asset-root", "", "Directory local image sources are confined to (default: --base-dir, else the input file's directory); relative sources resolve from --base-dir, and absolute paths or '..' outside the root are rejected")
	cmd.Flags().StringVar(&baseDir, "base-dir", "", "Directory relative image sources and @include paths resolve from (default: the input file's directory; a relative path resolves from the current directory). For building a temporary copy of a file: it also becomes the default --asset-root and --include-root, and must be inside --asset-root. An explicit --include-root need not contain it (includes then resolve from the include root). Images are only read at build time for docx, pdf and --render-mode offline-*; browser-mode HTML keeps each relative src as written, except images inside an @include'd file, which are rewritten relative to --base-dir")
	cmd.Flags().BoolVar(&failOnUnavailable, "fail-on-unavailable", false, "Exit with an error, and write no output, if anything would be left as a \"not available\" marker: an image that is missing, outside --asset-root or remote and not fetched, or a diagram, chart, map, equation or media item that could not be drawn. The message lists each one with its line and type. Applies to docx, pdf and html (browser-mode HTML resolves almost nothing at build time, so almost nothing can be missing there). Off by default: the markers are left and the build succeeds. Not valid with --format markdown")
	cmd.Flags().BoolVar(&noNetwork, "no-network", false, "Don't contact diagram or map tile servers while building: PlantUML diagrams (PlantUML or Kroki server), mermaid through Kroki and maps are left as a \"not available\" marker instead of being fetched. Charts, equations and mermaid through Chromium are drawn on this machine and are unaffected. Does not change what browser-mode HTML loads when a reader opens it, nor what an external --filter does. Chromium, when needed, starts with no network access. Cannot be combined with --allow-remote-images, --install-chromium or --tile-server")
	cmd.Flags().StringVar(&tileServer, "tile-server", "", "Map tile URL template for maps drawn at build time (docx, pdf and --render-mode offline-*), e.g. https://tiles.example.com/{z}/{x}/{y}.png; {s} expands to the a, b and c subdomains. Replaces OpenStreetMap and the satellite imagery provider. Browser-mode HTML maps are unaffected")
	cmd.Flags().StringVar(&tileUserAgent, "tile-user-agent", "", "User-Agent sent with map tile requests to --tile-server")
	cmd.Flags().StringVar(&tileAttribution, "tile-attribution", "", "Credit drawn in the corner of maps whose tiles come from --tile-server (plain text, up to 200 bytes). Without it such maps carry no credit; the default providers keep their own")
	cmd.Flags().BoolVar(&lintOnly, "lint-only", false, "Only run the linter, don't generate output")
	cmd.Flags().StringVar(&lintConfig, "lint-config", "", "Path to a YAML linter policy file. If unset, a 'lint_policy:' block embedded in the document's own frontmatter is used instead, if present")
	cmd.Flags().StringVar(&reportFormat, "report", "", "Generate a machine-readable linting report (json, sarif)")
	cmd.Flags().StringVar(&reportOut, "report-out", "", "Output path for the report (default: stdout)")
	cmd.Flags().StringArrayVar(&filters, "filter", nil, "Path to an external filter binary that transforms the AST between parse and lint (repeatable; runs in the order given, each filter's output feeds the next). Communicates via JSON on stdin/stdout — see https://ziradocs.com/docs/architecture/json-ast-contract/")
	cmd.Flags().StringVar(&includeRoot, "include-root", "", "Directory @include paths resolve from and are confined to (default: --base-dir, else the input file's directory); absolute paths and '..' outside it are rejected")

	return cmd
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// OutputFileName arma la ruta de salida de `build`: dir/<nombre del
// input sin extensión>.<extensión del formato>.
func OutputFileName(dir, inputFile, format string) (string, error) {
	baseName := strings.TrimSuffix(filepath.Base(inputFile), filepath.Ext(inputFile))
	switch format {
	case "html":
		return filepath.Join(dir, baseName+".html"), nil
	case "pdf":
		return filepath.Join(dir, baseName+".pdf"), nil
	case "docx":
		return filepath.Join(dir, baseName+".docx"), nil
	case "markdown", "md":
		return filepath.Join(dir, baseName+".md"), nil
	default:
		return "", fmt.Errorf("unsupported format: %s", format)
	}
}

func parseLogLevel(level string) (util.LogLevel, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error":
		return util.LevelError, nil
	case "warn", "warning":
		return util.LevelWarn, nil
	case "info", "":
		return util.LevelInfo, nil
	case "debug":
		return util.LevelDebug, nil
	default:
		return util.LevelInfo, fmt.Errorf("invalid log level: %s", level)
	}
}
