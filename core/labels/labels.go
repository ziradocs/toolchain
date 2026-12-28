// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package labels supplies localized text generated in documents and slides.
package labels

import (
	"strconv"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// Labels contains the generated text for one language. Language identifies
// the translations, which can differ from the document language on fallback.
type Labels struct {
	Language string

	ContentsTitle, ContentsSidebar, ContentsToggle string
	Question, Answer, Explanation                  string
	Figure, Table, Equation, Map, Code             string
	Chart, Diagram, DiagramLoading                 string
	Unavailable                                    UnavailableLabels
	Media                                          MediaLabels
	Callout                                        CalloutLabels
	MapMarker, MapValue, ChartPlaceholder          string
	// Footnotes titles the notes at the end of a document. FootnoteBacklink
	// names the link from a note back to a reference; it takes its number.
	Footnotes, FootnoteBacklink string

	locale, response, responses string
}

// UnavailableLabels contains the markers emitted when an asset could not be rendered.
type UnavailableLabels struct {
	Image, Map, Chart, Diagram, Equation, Media string
}

// MapTitle returns the map label as a name for a generated figure.
func (l Labels) MapTitle() string {
	return cases.Title(language.Make(l.Language)).String(l.Map)
}

// MediaLabels names media types and formats their source markers. MissingSource
// and BlockedSource take the media type. UnavailableSource also takes a URL.
type MediaLabels struct {
	Audio, Video                                    string
	MissingSource, BlockedSource, UnavailableSource string
}

// Type returns the display label for an audio or video element.
func (l MediaLabels) Type(mediaType string) string {
	if mediaType == "audio" {
		return l.Audio
	}
	return l.Video
}

// CalloutLabels contains the titles used for callouts with no author-supplied title.
type CalloutLabels struct {
	Info, Warning, Danger, Success, Tip string
}

// Title returns the label for a known callout kind, or an empty string.
func (l CalloutLabels) Title(kind string) string {
	switch kind {
	case "info":
		return l.Info
	case "warning":
		return l.Warning
	case "danger":
		return l.Danger
	case "success":
		return l.Success
	case "tip":
		return l.Tip
	default:
		return ""
	}
}

// ForLanguage selects the labels for the primary language of a BCP 47 tag.
// An empty or unsupported language uses Spanish.
func ForLanguage(tag string) Labels {
	if labels, ok := translations[PrimaryLanguage(tag)]; ok {
		labels.locale = strings.TrimSpace(tag)
		return labels
	}
	return translations["es"]
}

// PrimaryLanguage returns the lowercase primary subtag. An underscore is
// accepted as a separator for renderer callers that pass locale identifiers.
func PrimaryLanguage(tag string) string {
	tag = strings.TrimSpace(tag)
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		tag = tag[:i]
	}
	return strings.ToLower(tag)
}

// ResponseCount formats the optional response count of a quiz or poll.
func (l Labels) ResponseCount(count *int) string {
	if count == nil {
		return ""
	}
	word := l.responses
	locale := l.locale
	if locale == "" {
		locale = l.Language
	}
	if *count >= 0 && plural.Cardinal.MatchPlural(language.Make(locale), *count, 0, 0, 0, 0) == plural.One {
		word = l.response
	}
	return strconv.Itoa(*count) + " " + word
}

