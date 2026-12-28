// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package fence es la regla de las cercas de código flex (```lenguaje … ```
// y ~~~lenguaje … ~~~), una sola para todos los que leen una:
//
//   - Abre una línea que empieza con tres o más backticks, o con tres o más
//     tildes. El info string (el lenguaje y lo demás) es lo que sigue a todos
//     los caracteres de la cerca: ````python es python.
//   - Cierra, como en CommonMark, una línea de solo el mismo carácter, al
//     menos tantos como la apertura: una cerca de cuatro no cierra en ```, y
//     una de tres cierra en ```` o en ```.
//   - Respaldo: una cerca de backticks que con esa regla no cierra se lee
//     como antes, hasta la primera línea que es exactamente ```, o hasta el
//     final si no hay ninguna. Una de tildes que no cierra no es una cerca:
//     su línea es texto, como antes.
//   - Cierre corto: una cerca que guarda una línea de solo su carácter, más
//     corta que la apertura, que no cierra ninguna cerca de adentro (````,
//     a, ```), cierra en esa línea, como antes (ver End).
//
// Las líneas llegan sin recortar; la regla las compara recortadas.
package fence

import (
	"sort"
	"strings"
)

// Fence es una cerca abierta: su carácter ('`' o '~'), cuántos lleva y su
// info string, recortado.
type Fence struct {
	Char byte
	Len  int
	Info string
}

// Open lee trimmed (una línea ya recortada) como la apertura de una cerca.
func Open(trimmed string) (Fence, bool) {
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return Fence{}, false
	}
	c := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 3 {
		return Fence{}, false
	}
	return Fence{Char: c, Len: n, Info: strings.TrimSpace(trimmed[n:])}, true
}

// Closes dice si trimmed cierra f con la regla de CommonMark: es solo el
// carácter de f, al menos f.Len veces.
func (f Fence) Closes(trimmed string) bool {
	if len(trimmed) < f.Len || f.Len < 3 {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != f.Char {
			return false
		}
	}
	return true
}

// Index sabe, para unas líneas, dónde cierra cada cerca. Se arma la primera
// vez que se le pregunta, de una pasada, y responde cada pregunta con un
// árbol de segmentos en tiempo logarítmico, para cualquier largo de cerca:
// mil cercas sin cierre, o cercas de cien caracteres, no recorren el
// documento una vez cada una. Se vuelve a armar si las líneas no son las suyas.
type Index struct {
	lines []string
	built bool
	// pure[c]: las líneas de solo el carácter c (0 '`', 1 '~'), tres o más,
	// con su largo. fences[c]: las líneas que abren una cerca de c (también
	// las de solo c), con su largo y si son de solo c.
	pure   [2]runTree
	fences [2]runTree
	exact3 []int32 // las líneas que son exactamente ```
	// breaks[i] es cuántas de las primeras i líneas cortan una lámina o abren
	// una sección (ver isBreak).
	breaks []int32
}

