// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package chromium

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"go.ziradocs.com/core/v2/renderer"
)

// mermaidLabelHostCSS imita lo que el CSS de DocLang y de SlideLang le hace a
// una etiqueta HTML de Mermaid insertada en el documento: interlineado
// heredado, márgenes en 0 o distintos al <p> que Mermaid midió con 1em, texto
// justificado, un <code> con otra fuente y relleno, uno con !important, y una
// <img> con alto automático (DocLang).
const mermaidLabelHostCSS = `* { margin: 0; padding: 0; box-sizing: border-box; }
body { line-height: 1.7; }
p, span { line-height: 2; }
p { margin: 0.8em 0; text-align: justify; }
code { font-family: monospace; font-size: 0.9em; padding: 2px 6px !important; }
img { height: auto; border-radius: 4px; }`

// mermaidLabelTestImage es un PNG de 2x1 px: con alto automático y 60 px de
// ancho mide 30 px de alto, no los 20 que dice su atributo.
const mermaidLabelTestImage = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAABCAIAAAB7QOjdAAAAD0lEQVR4nGOQL9/yv54PAAntAtdTU0NWAAAAAElFTkSuQmCC"

// TestMermaidSVGHTMLLabelsKeepTheirMeasuredLayoutInADocument cubre las
// etiquetas HTML (<foreignObject>) del SVG que el PDF y el HTML offline-inline
// insertan en el documento (#608): ninguna se recorta y cada una queda donde
// Mermaid la midió, también cuando el diagrama trae su propio themeCSS (que
// reemplaza al de la captura).
func TestMermaidSVGHTMLLabelsKeepTheirMeasuredLayoutInADocument(t *testing.T) {
	r := newTestChromiumRenderer(t)
	ctx := context.Background()
	if err := r.ensureBrowser(ctx); err != nil {
		t.Fatal(err)
	}

	const flowchart = `flowchart LR
  A[Revisar controles] --> B{¿Pasan los tres?}
  B -->|Sí| C[Entregar piloto]
  B -->|No| D[Corregir y volver a validar]`
	const class = `classDiagram
  class Pedido {
    +String folio
    +agregar(partida) bool
  }
  Pedido --> Partida : agrupa`
	diagrams := map[string]string{
		"flowchart": flowchart,
		"class":     class,
		"state": `stateDiagram-v2
  [*] --> Borrador
  Borrador --> Revisión : enviar pago`,
		"markdown and HTML": "flowchart LR\n" +
			"  A[\"`**Negrita** y _cursiva_ gpy`\"] --> B[\"`Un texto en markdown que es lo bastante largo para partirse en varias líneas, ¿verdad?`\"]\n" +
			"  B --> C[\"<p>Párrafo gpy</p>\"]\n" +
			"  C --> D[\"Uno<br>Dos gpy\"]\n" +
			"  D --> E[\"Usar <code>npm run test:smoke</code> gpy\"]",
		"image": "flowchart LR\n" +
			"  A[\"<img src='" + mermaidLabelTestImage + "' width='60' height='20'/>\"] --> B[\"<img src='" + mermaidLabelTestImage + "' width='60' height='20'/> Con texto gpy\"]",
		"themeCSS directive":        `%%{init: {"themeCSS": ".node rect { stroke-width: 2px; }"}}%%` + "\n" + flowchart,
		"themeCSS directive, class": `%%{init: {"themeCSS": ".classTitle { font-weight: bold; }"}}%%` + "\n" + class,
	}
	for name, source := range diagrams {
		t.Run(name, func(t *testing.T) {
			svg, err := r.RenderMermaidToSVGWithTheme(ctx, source, renderer.DiagramThemeColors{})
			if err != nil {
				t.Fatal(err)
			}
			alone := mermaidHTMLLabelLayout(t, r, `<!DOCTYPE html><html><body>`+svg+`</body></html>`)
			inDoc := mermaidHTMLLabelLayout(t, r, `<!DOCTYPE html><html><head><style>`+mermaidLabelHostCSS+`</style></head>`+
				`<body><div class="mermaid-diagram mermaid-inline">`+svg+`</div></body></html>`)
			if len(alone) != len(inDoc) {
				t.Fatalf("got %d labels in the document, %d alone", len(inDoc), len(alone))
			}
			var problems []string
			for i, got := range inDoc {
				want := alone[i]
				if got.Clipped > 0.5 {
					problems = append(problems, got.Text+": clipped")
				}
				if math.Abs(got.OffX-want.OffX) > 1 || math.Abs(got.OffY-want.OffY) > 1 {
					problems = append(problems, got.Text+": moved inside its foreignObject")
				}
			}
			if len(problems) > 0 {
				t.Errorf("HTML labels changed when inserted in a document: %s", strings.Join(problems, "; "))
			}
		})
	}
}

type mermaidLabelLayout struct {
	Text    string  `json:"text"`
	Clipped float64 `json:"clipped"`
	OffX    float64 `json:"offX"`
	OffY    float64 `json:"offY"`
}

// mermaidHTMLLabelLayout mide cada etiqueta HTML de la página: cuánto se sale
// su contenido (las cajas de línea de cada nodo de texto, con ascendentes y
// descendentes, y la caja de cada <img>) de su <foreignObject>, y cuánto se
// aparta el centro del contenido del centro del <foreignObject>. Falla si no hay etiquetas HTML, para no
// pasar en vacío si Mermaid dejara de usarlas.
func mermaidHTMLLabelLayout(t *testing.T, r *ChromiumRenderer, html string) []mermaidLabelLayout {
	t.Helper()
	runCtx, cancel := r.newCaptureContext(context.Background(), captureTimeout)
	defer cancel()
	var labels []mermaidLabelLayout
	if err := chromedp.Do(runCtx,
		navigateAndSetContent(html),
		chromedp.WaitVisible(chromedp.CSS("svg")),
		store(&labels, chromedp.Evaluate[[]mermaidLabelLayout](`(() => {
            const range = document.createRange();
            const out = [];
            for (const fo of document.querySelectorAll('foreignObject')) {
                const text = fo.textContent.trim() || '<img>';
                const imgs = Array.from(fo.querySelectorAll('img'), img => img.getBoundingClientRect());
                if (!fo.textContent.trim() && !imgs.length) continue;
                const box = fo.getBoundingClientRect();
                const walker = document.createTreeWalker(fo, NodeFilter.SHOW_TEXT);
                const rects = [...imgs];
                for (let n; (n = walker.nextNode());) {
                    if (!n.data.trim()) continue;
                    range.selectNodeContents(n);
                    rects.push(...range.getClientRects());
                }
                let clipped = 0, l = Infinity, r = -Infinity, t = Infinity, b = -Infinity;
                for (const rc of rects) {
                    clipped = Math.max(clipped, box.top - rc.top, rc.bottom - box.bottom,
                        box.left - rc.left, rc.right - box.right);
                    l = Math.min(l, rc.left); r = Math.max(r, rc.right);
                    t = Math.min(t, rc.top); b = Math.max(b, rc.bottom);
                }
                out.push({text, clipped,
                    offX: (l + r) / 2 - (box.left + box.right) / 2,
                    offY: (t + b) / 2 - (box.top + box.bottom) / 2});
            }
            return out;
        })()`)),
	); err != nil {
		t.Fatal(err)
	}
	if len(labels) == 0 {
		t.Fatal("the diagram has no HTML labels to check")
	}
	return labels
}
