# Element Reference (ZiraDocs strict / ZiraDocs flex / DocLang flex)

This is the per-element syntax table. It is derived directly from the parser
source (`core/parser/strict.go`, `core/internal/elements/*.go`)
and the linter (`core/linter/rules.go`), not from prose docs, so it
stays accurate as the ground truth for "will this parse."

Both `.slidelang` and `.doclang` share the same element parsers. The
difference between the two CLIs is only in how the top-level document is
split into blocks (see `slidelang-strict.md`, `slidelang-flex.md`,
`doclang-flex.md`) — element syntax inside a block/section is identical.

## Quick table

`StrictParser` (`parser/strict.go`) dispatches each element by an explicit,
hand-written prefix switch — it does **not** use the same element-parser
registry as flex mode. Elements not in its switch are either misrouted or
silently dropped, even though the same parser type exists and works in flex.
The "Strict marker" column below reflects the switch, not the element's
theoretical existence.

| Element | Strict marker | Flex marker (slidelang + doclang) |
|---|---|---|
| text | `TEXT` | any unmatched line (fallback) |
| points (list) | `POINTS` | `- item`, `* item`, `+ item`, `1. item` |
| code | `CODE` (`CODE{verbatim}` when fmt needs it) | fenced ` ```lang ` or `~~~lang` (see below) |
| code-group | `:::code-group` | `:::code-group` or `::::code-group` |
| image | `IMAGE <src>` | `![alt](src)` |
| table | `TABLE` | pipe rows: `\| a \| b \|` |
| quote | `QUOTE` | `> quoted text` |
| checklist | `CHECKLIST` | `- [ ] todo` / `- [x] done` |
| mermaid | `<<mermaid>>` | `<<mermaid>>` or fenced ` ```mermaid ` |
| plantuml | `<<plantuml>>` | same |
| chart | `<<chart:type>>` | `<<chart:type>>` or fenced ` ```chart ` (JSON body only) |
| map | `<<map>>` | `<<map>>` or fenced ` ```map ` (JSON body only) |
| math | `<<math>>` … `<<end>>` | `<<math>>` … `<<end>>`, `$$ … $$` or fenced ` ```math ` |
| grid | `<<grid>>` / `<<column>>` / `<<end>>` | `::: grid` / `::: column` |
| special-block | `::: info\|warning\|danger\|success\|tip\|details` | same |
| directive | `@name` | `@name` |
| metric | `<<metric>>` | `<<metric>>` |

Code fences follow CommonMark in flex: a fence opens on three or more
backticks or tildes, and closes on a line of only the same character, at
least as many. So a four-backtick fence can hold a three-backtick one:

`````
````markdown
```js
let a = 1
```
````
`````

A backtick fence with no such closing line still closes on the first line
that is exactly ```` ``` ````; a tilde fence with no closing line is text.
`~~~mermaid`, `~~~chart` and the other fenced diagrams work like their
backtick forms.

**Grid uses a distinct spelling in each mode.** In strict, a grid is the
delimited block `<<grid>>` … `<<end>>`, with each column introduced by
`<<column>>` (column body = raw Markdown content; lines before the first
`<<column>>` are loose prose spanning the grid). The flex `::: grid` /
`::: column` form is **not** recognized in strict — using it there is a hard
parse error naming the correct strict syntax, not a warning: the build
fails rather than silently rendering the wrong thing. Both spellings produce
the same typed `GridElement`.

**Typed columns.** A column body is raw Markdown by default. To make the body
real elements (so an element inside it can carry `<!-- node-id: Name -->`),
open the column with `<<column typed>>` in strict or `::: column typed` in
flex. In strict the body is indented two spaces under the marker and uses the
same grammar as a `SLIDE` body (`TEXT`, `POINTS`, `IMAGE`, `<<chart>>`, ...);
in flex it is ordinary flex content. Raw and typed columns can be mixed in one
grid. A `<<grid>>` cannot be nested inside a typed column, and a heading line
(`###`) inside one is plain text, not a typed heading.

