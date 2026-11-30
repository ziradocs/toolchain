// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// Un <<plantuml>> sin @enduml que cierra con <<end>> se tragaba lo que venía
// después: el <<end>> era una línea más del diagrama y el bloque seguía hasta
// el @enduml de otro elemento o el límite siguiente. Ahora el <<end>> lo
// cierra, como en los demás <<…>>, y el TEXT de abajo es su propio elemento.
func TestStrictPlantUML_EndClosesWithoutEnduml(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		document  bool
		want      string
	}{
		{"documento, vacío", "---\nmode: strict\n---\n\nSECTION \"Uno\"\n  <<plantuml>>\n  <<end>>\n  TEXT\n    texto\n", true, "@startuml\n\n@enduml"},
		{"presentación, con cuerpo", "---\nmode: strict\n---\n\nSLIDE content\n  title: \"A\"\n  <<plantuml>>\n    C -> D\n  <<end>>\n  TEXT\n    texto\n", false, "@startuml\nC -> D\n@enduml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, eol := range []string{"\n", "\r\n"} {
				src := strings.ReplaceAll(tc.src, "\n", eol)
				var doc *ast.AST
				if tc.document {
					doc, _ = New(util.NewNoop()).ParseDocument(src, "d.doclang")
				} else {
					doc, _ = New(util.NewNoop()).Parse(src, "s.slidelang")
				}
				if doc == nil || len(doc.ContentBlocks) != 1 {
					t.Fatalf("want one block, got %+v", doc)
				}
				els := doc.ContentBlocks[0].Elements
				if len(els) != 2 {
					t.Fatalf("want the diagram and the TEXT, got %d elements: %+v", len(els), els)
				}
				if pu, ok := els[0].(*ast.PlantUMLElement); !ok || pu.Content != tc.want {
					t.Errorf("want the diagram %q, got %+v", tc.want, els[0])
				}
				if txt, ok := els[1].(*ast.TextElement); !ok || txt.Content != "texto" {
					t.Errorf("want the TEXT, got %+v", els[1])
				}
			}
		})
	}
}
