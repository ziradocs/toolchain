// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package chromium

import (
	"bytes"
	"context"
	"image/png"
	"math"
	"testing"
)

// TestRenderChartToPNGAtScale: el chart se dibuja en el contenedor pedido y
// sale a scale px por px CSS, también con una escala menor que 1.
func TestRenderChartToPNGAtScale(t *testing.T) {
	r := newTestChromiumRenderer(t)
	const config = `{"type":"bar","data":{"labels":["A"],"datasets":[{"data":[1],"backgroundColor":"#ff0000"}]},"options":{"maintainAspectRatio":false}}`
	for _, scale := range []float64{3, 0.5} {
		data, err := r.RenderChartToPNGAtScale(context.Background(), config, 400, 300, scale)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("not a PNG: %v", err)
		}
		w, h := int(400*scale), int(300*scale)
		if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
			t.Errorf("scale %g: PNG is %dx%d, want %dx%d", scale, b.Dx(), b.Dy(), w, h)
		}
		if cr, cg, cb, _ := img.At(w/2, h/2).RGBA(); cr>>8 < 240 || cg>>8 > 15 || cb>>8 > 15 {
			t.Errorf("scale %g: center pixel = %d,%d,%d, want the red bar", scale, cr>>8, cg>>8, cb>>8)
		}
	}
	for _, scale := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if _, err := r.RenderChartToPNGAtScale(context.Background(), config, 400, 300, scale); err == nil {
			t.Errorf("scale %g must fail", scale)
		}
	}
}

// TestRenderChartToPNG_LongAnimation: una animación más larga que la espera
// de la captura no deja la gráfica a medio dibujar.
func TestRenderChartToPNG_LongAnimation(t *testing.T) {
	r := newTestChromiumRenderer(t)
	for _, animation := range []string{`{"duration":60000}`, `{"duration":1000,"delay":60000}`} {
		config := `{"type":"bar","data":{"labels":["A"],"datasets":[{"data":[1],"backgroundColor":"#ff0000"}]},"options":{"maintainAspectRatio":false,"plugins":{"legend":{"display":false}},"animation":` + animation + `}}`
		data, err := r.RenderChartToPNG(context.Background(), config, 400, 300)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		// La barra de valor máximo llega al borde superior del área.
		if cr, cg, cb, _ := img.At(210, 20).RGBA(); cr>>8 < 240 || cg>>8 > 15 || cb>>8 > 15 {
			t.Errorf("animation %s: top of the bar = %d,%d,%d, want red", animation, cr>>8, cg>>8, cb>>8)
		}
	}
}