In flex mode, element detection goes through a priority-ordered parser
registry (most specific first, plain text last) — you never need to worry
about ordering when writing content, just use the markers above. Strict and
flex support the same 17 element types; what flex has more of is
*spellings* for some of them (`$$ … $$` and fenced ` ```math ` for math, fenced ` ```mermaid `,
`::: grid`/`::: column` for grid, `![alt](src)`, `- [ ]`, `> quote`) — not
types strict lacks.

## Metric (KPI)

Use a metric when a `stats` or `dashboard` slide needs a number with meaning.
It is the only data-layout primitive that the linter recognizes as a metric;
do not rely on a `$`, `%`, or the word "users" inside a paragraph.

```
<<metric>>
  label: "Monthly recurring revenue"
  value: "$42,300"
  delta: "+12.4% vs. last month"
  trend: up
  caption: "Updated 2026-09-16"
<<end>>
```

`label` and `value` should be present. `delta` and `caption` are optional;
`trend` is one of `up`, `down`, or `flat`. Unknown fields are reported as
`METRIC003`, an invalid `trend` as `METRIC004`, malformed YAML as `METRIC002`,
and a missing `<<end>>` as `METRIC001`. Each unknown field also gets
`METRIC006` on its own line.

## Slide layout options

Put `columns` and `align` next to `layout` in a flex metadata block, or as
properties in a strict `SLIDE`. `columns` is 1–4 and `align` is `left` or
`center`; both are optional and only affect layouts that use normal content
chrome.

```
---
layout: comparison
columns: 2
align: center
---
## Before and after
```

## Charts — canonical row-based schema

```
<<chart: bar>>
  data: [
    ["Q1", 45, 32],
    ["Q2", 52, 38]
  ]
  series: ["Product A", "Product B"]
  options:
    responsive: true
```

- `data` rows: first cell is the label, remaining cells are numeric values.
- `series` length must equal the number of numeric columns per row — a
  mismatch doesn't hard-fail the parser, but keep it consistent for a
  correct render.
- Types: `bar`, `line`, `pie`, `doughnut`, `radar`, `polarArea`, `scatter`,
  `bubble`, `combo`, `treemap`. No closing tag — do **not** write
  `<</chart>>` after a `key: value` body (it is only read after a JSON body).
- The type goes after a colon. `<<chart>>` and `<<chart type="bar">>` are
  **not** charts: in flex the line is dropped with a `FLEX001` warning that
  says to write `<<chart: bar>>`, and the body lines below it become text.
- `treemap` uses the same `data` matrix as everything else — first cell is
  the leaf label, second is its value — and takes exactly one numeric column.
  It has no legend and no axes: each rectangle is sized by its value and
  captioned with its own label.
