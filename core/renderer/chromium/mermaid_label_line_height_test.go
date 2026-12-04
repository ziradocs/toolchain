// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package chromium

import (
	"context"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"go.ziradocs.com/core/v2/renderer"
)

// TestMermaidSVGHTMLLabelsFitWhenInsertedInADocument cubre el recorte de las
// etiquetas HTML: Mermaid mide cada <foreignObject> en la página de captura y
// el PDF/HTML offline-inline insertan el SVG en un documento con otro
// line-height. Sin directiva, flowchart, class y state usan etiquetas HTML.
func TestMermaidSVGHTMLLabelsFitWhenInsertedInADocument(t *testing.T) {
	r := newTestChromiumRenderer(t)
	ctx := context.Background()
	if err := r.ensureBrowser(ctx); err != nil {
		t.Fatal(err)
	}

	diagrams := map[string]string{
		"flowchart": `flowchart LR
  A[Revisar controles] --> B{¿Pasan los tres?}
  B -->|Sí| C[Entregar piloto]
  B -->|No| D[Corregir y volver a validar]`,
		"class": `classDiagram
  class Pedido {
    +String folio
    +agregar(partida) bool
  }
  Pedido --> Partida : agrupa`,
		"state": `stateDiagram-v2
  [*] --> Borrador
  Borrador --> Revisión : enviar pago`,
	}
	for name, source := range diagrams {
		t.Run(name, func(t *testing.T) {
			svg, err := r.RenderMermaidToSVGWithTheme(ctx, source, renderer.DiagramThemeColors{})
			if err != nil {
				t.Fatal(err)
			}
			// El mismo line-height que hereda el cuerpo de un documento DocLang.
			page := `<!DOCTYPE html><html><head><style>body { line-height: 1.7; } p, span { line-height: 2; }</style></head>` +
				`<body><div class="mermaid-diagram mermaid-inline">` + svg + `</div></body></html>`
			clipped := clippedMermaidHTMLLabels(t, r, page)
			if len(clipped) > 0 {
				t.Errorf("HTML labels clipped by their foreignObject: %s", strings.Join(clipped, "; "))
			}
		})
	}
}

// clippedMermaidHTMLLabels devuelve las etiquetas cuyo texto (las cajas de
// línea de cada nodo de texto, con ascendentes y descendentes) se sale de su
// <foreignObject>. Falla si la página no trae ninguna etiqueta HTML, para no
// pasar en vacío si Mermaid dejara de usarlas.
func clippedMermaidHTMLLabels(t *testing.T, r *ChromiumRenderer, html string) []string {
	t.Helper()
	runCtx, cancel := r.newCaptureContext(context.Background(), captureTimeout)
	defer cancel()
	var res struct {
		Labels  int      `json:"labels"`
		Clipped []string `json:"clipped"`
	}
	if err := chromedp.Do(runCtx,
		navigateAndSetContent(html),
		chromedp.WaitVisible(chromedp.CSS("svg")),
		store(&res, chromedp.Evaluate[struct {
			Labels  int      `json:"labels"`
			Clipped []string `json:"clipped"`
		}](`(() => {
            const range = document.createRange();
            let labels = 0;
            const clipped = [];
            for (const fo of document.querySelectorAll('foreignObject')) {
                const text = fo.textContent.trim();
                if (!text) continue;
                labels++;
                const box = fo.getBoundingClientRect();
                const walker = document.createTreeWalker(fo, NodeFilter.SHOW_TEXT);
                let worst = 0;
                for (let n; (n = walker.nextNode());) {
                    range.selectNodeContents(n);
                    for (const rc of range.getClientRects()) {
                        worst = Math.max(worst, box.top - rc.top, rc.bottom - box.bottom,
                            box.left - rc.left, rc.right - box.right);
                    }
                }
                if (worst > 0.5) clipped.push(text + ' (' + worst.toFixed(1) + ' px)');
            }
            return {labels, clipped};
        })()`)),
	); err != nil {
		t.Fatal(err)
	}
	if res.Labels == 0 {
		t.Fatal("the diagram has no HTML labels to check")
	}
	return res.Clipped
}
