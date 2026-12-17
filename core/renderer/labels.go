// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import "go.ziradocs.com/core/v2/labels"

// Mark fixed labels whose language differs from the surrounding document.
func labelLanguageAttribute(labelLang, documentLang string) string {
	primary := labels.PrimaryLanguage(documentLang)
	if primary == "" || primary == labelLang {
		return ""
	}
	return ` lang="` + EscapeHTMLAttribute(labelLang) + `"`
}

func contextLabelLanguageAttribute(labelLang string, ctx *RenderContext) string {
	if ctx != nil && ctx.documentLang != "" {
		return labelLanguageAttribute(labelLang, ctx.documentLang)
	}
	return labelLanguageAttribute(labelLang, contextLang(ctx))
}
