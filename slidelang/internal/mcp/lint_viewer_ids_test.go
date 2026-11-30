// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// La herramienta lint registra ANCHOR005 y quita los ANCHOR002 de las
// etiquetas que el deck dibuja sin id, igual que slidelang build.
func TestLintTool_ViewerIDLabels(t *testing.T) {
	session, ctx := newTestSession(t)
	src := "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\nVer \\ref{next-slide-btn}, \\ref{Next Slide Btn}, \\ref{arrowhead} y \\ref{Fig: A!}.\n\n" +
		"# Dos\n\n<<math>>\nx = 1\nlabel: \"next-slide-btn\"\n<<end>>\n\n<<math>>\ny = 2\nlabel: \"Next Slide Btn\"\n<<end>>\n\n" +
		"<<math>>\nz = 3\nlabel: \"arrowhead\"\n<<end>>\n\n<<math>>\na = 1\nlabel: \"fig:a\"\n<<end>>\n\n<<math>>\nb = 2\nlabel: \"Fig: A!\"\n<<end>>\n\n```mermaid\nsequenceDiagram\n  A->>B: hola\n```\n"
	res := callTool(t, session, ctx, "lint", map[string]any{"source": src})
	if res.IsError {
		t.Fatalf("unexpected error result: %s", resultText(t, res))
	}
	var out lintOutput
	if err := json.Unmarshal([]byte(resultText(t, res)), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	got := map[string][]int{}
	for _, d := range out.Diagnostics {
		if strings.HasPrefix(d.RuleID, "ANCHOR") {
			got[d.RuleID] = append(got[d.RuleID], d.Position.Line)
		}
	}
	if lines := got["ANCHOR005"]; len(lines) != 3 || lines[0] != 12 || lines[1] != 17 || lines[2] != 22 {
		t.Errorf("ANCHOR005 on lines %v, want [12 17 22]", lines)
	}
	// Next Slide Btn (línea 17) no lleva id, así que no repite nada. El par
	// común (Fig: A!, línea 32) sí lo avisa el core que ya corre ANCHOR002
	// en decks; con el core publicado antes no, y la prueba no lo exige.
	for _, line := range got["ANCHOR002"] {
		if line != 32 {
			t.Errorf("ANCHOR002 on line %d, want it only on line 32 (Fig: A!), never on a label drawn without its id", line)
		}
	}
}
