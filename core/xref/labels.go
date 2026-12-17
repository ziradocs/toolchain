// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package xref

import "go.ziradocs.com/core/v2/labels"

// Labels returns the display name of each cross-reference kind for the given
// BCP 47 language tag, with Spanish as the fallback.
func Labels(lang string) map[Kind]string {
	text := labels.ForLanguage(lang)
	return map[Kind]string{
		KindFigure:   text.Figure,
		KindTable:    text.Table,
		KindEquation: text.Equation,
	}
}