- Flex mode only, a fenced ` ```chart ` block is also recognized, but with a
  single JSON object as its body only (not the `data:`/`series:` YAML form
  above) — the same shape as `<<chart` followed directly by a `{`-prefixed
  JSON payload:
  ````
  ```chart
  {"type": "bar", "data": {"labels": ["Q1", "Q2"], "datasets": [{"data": [45, 52]}]}}
  ```
  ````
- The linter warns on three separate things. `CHART001`: no data at all
  (neither `data`/`series` YAML nor a JSON payload). `CHART003`: the type in
  the tag isn't one of the types listed above. `CHART004`: a JSON-mode
  payload that isn't a Chart.js config (`data.datasets` missing or empty).
  Column/series consistency is still **not** checked, so get that right
  yourself.

## Mermaid

```
<<mermaid>>
  graph TD
      A[Start] --> B{Decision}
      B -->|Yes| C[Path 1]
      B -->|No| D[Path 2]
```

- No closing tag. Any valid Mermaid diagram type works: `graph`,
  `flowchart`, `sequenceDiagram`, `gantt`, `classDiagram`, `stateDiagram-v2`,
  `erDiagram`, `mindmap`.
- Renders **client-side** via mermaid.js in the browser — no build-time
  dependency.

## Map

```
<<map>>
  type: world
  markers:
    - lat: 40.7128
      lng: -74.0060
      label: "New York"
      value: 45
  heatmap: true
  zoom: 2
  center: 39.8283, -98.5795
```

- Each marker needs `lat`, `lng`; `label` and `value` are optional but
  recommended.
- `center:` takes `lat, lng` or `[lat, lng]` (`center: [39.8283, -98.5795]`).
- Renders client-side via Leaflet in browser mode.
- Flex mode only, a fenced ` ```map ` block is also recognized, with a single
  JSON object as its body: `center`/`zoom`/`type`/`heatmap`/`title`/`width`/
  `height`, plus `markers: [{"position": [lat, lng], "popup": "…"}, …]`
  (Leaflet-style field names — `position`/`popup` — or this section's own
  `lat`/`lng`/`label` also work per marker). Invalid JSON is reported
  (`MAP002`) and the map renders with no data.

## Math (LaTeX)

Two spellings. The delimited block works in both modes:

```
<<math>>
label: "eq:euler"
e^{i\pi} + 1 = 0
<<end>>
```

The `$$` form and the fenced ` ```math ` form (the one GitHub and GitLab
render; `~~~math` too) are flex-only (ZiraDocs flex and DocLang). An unclosed
fence is not math, and `fmt` rewrites both forms as `<<math>>`:

```
$$
E = mc^2
$$
```

````
```math
E = mc^2
```
````

- **Block/display math only.** There is no inline math — `$x$` in the
  middle of a sentence is not parsed as math, it stays literal text. `$$`
  must open the line; `$$formula$$` on a single line also works, and text
  after its closing `$$` (`$$E = mc^2$$.`) is a paragraph after the formula.
- Close every `$$` block: one with no closing `$$` ends at the next `# ` or
  `## ` heading (or `---`, or the end) with the warning `MATH002`.
- `<<end>>` closes the delimited form (without it, the formula ends at the
  next `# ` or `## ` heading, `---` or EOF with the warning `MATH002`, but
  write `<<end>>`).
- The optional `label:` line is recognized **only inside the `<<math>>`
  form** — it numbers the equation and makes it addressable by `\ref{...}`.
  The `$$` and ` ```math ` forms carry no metadata.
- Rendered with MathJax (SVG output), loaded from CDN in the default
  browser render mode. PDF, DOCX and the offline render modes use a copy
  of MathJax built into the binary and need no network.

## Special blocks (info/callouts)

```
::: info
Key contextual note.
:::

::: warning
Important caution.
:::
```

**The only valid `BlockType` values are `info`, `warning`, `danger`,
`success`, `tip`, `details`** (linter rule `SPECIAL001`). Anything else —
`note`, `error`, `example`, `poll`, `qa_session`, `reveal`, `notes` — is
**not** a real element type and will only warn, not render as intended.
Represent unsupported interactive ideas (progressive reveal) as plain prose
instead of inventing a block type. Two exceptions exist as their own tags, not
as block types: presenter notes are the `@notes` directive, and polls and
quizzes are `<<poll>>`/`<<quiz>>` (see "Quiz and poll").

In strict, a block whose body has a heading, fenced code, a pipe table or an
image needs the `typed` attribute on its opening line (`::: info{typed}`,
`::: info{typed} Title`) for those lines to become nested elements as they do in
flex; a block with plain prose needs nothing. Write the body flush with the
opening line. See `slidelang-strict.md`.

## Code groups

```
:::code-group
```bash [npm]
npm install package-name
```

```bash [yarn]
yarn add package-name
```
:::
```

- Must contain at least one fenced code block (`CODEGROUP001` — error if
  empty).
- The `[label]` is the tab's text, not code: a `{{variable}}` in it is
  substituted, like in a caption. In DocLang the code body is shown as
  written, and so is a `{{variable}}` between backticks in the label.
- Do not leave a `:::code-item{title="..."}` tab outside a recognized
  `:::code-group`/`::::code-group` wrapper — that produces an orphaned tab
  (`CODEGROUP002` — error) instead of a working code group.
- In strict, close the group with a `:::` line. Without it the group ends
  at the next `SLIDE` or `SECTION`, or at the end of the file, with the
  warning `CODEGROUP004`.

## Table

Markdown pipe syntax works in both modes:

```
| Metric | Q4 | Q3 | Change |
|--------|----|----|--------|
| Revenue | $387K | $312K | +24.0% |
```

- Needs headers (`TABLE001` — warning if missing) and at least one row
  (`TABLE002` — warning if empty).
- **Every row should have the same number of columns as the header row.**
  A row with more cells is `TABLE003` — an error, not a warning (inside a
  typed grid column, `<<column typed>>`, it is `TABLE009`, a warning; fix it
  the same way). A row with fewer cells is completed with empty cells, as in
  GFM, with a `TABLE010` warning: write the empty cells (`| a | |`) anyway.
- In a pipe table the separator row goes right after the header:
  `|---|---|`, `|:--|--:|`, `|--|--|` (two dashes or more per cell) or
  `--- | ---` without the leading `|`, with one cell per column. Any row of
  dashes below it (`| --- | --- |`) is a data row, so don't use one as a
  divider between groups of rows: it renders as a row of `---` cells. `| - | - |` is a data row
  too, also right after the header (inside a `TABLE` block, a `|` row of
  dashes right after the header is its delimiter row).
- In a `TABLE` block, write each row below `rows:` indented more than `rows:`,
  every row at the same indentation, with no blank line between rows. A
  `rows: [` array may span several lines and close with `]` on its own line or
  at the end of the last row (`["c", "d"]]`).

## Checklist

Strict:

```
CHECKLIST
  - [x] Done item
  - [ ] Todo item
