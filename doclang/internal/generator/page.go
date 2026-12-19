// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"strconv"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// resolvePDFOptions resolves the parsed `page:` front matter namespace
// (ast.PageConfig — author-facing strings verbatim, "A4", "2cm", see
// core/util/length.go's doc comment) into renderer.PDFOptions, which
// Chromium's own Page.printToPDF wants in inches (renderer.PDFOptions is
// engine-agnostic in name, but today only the chromium backend consumes
// it). All the coupling to PageConfig's shape lives in this one file: if
// core's contract for `page:` ever changes shape, only this file moves.
//
// Starts from renderer.DefaultPDFOptions() and overrides only what page
// actually declares — not stylistic: cdproto's PDFOptions margin fields are
// float64 WITHOUT `omitempty`, so a bare `0` serializes as a real
// zero-margin instruction to Chromium. An "unset = 0" internal
// representation here would turn an undeclared margin side into an actual
// zero margin instead of falling back to DefaultPDFOptions' 0.4in.
//
// An unrecognized page.size or page.margins.* value logs a warning and
// falls back to the default rather than failing the build — same criterion
// core/parser/frontmatter.go uses for a malformed `lang:` — the parser
// already warned once at parse time (FRONT006) and conserved the value
// verbatim; this is the point where a still-unresolvable value finally
// falls back to something renderable.
//
// Los márgenes se resuelven en tres capas, cada una sobre la anterior: el
// default (0.4in por lado), la variable del tema --doclang-print-page-margin
// (ver themePageMargins) y page.margins del front matter, que gana por lado.
// El tema no los pone con un `@page { margin }` en el CSS porque Chromium
// imprime con preferCSSPageSize y ese margen pisaría el de page.margins.
//
// defaultSize es GeneratorOptions.DefaultPageSize (--default-page-size): el
// papel cuando page.size no está o no se reconoce (ver resolvePaperSize).
// Vacío deja el A4 de DefaultPDFOptions, como siempre.
func resolvePDFOptions(page *ast.PageConfig, defaultSize string, themeVars map[string]string, logger util.Logger) renderer.PDFOptions {
	opts := renderer.DefaultPDFOptions()
	if w, h, ok := resolvePaperSize(page, defaultSize, func(declared string) {
		if defaultSize == "" {
			logger.Warn("page.size %q is not a recognized paper size (e.g. A4, Letter, Legal) — keeping the default", declared)
			return
		}
		logger.Warn("page.size %q is not a recognized paper size (e.g. A4, Letter, Legal) — using the default page size %s", declared, defaultSize)
	}); ok {
		opts.PaperWidth = w
		opts.PaperHeight = h
	}
	// Los márgenes del tema se miden contra el papel ya resuelto.
	if margins, ok := themePageMargins(themeVars, opts.PaperWidth, opts.PaperHeight, logger); ok {
		opts.MarginTop, opts.MarginRight, opts.MarginBottom, opts.MarginLeft = margins[0], margins[1], margins[2], margins[3]
	}
	if page == nil {
		return opts
	}

	if page.Margins != nil {
		resolveMargin(logger, "top", page.Margins.Top, &opts.MarginTop)
		resolveMargin(logger, "right", page.Margins.Right, &opts.MarginRight)
		resolveMargin(logger, "bottom", page.Margins.Bottom, &opts.MarginBottom)
		resolveMargin(logger, "left", page.Margins.Left, &opts.MarginLeft)
	}

	return opts
}

// resolvePaperSize elige el papel de PDF y DOCX, en este orden: page.size
// del front matter si es un nombre que util.PaperSizeInches reconoce;
// defaultSize (--default-page-size) si page.size no está o no se reconoce
// (en ese caso llama a warn con el valor declarado); y si no hay ninguno de
// los dos, ok es false y quien llama conserva su A4 de siempre.
func resolvePaperSize(page *ast.PageConfig, defaultSize string, warn func(declared string)) (widthIn, heightIn float64, ok bool) {
	if page != nil && page.Size != "" {
		if w, h, ok := util.PaperSizeInches(page.Size); ok {
			return w, h, true
		}
		warn(page.Size)
	}
	if defaultSize == "" {
		return 0, 0, false
	}
	return util.PaperSizeInches(defaultSize)
}