// isBreak dice si trimmed corta una lámina (---) o abre una sección (#, ##,
// … seguido de un espacio): openCut solo corta una cerca que llega hasta
// otra lámina o sección.
func isBreak(trimmed string) bool {
	if trimmed == "---" {
		return true
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == '#' {
		n++
	}
	return n > 0 && n <= 6 && n < len(trimmed) && trimmed[n] == ' '
}

// runTree son líneas en orden con un largo cada una, y un árbol de
// segmentos con el mínimo y el máximo de los largos de cada tramo.
type runTree struct {
	pos, length []int32
	pureRun     []bool
	min, max    []int32
	size        int
	// Solo en fences: next[k] es la línea de cerca (índice) que sigue a la
	// cerca que abre k si se lee como cerca de adentro, después de su cierre
	// (la primera línea de solo el carácter de al menos su largo); len(pos)
	// si no cierra. Una línea de solo el carácter cuyo cierre viene después
	// de una apertura con info string de al menos su largo no se lee así: es
	// una ``` suelta, y next es len(pos). Las cercas encadenadas forman un árbol (next es el
	// padre), y in/out son sus tiempos de entrada y salida.
	next, in, out []int32
	// Solo en fences: unclosed[k] es la primera cerca de la cadena que
	// empieza en k que no cierra (sin cierre, o la ``` suelta de next), o -1
	// si todas cierran.
	unclosed []int32
}

func (t *runTree) add(i, n int, pure bool) {
	t.pos = append(t.pos, int32(i))
	t.length = append(t.length, int32(n))
	t.pureRun = append(t.pureRun, pure)
}

func (t *runTree) seal() {
	t.size = 1
	for t.size < len(t.pos) {
		t.size *= 2
	}
	t.min = make([]int32, 2*t.size)
	t.max = make([]int32, 2*t.size)
	for k := range t.min {
		t.min[k] = 1 << 30
	}
	for k, n := range t.length {
		t.min[t.size+k], t.max[t.size+k] = n, n
	}
	for k := t.size - 1; k >= 1; k-- {
		t.min[k] = min(t.min[2*k], t.min[2*k+1])
		t.max[k] = max(t.max[2*k], t.max[2*k+1])
	}
}

// first devuelve el primer k >= from (índice en pos) cuyo largo cumple ok,
// sabiendo que ok(min) o ok(max) del tramo dice si puede haber uno; -1 si no
// hay.
func (t *runTree) first(from int, atLeast bool, n int32) int {
	if from >= len(t.pos) {
		return -1
	}
	var walk func(node, lo, hi int) int
	walk = func(node, lo, hi int) int {
		if hi <= from || lo >= len(t.pos) {
			return -1
		}
		if atLeast && t.max[node] < n || !atLeast && t.min[node] >= n {
			return -1
		}
		if hi-lo == 1 {
			return lo
		}
		mid := (lo + hi) / 2
		if k := walk(2*node, lo, mid); k >= 0 {
			return k
		}
		return walk(2*node+1, mid, hi)
	}
	return walk(1, 0, t.size)
}

// NewIndex devuelve un Index vacío.
func NewIndex() *Index { return &Index{} }

func (ix *Index) of(lines []string) bool {
	if !ix.built || len(ix.lines) != len(lines) {
		return false
	}
	return len(lines) == 0 || &ix.lines[0] == &lines[0]
}

func (ix *Index) ensure(lines []string) {
	if !ix.of(lines) {
		ix.build(lines)
	}
}

func (ix *Index) build(lines []string) {
	*ix = Index{lines: lines, built: true, breaks: make([]int32, len(lines)+1)}
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		ix.breaks[i+1] = ix.breaks[i]
		if isBreak(t) {
			ix.breaks[i+1]++
		}
		f, ok := Open(t)
		if !ok {
			continue
		}
		c := charIndex(f.Char)
		pure := f.Info == ""
		ix.fences[c].add(i, f.Len, pure)
		if pure {
			ix.pure[c].add(i, f.Len, true)
			if c == 0 && f.Len == 3 {
				ix.exact3 = append(ix.exact3, int32(i))
			}
		}
	}
	for c := range 2 {
		ix.pure[c].seal()
		ix.fences[c].seal()
		ix.fences[c].chain(&ix.pure[c])
	}
}

