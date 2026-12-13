// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package document

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadTheme_UntrustedTraversalRejected es una regresión para
// docs/SECURITY_AUDIT_2026-07.md ME-2: un nombre de tema no confiable
// (frontmatter) con ".." no debe leer archivos fuera de los searchPaths.
func TestLoadTheme_UntrustedTraversalRejected(t *testing.T) {
	dir := t.TempDir()
	secretPath := filepath.Join(dir, "secret.json")
	if err := os.WriteFile(secretPath, []byte(`{"name":"leaked"}`), 0644); err != nil {
		t.Fatal(err)
	}

	themesDir := filepath.Join(dir, "themes")
	if err := os.MkdirAll(themesDir, 0755); err != nil {
		t.Fatal(err)
	}

	loader := NewThemeLoaderWithPaths([]string{themesDir})

	_, err := loader.LoadTheme("../secret", false)
	if err == nil {
		t.Fatal("expected an error for an untrusted traversal theme name")
	}

	// Un nombre no confiable pero legítimo (sin separadores/".." ) sigue
	// intentando resolverse normalmente (aunque no exista, cae al fallback
	// professional con un error de "not found", no de traversal).
	_, err = loader.LoadTheme("nonexistent-legit-name", false)
	if err == nil {
		t.Fatal("expected a 'not found' error for a nonexistent theme")
	}
}

// TestLoadTheme_TrustedNameUnaffected confirma que el flag --theme del
// operador (trusted=true) sigue resolviendo nombres legítimos sin cambios.
func TestLoadTheme_TrustedNameUnaffected(t *testing.T) {
	loader := NewThemeLoader()

	theme, err := loader.LoadTheme("professional", true)
	if err != nil {
		t.Fatalf("expected the embedded 'professional' theme to load: %v", err)
	}
	if theme.Name == "" {
		t.Fatal("expected a non-empty theme name")
	}
}

func TestLoadTheme_EmbeddedThemeAlwaysAllowed(t *testing.T) {
	loader := NewThemeLoader()

	// Un tema embebido se resuelve por su mapa interno antes de cualquier
	// validación de path, sin importar trusted.
	theme, err := loader.LoadTheme("professional", false)
	if err != nil {
		t.Fatalf("expected the embedded 'professional' theme to load even when untrusted: %v", err)
	}
	if theme.Name == "" {
		t.Fatal("expected a non-empty theme name")
	}
}

// El vocabulario lista las variables de peso de título y la regla de cierre
// de tabla.
func TestStandardVariables_ListWeightsAndBottomRule(t *testing.T) {
	std := map[string]bool{}
	for _, v := range StandardVariables {
		std[v] = true
	}
	for _, name := range []string{
		"--doclang-title-weight", "--doclang-h1-weight", "--doclang-h2-weight",
		"--doclang-h3-weight", "--doclang-h4-weight", "--doclang-table-bottom-rule",
	} {
		if !std[name] {
			t.Errorf("StandardVariables no lista %s", name)
		}
	}
}

// Los temas de fábrica no definen las variables nuevas: dibujan con los
// respaldos de siempre (700 y 600) y sin regla de cierre de tabla.
func TestBuiltinThemes_DoNotDefineNewWeightsOrBottomRule(t *testing.T) {
	for _, name := range []string{"professional", "academic", "technical", "page-view"} {
		vars := GetTheme(name).Variables
		for _, v := range []string{
			"--doclang-title-weight", "--doclang-h2-weight", "--doclang-h3-weight",
			"--doclang-h4-weight", "--doclang-table-bottom-rule",
		} {
			if _, ok := vars[v]; ok {
				t.Errorf("%s define %s", name, v)
			}
		}
	}
}