```

Flex uses the bare list form directly, no `CHECKLIST` keyword:

```
- [x] Done item
- [ ] Todo item
```

## Quiz and poll

Both take a **YAML body** closed by `<<end>>` (`<</quiz>>`/`<</poll>>` are
tolerated). `options` accepts a YAML list or an inline array.

```
<<quiz>>
question: "Which type of ML would you use for email spam detection?"
options:
  - "Unsupervised learning"
  - "Supervised learning"
  - "Reinforcement learning"
answer: 1
explanation: "We have labeled examples of spam and legitimate email."
<<end>>

<<poll>>
question: "What's your programming experience level?"
options: ["Beginner", "Intermediate", "Advanced"]
multiple: false
<<end>>
```

| Key | Element | Notes |
|---|---|---|
| `question` | both | |
| `options` | both | YAML list or inline array; at least 2 |
| `answer` | quiz | **0-based**: `answer: 1` selects the *second* option |
| `explanation` | quiz | optional |
| `multiple` | poll | optional, defaults to `false` |

**Errors and warnings.** `answer` out of range (or missing) is `QUIZ001`, an
**error** that fails the build. Fewer than 2 options is `QUIZ002`/`POLL001`; a
missing question is `QUIZ003`/`POLL002`; an unrecognized key is
`QUIZ005`/`POLL004` on the opening line and `QUIZ007`/`POLL007` on the key's
own line; a block left unclosed is `QUIZ006`/`POLL005`.

**Both are static.** No answers are collected — there is no backend. The HTML
reveals the correct option on click, locally to whoever opens it; every other
format (PDF, PPTX, DOCX, Markdown) renders the quiz already solved. Never write
copy promising the audience their responses are recorded.

## Links

`[text](url)` and `![alt](url)` work in any prose field. Parentheses inside
the URL are fine when they balance (`.../wiki/Foo_(bar)`). Only `http:`,
`https:`, `mailto:`, `tel:`, `ftp:` and relative or `#anchor` URLs are emitted;
any other scheme, `javascript:` included, is dropped (the link keeps only its
text) and the linter warns with `LINK001`.

## Emphasis and literal asterisks