// chain arma next, in y out de un árbol de fences con su árbol de líneas de
// solo el carácter.
func (t *runTree) chain(pure *runTree) {
	n := len(t.pos)
	t.next = make([]int32, n)
	open := make([]bool, n)
	for k := range n {
		t.next[k] = int32(n)
		open[k] = true
		e := pure.first(after(pure.pos, int(t.pos[k])), true, t.length[k])
		if e < 0 {
			continue
		}
		c := after(t.pos, int(pure.pos[e])) // el índice que sigue al cierre
		if t.pureRun[k] {
			// Una apertura con info string de al menos su largo antes de su
			// cierre: no es una cerca de adentro de esa línea, así que la
			// línea es una ``` suelta. Una más corta sí lo es (````, ```js,
			// x, ```, ````).
			if q := t.first(k+1, true, t.length[k]); q >= 0 && q < c-1 {
				continue
			}
		}
		t.next[k], open[k] = int32(c), false
	}
	t.unclosed = make([]int32, n)
	for k := n - 1; k >= 0; k-- {
		switch {
		case open[k]:
			t.unclosed[k] = int32(k)
		case int(t.next[k]) == n:
			t.unclosed[k] = -1
		default:
			t.unclosed[k] = t.unclosed[t.next[k]]
		}
	}
	// Hijos por padre (el padre n es la raíz), y un recorrido en profundidad
	// sin recursión.
	start := make([]int32, n+2)
	for _, p := range t.next {
		start[p+1]++
	}
	for k := 1; k < n+2; k++ {
		start[k] += start[k-1]
	}
	child := make([]int32, n)
	fill := append([]int32(nil), start[:n+1]...)
	for k, p := range t.next {
		child[fill[p]] = int32(k)
		fill[p]++
	}
	t.in = make([]int32, n+1)
	t.out = make([]int32, n+1)
	clock := int32(0)
	type frame struct{ node, i int32 }
	stack := []frame{{int32(n), start[n]}}
	t.in[n] = clock
	clock++
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.i < start[top.node+1] {
			k := child[top.i]
			top.i++
			t.in[k] = clock
			clock++
			stack = append(stack, frame{k, start[k]})
			continue
		}
		t.out[top.node] = clock
		stack = stack[:len(stack)-1]
	}
}

// firstUnclosed es unclosed[x], o -1 si x no es una cerca (no hay más).
func (t *runTree) firstUnclosed(x int) int {
	if x >= len(t.pos) {
		return -1
	}
	return int(t.unclosed[x])
}

// reaches dice si la cadena de cercas que empieza en x pasa por b: si, leídas
// como cercas de adentro una tras otra, terminan justo antes de b.
func (t *runTree) reaches(x, b int) bool {
	return t.in[b] <= t.in[x] && t.in[x] < t.out[b]
}

func charIndex(c byte) int {
	if c == '~' {
		return 1
	}
	return 0
}

func after(list []int32, i int) int {
	return sort.Search(len(list), func(k int) bool { return int(list[k]) > i })
}

// Close devuelve la línea que cierra con la regla de CommonMark la cerca f
// que abre en lines[open], o -1 si ninguna la cierra.
func (ix *Index) Close(lines []string, open int, f Fence) int {
	ix.ensure(lines)
	t := &ix.pure[charIndex(f.Char)]
	if k := t.first(after(t.pos, open), true, int32(f.Len)); k >= 0 {
		return int(t.pos[k])
	}
	return -1
}

// shortClose es la línea de cierre corto de la cerca f que abre en open y
// cierra con CommonMark en j, o -1 si no la tiene. La ventana va de la
// apertura a j o a la primera línea con info string de al menos tantos
// caracteres como f, si viene antes: adentro, toda línea de cerca de f.Char
// es más corta que f. Las aperturas con info string de la ventana son
// cercas de adentro y se saltan. La primera línea de solo el carácter que
// queda es la candidata:
//
//   - si desde ella las cercas se leen como cercas de adentro una tras otra
//     y terminan justo al final de la ventana, es una cerca de adentro sin
//     lenguaje (un ```, x, ``` dentro de un ````md) y la cerca cierra en j,
//     como en CommonMark;
//   - si no, es una ``` suelta: el autor cerró ahí la cerca con menos
//     caracteres de los que la abrieron, como la leían las versiones
//     anteriores, y lo que sigue (otras láminas, otra cerca con lenguaje o
//     sin él) queda afuera.
//
// Una línea de solo el carácter cuyo cierre viene después de una apertura
// con info string no se lee como cerca de adentro (````, a, ```, t,
// ```python, b, ```: la ``` es la suelta). Las dos preguntas salen del árbol
// de next, así que una cerca no recorre lo que queda hasta j: cien cercas que
// comparten un j lejano no lo recorren cien veces.
func (ix *Index) shortClose(open, j int, f Fence) int {
	fences := &ix.fences[charIndex(f.Char)]
	a := after(fences.pos, open)
	b := after(fences.pos, j-1) // j es de solo el carácter: está en fences
	if k := fences.first(a, true, int32(f.Len)); k >= 0 && k < b {
		b = k // una línea con info string de al menos f.Len
	}
	k := a
	for k < b && !fences.pureRun[k] {
		k = int(fences.next[k]) // una cerca de adentro con lenguaje
	}
	if k >= b {
		return -1
	}
	if fences.reaches(k, b) {
		return -1
	}
	return int(fences.pos[k])
}

