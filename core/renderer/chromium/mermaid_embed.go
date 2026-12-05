// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package chromium

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/chromedp/chromedp"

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

// mermaidLabelStyleProps son las propiedades que deciden cómo se acomoda el
// texto de una etiqueta HTML de Mermaid (<foreignObject>): las tipográficas
// que se heredan y las de caja que un documento suele poner a todo (* {
// margin: 0 }) o a ciertos elementos (p, code). mermaidFreezeLabelsJS las
// deja escritas en cada etiqueta con el valor que tenían al medirla.
var mermaidLabelStyleProps = []string{
	"display", "box-sizing", "vertical-align",
	"margin-top", "margin-right", "margin-bottom", "margin-left",
	"padding-top", "padding-right", "padding-bottom", "padding-left",
	"border-top-width", "border-right-width", "border-bottom-width", "border-left-width",
	"border-top-style", "border-right-style", "border-bottom-style", "border-left-style",
	"font-family", "font-size", "font-weight", "font-style", "font-variant", "font-stretch",
	"font-kerning", "font-feature-settings", "font-variation-settings", "text-rendering",
	"line-height", "letter-spacing", "word-spacing", "text-align", "text-indent",
	"text-transform", "white-space", "word-break", "overflow-wrap", "hyphens",
	"tab-size", "direction",
}

// mermaidLabelSizeProps son las medidas de una <img> dentro de la etiqueta,
// que un documento le puede cambiar (img { height: auto } en DocLang le da a
// una imagen de width="60" height="20" el alto de su proporción). Solo van en
// las <img>: en el texto no hacen falta, y escribir el ancho calculado de un
// <div> con <br> movía la segunda línea una fracción de píxel en la captura.
var mermaidLabelSizeProps = []string{
	"width", "height", "min-width", "min-height", "max-width", "max-height",
}

// mermaidFreezeLabelsJS corre en la página de captura después de que Mermaid
// dibujó, antes de sacar el SVG o la imagen, y escribe en el style de cada
// <foreignObject> y de todo lo que contiene el valor calculado de
// mermaidLabelStyleProps (y de mermaidLabelSizeProps en cada <img>), con
// !important.
//
// Mermaid mide cada etiqueta HTML en la página de captura y le da a su
// <foreignObject> el alto que midió; lo que se salga queda recortado. El PDF
// y el HTML offline-inline insertan el SVG en un documento cuyo CSS sí le
// llega a la etiqueta: DocLang le hereda line-height: 1.7, así que la línea
// pasa de 18 a 27.2 px y el <foreignObject> corta los descendentes (#608);
// los dos CLIs ponen margin: 0 (o 0.8em) al <p> de una etiqueta Markdown, que
// Mermaid midió con 1em, y el texto sube. Con los valores escritos en la
// etiqueta, se acomoda como Mermaid la midió en cualquier documento: el style
// con !important le gana a cualquier hoja de estilos, incluido el themeCSS
// que un diagrama trae en su directiva (que reemplaza al de la captura en vez
// de sumarse).
//
// En la página de captura no cambia nada: cada valor es el que ya tenía. Se
// salta los <foreignObject> vacíos (las aristas sin etiqueta), donde no hay
// nada que acomodar.
//
// También deja en 1 la opacidad del fondo de las etiquetas de aristas
// (MermaidSVGEdgeLabelSelector) cuando sigue en el 0.5 de Mermaid: el
// themeCSS de la captura la pone en 1, pero se pierde cuando el diagrama trae
// su propio themeCSS. Si ese themeCSS fija otra opacidad, se respeta.
var mermaidFreezeLabelsJS = `(() => {
    const props = ` + jsJSON(mermaidLabelStyleProps) + `;
    const sizes = props.concat(` + jsJSON(mermaidLabelSizeProps) + `);
    for (const fo of document.querySelectorAll('.mermaid svg foreignObject')) {
        if (!fo.textContent.trim() && !fo.querySelector('img, i, svg')) continue;
        for (const el of [fo, ...fo.querySelectorAll('*')]) {
            const cs = getComputedStyle(el);
            for (const [p, v] of (el.localName === 'img' ? sizes : props).map(p => [p, cs.getPropertyValue(p)])) {
                if (v) el.style.setProperty(p, v, 'important');
            }
        }
    }
    for (const rect of document.querySelectorAll(` + jsJSON(".mermaid svg"+renderer.MermaidSVGEdgeLabelSelector) + `)) {
        if (getComputedStyle(rect).opacity === '0.5') rect.style.setProperty('opacity', '1');
    }
    return true;
})()`

// freezeMermaidLabels corre mermaidFreezeLabelsJS en la página de captura.
func freezeMermaidLabels() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := chromedp.Evaluate[bool](mermaidFreezeLabelsJS)(ctx, t)
		return err
	})
}

// jsJSON serializa v como literal JS. Los valores son constantes del paquete.
func jsJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func mermaidCaptureConfig(theme renderer.DiagramThemeColors) string {
	// themeCSS incorpora el estilo al SVG para conservarlo también al
	// separar el diagrama de la página de captura.
	return renderer.MermaidInitConfigJSWithTheme(true, theme, renderer.MermaidExtra{
		Key:   "themeCSS",
		Value: "&" + renderer.MermaidSVGEdgeLabelSelector + " { opacity: 1; }",
	})
}
