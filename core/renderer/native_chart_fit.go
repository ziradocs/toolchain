// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package renderer

import (
	"math"
	"strconv"

	"github.com/go-analyze/charts"

	"go.ziradocs.com/core/v2/ast"
)

// native_chart_fit.go acomoda en el lienzo lo que go-analyze/charts no sabe
// acomodar: las etiquetas de categoría que no caben en su lugar y los grupos
// de barras más angostos que sus márgenes, que son fijos.

const (
	nativeAxisFontSize    = 12.0 // puntos: la letra por defecto de los ejes
	nativeLabelGap        = 8    // px entre dos etiquetas
	nativeShortLabelWidth = 48   // px: hasta aquí, mejor saltar etiquetas que girarlas
	nativeMaxLabelHeight  = 0.55 // fracción del alto sin título ni leyenda que puede tomar una etiqueta girada
	nativeMinBarWidth     = 3    // px
	// nativeLineGapSlot es boundaryGapDefaultThreshold de la librería: con
	// lugares de este ancho o menos, una gráfica de líneas pone cada punto
	// sobre su marca y no entre dos.
	nativeLineGapSlot = 40
)

// nativeCategorySlot estima, sin pasarse, los px de ancho que le tocan a cada
// categoría: el lienzo menos el margen (20 por lado) y el eje de valores.
func nativeCategorySlot(values [][]float64, width, categories int) float64 {
	lo, hi, _ := nativeSeriesRange(values)
	top := max(math.Abs(lo), math.Abs(hi)) * 1.2
	// Lo más que mide una cifra del eje: "0.25", "-120.5", "-999.99k". Desde
	// 1e15 la librería ya no tiene sufijo y escribe todos los dígitos.
	chars := len(strconv.FormatFloat(math.Trunc(min(top, 999)), 'f', 0, 64)) + 2
	if top >= 1e15 {
		chars = len(charts.FormatValueHumanizeShort(top, 2, false)) + 4
	} else if top >= 1000 {
		chars = 8
	}
	return max(float64(width-40-16-9*chars)/float64(categories), 0)
}

// nativeBarWidth son los px de cada barra según calculateGroupMarginsAndSize
// (bar_chart.go) si a la categoría le tocan slot px: cero o menos si no cabe.
// tight es con BarMargin en 1 px.
func nativeBarWidth(series, slot int, tight bool) int {
	groupMargin, barMargin := 10, 5
	if slot < 20 {
		groupMargin, barMargin = 2, 2
	} else if slot < 50 {
		groupMargin, barMargin = 5, 3
	}
	// La librería ignora BarMargin si su propia separación no cabe.
	if tight && barMargin < slot/series {
		barMargin = 1
	}
	return (slot - 2*groupMargin - barMargin*(series-1)) / series
}

// nativeBarFit dice cuánto miden, por lo menos, las barras de values en un
// lienzo de width px, y si hay que juntarlas. El ancho por categoría es una
// estimación y los márgenes de la librería suben de golpe a los 20 y a los 50
// px, así que se toma el peor caso de todos los anchos posibles.
func nativeBarFit(values [][]float64, width int) (barWidth int, tight bool) {
	series, categories := len(values), len(values[0])
	from, to := int(nativeCategorySlot(values, width, categories)), (width-40)/categories+1
	worst := func(tight bool) int {
		w := math.MaxInt
		for slot := from; slot <= to; slot++ {
			w = min(w, nativeBarWidth(series, slot, tight))
		}
		return w
	}
	if w := worst(false); w >= 2*nativeMinBarWidth {
		return w, false
	}
	return worst(true), true
}

// nativeCanvasTimes es cuántas veces hay que agrandar un lienzo de width px
// para que quepan las barras de elem; 1 si ya caben o si no es de barras. Lo
// dibujado en el lienzo grande se reduce al tamaño pedido, con la letra más
// chica. Sin esto la librería calculaba un ancho de cero o negativo y la
// gráfica salía con ejes, sin ninguna barra y sin error.
//
// Hasta 1.5 veces la letra todavía se lee bien, y ahí se buscan barras de
// nativeMinBarWidth px. No pasa de 2: con cientos de categorías las barras
// quedarían de una fracción de px, casi transparentes. Ahí puede que tampoco
// quepan, y snapChartBar les da el px que les falta.
func nativeCanvasTimes(elem *ast.ChartElement, width int) float64 {
	if elem.ChartType != "bar" || !SupportsNativeChartRenderingWithOptions(elem) {
		return 1
	}
	values, _, err := chartSeriesValues(elem)
	if err != nil || len(values) == 0 || len(values[0]) == 0 {
		return 1 // drawNativeChart da el error
	}
	fits := func(times float64, minWidth int) bool {
		w, _ := nativeBarFit(values, int(math.Round(float64(width)*times)))
		return w >= minWidth
	}
	for _, times := range []float64{1, 1.25, 1.5} {
		if fits(times, nativeMinBarWidth) {
			return times
		}
	}
	if fits(1.5, 1) {
		return 1.5
	}
	return 2
}