`*`, `**`, `***`, `==` and `~~` open a format only when the next character is
not a space: `2 * 3 * 4` and `a == b == c` stay as written, `**Label: **value`
is still bold. To show a delimiter that would otherwise open, escape it:
`\*not italic\*`, `\=\=`, `\~\~`. Do not escape `_` (it is never a
delimiter here, so `\_` keeps its backslash). PPTX and DOCX follow the same
rule for bold and italic.

## Inline spans

Markdown has no spelling for underline, subscript, superscript or keyboard
keys. **Never write the raw HTML tag** — the sanitizer escapes all user HTML,
so `<u>x</u>` shows up on the slide as literal text. Use the token instead:

| Token | Renders as |
|---|---|
| `[x]{.underline}` | underline |
| `[x]{.sub}` | subscript |
| `[x]{.sup}` | superscript |
| `[x]{.kbd}` | a keyboard key |
| `[x]{.small}` / `[x]{.large}` | smaller / larger text |
| `[x]{.danger}` `.info` `.success` `.warning` `.accent` | colored text |
| `[x]{.highlight-warning}` `.highlight-info` `.highlight-success` | highlight |
| `[x]{lang=fr}` | marks a passage in another language |

Highlight also has a Markdown form, `==x==`. Strikethrough is `~~x~~`.

The content normalizer rewrites a raw `<u>`, `<sub>`, `<sup>`, `<kbd>`,
`<mark>`, `<small>` or `<code>` into its token when the pair opens and closes on
the same line — but it is a safety net, not a guarantee: write the token.

DOCX represents `underline` and `kbd`; `sub`/`sup` keep their text and lose the
position, because the DOCX library has no vertical-alignment support. In a
paragraph, a list item or a table cell, PPTX represents `underline`, `kbd`,
`small`/`large` and the text colors; in a `###` heading it keeps the text of
those tokens but not their style. PPTX cannot write a baseline either, so
`sub`/`sup` come out with TeX marks, `H_2O` and `10^6`, with braces when the
text is longer than one character (`10^{12}`) or the next character would
read as part of it (`x^{2}1`), instead of a plain "H2O" or "106".

## Grid layout

Different spelling per mode (both produce the same typed `GridElement`).

Flex:

```
::: grid
::: column
<!-- column content -->
:::
::: column
<!-- column content -->
:::
:::
```

Strict:

```
<<grid>>
<<column>>
<!-- column content -->
<<column>>
<!-- column content -->
<<end>>
```

Typed column (the body becomes elements, indented under the marker in strict):

```
<<grid>>
<<column typed>>
  TEXT
    Left side.
<<column>>
Raw right side.
<<end>>
```

```
::: grid
::: column typed
Left side.
:::
::: column
Raw right side.
:::
:::
```

## Directives

A directive is a single line starting with `@`, in both strict and flex.
`@name args` and `@name: args` are equivalent — the trailing colon is
stripped. The parser accepts any name, but only these seven have
argument semantics of their own:

| Directive | Forms | Parsed as |
|---|---|---|
| `@notes` | `@notes "text"`, or `@notes:` / `@notes` followed by lines of text | Presenter notes. In the one-line form a pair of quotes around the text is dropped; text that itself begins and ends with a quote needs a second pair (`@notes ""One" and "two""`) or the multi-line form. The multi-line form collects following lines until a blank line, another `@`, a `#` heading, or `---` (in strict, also a `SLIDE` or `SECTION` at column 0). Indentation does not end it: in strict, indent the notes under `@notes` and leave a blank line before the next element, or that element is read as notes text, with `DIRECTIVE005` |
| `@timer` | `@timer 300` or `@timer duration=300 warning=60` | Countdown in seconds (bare number → `duration`) |
| `@transition` | `@transition type="fade" duration="1000ms"` | key=value only |
| `@highlight` | `@highlight yellow` or `@highlight color="yellow"` | Bare value → `color` |
| `@delay` | `@delay 2000` | Milliseconds (always a bare value) |
| `@auto-play` | `@auto-play 5000` or `@auto-play interval=5000` | Bare value → `interval` |
| `@include` | `@include path/to/file.doclang` | Build-time file transclusion — see below |

