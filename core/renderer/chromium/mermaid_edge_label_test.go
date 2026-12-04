// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package chromium

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

func TestMermaidSVGEdgeLabelsHaveOpaqueThemedBackground(t *testing.T) {
	r := newTestChromiumRenderer(t)
	ctx := context.Background()
	if err := r.ensureBrowser(ctx); err != nil {
		t.Fatal(err)
	}

	const flowchart = `flowchart LR
  A[Revisar controles] --> B{¿Pasan los tres?}
  B -->|Sí| C[Entregar piloto]
  B -->|No| D[Corregir y volver a validar]`
	const svgFlowchart = `%%{init: {"flowchart": {"htmlLabels": false}}}%%` + "\n" + flowchart
	theme := renderer.DiagramThemeColors{EdgeLabelBack: "#f3b381"}

	t.Run("browser HTML", func(t *testing.T) {
		// Doclang already selects SVG labels in this mode without a diagram directive.
		source := "# Piloto\n\n```mermaid\n" + flowchart + "\n```\n"
		doc, findings := parser.New(util.NewNoop()).ParseDocument(source, "piloto.md")
		if doc == nil {
			t.Fatalf("ParseDocument: %v", findings)
		}
		html := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{
			DiagramThemeColors: theme, ChartMode: "offline-inline",
			MapMode: "offline-inline", MathMode: "offline-inline",
		}, nil)
		// Serve the exact pinned CDN bytes inline with the document's nonce.
		nonce := regexp.MustCompile(`<script nonce="([^"]+)">`).FindStringSubmatch(html)
		if nonce == nil || !strings.Contains(html, renderer.MermaidCDNScriptTag) {
			t.Fatal("browser HTML missing the initializer or the pinned Mermaid script")
		}
		script := strings.Replace(embeddedMermaidScriptTag, "<script>", `<script nonce="`+nonce[1]+`">`, 1)
		html = strings.Replace(html, renderer.MermaidCDNScriptTag, script, 1)
		assertOpaqueMermaidEdgeLabels(t, r, html, "rgb(243, 179, 129)")
	})
	t.Run("standalone SVG", func(t *testing.T) {
		svg, err := r.RenderMermaidToSVGWithTheme(ctx, svgFlowchart, theme)
		if err != nil {
			t.Fatal(err)
		}
		// PDF and offline HTML insert the captured SVG in a different document.
		assertOpaqueMermaidEdgeLabels(t, r, `<!DOCTYPE html><div class="mermaid">`+svg+`</div>`, "rgb(243, 179, 129)")
	})
	t.Run("DOCX capture", func(t *testing.T) {
		assertOpaqueMermaidEdgeLabels(t, r, buildMermaidPNGHTML(svgFlowchart, 800), "rgb(232, 232, 232)")
	})
	t.Run("standalone SVG with its own themeCSS", func(t *testing.T) {
		// A themeCSS in the directive replaces the capture's instead of adding to it.
		source := `%%{init: {"flowchart": {"htmlLabels": false}, "themeCSS": ".node rect { stroke-width: 2px; }"}}%%` + "\n" + flowchart
		svg, err := r.RenderMermaidToSVGWithTheme(ctx, source, theme)
		if err != nil {
			t.Fatal(err)
		}
		assertOpaqueMermaidEdgeLabels(t, r, `<!DOCTYPE html><div class="mermaid">`+svg+`</div>`, "rgb(243, 179, 129)")
	})
	t.Run("an opacity set by the diagram's themeCSS is kept", func(t *testing.T) {
		source := `%%{init: {"flowchart": {"htmlLabels": false}, "themeCSS": ".edgeLabel rect { opacity: 0.3; }"}}%%` + "\n" + flowchart
		svg, err := r.RenderMermaidToSVGWithTheme(ctx, source, theme)
		if err != nil {
			t.Fatal(err)
		}
		labels := mermaidEdgeLabelStyles(t, r, `<!DOCTYPE html><div class="mermaid">`+svg+`</div>`)
		for _, text := range []string{"Sí", "No"} {
			if got := labels[text]; len(got) != 2 || got[0] != "0.3" {
				t.Errorf("edge label %q: got opacity/fill %v, want the diagram's 0.3", text, got)
			}
		}
	})
}

func assertOpaqueMermaidEdgeLabels(t *testing.T, r *ChromiumRenderer, html, fill string) {
	t.Helper()
	labels := mermaidEdgeLabelStyles(t, r, html)
	for _, text := range []string{"Sí", "No"} {
		got := labels[text]
		if len(got) != 2 || got[0] != "1" || got[1] != fill {
			t.Errorf("edge label %q: got opacity/fill %v, want 1 and %s", text, got, fill)
		}
	}
}

// mermaidEdgeLabelStyles returns the computed opacity and fill of each edge
// label background, by label text.
func mermaidEdgeLabelStyles(t *testing.T, r *ChromiumRenderer, html string) map[string][]string {
	t.Helper()
	ctx, cancel := r.newCaptureContext(context.Background(), captureTimeout)
	defer cancel()
	var labels map[string][]string
	if err := chromedp.Do(ctx,
		navigateAndSetContent(html),
		chromedp.WaitVisible(chromedp.CSS(".mermaid svg")),
		store(&labels, chromedp.Evaluate[map[string][]string](`Object.fromEntries(
            Array.from(document.querySelectorAll('.mermaid svg .edgeLabel .label > rect'), rect => {
                const style = getComputedStyle(rect);
                return [rect.parentElement.textContent.trim(), [style.opacity, style.fill]];
            })
        )`)),
	); err != nil {
		t.Fatal(err)
	}
	return labels
}

func TestMermaidFetcherDoesNotReuseTranslucentEdgeLabelAssets(t *testing.T) {
	const source = "flowchart LR\nA -->|Sí| B"
	theme := renderer.DiagramThemeColors{EdgeLabelBack: "#f3b381"}
	themed := MermaidFetcher{themeColors: theme}
	plain := MermaidFetcher{}

	if plain.cacheKey(source) == GenerateContentHash(source) {
		t.Error("default theme reused the legacy SVG cache key")
	}
	if themed.cacheKey(source) == GenerateContentHash(source+"|"+theme.CacheFingerprint()) {
		t.Error("custom theme reused the legacy SVG cache key")
	}
	if plain.cacheKey(source) == themed.cacheKey(source) {
		t.Error("default and custom themes produced the same SVG cache key")
	}
}
