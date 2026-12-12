// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package pipeline

import (
	"strings"
	"testing"
)

// El bloque de título sale cuando la fuente trae front matter. --title sobre
// una fuente sin front matter cambia el <title> y nada más (las pruebas de
// paridad de arriba): tampoco prende el bloque.
func TestGenerateTitleBlock_FollowsSourceFrontMatter(t *testing.T) {
	prepared, _ := prepareTitleFixture(t, "---\ntitle: Informe anual\nauthor: Ana\ntoc: false\n---\n\n# Introducción\n\nTexto.\n")
	page := generateTitleHTML(t, prepared, "")
	if !strings.Contains(page, `<p class="doc-title">Informe anual</p>`) || !strings.Contains(page, `<p class="doc-meta">Ana</p>`) {
		t.Errorf("con front matter falta el bloque de título")
	}

	prepared, _ = prepareTitleFixture(t, "# Setup\n\nIntro.\n")
	if page := generateTitleHTML(t, prepared, "Guía Q3"); strings.Contains(page, `class="doc-title-block"`) {
		t.Errorf("--title sobre una fuente sin front matter prendió el bloque de título")
	}
}
