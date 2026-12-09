# Validation Checklist — Par With The Linter

This checklist mirrors **every diagnostic code** the actual linter
(`core/linter/rules.go` + `layout_validation.go`) can produce, so
it stays auditable: each item names the rule ID that backs it. Run
through it before presenting final ZiraDocs output, or better, run the
real thing:

```bash
slidelang build your-file.slidelang --lint-only
```

or, via the MCP server, the `lint` tool (see `README.md`'s "Validation
surfaces" section). **DocLang runs the same linter** — `doclang build
your-file.doclang --lint-only`, or `doclang mcp`'s `lint` tool — but not
every item below applies to it: §3 carries over in full, §1 partly, and
§2, §4, §5, §6 are written against the slide model. See "For DocLang" at
the end.

## 1. Presentation-level structure

- [ ] `---` frontmatter present at file start (`FRONT003` — error if missing)
- [ ] `mode:` set explicitly in frontmatter (`FRONT009` — the **parser**
      emits this as a WARNING and backfills `mode: auto` if missing; the
      linter's own `FRONT001` check can never fire, because by the time it
      runs, `mode` has already been backfilled to `auto` — so a missing
      `mode` is a warning, not a build-blocking error. Still don't skip it:
      `auto` silently changes which grammar your file is parsed as)
- [ ] At least one slide exists (`CORE001` — error if the presentation has
      zero content blocks)
- [ ] No slide is completely empty (`SLIDE002` — warning) — this also
      flags likely indentation mistakes (`SYNTAX001` — warning: "check
      syntax, content should be indented under SLIDE declaration"). A slide
      counts as empty only when it has no elements **and** none of
      `title`, `heading`, `subtitle`, `kicker` or `logo`: a title slide with
      just `heading:` (strict) or just `# H1` (flex) is not empty.
- [ ] No two consecutive empty slides, by that same definition (`PARSE001` —
      **error**: a strong signal of a parsing/structural bug, not just
      sparse content). Two adjacent title-only or heading-only slides — a
      cover followed by a `closing` with only `heading:`, say — are fine.
- [ ] The document doesn't look like a single mis-parsed blob — i.e. not
      exactly one slide, and that one empty by the same definition
      (`PARSE002` — warning: "ensure content is properly indented")

## 2. Strict-mode-only rules (only apply when `mode: strict`)

- [ ] Every `content`-type slide (or untyped slide) has either a `title` or
      at least one element (`STRICT002` — error)

(The `title`-slide check is **not** strict-only: it is `LAYOUT001` in §5,
and it applies to any slide typed `title` in either mode.)

## 3. Element structure

- [ ] **Tables**: has headers (`TABLE001` — warning), has at least one row
      (`TABLE002` — warning), and **every row has the same column count as
      the header row**: a row with more cells is `TABLE003` — **error**, the
      strictest of the three (inside a typed grid column, `<<column typed>>`,
      it is `TABLE009`, a warning: fix it like `TABLE003`); a row with fewer
      cells is completed with empty cells and warned as `TABLE010`
- [ ] **Separator row**: only the line right after the header
      (`|---|---|`, `|--|--|`, `--- | ---`, one cell per column). A row of
      only dashes below it is data when it has one cell per column, and is
      skipped with `TABLE008` when it does not. Don't use `|---|---|` as a
      divider between groups of rows: it renders as a row of `---` cells.
      Under a `lint_policy` that raises `TABLE008` to error, a dash row that
      does not fit fails the build; `TABLE009` changes only if the policy
      names it
- [ ] **Rows below `rows:`**: each `[…]` row indented more than `rows:`, all
      at the indentation of the first row, no blank line between rows. A row
      at another indentation, or a new-indentation row whose cell count
      differs from the headers, is skipped with `TABLE008`
- [ ] **Table rows on the `rows:` line**: `rows: [["a", "b"], ["c", "d"]]`
      is read only when every cell is in double quotes (no other quote
      inside) or unquoted; single quotes, an unquoted cell starting or
      ending with an apostrophe (`'90s`), stray quotes or text after the
      array, or a row whose cell count differs from the headers, give no
      rows and the parser warning `TABLE007`. When unsure,
      put each row on its own line below `rows:`
- [ ] **Code groups**: contains at least one code block (`CODEGROUP001` —
      error); no `:::code-item{...}` tab left orphaned outside a real
      `:::code-group`/`::::code-group` wrapper (`CODEGROUP002` — error —
      this usually means the code-group normalization didn't run or
      failed); in strict, the group ends with a `:::` line
      (`CODEGROUP004` — warning)
- [ ] **Math**: every `$$` block and every `<<math>>` block is closed (`$$`,
      `<<end>>`); one that is not ends at the next `# ` or `## ` heading,
      `---` or the end (`MATH002` — warning)
- [ ] **Special blocks**: `BlockType` is one of exactly `info`, `warning`,
      `danger`, `success`, `tip`, `details` (`SPECIAL001` — warning for
      anything else, e.g. `note`, `error`, `poll`, `notes`)
- [ ] **Charts**: has data — either `data`/`series` YAML or a JSON payload
      (`CHART001` — warning if neither is present; column/series
      consistency is **not** checked by the linter, verify it yourself)
- [ ] **Charts**: the type in the tag is a real chart type (`CHART003` —
      warning for anything else, e.g. `json`, `gantt`, a typo like `barr`;
      the message lists the accepted set)
- [ ] **Charts**: a JSON-mode payload is an actual Chart.js config, i.e.
      `data.datasets` is a non-empty array (`CHART004` — a flat
      `{labels, data, series}` object is valid JSON but draws nothing)
- [ ] **Images**: has a non-empty `source` (`IMG001` — error)
- [ ] **Links and images**: every destination uses `http:`, `https:`,
      `mailto:`, `tel:`, `ftp:` or is relative/`#anchor` (`LINK001` —
      warning). Anything else (`javascript:`, `data:`, `vbscript:`, `file:`,
      an unknown scheme) or an invalid URL is dropped: the link renders as its
      text alone and a block image is not drawn. Parentheses inside a
      destination are fine when balanced, e.g. `.../wiki/Foo_(bar)`
- [ ] **Code**: block is not empty (`CODE001` — warning)
- [ ] **`@include` in code (DocLang only)**: no `@include` line inside a code
      block meant to include a file. `doclang build` keeps it as code, does
      not expand it and warns with `INCLUDE001`; `slidelang build` expands it
- [ ] **Blocks closed in the file that opens them (DocLang only)**: an
      included file closes every fence, `:::code-group` and `$$` block it
      opens. `doclang build` closes one left open where the file ends and
      warns with `INCLUDE002`; the including document cannot close it

## 4. Slide properties

- [ ] If a slide sets `logo:`, it points to a file with a valid image
      extension — `.png`, `.jpg`, `.jpeg`, `.gif`, `.svg`, `.webp`
      (`PROP001` — warning otherwise)

## 5. Per-layout schema (only applies when a slide has a recognized
   `layout`/`BlockType`)

