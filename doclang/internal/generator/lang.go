// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import "go.ziradocs.com/core/v2/ast"

// documentLang es el idioma con el que se genera doc: el lang: de su front
// matter si lo declara y, si no, defaultLang (--default-lang de `doclang
// build`, GeneratorOptions.DefaultLang). Vacío cuando no hay ninguno de los
// dos: cada consumidor cae entonces a su comportamiento de siempre (español
// en las etiquetas, `<html lang="es">`, un DOCX sin idioma declarado).
func documentLang(doc *ast.AST, defaultLang string) string {
	if doc != nil && doc.FrontMatter != nil && doc.FrontMatter.Lang != "" {
		return doc.FrontMatter.Lang
	}
	return defaultLang
}

// withRenderLang es doc tal como lo recibe renderer.GenerateDocumentHTML de
// core cuando el documento no declara lang: y hay defaultLang: una copia
// superficial con un front matter propio cuyo Lang es defaultLang. Ese
// renderer solo lee el idioma de FrontMatter.Lang (el `<html lang>`, del que
// sale también el /Lang del PDF, y el RenderContext.Lang de las etiquetas
// Figura/Tabla y los marcadores de contenido no disponible), así que es la
// única forma de pasárselo sin cambiar core.
//
// Sin front matter se arma uno que solo lleva Lang. Para GenerateDocumentHTML
// eso no cambia nada más: el título declarado y el theme_mode vacíos valen lo
// mismo que un front matter ausente, y el mapa de variables vacío lo crea él
// mismo cuando no hay front matter. Todo lo demás que depende de tener front
// matter (índice, numeración, bloque de título) lo decide doclang antes, sobre
// el documento tal cual, y llega en DocumentHTMLOptions.
//
// Ni doc ni su front matter se modifican: el AST que ven los filtros, el lint
// y get_ast no lleva el idioma inyectado.
func withRenderLang(doc *ast.AST, defaultLang string) *ast.AST {
	if doc == nil || defaultLang == "" || (doc.FrontMatter != nil && doc.FrontMatter.Lang != "") {
		return doc
	}
	fm := ast.FrontMatterNode{}
	if doc.FrontMatter != nil {
		fm = *doc.FrontMatter
	}
	fm.Lang = defaultLang
	out := *doc
	out.FrontMatter = &fm
	return &out
}
