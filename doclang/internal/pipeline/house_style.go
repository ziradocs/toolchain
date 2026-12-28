// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package pipeline

import "fmt"

// ValidateHouseStyleFormat rechaza --house-style con html y markdown: solo el
// PDF y el DOCX tienen hojas con encabezado y pie de la organización, y sin
// el error la bandera se habría ignorado en silencio y el archivo saldría sin
// el logo ni el aviso.
func ValidateHouseStyleFormat(format string) error {
	switch format {
	case "pdf", "docx":
		return nil
	}
	return fmt.Errorf("--house-style does not apply to --format %s: it sets the page header and footer of pdf and docx", format)
}
