// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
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
		// Cabe por el ancho probable (9.9 em) aunque no por la cota: intacta.
		{"abcdefghijklmnop", "", `"abcdefghijklmnop"`, 1},
		{"de ABCDEFGHIJKLMNO fin", "", `"de ABCDEFGHIJKL` + zw + `MNO fin"`, 3},
		{"abcdefghijklmnopqe\u0301r", "", `"abcdefghijklmno` + zw + `pqe\301 r"`, 2},
		{"abcdefghijklmnoe\u0301e\u0301", "", `"abcdefghijklmno` + zw + `e\301 e\301 "`, 2},
		{"abcdefghijklmno👩\u200d💻", "", `"abcdefghijklmno` + zw + `\1f469 \200d \1f4bb "`, 2},
		{"ＡＢＣＤＥＦＧＨＩＪＫ", "", `"` + strings.Trim(cssString("ＡＢＣＤＥＦＧＨＩ"), `"`) + zw + strings.Trim(cssString("ＪＫ"), `"`) + `"`, 2},
		// Chromium ya corta tras el guion y entre ideogramas.
		{"www.empresa-ejemplo.com.mx", "", `"www.empresa-ejemplo.com.mx"`, 2},
		{"漢字仮名交文章漢字漢字漢字。", "", cssString("漢字仮名交文章漢字漢字漢字。"), 2},
		{"PR-ABCDEFGHIJKLMNO", "", `"PR-ABCDEFGHIJKL` + zw + `MNO"`, 3},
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

// TestPDFMarginBoxes_WordsThatFit: una palabra que cabe por poco va entera, y
// un texto en cirílico no se recorta por medirlo como si fuera CJK.
func TestPDFMarginBoxes_WordsThatFit(t *testing.T) {
	css := func(t *testing.T, size string, text [3]string) string {
		logger := newTestLogger()
		opts := resolvePDFOptions(&ast.PageConfig{Size: size, Margins: &ast.PageMargins{Left: "22mm", Right: "22mm"}}, "", nil, logger)
		w, h := headerLogoSize(&ast.LogoConfig{}, nil, 3, opts.PaperWidth-opts.MarginLeft-opts.MarginRight, logger)
		page := pdfPageChrome{header: pdfZones{text: text, logo: &pdfHeaderLogo{src: "data:image/png;base64,AA==", w: w, h: h}}}
		out := pdfMarginBoxesCSS([]pdfPageChrome{page}, opts, "", logger)
		if strings.Contains(out, `\2026 `) || len(logger.warns) > 0 {
			t.Errorf("%s %q: the text was cut: %v", size, text, logger.warns)
		}
		return out
	}
	t.Run("latin", func(t *testing.T) {
		for size, text := range map[string][3]string{
			"A4": {"MANUAL DE RESPONSABILIDADES ADMINISTRATIVAS", "Área de internacionalización", "PROCEDIMIENTO DE DESCONTAMINACIÓN"},
			"A5": {"MANUAL DE RESPONSABILIDADES ADMINISTRATIVAS", "", "www.empresa-ejemplo.com.mx"},
		} {
			if strings.Contains(css(t, size, text), `\200b `) {
				t.Errorf("%s %q: a word that fits was broken", size, text)
			}
		}
	})
	t.Run("cyrillic", func(t *testing.T) {
		css(t, "A5", [3]string{"Отдел администрирования", "Политика конфиденциальности и обеспечения безопасности персональных данных сотрудников организации, утверждённая приказом генерального директора", "Для внутреннего использования"})
	})
}
