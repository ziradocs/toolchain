// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package chromium

import (
	_ "embed"
	"strings"

	"go.ziradocs.com/core/v2/renderer"
)

// embeddedMermaidJS es el mismo build de mermaid que carga el HTML en modo
// browser (renderer.MermaidCDNScriptTag: mermaid@10.9.6/dist/mermaid.min.js),
// copiado tal cual de jsDelivr. TestEmbeddedMermaid_MatchesCDNIntegrity
// verifica que su sha384 sea el mismo hash SRI de ese tag, así que un bump de
// versión en un lado sin el otro rompe el test en vez de divergir en
// silencio. Licencia MIT: third_party/mermaid/LICENSE y NOTICE.
//
// Vive en este paquete (//go:build !js) y no en renderer porque solo lo usan
// las páginas que rasteriza Chromium; el build WASM del playground no carga
// estos ~3.3 MB.
//
//go:embed third_party/mermaid/mermaid.min.js
var embeddedMermaidJS string

// embeddedMermaidScriptTag inyecta el build embebido como <script> inline,
// para que rasterizar mermaid (DOCX, PDF y HTML offline-*) no necesite red.
// El bundle no contiene "</script" (lo verifica un test); el reemplazo es
// solo una defensa por si un bump futuro lo trajera, y es inocuo dentro de
// JS ("<\/" y "</" son el mismo texto en strings y regex).
var embeddedMermaidScriptTag = inlineScriptTag(embeddedMermaidJS)

// inlineScriptTag envuelve un bundle embebido en un <script> inline. Los
// bundles no contienen "</script" (lo verifican los tests de cada embed); el
// reemplazo es solo una defensa por si un bump futuro lo trajera.
func inlineScriptTag(js string) string {
	return "<script>" + strings.ReplaceAll(js, "</script", `<\/script`) + "</script>"
}

// mermaidRenderCSP es la CSP de las páginas de mermaid (y, con otro nombre,
// de chart y math): sin cdn.jsdelivr.net, porque el script ya va inline. Sin
// ningún origen de red permitido, la página no puede pedir nada afuera
// aunque quisiera.
const mermaidRenderCSP = "default-src 'none'; script-src 'unsafe-inline'; " +
	"style-src 'unsafe-inline'; img-src data:; connect-src 'none'; object-src 'none'; base-uri 'none';"

// mermaidLabelLineHeightCSS fija el interlineado de todo el diagrama en el
// valor con el que Mermaid mide las etiquetas HTML (<foreignObject>) en la
// página de captura, donde no hay CSS que lo cambie: normal.
//
// Mermaid le da a cada <foreignObject> el alto que midió ahí (18 px para una
// línea a 16 px), y lo que se salga de esa caja queda recortado. El PDF y el
// HTML offline-inline insertan ese mismo SVG en el documento, que le hereda
// su line-height (1.7 en DocLang: 27.2 px por línea). La línea crece, el
// texto baja 4.6 px y el <foreignObject> le corta los descendentes («g»,
// «p», «y», «¿»). Tiene que llegar también al <foreignObject> y no solo a
// sus hijos: el <div> de la etiqueta es inline-block y se acomoda en una
// línea del propio <foreignObject>.
//
// Va con el selector universal porque Mermaid pasa themeCSS a minúsculas, y
// en un elemento SVG el selector de tipo distingue mayúsculas según la
// especificación: foreignobject no tiene por qué encontrar a foreignObject
// (Chromium sí lo encuentra). En la página de captura no cambia nada: todo
// ya estaba en normal y el texto SVG no usa line-height. En el documento, el
// id del diagrama que Mermaid antepone le gana a las reglas sin id.
const mermaidLabelLineHeightCSS = "&, & * { line-height: normal; }"

func mermaidCaptureConfig(theme renderer.DiagramThemeColors) string {
	// themeCSS incorpora el estilo al SVG para conservarlo también al
	// separar el diagrama de la página de captura.
	return renderer.MermaidInitConfigJSWithTheme(true, theme, renderer.MermaidExtra{
		Key:   "themeCSS",
		Value: "&" + renderer.MermaidSVGEdgeLabelSelector + " { opacity: 1; } " + mermaidLabelLineHeightCSS,
	})
}
