// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/linter"
)

// viewerIDsDeck tiene dos etiquetas que dan el id del botón Siguiente, una
// que da el marcador #arrowhead de mermaid, y dos etiquetas comunes con el
// mismo id.
const viewerIDsDeck = "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\nVer \\ref{next-slide-btn}, \\ref{Next Slide Btn}, \\ref{arrowhead} y \\ref{Fig: A!}.\n\n" +
	"# Dos\n\n<<math>>\nx = 1\nlabel: \"next-slide-btn\"\n<<end>>\n\n<<math>>\ny = 2\nlabel: \"Next Slide Btn\"\n<<end>>\n\n" +
	"<<math>>\nz = 3\nlabel: \"arrowhead\"\n<<end>>\n\n<<math>>\na = 1\nlabel: \"fig:a\"\n<<end>>\n\n<<math>>\nb = 2\nlabel: \"Fig: A!\"\n<<end>>\n\n```mermaid\nsequenceDiagram\n  A->>B: hola\n```\n"

// anchorRules cuenta los avisos ANCHOR* por regla y anota sus líneas.
func anchorRules(diags []diagnostics.Diagnostic) map[string][]int {
	out := map[string][]int{}
	for _, d := range diags {
		if strings.HasPrefix(d.RuleID, "ANCHOR") {
			out[d.RuleID] = append(out[d.RuleID], d.Position.Line)
		}
	}
	return out
}

// checkViewerIDsDiagnostics: ANCHOR005 en las tres etiquetas que el deck
// dibuja sin id, y ANCHOR002 solo en el par común: no en Next Slide Btn, que
// tampoco lleva id, así que no repite nada.
func checkViewerIDsDiagnostics(t *testing.T, diags []diagnostics.Diagnostic) {
	t.Helper()
	got := anchorRules(diags)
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

// slidelang build registra ANCHOR005 y quita los ANCHOR002 de las etiquetas
// que el deck dibuja sin id.
func TestRunBuild_ViewerIDLabels(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "deck.slidelang")
	if err := os.WriteFile(input, []byte(viewerIDsDeck), 0o644); err != nil {
		t.Fatal(err)
	}
	var active []diagnostics.Diagnostic
	opts := &BuildOptions{InputFile: input, Mode: "auto", LogLevel: "error", NoColors: true, LintOnly: true}
	postLint := func(_ *ast.AST, a []diagnostics.Diagnostic, _ []linter.WaivedDiagnostic) error {
		active = a
		return nil
	}
	if err := runBuild(opts, nil, nil, nil, nil, postLint); err != nil {
		t.Fatalf("runBuild() error = %v", err)
	}
	checkViewerIDsDiagnostics(t, active)
}