### Choosing a layout

Use `content` for ordinary narrative slides; it is the safest default.
Choose `section` only for a divider, `stats` for a small set of KPIs,
`dashboard` for several metrics plus charts/tables, `comparison` for two
alternatives, `timeline` or `process` for ordered steps, and `code_example`
only when code is the focal point. `hero`, `testimonial`, `team`, `pricing`,
`feature_showcase`, and `call_to_action` are rhetorical layouts: choose them
only when that purpose is explicit. A specialized layout is not decoration;
it opts into the validation in the table below.

Every layout type below has a schema: required properties, allowed vs.
forbidden element types, and min/max element counts. Violations surface as
`LAYOUT_MIN_ELEMENTS`, `LAYOUT_MAX_ELEMENTS`, `LAYOUT_FORBIDDEN_ELEMENT`
(all warnings), plus a layout-specific rule with its own code (see table).
The same data, minus the allowed column, is published as JSON in
`schema/layout-content-v1.json` (generated from the linter's schemas).

| Layout | Required props | Allowed elements | Forbidden elements | Min/Max | Specific rule |
|---|---|---|---|---|---|
| `title` | `heading` (or `title`) | *(none — properties only)* | text, code, points, table, image | 0 / 0 | `LAYOUT001` errors only when **both** `heading` and `title` are missing; `LAYOUT002` warns if content elements present |
| `title_slide` | `heading` | *(none)* | text, code, points, table | 0 / 1 | — |
| `content` | `title` | text, code, points, table, image, special_block, mermaid, chart, map, directive | *(none)* | 1 / ∞ | `LAYOUT003` missing title (warning); `LAYOUT004` no elements (**error**) |
| `section` | `title` | text, points | code, table, chart, map | 1 / 3 | `LAYOUT005` complex elements present (warning) |
| `comparison` | `title` | text, points, table, special_block | code, mermaid, chart | 2 / 4 | `LAYOUT006` <2 elements (warning) |
| `stats` | `title` | text, chart, table, metric, special_block | code, mermaid | 1 / 3 | `LAYOUT007` no chart/table/metric (warning) |
| `code_example` | `title` | text, code, points | table, chart, map | 1 / 4 | `LAYOUT008` no code block (**error**) |
| `hero` | `title` | text, points, checklist, quote, metric, image, directive | code, code_group, table, chart, mermaid, plantuml, map, grid, special_block, math, media, quiz, poll | 0 / 3 | `LAYOUT009` no title (**error**) |
| `testimonial` | *(none)* | text, image, special_block | code, table, chart | 1 / 3 | `LAYOUT010` no quote/author signal (warning) |
| `timeline` | `title` | text, points, special_block | code, table, chart | 2 / 6 | `LAYOUT011` <2 events (warning) |
| `before_after` | `title` | text, image, points, special_block | code, chart | 2 / 4 | `LAYOUT012` missing before/after sections (warning) |
| `pricing` | `title` | text, table, special_block | code, chart, mermaid | 1 / 4 | `LAYOUT013` no plan/price signal (warning) |
| `team` | `title` | text, image, special_block | code, chart, table | 1 / 8 | `LAYOUT014` no member/role signal (warning) |
| `feature_showcase` | `title` | text, points, image, special_block | code, table | 2 / 6 | `LAYOUT015` <2 features (warning) |
| `call_to_action` | `title` | text, special_block | code, table, chart, mermaid | 1 / 3 | `LAYOUT016` no CTA signal (warning) |
| `dashboard` | `title` | text, chart, table, metric, special_block | code, mermaid | 1 / 6 | `LAYOUT017` no metric/chart/table (warning) |
| `process` | `title` | text, points, special_block | code, table, chart | 2 / 6 | `LAYOUT018` <2 steps (warning) |
| `default` | *(none)* | text, code, points, table, image, special_block, mermaid, chart, map, directive | *(none)* | 0 / ∞ | — |
| `closing` | *(none)* | text, image, points | code, table, chart, mermaid, map | 0 / 3 | complex-element / >3-element warnings |

- [ ] Don't repeat the same specialized layout more than ~2 times
      consecutively (this is a style guideline from the original quality
      checklist, not a linter-enforced rule — no rule ID)

## 6. Auto-detection (informational, not something you need to prevent)

- [ ] The **last** slide, if it has no title/heading and its type is
      unset/`content`/`default`, is automatically re-typed as `closing`
      (`LAYOUT_AUTO_CLOSING` — info-level, not an error or warning; you
      don't need to do anything about this, just know it happens)

## 7. Content-quality guidelines (not linter-enforced — style only)

None of these have rule IDs; they're carried over from prior authoring
guidance because they still produce better decks, but the linter will not
flag their absence:

- [ ] Max ~5 bullet points per text-heavy slide
- [ ] One primary visual (chart/diagram) per slide, not several competing
      for attention
- [ ] Chart `series` length matches the number of numeric columns per
      `data` row, and units are consistent within a series
- [ ] Numeric consistency across slides (totals, percentages that should
      agree, do agree)
- [ ] Any `{{variable}}` placeholder used in content is defined in
      frontmatter `variables:` (or removed)

## 8. Output contract

### Additional diagnostic IDs

The parser can also emit these diagnostics, which are useful when repairing
LLM-authored source: `CHART002`, `CHART005`, `DIRECTIVE001`, `FLEX002`,
`SPECIAL002`, `FRONT002`, `FRONT004`, `FRONT005`, `FRONT006`, `FRONT007`,
`FRONT008`, `FRONT009`, `IMG002`, `IMG003`, `MAP002`, `POLL006`, `TABLE004`,
`TABLE005`, `TABLE006`, `TEXT001`, `TEXT002`, `DIRECTIVE005`, `METRIC001`, `METRIC002`,
`METRIC003`, and `METRIC004`. `TEXT002` means a `TEXT` with no indented body
read the element written after it at its own indentation or less (`TEXT` /
`POINTS`) as plain paragraph text: indent the paragraph under `TEXT`, or
delete the empty `TEXT`. The same happens after a `TEXT hola` with no indented
body. Text after `TEXT` or `QUOTE` on its own line (`TEXT hola`, `QUOTE: una
cita`) is the first line of its content, except glued letters (`TEXTO`), a
`\ref`, a node-id or `@include`, and in `QUOTE` an `AUTHOR:`, `SOURCE:`,
`---` or a line that opens another element: those get `STRICT004`.
`DIRECTIVE005` means a strict multi-line `@notes` read an element written
after it at its own indentation as notes text: indent the notes under
`@notes` and leave a blank line before the element.
In strict, a line inside an element that the element does not read is a
warning on that line, never a silent drop: `STRICT003`, `STRICT004`,
`STRICT005`, `POINTS001`, `CHECKLIST001`, `CHECKLIST002`, `QUOTE001`, `MATH001`, `IMG005`,
`TABLE008`, `CHART007`, `METRIC006`, `QUIZ007`, `POLL007`, `MAP003`,
`MAP004`, `MEDIA002`, `CODEGROUP003`, `SPECIAL003` and `DIRECTIVE004` (see the spec, "Lines an
element does not read"). The ones of blocks both dialects share (`TABLE008`
for the `TABLE` block and for Markdown tables inside `:::`, `CHART007`,
`MATH001`, `METRIC006`, `QUIZ007`, `POLL007`, `MAP003`, `MAP004`,
`MEDIA002`, `CODEGROUP003`,
`SPECIAL003`, `DIRECTIVE004`) fire in flex too. A property written twice
(`caption:`, `label:`, a chart's `data:`, a `SLIDE`'s `title:`, a `SECTION`'s
`level:` or `id:`, a `<<map>>` key, a directive parameter) keeps the later one
and reports the earlier; an attribute repeated on a tag line (`<<map>>`,
`<<video>>`, `<<audio>>`, `<<chart>>`) keeps one and reports the others; in `<<metric>>`, `<<quiz>>` and `<<poll>>` a repeated
key makes the whole YAML body invalid, so nothing is read and the earlier key
is reported too. Each one means text that is not in the output: fix the line instead of
accepting the warning.
The linter adds, among others, `CONTRAST001`, `CONTRAST002`, `POLL001`,
`POLL002`, `QUIZ002`, and `QUIZ003`. They complement the rule IDs named inline
above; none should be guessed from prose—use the diagnostic's message and
source position.

- [ ] Final ZiraDocs output is presented as a single fenced
      ` ```slidelang ` block — no partial/duplicate frontmatter, no
      leftover bracket placeholders (`[CHART: ...]`, `[DIAGRAM: ...]`) in
      the final version
- [ ] No unsupported closing tags anywhere (`<</mermaid>>`, and `<</chart>>`
      after a `key: value` chart body; `<</map>>` is accepted for maps) and no
      unimplemented interactive tags (`:::poll`,
      `:::qa_session`, `:::reveal`) — see `reference/elements.md`'s "no
      unsupported closing tags" section
- [ ] Every `<<quiz>>` has a `question`, at least 2 `options` and an `answer`
      that is a valid 0-based index into them — an out-of-range `answer` is a
      hard error (`QUIZ001`), and a block left unclosed is `QUIZ006`

## For DocLang: what's actually checked

`doclang build` runs the parser **and** the same linter, so most of this
list is not ZiraDocs-only:

- **Section 3 (element structure) applies in full.** DocLang uses the
  identical element parsers, so `TABLE003`, `CODEGROUP001/002`, `IMG001`,
  `LINK001`, `CODE001`, `CHART001/003/004` and `SPECIAL001` fire on `.doclang` exactly
  as they do on `.slidelang`. A mismatched table row is an error in both.
- **Anchors.** `ANCHOR001` to `ANCHOR004` warn when a `.doclang` would draw an
  anchor twice (a strict `id:` equal to a label's anchor, two labels with the
  same anchor, two equal `id:` values) or a label has no character for an
  anchor. On a `.slidelang` `ANCHOR001`, `ANCHOR002` and `ANCHOR004` run, on
  the label, plus `ANCHOR005` for a label whose anchor is an id of the slide
  viewer or of a diagram it draws (`next-slide-btn`, `slidelang-slide-2`,
  Mermaid's `arrowhead`), which the deck then drops: a
  deck draws a numbered labeled object with its label's id, so a label whose
  anchor is a heading's, or another label's, repeats that id, and a link
  reaches whichever comes first. A heading inside a `:::` block does not
  count, because the deck draws it without an id.
- **Sections 2, 5 and 6 don't meaningfully apply.** The strict-mode rules
  never fire (DocLang ignores `mode:`), and the per-layout schemas are
  written for slides: `doclang build` and `doclang mcp` lint with the
  documents dialect, so the layout schemas (`LAYOUT002` and friends) and
  the automatic closing layout don't run on a `.doclang`.
- **Section 1 partly applies.** `FRONT003` does not fire on `.doclang`:
  frontmatter is optional there. `CORE001` does — an empty document is an
  error, reported as "Document has no content". The slide-shaped items in that
  section (`SLIDE002`, `SYNTAX001`, `PARSE001/002`) are ZiraDocs
  concerns. **Section 4** (slide `logo:` property) is ZiraDocs-only.
- **Section 8's output contract** applies with ` ```doclang ` as the fence.

Plus the DocLang-specific reading: frontmatter (if present) is well-formed
YAML between `---` fences, and every `#`/`##`/`###` reads as intended given
the section-vs-nested-heading rule (see `reference/doclang-flex.md`) —
neither of which the linter checks for you.

Run it, the same way you would for ZiraDocs:

```bash
doclang build your-file.doclang --lint-only
```
