// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package pipeline

import (
	"fmt"
	"strings"
)

// ValidateDefaultPageSize revisa el valor de --default-page-size (de
// `doclang build` y de `doclang mcp`) y lo devuelve normalizado ("A4" o
// "Letter"). Vacío es "sin valor" y vale: el papel de un documento sin
// page.size sigue siendo el A4 de siempre. Mayúsculas, minúsculas y
// espacios alrededor dan igual, como en page.size del front matter
// (util.PaperSizeInches); cualquier otro nombre es un error de uso.
func ValidateDefaultPageSize(size string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(size)) {
	case "":
		if size == "" {
			return "", nil
		}
	case "a4":
		return "A4", nil
	case "letter":
		return "Letter", nil
	}
	return "", fmt.Errorf("invalid paper size %q: expected A4 or Letter", size)
}