Any other name still parses: `key=value` pairs become parameters, a single
bare argument becomes `value`.

**Where they actually do something.** ZiraDocs renders directives:
`@notes` is lifted out of the slide into presenter notes (toggled with `N`
in the generated deck), `@timer` renders a live countdown, `@transition`
and `@auto-play` drive the deck's JS, and the generator also recognizes a
set of styling names that map to CSS classes — `@center`, `@large`,
`@small`, `@fade-in`, `@slide-up`, `@bounce`, `@float-left`,
`@float-right`, `@spacing-wide`, `@margin-large`, `@no-transition`,
`@full-screen`. **DocLang parses directives but renders nothing for
them** — they silently disappear from document output. Don't use them to
carry content a `.doclang` reader needs to see.

### `@include`

`@include` is not an AST directive at all: it is textual expansion that
runs at **build time, before parsing**, in both CLIs. The line is replaced
by the referenced file's content (its frontmatter, if any, is stripped),
recursively, up to 32 levels; include cycles are detected and abort the
build.

The two CLIs differ on an `@include` line inside a code block (a fenced
block, or a strict `CODE` body). `doclang build` and the `doclang mcp`
`export` tool treat it as code: the line stays as written, is not expanded,
and the build warns with `INCLUDE001` on that line (in the file that has it,
also when that file was itself included). So a `.doclang` cannot embed a
file's source in a code block with `@include`; to include a file, write the
`@include` outside the code block. `slidelang build` does not make that
distinction: it replaces every `@include` line, inside a code block or not.

In `doclang build` an included file is also self-contained: a fence, a
`:::code-group` or a `$$` block that it opens and does not close ends where
the file ends, so it never swallows the lines after the `@include`, and the
build warns with `INCLUDE002` on the `@include` line. A file cannot open a
code block for the including document to close: close every block in the file
that opens it.

Paths are **confined** to a root directory — by default the input file's
own directory, overridable with `--include-root`. Absolute paths and any
attempt to escape the root (including via symlink) are rejected. Two
consequences worth knowing: `fmt` does not expand includes (the formatted
file keeps declaring `@include`), and neither does the MCP `lint`/`get_ast`
path, which works on in-memory source with no base directory — so an
`@include` line surfaces there unexpanded.

## Lines an element does not read

In strict, a line inside an element that the element does not read is never
dropped silently: it gets a warning on that line that quotes it. The build
still passes, but the text is not in the output, so fix the line. The IDs of
blocks flex reads the same way (`TABLE`, `<<chart>>`, `<<metric>>`, `<<quiz>>`,
`<<poll>>`, `:::code-group`, directives) fire in flex too. The common ones:

- `STRICT004`: text on a keyword line that is not read (`POINTS: uno`,
  `TEXTO`, `CODEX`, a third quoted string after `IMAGE`, words after
  `SLIDE <type>`). Put the text on the indented lines below. `TEXT` and
  `QUOTE` do read the text on their line (`TEXT hola`, `QUOTE: una cita`) as
  their first line of content, except a `\ref`, a node-id, an `@include` and,
  in `QUOTE`, an `AUTHOR:`, `SOURCE:`, `---` or a line that opens another
  element.
- `POINTS001`: a line of a `POINTS` body that is not a `- item`. Strict lists
  have no continuation lines.
- `IMG005`: an `IMAGE` property it does not read. The alt text is the second
  quoted string on the `IMAGE` line, not `alt:`; there is no `width:`,
  `height:` or `src:`.
