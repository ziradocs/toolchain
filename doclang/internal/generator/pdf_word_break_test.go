// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"reflect"
	"strings"
	"testing"
)

func TestGraphemes(t *testing.T) {
	for in, want := range map[string][]string{
		"":               nil,
		"ab":             {"a", "b"},
		"e\u0301o":       {"e\u0301", "o"},
		"👩\u200d💻x":      {"👩\u200d💻", "x"},
		"👍🏽👍":            {"👍🏽", "👍"},
		"🇲🇽🇪🇸":           {"🇲🇽", "🇪🇸"},
		"❤\ufe0f1":       {"❤\ufe0f", "1"},
		"\u1112\u1161가":  {"\u1112\u1161", "가"},
		"क\u094dष\u093f": {"क\u094dष\u093f"},
		"\u0301a":        {"\u0301", "a"},
	} {
		if got := graphemes(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

// TestPDFZones_BreaksOnlyWideWords: solo la palabra que no cabe lleva U+200B,
// nunca dentro de un grafema ni de un número de página.
func TestPDFZones_BreaksOnlyWideWords(t *testing.T) {
	const zw = `\200b `
	content := func(z pdfZones, em float64) (string, int, string) {
		return z.content(zoneLeft, strings.NewReplacer("{{current}}", "999", "{{total}}", "999").Replace(z.number), em)
	}
	for _, tt := range []struct {
		text, number string
		want         string
		lines        int
	}{
		{"Manual de calidad", "", `"Manual de calidad"`, 2},
		{"de ABCDEFGHIJKLMNO fin", "", `"de ABCDEFGHIJKL` + zw + `MNO fin"`, 3},
		{"abcdefghijklmnope\u0301r", "", `"abcdefghijklmno` + zw + `pe\301 r"`, 2},
		{"abcdefghijklmne\u0301e\u0301", "", `"abcdefghijklmne\301 ` + zw + `e\301 "`, 2},
		{"abcdefghijklmno👩\u200d💻", "", `"abcdefghijklmno` + zw + `\1f469 \200d \1f4bb "`, 2},
		{"Hoja", "{{current}} de {{total}}", `"Hoja" " " counter(page) " de " counter(pages)`, 2},
		{"", "AAAAAAAAAAA{{current}}/{{total}} fin", `"AAAAAAAAAAA` + zw + `" counter(page) "/" counter(pages) " fin"`, 2},
	} {
		got, lines, cut := content(pdfZones{text: [3]string{tt.text}, number: tt.number}, 10)
		if got != tt.want || lines != tt.lines || cut != "" {
			t.Errorf("%q %q = %s, %d lines, cut %q\nwant %s, %d", tt.text, tt.number, got, lines, cut, tt.want, tt.lines)
		}
	}
	long := strings.Repeat("W", 5000)
	for _, z := range []pdfZones{{text: [3]string{long}}, {number: long + "{{current}}"}, {text: [3]string{long}, number: long}} {
		got, lines, cut := content(z, 10)
		if lines != zoneMaxLines || cut == "" || !strings.Contains(got, `\2026 `) || strings.Count(got, "W") > 60 {
			t.Errorf("a very long word: %d lines, cut %t, %d letters", lines, cut != "", strings.Count(got, "W"))
		}
	}
}