// tightenNativeBars junta las barras de cada grupo si con la separación de la
// librería quedarían muy angostas.
func tightenNativeBars(opt *charts.BarChartOption, values [][]float64, width int) {
	if len(values) == 0 || len(values[0]) == 0 {
		return
	}
	if _, tight := nativeBarFit(values, width); tight {
		// BarMargin es una fracción del ancho de la categoría.
		opt.BarMargin = charts.Ptr(1 / max(nativeCategorySlot(values, width, len(values[0])), 1))
	}
}

// nativeLegendHeight estima los px de alto de la leyenda, que se acomoda en
// tantos renglones como haga falta.
func nativeLegendHeight(names []string, width int, measure func(string) int) int {
	const itemExtra, rowHeight = 57, 18 // px: ícono y separaciones; un renglón
	rows, x := 1, 0
	for _, name := range names {
		w := measure(name) + itemExtra
		if x > 0 && x+w > width-40 {
			rows, x = rows+1, 0
		}
		x += w
	}
	return 10 + rows*rowHeight
}

// fitNativeCategoryLabels pone las etiquetas del eje de categorías: todas en
// horizontal si caben; si no, giradas 90 grados; y si tampoco caben, una de
// cada tantas. La librería solo sabe saltarse etiquetas, y siempre escribe la
// última aunque quede encima de la anterior: de doce meses salían cinco, con
// noviembre y diciembre encimados.
func fitNativeCategoryLabels(p *charts.Painter, axis *charts.CategoryAxisOption, labels, series []string, title string, values [][]float64, width, height int, bars bool) {
	axis.Labels = labels
	if len(labels) < 2 {
		return
	}
	font := charts.FontStyle{FontSize: nativeAxisFontSize, FontColor: charts.ColorBlack}
	measure := func(s string) int { return p.MeasureText(s, 0, font).Width() }

	fitted := make([]string, len(labels))
	copy(fitted, labels)
	pitch := 0 // px que ocupa cada etiqueta a lo ancho
	for _, label := range fitted {
		pitch = max(pitch, measure(label))
	}

	slot := nativeCategorySlot(values, width, len(labels))
	if slot <= 0 {
		return
	}
	if float64(pitch+nativeLabelGap) > slot && pitch > nativeShortLabelWidth {
		axis.LabelRotation = math.Pi / 2
		pitch = p.MeasureText("0", 0, font).Height()
		free := height - 40 - nativeLegendHeight(series, width, measure)
		if title != "" {
			free -= 25
		}
		limit := max(int(float64(free)*nativeMaxLabelHeight), nativeShortLabelWidth)
		for i, label := range fitted {
			fitted[i] = truncateNativeLabel(label, limit, measure)
		}
	}

	// En barras cada etiqueta va centrada bajo su grupo. En líneas también,
	// salvo que la librería ponga los puntos sobre las marcas: ahí la
	// etiqueta empieza en su punto y la última termina en el suyo.
	centered := bars || slot > nativeLineGapSlot
	axis.BoundaryGap = charts.Ptr(centered)
	step := max(int(math.Ceil(float64(pitch+nativeLabelGap)/slot)), 1)
	last := len(fitted) - 1
	if !centered && float64((last-(last-1)/step*step))*slot < float64(2*pitch+nativeLabelGap/2) {
		fitted[last] = ""
	}
	for i := range fitted {
		if i%step != 0 {
			fitted[i] = ""
		}
	}
	// La penúltima visible también puede llegar al borde: empieza en su punto.
	if tail := last % step; !centered && tail > 0 && float64(tail)*slot < float64(pitch) {
		fitted[last-tail] = ""
	}
	axis.Labels = fitted
	axis.LabelCount = len(fitted) // la librería ya no se salta ninguna
}

// truncateNativeLabel recorta label con puntos suspensivos si mide más de limit
// px.
func truncateNativeLabel(label string, limit int, measure func(string) int) string {
	if measure(label) <= limit {
		return label
	}
	runes := []rune(label)
	lo, hi := 0, len(runes) // el prefijo más largo que cabe
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if measure(string(runes[:mid])+"…") <= limit {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(runes[:lo]) + "…"
}
