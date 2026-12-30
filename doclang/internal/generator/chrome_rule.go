// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"math"
	"strings"

	"github.com/mazznoer/csscolorparser"
	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

// Línea del encabezado y del pie (border:), común al PDF y al DOCX.

// chromeRule es un border: ya leído. El valor cero es sin línea.
type chromeRule struct {
	top, bottom bool
	px          float64
	style       string // solid, dashed, dotted o double
	color       string // RRGGBB
}

func (r chromeRule) drawn() bool { return r.top || r.bottom }

const (
	// Los mismos respaldos que el HTML (renderHeaderFooterBorder en core).
	chromeRuleDefaultPx    = 1
	chromeRuleDefaultColor = "CCCCCC"
	// chromeRuleMinPx y chromeRuleMaxPx son lo que Word sabe dibujar: de 1/4
	// a 12 puntos.
	chromeRuleMinPx = 1.0 / 3
	chromeRuleMaxPx = 16
)

// readChromeRule lee el border: de un encabezado o un pie. Sin position (o
// con una que no se reconoce) la línea va del lado del cuerpo: bajo el
// encabezado y arriba del pie. Lo que no se entiende cae a su respaldo y
// queda en problems, con la clave por delante.
func readChromeRule(b *ast.BorderConfig, footer bool, variables map[string]interface{}) (r chromeRule, problems []string) {
	if b == nil || !b.Enabled {
		return chromeRule{}, nil
	}
	value := func(s string) string {
		return strings.ToLower(strings.TrimSpace(renderer.ProcessVariables(s, variables)))
	}

	r = chromeRule{px: chromeRuleDefaultPx, color: chromeRuleDefaultColor, style: "solid"}
	switch position := value(b.Position); position {
	case "top":
		r.top = true
	case "bottom":
		r.bottom = true
	case "both":
		r.top, r.bottom = true, true
	default:
		if position != "" {
			problems = append(problems, fmt.Sprintf("position: %q is not valid (expected top, bottom, both)", position))
		}
		r.top, r.bottom = footer, !footer
	}
	if v := value(b.Width); v != "" {
		if px, ok := cssBorderWidthPx(v, zoneFontPx*0.75); ok && !math.IsNaN(px) && !math.IsInf(px, 0) {
			if px == 0 {
				return chromeRule{}, problems
			}
			r.px = min(max(px, chromeRuleMinPx), chromeRuleMaxPx)
		} else {
			problems = append(problems, fmt.Sprintf("width: %q is not a border width (e.g. 1px, 0.5pt, thin)", v))
		}
	}
	switch v := value(b.Style); v {
	case "":
	case "none", "hidden":
		return chromeRule{}, problems
	case "dashed", "dotted", "double":
		r.style = v
	default:
		if cssBorderStyle[v] == 0 {
			problems = append(problems, fmt.Sprintf("style: %q is not valid (expected solid, dashed, dotted, double, none)", v))
		}
	}
	if v := value(b.Color); v != "" {
		c, err := csscolorparser.Parse(v)
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("color: %q is not a CSS color", v))
		case c.A <= 0:
			return chromeRule{}, problems
		default:
			// Word no tiene transparencia aquí: se mezcla con el papel blanco.
			c = c.Clamp()
			mix := func(v float64) uint8 { return uint8(math.Round((v*c.A + 1 - c.A) * 255)) }
			r.color = fmt.Sprintf("%02X%02X%02X", mix(c.R), mix(c.G), mix(c.B))
		}
	}
	return r, problems
}

// css es la línea como valor de border-top o border-bottom.
func (r chromeRule) css() string {
	return fmt.Sprintf("%s %s #%s", cssInches(r.px/96), r.style, r.color)
}

// docx es la línea como borde de párrafo de Word, cuyo grosor va en octavos
// de punto. El de una doble es el de cada trazo, y en CSS el del conjunto.
func (r chromeRule) docx() domain.BorderStyle {
	px := r.px
	if r.style == "double" {
		px /= 3
	}
	var c domain.Color
	_, _ = fmt.Sscanf(r.color, "%02X%02X%02X", &c.R, &c.G, &c.B)
	return domain.BorderStyle{Style: cssBorderStyle[r.style], Width: max(int(math.Round(px*6)), 2), Color: c}
}
