// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/renderer/chromium"
	"go.ziradocs.com/core/v2/util"
)

// Issue #553: el título de un documento que no lo declara sigue una sola
// regla en HTML, PDF y DOCX (ver generator.DocumentTitle): el `title:` del
// front matter (o --title), si no el primer `#`, si no el nombre del
// archivo. Lo que se pinta en el cuerpo (el párrafo de título del DOCX, la
// salida Markdown) solo sale de un título declarado.

// fallbackTitleFile es el nombre de la fuente en estas pruebas: el de una
// copia temporal, para ver dónde llega el nombre del archivo.
const (
	fallbackTitleFile = "informe-tmp-123.doclang"
	fallbackTitleStem = "informe-tmp-123"
)

type fallbackTitleCase struct {
	name string
	src  string
	args []string
	want string // <title>, encabezado de vista de página, dc:title y /Title
	// markdown dice si el caso se construye también en Markdown (--title no
	// aplica ahí).
	markdown bool
	// heading es el `#` como lo escribe la salida Markdown, que conserva la
	// fuente ({{variables}} sin sustituir). Vacío = want.
	heading string
}

var fallbackTitleCases = []fallbackTitleCase{
	{
		name:     "sin front matter ni #",
		src:      "Solo texto, sin encabezado.\n\n## Sub\n\nMás.\n",
		want:     fallbackTitleStem,
		markdown: true,
	},
	{
		name:     "front matter sin title, con #",
		src:      "---\nauthor: Equipo\n---\n\n# Setup\n\nTexto.\n",
		want:     "Setup",
		markdown: true,
	},
	{
		name:     "front matter sin title ni #",
		src:      "---\nauthor: Equipo\n---\n\nTexto.\n\n## Sub\n\nMás.\n",
		want:     fallbackTitleStem,
		markdown: true,
	},
	{
		name:     "front matter con title vacío, con #",
		src:      "---\ntitle: \"\"\nauthor: Equipo\n---\n\n# Setup\n\nTexto.\n",
		want:     "Setup",
		markdown: true,
	},
	{
		name:     "title de puros espacios, con #",
		src:      "---\ntitle: \"   \"\nauthor: Equipo\n---\n\n# Setup\n\nTexto.\n",
		want:     "Setup",
		markdown: true,
	},
	{
		name:     "title de puros espacios, sin #",
		src:      "---\ntitle: \"   \"\nauthor: Equipo\n---\n\nTexto.\n\n## Sub\n\nMás.\n",
		want:     fallbackTitleStem,
		markdown: true,
	},
	{
		// El título dice lo mismo que el encabezado en el cuerpo.
		name:     "# con {{variables}}",
		src:      "---\nauthor: Equipo\nvariables:\n  proyecto: Atlas\n---\n\n# Informe {{proyecto}}\n\nTexto.\n\n## Sub\n",
		want:     "Informe Atlas",
		markdown: true,
		heading:  "Informe {{proyecto}}",
	},
	{
		// Sin front matter no hay variables: queda literal, como en el cuerpo.
		name:     "# con {{variables}}, sin front matter",
		src:      "# Informe {{proyecto}}\n\nTexto.\n",
		want:     "Informe {{proyecto}}",
		markdown: true,
	},
	{
		// Un # dentro de un bloque ::: no es una sección.
		name:     "# dentro de un bloque :::",
		src:      "---\nauthor: Equipo\n---\n\nIntro.\n\n::: note\n# Dentro\n:::\n\n## Sub\n\nMás.\n",
		want:     fallbackTitleStem,
		markdown: true,
	},
	{
		name:     "strict: SECTION vacío seguido de otro",
		src:      "---\nmode: strict\nauthor: x\n---\n\nSECTION \"\"\n\n  TEXT\n    a\n\nSECTION \"Y\"\n\n  TEXT\n    b\n",
		want:     "Y",
		markdown: true,
	},
	{
		name:     "# que no es la primera línea, con front matter",
		src:      "---\nauthor: Equipo\n---\n\nIntro.\n\n# Tarde\n\nTexto.\n\n# Otra\n\nMás.\n",
		want:     "Tarde",
		markdown: true,
	},
	{
		name:     "# que no es la primera línea, sin front matter",
		src:      "Intro.\n\n# Tarde\n\nTexto.\n\n# Otra\n\nMás.\n",
		want:     "Tarde",
		markdown: true,
	},
	{
		name:     "strict sin título de documento",
		src:      "---\nmode: strict\n---\n\nSECTION \"\"\n\n  TEXT\n    a\n\nSECTION \"\"\n\n  TEXT\n    b\n\nSECTION \"X\"\n\n  TEXT\n    c\n",
		want:     fallbackTitleStem,
		markdown: true,
	},
	{
		name: "--title sobre front matter sin title ni #",
		src:  "---\nauthor: Equipo\n---\n\nTexto.\n\n## Sub\n\nMás.\n",
		args: []string{"--title", "Guía Q3"},
		want: "Guía Q3",
	},
	{
		name: "--title sin front matter ni #",
		src:  "Solo texto, sin encabezado.\n\n## Sub\n\nMás.\n",
		args: []string{"--title", "Guía Q3"},
		want: "Guía Q3",
	},
}