// openCut es el respaldo, la primera ``` exacta f3 después de open, cuando
// la cerca de backticks f que abre en open y cierra con CommonMark en j no
// tiene cierre propio: el autor la dejó abierta (o le faltó la cuarta
// comilla al cierre) después de un bloque completo de adentro, y su cierre
// de CommonMark es de otra cerca de más abajo. -1 si no es el caso.
//
// Solo si entre f3 y j hay una línea que corta una lámina (---) o abre una
// sección (#, ##, …): la cerca llega hasta otra lámina o sección.
//
// Compara las dos lecturas con las cercas que siguen, leídas una tras otra
// (la cadena de next): cerrando en j, la primera cerca que queda sin cerrar
// después de j; cerrando en f3, la primera después de f3. Cierra en f3 si
// con j alguna queda sin cerrar y con f3 ninguna, o la primera viene más
// abajo. Así ````markdown, ```python, print(1), ```, y en otra lámina ````,
// b, ```` cierra en la ``` (con j, la ```` de b quedaría abierta), y una
// cerca de cuatro bien cerrada que guarda Markdown con ``` adentro sigue
// leyéndose como en CommonMark mientras lo que sigue cierre.
//
// También cierra en f3 si entre f3 y j hay una apertura con info string de
// al menos el largo de f y no más larga que j (````md, b, ````): j es su
// cierre, y con j su apertura quedaría adentro de f.
func (ix *Index) openCut(open, j int, f Fence) int {
	if f.Char != '`' {
		return -1
	}
	k3 := after(ix.exact3, open)
	if k3 >= len(ix.exact3) || int(ix.exact3[k3]) >= j {
		return -1
	}
	f3 := int(ix.exact3[k3])
	if ix.breaks[j]-ix.breaks[f3+1] == 0 {
		return -1 // entre f3 y j no termina ninguna lámina ni sección
	}
	fences := &ix.fences[0]
	kj := after(fences.pos, j-1) // j es de solo backticks: está en fences
	if k := fences.first(after(fences.pos, f3), true, int32(f.Len)); k >= 0 && k < kj && fences.length[k] <= fences.length[kj] {
		return f3
	}
	uj := fences.firstUnclosed(after(fences.pos, j))
	if uj < 0 {
		return -1
	}
	if u3 := fences.firstUnclosed(after(fences.pos, f3)); u3 >= 0 && u3 <= uj {
		return -1
	}
	return f3
}

// End devuelve dónde termina la cerca f que abre en lines[open]: la línea
// que la cierra (closed en true) o, si es de backticks y no cierra con la
// regla de CommonMark, la primera línea que es exactamente ``` (el
// respaldo, closed en true) o la última línea (closed en false). ok es false
// si f es de tildes y no cierra: entonces no es una cerca.
//
// Una cerca con cierre corto (ver shortClose) cierra en él: ````, a, ```, y
// más abajo otra cerca de cuatro, con o sin info string, es una cerca de
// cuatro que el autor cerró con ```, como la leían las versiones anteriores.
// Así no se traga lo que sigue (otras láminas, un :::code-group) hasta la
// cerca de otra parte del documento. Una cerca de backticks que no cerró su
// autor y que guarda un bloque completo cierra en el respaldo, como antes,
// cuando su cierre de CommonMark es de otra cerca (ver openCut).
func (ix *Index) End(lines []string, open int, f Fence) (end int, closed, ok bool) {
	if j := ix.Close(lines, open, f); j >= 0 {
		if s := ix.shortClose(open, j, f); s >= 0 {
			return s, true, true
		}
		if s := ix.openCut(open, j, f); s >= 0 {
			return s, true, true
		}
		return j, true, true
	}
	if f.Char == '~' {
		return 0, false, false
	}
	if j := after(ix.exact3, open); j < len(ix.exact3) {
		return int(ix.exact3[j]), true, true
	}
	return len(lines) - 1, false, true
}