var translations = map[string]Labels{
	"es": {
		Language:      "es",
		ContentsTitle: "Tabla de Contenidos", ContentsSidebar: "Contenidos", ContentsToggle: "Mostrar u ocultar el índice",
		Question: "Pregunta", Answer: "Respuesta", Explanation: "Explicación", response: "respuesta", responses: "respuestas",
		Figure: "Figura", Table: "Tabla", Equation: "Ecuación", Map: "mapa", Code: "Código",
		Chart: "Gráfica", Diagram: "Diagrama", DiagramLoading: "Generando diagrama...",
		Media: MediaLabels{Audio: "audio", Video: "video",
			MissingSource: "%s sin fuente", BlockedSource: "%s bloqueado por seguridad", UnavailableSource: "%s no disponible: %s"},
		Unavailable: UnavailableLabels{
			Image: "Imagen no disponible", Map: "Mapa no disponible", Chart: "Gráfica no disponible",
			Diagram: "Diagrama no disponible", Equation: "Ecuación no disponible", Media: "Contenido multimedia no disponible",
		},
		Callout:   CalloutLabels{Info: "Información", Warning: "Advertencia", Danger: "Peligro", Success: "Éxito", Tip: "Consejo"},
		MapMarker: "Etiqueta", MapValue: "Valor", ChartPlaceholder: "Aquí irían los datos de la gráfica",
		Footnotes: "Notas", FootnoteBacklink: "Volver a la referencia %s",
	},
	"en": {
		Language:      "en",
		ContentsTitle: "Table of Contents", ContentsSidebar: "Contents", ContentsToggle: "Toggle contents panel",
		Question: "Question", Answer: "Answer", Explanation: "Explanation", response: "response", responses: "responses",
		Figure: "Figure", Table: "Table", Equation: "Equation", Map: "map", Code: "Code",
		Chart: "Chart", Diagram: "Diagram", DiagramLoading: "Rendering diagram...",
		Media: MediaLabels{Audio: "audio", Video: "video",
			MissingSource: "%s without a source", BlockedSource: "%s blocked for security", UnavailableSource: "%s not available: %s"},
		Unavailable: UnavailableLabels{
			Image: "Image not available", Map: "Map not available", Chart: "Chart not available",
			Diagram: "Diagram not available", Equation: "Equation not available", Media: "Media not available",
		},
		Callout:   CalloutLabels{Info: "Information", Warning: "Warning", Danger: "Danger", Success: "Success", Tip: "Tip"},
		MapMarker: "Label", MapValue: "Value", ChartPlaceholder: "Chart data would be here",
		Footnotes: "Notes", FootnoteBacklink: "Back to reference %s",
	},
	"pt": {
		Language:      "pt",
		ContentsTitle: "Sumário", ContentsSidebar: "Sumário", ContentsToggle: "Mostrar ou ocultar o sumário",
		Question: "Pergunta", Answer: "Resposta", Explanation: "Explicação", response: "resposta", responses: "respostas",
		Figure: "Figura", Table: "Tabela", Equation: "Equação", Map: "mapa", Code: "Código",
		Chart: "Gráfico", Diagram: "Diagrama", DiagramLoading: "Gerando diagrama...",
		Media: MediaLabels{Audio: "áudio", Video: "vídeo",
			MissingSource: "%s sem fonte", BlockedSource: "%s bloqueado por segurança", UnavailableSource: "%s indisponível: %s"},
		Unavailable: UnavailableLabels{
			Image: "Imagem indisponível", Map: "Mapa indisponível", Chart: "Gráfico indisponível",
			Diagram: "Diagrama indisponível", Equation: "Equação indisponível", Media: "Conteúdo multimídia indisponível",
		},
		Callout:   CalloutLabels{Info: "Informação", Warning: "Aviso", Danger: "Perigo", Success: "Sucesso", Tip: "Dica"},
		MapMarker: "Rótulo", MapValue: "Valor", ChartPlaceholder: "Aqui ficariam os dados do gráfico",
		Footnotes: "Notas", FootnoteBacklink: "Voltar à referência %s",
	},
	"fr": {
		Language:      "fr",
		ContentsTitle: "Table des matières", ContentsSidebar: "Sommaire", ContentsToggle: "Afficher ou masquer le sommaire",
		Question: "Question", Answer: "Réponse", Explanation: "Explication", response: "réponse", responses: "réponses",
		Figure: "Figure", Table: "Tableau", Equation: "Équation", Map: "carte", Code: "Code",
		Chart: "Graphique", Diagram: "Diagramme", DiagramLoading: "Génération du diagramme…",
		Media: MediaLabels{Audio: "audio", Video: "vidéo",
			MissingSource: "%s : source manquante", BlockedSource: "%s : source bloquée pour des raisons de sécurité", UnavailableSource: "%s : source indisponible (%s)"},
		Unavailable: UnavailableLabels{
			Image: "Image indisponible", Map: "Carte indisponible", Chart: "Graphique indisponible",
			Diagram: "Diagramme indisponible", Equation: "Équation indisponible", Media: "Contenu multimédia indisponible",
		},
		Callout:   CalloutLabels{Info: "Information", Warning: "Avertissement", Danger: "Danger", Success: "Succès", Tip: "Conseil"},
		MapMarker: "Libellé", MapValue: "Valeur", ChartPlaceholder: "Les données du graphique apparaîtraient ici",
		Footnotes: "Notes", FootnoteBacklink: "Retour à la référence %s",
	},
	"de": {
		Language:      "de",
		ContentsTitle: "Inhaltsverzeichnis", ContentsSidebar: "Inhalt", ContentsToggle: "Inhaltsverzeichnis ein- oder ausblenden",
		Question: "Frage", Answer: "Antwort", Explanation: "Erklärung", response: "Antwort", responses: "Antworten",
		Figure: "Abbildung", Table: "Tabelle", Equation: "Gleichung", Map: "Karte", Code: "Code",
		Chart: "Diagramm", Diagram: "Schaubild", DiagramLoading: "Diagramm wird erstellt…",
		Media: MediaLabels{Audio: "Audio", Video: "Video",
			MissingSource: "%s ohne Quelle", BlockedSource: "%s aus Sicherheitsgründen blockiert", UnavailableSource: "%s nicht verfügbar: %s"},
		Unavailable: UnavailableLabels{
			Image: "Bild nicht verfügbar", Map: "Karte nicht verfügbar", Chart: "Diagramm nicht verfügbar",
			Diagram: "Schaubild nicht verfügbar", Equation: "Gleichung nicht verfügbar", Media: "Medieninhalt nicht verfügbar",
		},
		Callout:   CalloutLabels{Info: "Information", Warning: "Warnung", Danger: "Gefahr", Success: "Erfolg", Tip: "Tipp"},
		MapMarker: "Beschriftung", MapValue: "Wert", ChartPlaceholder: "Hier würden die Diagrammdaten stehen",
		Footnotes: "Anmerkungen", FootnoteBacklink: "Zurück zum Verweis %s",
	},
	"it": {
		Language:      "it",
		ContentsTitle: "Indice", ContentsSidebar: "Indice", ContentsToggle: "Mostra o nascondi l’indice",
		Question: "Domanda", Answer: "Risposta", Explanation: "Spiegazione", response: "risposta", responses: "risposte",
		Figure: "Figura", Table: "Tabella", Equation: "Equazione", Map: "mappa", Code: "Codice",
		Chart: "Grafico", Diagram: "Diagramma", DiagramLoading: "Generazione del diagramma…",
		Media: MediaLabels{Audio: "audio", Video: "video",
			MissingSource: "%s senza sorgente", BlockedSource: "%s bloccato per motivi di sicurezza", UnavailableSource: "%s non disponibile: %s"},
		Unavailable: UnavailableLabels{
			Image: "Immagine non disponibile", Map: "Mappa non disponibile", Chart: "Grafico non disponibile",
			Diagram: "Diagramma non disponibile", Equation: "Equazione non disponibile", Media: "Contenuto multimediale non disponibile",
		},
		Callout:   CalloutLabels{Info: "Informazioni", Warning: "Avvertenza", Danger: "Pericolo", Success: "Successo", Tip: "Suggerimento"},
		MapMarker: "Etichetta", MapValue: "Valore", ChartPlaceholder: "Qui comparirebbero i dati del grafico",
		Footnotes: "Note", FootnoteBacklink: "Torna al riferimento %s",
	},
	"ca": {
		Language:      "ca",
		ContentsTitle: "Índex", ContentsSidebar: "Índex", ContentsToggle: "Mostra o amaga l’índex",
		Question: "Pregunta", Answer: "Resposta", Explanation: "Explicació", response: "resposta", responses: "respostes",
		Figure: "Figura", Table: "Taula", Equation: "Equació", Map: "mapa", Code: "Codi",
		Chart: "Gràfic", Diagram: "Diagrama", DiagramLoading: "S’està generant el diagrama…",
		Media: MediaLabels{Audio: "àudio", Video: "vídeo",
			MissingSource: "%s sense font", BlockedSource: "%s blocat per seguretat", UnavailableSource: "%s no disponible: %s"},
		Unavailable: UnavailableLabels{
			Image: "Imatge no disponible", Map: "Mapa no disponible", Chart: "Gràfic no disponible",
			Diagram: "Diagrama no disponible", Equation: "Equació no disponible", Media: "Contingut multimèdia no disponible",
		},
		Callout:   CalloutLabels{Info: "Informació", Warning: "Advertiment", Danger: "Perill", Success: "Èxit", Tip: "Consell"},
		MapMarker: "Etiqueta", MapValue: "Valor", ChartPlaceholder: "Aquí hi hauria les dades del gràfic",
		Footnotes: "Notes", FootnoteBacklink: "Torna a la referència %s",
	},
	"nl": {
		Language:      "nl",
		ContentsTitle: "Inhoudsopgave", ContentsSidebar: "Inhoud", ContentsToggle: "Inhoudsopgave tonen of verbergen",
		Question: "Vraag", Answer: "Antwoord", Explanation: "Uitleg", response: "antwoord", responses: "antwoorden",
		Figure: "Figuur", Table: "Tabel", Equation: "Vergelijking", Map: "kaart", Code: "Code",
		Chart: "Grafiek", Diagram: "Diagram", DiagramLoading: "Diagram wordt gemaakt…",
		Media: MediaLabels{Audio: "audio", Video: "video",
			MissingSource: "%s zonder bron", BlockedSource: "%s geblokkeerd om veiligheidsredenen", UnavailableSource: "%s niet beschikbaar: %s"},
		Unavailable: UnavailableLabels{
			Image: "Afbeelding niet beschikbaar", Map: "Kaart niet beschikbaar", Chart: "Grafiek niet beschikbaar",
			Diagram: "Diagram niet beschikbaar", Equation: "Vergelijking niet beschikbaar", Media: "Media-inhoud niet beschikbaar",
		},
		Callout:   CalloutLabels{Info: "Informatie", Warning: "Waarschuwing", Danger: "Gevaar", Success: "Succes", Tip: "Tip"},
		MapMarker: "Label", MapValue: "Waarde", ChartPlaceholder: "Hier zouden de gegevens van de grafiek staan",
		Footnotes: "Noten", FootnoteBacklink: "Terug naar verwijzing %s",
	},
}