// runFallbackTitleBuild es runTitleBuild con la fuente en fallbackTitleFile.
func runFallbackTitleBuild(t *testing.T, src, format string, extraArgs ...string) string {
	t.Helper()
	dir := t.TempDir()
	docPath := filepath.Join(dir, fallbackTitleFile)
	if err := os.WriteFile(docPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")
	cmd := NewBuildCommand(nil, nil, nil, nil, nil)
	cmd.SetArgs(append([]string{docPath, "--format", format, "--output", outDir, "--log-level", "error"}, extraArgs...))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	if err := cmd.Execute(); err != nil {
		t.Fatalf("build %s %v: %v", format, extraArgs, err)
	}
	ext := format
	if format == "markdown" {
		ext = "md"
	}
	data, err := os.ReadFile(filepath.Join(outDir, fallbackTitleStem+"."+ext))
	if err != nil {
		t.Fatalf("reading the output: %v", err)
	}
	return string(data)
}

var (
	htmlTitleRe      = regexp.MustCompile(`<title>([^<]*)</title>`)
	pageViewHeaderRe = regexp.MustCompile(`<div class="page-(?:header|footer)">\s*<span>([^<]*)</span>`)
)

func htmlTitle(t *testing.T, page string) string {
	t.Helper()
	m := htmlTitleRe.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("the page has no <title>")
	}
	return m[1]
}

func TestFallbackTitle_HTML(t *testing.T) {
	for _, tc := range fallbackTitleCases {
		t.Run(tc.name, func(t *testing.T) {
			page := runFallbackTitleBuild(t, tc.src, "html", tc.args...)
			if got := htmlTitle(t, page); got != tc.want {
				t.Errorf("<title> = %q, want %q", got, tc.want)
			}
			// El nombre del archivo solo va al <title>, no al cuerpo.
			if n := strings.Count(page, fallbackTitleStem); tc.want == fallbackTitleStem && n != 1 {
				t.Errorf("the file name appears %d times in the page, want 1 (the <title>)", n)
			}
		})
	}
}

func TestFallbackTitle_HTMLPageViewHeader(t *testing.T) {
	for _, tc := range fallbackTitleCases {
		t.Run(tc.name, func(t *testing.T) {
			page := runFallbackTitleBuild(t, tc.src, "html", append([]string{"--theme", "page-view"}, tc.args...)...)
			if got := htmlTitle(t, page); got != tc.want {
				t.Errorf("<title> = %q, want %q", got, tc.want)
			}
			// El encabezado y el pie de cada página llevan el título.
			spans := pageViewHeaderRe.FindAllStringSubmatch(page, -1)
			if len(spans) < 2 {
				t.Fatalf("the page-view page has %d header/footer title spans, want at least 2", len(spans))
			}
			for _, m := range spans {
				if m[1] != tc.want {
					t.Errorf("page-view header/footer = %q, want %q", m[1], tc.want)
				}
			}
		})
	}
}