// themePageMarginVariable es la variable de tema con los márgenes de página
// del PDF.
const themePageMarginVariable = "--doclang-print-page-margin"

// themePageMargins lee --doclang-print-page-margin: de una a cuatro
// longitudes separadas por espacios, con el mismo orden y la misma expansión
// que el atajo `margin` de CSS (una: los cuatro lados; dos: arriba y abajo,
// derecha e izquierda; tres: arriba, derecha e izquierda, abajo; cuatro:
// arriba, derecha, abajo, izquierda). Cada una con una unidad que entienda
// util.ParseLengthInches, o un 0 sin unidad. Devuelve los márgenes en
// pulgadas en orden arriba, derecha, abajo, izquierda, y false si el tema no
// la define. Un valor que no se entiende entero, con una longitud negativa o
// que deja sin área de contenido el papel de paperW x paperH pulgadas
// (izquierda más derecha, o arriba más abajo, igual o mayor que el papel) se
// avisa y se ignora: quedan los márgenes por defecto.
func themePageMargins(vars map[string]string, paperW, paperH float64, logger util.Logger) ([4]float64, bool) {
	raw, ok := vars[themePageMarginVariable]
	if !ok {
		return [4]float64{}, false
	}
	values, err := parseMarginShorthand(raw)
	if err == nil && (values[1]+values[3] >= paperW || values[0]+values[2] >= paperH) {
		err = fmt.Errorf("no deja área de contenido en un papel de %.2f x %.2f pulgadas", paperW, paperH)
	}
	if err != nil {
		logger.Warn("la variable de tema %s %q no es un margen válido (de una a cuatro longitudes, como 20mm o 0.5in); quedan los márgenes por defecto: %v", themePageMarginVariable, raw, err)
		return [4]float64{}, false
	}
	return values, true
}

func parseMarginShorthand(raw string) ([4]float64, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 || len(fields) > 4 {
		return [4]float64{}, fmt.Errorf("se esperaban de una a cuatro longitudes, hay %d", len(fields))
	}
	inches := make([]float64, len(fields))
	for i, f := range fields {
		// Un cero sin unidad (0, 0.0) vale, como en CSS; con unidad
		// (0mm) lo lee ParseLengthInches.
		if z, err := strconv.ParseFloat(f, 64); err == nil && z == 0 {
			continue
		}
		v, err := util.ParseLengthInches(f)
		if err != nil {
			return [4]float64{}, err
		}
		if v < 0 {
			return [4]float64{}, fmt.Errorf("longitud negativa %q", f)
		}
		inches[i] = v
	}
	switch len(inches) {
	case 1:
		return [4]float64{inches[0], inches[0], inches[0], inches[0]}, nil
	case 2:
		return [4]float64{inches[0], inches[1], inches[0], inches[1]}, nil
	case 3:
		return [4]float64{inches[0], inches[1], inches[2], inches[1]}, nil
	default:
		return [4]float64{inches[0], inches[1], inches[2], inches[3]}, nil
	}
}

// resolveMargin overrides *target in place only when value is declared and
// resolves to a recognized length — an empty side (the per-side map form
// leaves undeclared sides as "") or an unrecognized unit both leave *target
// at whatever renderer.DefaultPDFOptions() already set it to.
func resolveMargin(logger util.Logger, side, value string, target *float64) {
	if value == "" {
		return
	}
	inches, err := util.ParseLengthInches(value)
	if err != nil {
		logger.Warn("page.margins.%s %q is not a recognized length (e.g. 2cm, 0.5in, 40px) — keeping the default", side, value)
		return
	}
	*target = inches
}
