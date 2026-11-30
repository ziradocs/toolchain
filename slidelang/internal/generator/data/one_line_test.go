// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package data

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// OneLineVariables es la regla de una línea de core y doclang: sin los
// saltos ni los espacios de los extremos, cada secuencia de saltos como un
// espacio, también en una lista o un mapa (claves incluidas), y con claves
// que chocan resueltas siempre igual.
func TestOneLineVariables(t *testing.T) {
	flat := OneLineVariables(map[string]interface{}{
		"t": "uno  \ndos \n",
		"e": "uno\n\ndos",
		"l": []interface{}{"uno\ndos\n"},
		"c": map[string]interface{}{"a\n": "uno", "a": "dos", "\na": "tres"},
		"s": "sin saltos ",
	})
	for k, want := range map[string]string{"t": "uno dos", "e": "uno dos", "l": "[uno dos]", "c": "map[a:uno]", "s": "sin saltos "} {
		for i := 0; i < 20; i++ {
			if got := fmt.Sprintf("%v", flat[k]); got != want {
				t.Fatalf("%s: got %q, want %q", k, got, want)
			}
		}
	}
}

// El título de una lámina en el HTML va en una línea, como en el PPTX: un
// mapa con una clave "a\n" daba "M map[a :x]" y el PPTX "M map[a:x]".
func TestSlideTitleWithMultilineVariableIsOneLine(t *testing.T) {
	doc := &ast.AST{
		FrontMatter:   &ast.FrontMatterNode{Variables: map[string]interface{}{"m": map[string]interface{}{"a\n": "x"}, "t": "uno  \ndos \n"}},
		ContentBlocks: []ast.ContentBlock{{BlockType: "content", Title: "M {{m}}", Subtitle: "S {{t}} fin"}},
	}
	pres := PrepareTemplateData(doc, util.NewNoop())
	if len(pres.ContentBlocks) != 1 {
		t.Fatalf("want one slide, got %d", len(pres.ContentBlocks))
	}
	s := pres.ContentBlocks[0]
	if s.Title != "M map[a:x]" || string(s.TitleHTML) != "M map[a:x]" || !strings.Contains(string(s.SubtitleHTML), "S uno dos fin") {
		t.Errorf("title %q, titleHTML %q, subtitleHTML %q", s.Title, s.TitleHTML, s.SubtitleHTML)
	}
}

// Una clave NaN conserva su valor, como en core (revisión de #598).
func TestOneLineVariables_NaNKeyKeepsItsValue(t *testing.T) {
	flat := OneLineVariables(map[string]interface{}{"m": map[interface{}]interface{}{math.NaN(): "uno\ndos"}})
	if got := fmt.Sprintf("%v", flat["m"]); got != "map[NaN:uno dos]" {
		t.Errorf("got %q", got)
	}
}