- `TABLE008`: a `TABLE` line that is not a row or `headers:`, `rows:`,
  `cells:`, `tableRows:`, `caption:`, `label:`; a `rows:` row indented
  differently from the first one, or one at a new indentation whose cell
  count differs from the headers; a line of dashes with no `|`
  (`---`) right after a Markdown table header, which is read as its separator.
  A Markdown row with dashes in a cell (`| 2019 | --- |`), or a row of only
  dashes below the separator (`| --- |`), is a data row when it has one cell
  per column; with another number of cells it is skipped, with this warning.
  Only the line right after the header is the separator.
- `CHART007`: a chart line nested under a key that does not read it, an
  unsupported Chart.js key, an invalid `options:` block.
- `TEXT002`: a `TEXT` with no indented body followed by an element at its own
  indentation, or less (`TEXT` / `POINTS` / `- uno`). The element and what follows it at
  that indentation are read as the paragraph of the `TEXT`, as plain text.
  Indent the paragraph under `TEXT`, or delete the empty `TEXT`. `TEXT001` is a
  `TEXT` with no content at all.
- `SPECIAL003`: an element inside a `:::` block with a problem that the block
  used to drop, such as `CODE python main.py extra` (one argument too many).
- A property written twice keeps the later one and reports the earlier:
  `QUOTE001` (`AUTHOR:`/`SOURCE:`), `MATH001` (`caption:`/`label:` of
  `<<math>>`), `IMG005`, `TABLE008` and `CHART007` for their own
  properties (`CHART007` also for a key repeated in an object of a JSON
  chart body), `STRICT005` for a `SLIDE` property (`title:`, `heading:`,
  `subtitle:`, `kicker:`, `logo:`, a layout option) and a `SECTION`'s
  `level:`/`id:`, `MAP003` for a `<<map>>` or marker key, and `DIRECTIVE004`
  for a directive parameter. An attribute repeated on a tag line keeps one and
  reports the others: `MAP003` (`<<map>>`), `MEDIA002` (`<<video>>`,
  `<<audio>>`), `CHART007` (`<<chart>>`).
- `MAP004`: a `<<map>>` value that is not read as written: a `zoom:` that is
  not a whole number (zoom 2), a marker property before the first `- lat:`, a
  `center:` without two numeric coordinates (`lat, lng` or `[lat, lng]`). In `<<metric>>`, `<<quiz>>` and `<<poll>>` a
  repeated key makes the YAML invalid and the whole body is ignored
  (`METRIC002`/`QUIZ004`/`POLL006`); the earlier key gets
  `METRIC006`/`QUIZ007`/`POLL007`.
- `CHECKLIST002` (an item with no text), `CODEGROUP003` (a line outside the
  fences of a `:::code-group`), `DIRECTIVE004` (directive text that is not
  `key=value`), and `STRICT003` for a lone `:::`.
- `DIRECTIVE005`: a strict multi-line `@notes` that took in an element written
  after it at its own indentation (`@notes` / `  nota` / `TEXT` …) as notes
  text. Indent the notes under `@notes`, and leave a blank line before the
  element.

The full list is in the spec, "Lines an element does not read".

## No unsupported closing tags

Legacy/invalid syntax that must never appear in output: `<</mermaid>>`,
`:::poll`, `:::qa_session`, `:::reveal`, `:::notes` (as a block type — the
`@notes` directive is the real presenter-notes mechanism). The parser does not
implement these: a `<</mermaid>>` line is dropped with `STRICT003`.

`<</chart>>` depends on the chart body. After a JSON body it is read and
consumed (it is what `fmt` writes there); after a `key: value` body it is dropped
as an unrecognized line (`STRICT003`). Charts in this kit use the `key: value`
body, so do not write it.

A `<<map>>` is the exception for closers: its body ends at `<</map>>` or at the
first line the map parser does not recognize (a `key: value` line it knows, a
`marker:` line and so on keep it going), so it needs no closer, and `<</map>>`
is accepted (it is what `fmt` writes). A `<<end>>` after a map is not read by the map parser.

`<<quiz>>` and `<<poll>>` are implemented — see "Quiz and poll" above. Their
canonical closer is `<<end>>`; `<</quiz>>`/`<</poll>>` are tolerated.