// At dice si lines[i] abre una cerca, y cuál: una de backticks siempre, una
// de tildes solo si cierra (ver End).
func (ix *Index) At(lines []string, i int) (Fence, bool) {
	f, ok := Open(strings.TrimSpace(lines[i]))
	if !ok {
		return Fence{}, false
	}
	if f.Char == '~' {
		if ix.Close(lines, i, f) < 0 {
			return Fence{}, false
		}
	}
	return f, true
}

// Lines dice, para cada línea de lines, si es de una cerca de código, de la
// línea que la abre a la que la cierra, leyendo las cercas de arriba abajo
// con la regla del paquete. skip, si no es nil, dice qué líneas no pueden
// abrir una cerca (las de una fórmula, por ejemplo); una cerca ya abierta
// sigue hasta su cierre.
func Lines(lines []string, skip []bool) []bool {
	out := make([]bool, len(lines))
	ix := NewIndex()
	for i := 0; i < len(lines); i++ {
		if skip != nil && skip[i] {
			continue
		}
		f, ok := ix.At(lines, i)
		if !ok {
			continue
		}
		end, _, _ := ix.End(lines, i, f)
		for k := i; k <= end; k++ {
			out[k] = true
		}
		i = end
	}
	return out
}

// For devuelve la cerca con la que se escribe content como bloque de código
// para que se relea igual: de backticks, una más larga que la línea de solo
// backticks más larga de content (tres como mínimo). Si con esa cerca alguna
// línea de content la cerraría antes (un cierre corto: una ``` suelta, ver
// End), va de tildes, con la misma regla. ok es false si las dos la
// cerrarían antes (el contenido guarda una ``` suelta y una ~~~ suelta):
// ninguna cerca se relee igual.
//
// Si content guarda una ``` exacta y después una línea que corta una lámina
// o abre una sección, va de tildes cuando se relee igual: con backticks,
// openCut podría cerrar la cerca en esa ``` según las cercas que vengan
// después en el documento. Si las tildes tampoco sirven, va de backticks, y
// el fmt de los CLIs relee el documento completo antes de escribirlo.
func For(content string) (f string, ok bool) {
	return forContent(content, true)
}

// ForBackticksFirst es For sin preferir tildes para una ``` exacta seguida
// de un corte: el formatter la usa cuando el documento tiene una línea de
// texto que abriría una cerca de tildes (una ~~~ decorativa sin cierre),
// porque una cerca de tildes escrita después la cerraría al releer.
func ForBackticksFirst(content string) (f string, ok bool) {
	return forContent(content, false)
}

func forContent(content string, preferTildes bool) (f string, ok bool) {
	lines := strings.Split(content, "\n")
	try := func(c byte) (string, bool) {
		n := 3
		for _, line := range lines {
			if t := strings.TrimSpace(line); len(t) >= n && strings.Trim(t, string(c)) == "" {
				n = len(t) + 1
			}
		}
		f := strings.Repeat(string(c), n)
		all := append(append([]string{f}, lines...), f)
		end, closed, _ := NewIndex().End(all, 0, Fence{Char: c, Len: n})
		return f, closed && end == len(all)-1
	}
	risky, exact := false, false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		exact = exact || t == "```"
		risky = risky || exact && isBreak(t)
	}
	b, bok := try('`')
	if bok && (!risky || !preferTildes) {
		return b, true
	}
	if t, ok := try('~'); ok {
		return t, true
	}
	if !bok {
		return "", false
	}
	return b, true
}

// Prose es Lines para las cercas escritas dentro de un texto de prosa: una línea
// de backticks con otros más adelante (```código``` en línea) no abre ninguna.
// Devuelve nil si no hay cercas.
func Prose(lines []string) []bool {
	var skip []bool
	for i, line := range lines {
		if f, ok := Open(strings.TrimSpace(line)); ok {
			if skip == nil {
				skip = make([]bool, len(lines))
			}
			skip[i] = f.Char == '`' && strings.Contains(f.Info, "`")
		}
	}
	if skip == nil || len(lines) == 1 {
		return nil
	}
	return Lines(lines, skip)
}
