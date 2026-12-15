// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package pipeline

import (
	"fmt"

	"go.ziradocs.com/core/v2/a11y"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/transform"
	"go.ziradocs.com/core/v2/xref"
)

// ValidateDefaultLang revisa el valor de --default-lang (de `doclang build`
// y de `doclang mcp`): vacío es "sin valor" y vale; cualquier otro tiene que
// tener la forma de un tag BCP 47 (a11y.IsValidLangTag, la misma regla que
// el parser aplica a un lang: del front matter). Mayúsculas y minúsculas dan
// igual ("pt-br" y "pt-BR" valen los dos, como el vscode.env.language de
// VS Code), y un guion bajo no vale ("pt_BR").
func ValidateDefaultLang(lang string) error {
	if lang == "" || a11y.IsValidLangTag(lang) {
		return nil
	}
	return fmt.Errorf("invalid language %q: not a well-formed BCP 47 language tag (e.g. \"en\", \"en-US\", \"pt-BR\", \"zh-CN\")", lang)
}

// XrefTransform es el built-in de numeración y \ref (xref.Transform) con el
// idioma de un documento que no declara lang: en su front matter. xref.
// ResolveRefs escribe el texto de cada \ref ("Figura 2" o "Figure 2") en el
// AST y toma el idioma de doc.FrontMatter.Lang; para que use defaultLang
// sin cambiar core, el front matter se cambia por una copia con ese Lang
// mientras corre (sin front matter, por uno que solo lleva Lang) y se
// restaura antes de volver, así que el AST resultante no lleva el idioma
// inyectado. Lo que sí queda en el AST es el texto de los \ref ya
// resuelto en ese idioma, igual que con un lang: declarado.
//
// Con defaultLang vacío, o con un lang: declarado, es xref.Transform tal
// cual.
func XrefTransform(defaultLang string) transform.Transform {
	if defaultLang == "" {
		return xref.Transform
	}
	return func(doc *ast.AST) (*ast.AST, error) {
		if doc == nil || (doc.FrontMatter != nil && doc.FrontMatter.Lang != "") {
			return xref.Transform(doc)
		}
		declared := doc.FrontMatter
		fm := ast.FrontMatterNode{}
		if declared != nil {
			fm = *declared
		}
		fm.Lang = defaultLang
		doc.FrontMatter = &fm
		defer func() { doc.FrontMatter = declared }()
		out, err := xref.Transform(doc)
		if out != nil {
			out.FrontMatter = declared
		}
		return out, err
	}
}
