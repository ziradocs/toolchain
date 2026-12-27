// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// Un node-id antes de POINTS se liga al primer elemento de la lista, lleve
// tareas o no, y ningún elemento termina antes de donde empieza.
func TestDocumentStrictPointsNodeID(t *testing.T) {
	for body, want := range map[string]string{
		"    - a\n    - b\n":                "points:z",
		"    - [ ] a\n    - [x] b\n":        "checklist:z",
		"    - a\n    - [x] b\n":            "points:z checklist:",
		"    - [x] a\n    - b\n":            "checklist:z points:",
		"    - a\n      - [x] b\n    - c\n": "points:z",
	} {
		src := "---\nmode: strict\n---\n\nSECTION \"S\"\n  <!-- node-id: z -->\n  POINTS\n" + body
		doc, diags := New(util.NewNoop()).ParseDocument(src, "d.doclang")
		if doc == nil || len(doc.ContentBlocks) == 0 || len(diags) > 0 {
			t.Errorf("%q: %v", body, diags)
			continue
		}
		var got []string
		for _, el := range doc.ContentBlocks[0].Elements {
			var base ast.BaseNode
			switch e := el.(type) {
			case *ast.PointsElement:
				base = e.BaseNode
			case *ast.ChecklistElement:
				base = e.BaseNode
			}
			if base.EndPosition.Line < base.Position.Line {
				t.Errorf("%q: va de la línea %d a la %d", body, base.Position.Line, base.EndPosition.Line)
			}
			got = append(got, string(el.GetType())+":"+base.NodeID)
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q: %s, se esperaba %s", body, s, want)
		}
	}
}