func TestFallbackTitle_DOCX(t *testing.T) {
	for _, tc := range fallbackTitleCases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(runFallbackTitleBuild(t, tc.src, "docx", tc.args...))
			if got := dcTitle(t, data); got != tc.want {
				t.Errorf("dc:title = %q, want %q", got, tc.want)
			}
			paragraphs := docxParagraphs(t, data)
			// El primer párrafo es la línea de autor y fecha (aquí solo el
			// autor), no un título.
			if strings.HasPrefix(tc.name, "title de puros espacios") && (len(paragraphs) == 0 || paragraphs[0] != "Equipo") {
				t.Errorf("a title: of only spaces painted a title paragraph: %q", paragraphs)
			}
			body := strings.Join(paragraphs, "|")
			if strings.Contains(body, fallbackTitleStem) {
				t.Errorf("the file name reached the body: %q", body)
			}
			if tc.args == nil && tc.want != fallbackTitleStem {
				// Sin título declarado no hay párrafo de título: un título que
				// sale del primer `#` aparece una sola vez, como ese encabezado
				// (sin el TOC, que lo repite).
				noTOC := []byte(runFallbackTitleBuild(t, tc.src, "docx", "--toc=false"))
				body := strings.Join(docxParagraphs(t, noTOC), "|")
				if n := strings.Count(body, tc.want); n != 1 {
					t.Errorf("%q appears %d times in the body, want 1 (its heading): %q", tc.want, n, body)
				}
			}
		})
	}
}

// La salida Markdown es la de ida y vuelta: solo escribe un título que la
// fuente declara, así que ni el primer `#` ni el nombre del archivo agregan
// un `title:` o un `# título`.
func TestFallbackTitle_Markdown(t *testing.T) {
	for _, tc := range fallbackTitleCases {
		if !tc.markdown {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			md := runFallbackTitleBuild(t, tc.src, "markdown")
			if strings.Contains(md, fallbackTitleStem) {
				t.Errorf("the file name reached the Markdown:\n%s", md)
			}
			if strings.Contains(md, "title:") {
				t.Errorf("the Markdown declares a title the source does not:\n%s", md)
			}
			if tc.want != fallbackTitleStem {
				heading := tc.heading
				if heading == "" {
					heading = tc.want
				}
				// La línea del encabezado, con o sin su {#id}.
				n := 0
				for _, line := range strings.Split(md, "\n") {
					if line == "# "+heading || strings.HasPrefix(line, "# "+heading+" {#") {
						n++
					}
				}
				if n != 1 {
					t.Errorf("# %s appears %d times, want 1:\n%s", heading, n, md)
				}
			}
		})
	}
}

func TestFallbackTitle_PDF(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Chromium")
	}
	if _, err := chromium.NewChromiumManager("", false, &renderer.ChromiumLoggerAdapter{Logger: util.NewNoop()}).Detect(); err != nil {
		t.Skipf("Chromium not available: %v", err)
	}
	// Cada PDF arranca Chromium: solo los casos que separan la regla nueva de
	// la de antes (el /Title decía "Document" o las llaves literales) y uno
	// con --title. El PDF toma
	// el mismo título que el HTML (outputTitle), que cubren todos los casos.
	pdfCases := map[string]bool{
		"front matter sin title, con #":             true,
		"front matter sin title ni #":               true,
		"# con {{variables}}":                       true,
		"--title sobre front matter sin title ni #": true,
	}
	for _, tc := range fallbackTitleCases {
		if !pdfCases[tc.name] {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(runFallbackTitleBuild(t, tc.src, "pdf", tc.args...))
			if got := pdfTitle(t, data); got != tc.want {
				t.Errorf("/Title = %q, want %q", got, tc.want)
			}
		})
	}
}
