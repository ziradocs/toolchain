// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

// Ids que meten en la página las bibliotecas que carga la plantilla, al
// dibujar un diagrama o una ecuación. Cuentan como ids del visor
// (ViewerID): una figura, una tabla o una ecuación cuya etiqueta da uno de
// estos no lleva id, y el linter avisa con ANCHOR005. Con una tabla
// label: "arrowhead" y un sequenceDiagram en la misma lámina el HTML tenía
// dos id="arrowhead", y como marker-end="url(#arrowhead)" toma el primero,
// las flechas del diagrama apuntaban a la tabla y desaparecían.
//
// Salen del build de mermaid que carga la plantilla, el mismo que core
// embebe para el modo offline (core/renderer/chromium/third_party/mermaid,
// con el SRI de renderer.MermaidCDNScriptTag), no de memoria:
// TestLibraryIDsMatchTheBundles vuelve a extraerlos de ese archivo y falla
// si la lista o la versión no coinciden. Solo importan los que una etiqueta
// puede dar: xref.AnchorID solo da [a-z0-9] unidos por "-", así que un id con
// mayúsculas o "_" (linearGradient-1, ZERO_OR_ONE_START,
// mermaid-1_flowchart-pointEnd) no puede repetirse con una etiqueta.
//
// MathJax (renderer.MathCDNScriptTag) escribe sus ids con mayúsculas
// (MJX-…, MathJax_Menu) o con ":" (mjx-eqn:…), que una etiqueta tampoco puede
// dar. La excepción es el menú contextual, que numera sus elementos
// ctxt-selection<n> al abrirse.
//
// Solo cuentan si el deck los puede meter (LibraryUse): los de mermaid con
// al menos un diagrama de mermaid, el menú de MathJax con matemáticas que
// MathJax dibuje, y flowchart-<nodo>-<n> para los nodos de los flowcharts
// del deck. En un deck sin diagramas, label: "database" no choca con nada y
// lleva su id.
//
// Lo que no se cubre: los ids que mermaid arma con los nombres que escribe
// el autor en el diagrama (el id de una tarea de gantt, el nombre de un
// estado, de un bloque o de un requisito). Esos dependen del texto de cada
// diagrama, no de la biblioteca. Ninguno es destino de un url(#…), así que el
// diagrama se sigue dibujando, pero el id se repite.

// mermaidIDsVersion es la versión de mermaid de la que salen las listas;
// la prueba la compara con la de renderer.MermaidCDNScriptTag.
const mermaidIDsVersion = "10.9.6"

// mathJaxIDsVersion es la versión de MathJax revisada; la prueba la compara
// con la de renderer.MathCDNScriptTag.
const mathJaxIDsVersion = "4.1.3"

// mermaidFixedIDs son los attr("id","…") literales del build de mermaid que
// una etiqueta puede dar. Los referencia el propio SVG: marker-end y
// url(#arrowhead), los símbolos database/computer/clock, y las reglas
// #arrowhead, #crosshead y #sequencenumber de su CSS.
var mermaidFixedIDs = []string{
	"arrowend",
	"arrowhead",
	"clock",
	"computer",
	"crosshead",
	"cy",
	"database",
	"filled-head",
	"sequencenumber",
}

// libraryIDFamily es una forma de id que una biblioteca arma con un número
// o un nombre. evidence es el texto del build que la arma; la prueba
// comprueba que siga ahí.
type libraryIDFamily struct {
	pattern  string
	name     string
	evidence string
	mathjax  bool
}

// flowchartNodeFamily es el id de un nodo de flowchart, flowchart-<nodo>-<n>.
// No va en libraryIDFamilies: solo se reserva para los nodos que de verdad
// tienen los flowcharts del deck (LibraryUse.FlowchartNodes).
var flowchartNodeFamily = libraryIDFamily{pattern: `flowchart-%s-[0-9]+`, name: "flowchart-<node>-<n>", evidence: `="flowchart-"`}

// libraryIDFamilies: las de mermaid de la forma attr("id","<prefijo>"+n),
// que la prueba vuelve a extraer del build, más las relaciones (rel<n>) y el
// menú de MathJax.
var libraryIDFamilies = []libraryIDFamily{
	{pattern: `actor[0-9]+`, name: "actor<n>", evidence: `attr("id","actor"+`},
	{pattern: `actor-man-arms[0-9]+`, name: "actor-man-arms<n>", evidence: `attr("id","actor-man-arms"+`},
	{pattern: `actor-man-torso[0-9]+`, name: "actor-man-torso<n>", evidence: `attr("id","actor-man-torso"+`},
	{pattern: `edge[0-9]+`, name: "edge<n>", evidence: `attr("id","edge"+`},
	{pattern: `node-(?:[0-9]+|undefined)`, name: "node-<n>", evidence: `attr("id","node-"+`},
	{pattern: `rel[0-9]+`, name: "rel<n>", evidence: `"rel"+`},
	{pattern: `root-[0-9]+`, name: "root-<n>", evidence: `attr("id","root-"+`},
	{pattern: `task[0-9]+`, name: "task<n>", evidence: `attr("id","task"+`},
	{pattern: `ctxt-selection[0-9]+`, name: "ctxt-selection<n>", evidence: `prefix="ctxt-selection"`, mathjax: true},
}
