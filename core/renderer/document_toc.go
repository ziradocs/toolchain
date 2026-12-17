// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import "strings"

type documentTOCLabels struct {
	title         string
	sidebarTitle  string
	sidebarToggle string
}

// Los títulos largos coinciden con los que usa DocLang en el índice de Word.
var documentTOCLabelsByLanguage = map[string]documentTOCLabels{
	"es": {"Tabla de Contenidos", "Contenidos", "Mostrar u ocultar el índice"},
	"en": {"Table of Contents", "Contents", "Toggle contents panel"},
	"pt": {"Sumário", "Sumário", "Mostrar ou ocultar o sumário"},
	"fr": {"Table des matières", "Sommaire", "Afficher ou masquer le sommaire"},
	"de": {"Inhaltsverzeichnis", "Inhalt", "Inhaltsverzeichnis ein- oder ausblenden"},
	"it": {"Indice", "Indice", "Mostra o nascondi l’indice"},
	"ca": {"Índex", "Índex", "Mostra o amaga l’índex"},
	"nl": {"Inhoudsopgave", "Inhoud", "Inhoudsopgave tonen of verbergen"},
}

func tocLabelsForLanguage(lang, documentLang string) (documentTOCLabels, string) {
	primary := primaryTOCLanguage(lang)
	labels, ok := documentTOCLabelsByLanguage[primary]
	if !ok {
		primary = "es"
		labels = documentTOCLabelsByLanguage[primary]
	}

	// Si las etiquetas no están en el idioma del documento, marcar solo
	// el texto fijo para que el lector de pantalla lo pronuncie bien.
	if primary != primaryTOCLanguage(documentLang) {
		return labels, ` lang="` + EscapeHTMLAttribute(primary) + `"`
	}
	return labels, ""
}

func primaryTOCLanguage(lang string) string {
	primary := strings.ToLower(strings.TrimSpace(lang))
	if i := strings.IndexAny(primary, "-_"); i >= 0 {
		primary = primary[:i]
	}
	return primary
}
