# Frontmatter Reference

ZiraDocs and DocLang share **the exact same frontmatter parser**
(`core/parser/frontmatter.go`). Whatever is true here applies to
both formats, with the differences noted.

## Hard requirement: the `---` delimiter

**Every `.slidelang` file must start with a `---` line**, or the parser
fails immediately with a fatal "Missing FrontMatter delimiter" error —
before anything else is even attempted. A missing closing `---` is
likewise fatal.

**DocLang is the one exception**: frontmatter is optional. A file with no
`---` block builds; the title then comes from the first `#` heading (or
the file name), and TOC/numbering stay off unless requested by flag. If
you write one, it must be well-formed (opening and closing `---`).

To title a build without editing the source, use `doclang build --title
"..."` (or the `title` argument of the MCP `export` tool) instead of adding
a frontmatter: it sets the title wherever `title:` would, wins over a
frontmatter `title:`, and turns nothing else on.

A DocLang document without `lang:` is built as Spanish (`<html lang="es">`,
"Figura 1"). `doclang build --default-lang en` (or `doclang mcp
--default-lang en`) sets the language of such documents without editing
them, not even in Markdown output, which gets no `lang:` from the flag; a
frontmatter `lang:` wins over the flag.

## Recognized fields (the only ones that do anything)

```yaml
---
mode: flex            # strict | flex | flex-full | auto (ZiraDocs only — ignored by doclang; flex-ai is a deprecated alias for flex-full)
title: "..."
author: "..."
date: "..."
theme: "modern-blue"   # CLI --theme flag overrides this if both are given
theme_mode: dark        # light | dark — force the theme scheme instead of the system preference
numbering: true        # true | false (DocLang only, see below) — opt out of section auto-numbering
toc: true              # true | false | {enabled: bool, depth: int} (DocLang only, see below)
page:                  # {size: "A4", margins: "2cm"} (DocLang PDF and DOCX, see below)
variables:             # arbitrary key/value map, used for {{variable}} substitution
  company: "Acme Inc"
header:                # optional rich header config (see below)
footer:                # optional rich footer config (see below)
layout_defaults:       # per-layout header/footer overrides (see below)
lint_policy:           # per-document linter policy (see below)
watermark:             # optional repeating overlay, both CLIs (see below)
---
```

Anything else you put in the YAML block is **silently ignored** — the YAML
parser (`yaml.Unmarshal`, not strict mode) does not error on unknown keys,
it just drops them. This is a common trap: a key that "looks like" it
should configure something (because you saw it in an example or an
`init` template) may in fact do nothing.

### `mode` (ZiraDocs only)

- Valid values: `strict`, `flex`, `flex-full`, `auto` (`flex-ai` still works as a
  permanently-supported deprecated alias for `flex-full`).
- If omitted, the **parser** backfills `mode: auto` and emits a WARNING
  (`FRONT009`) before the linter ever runs — the linter has its own
  `FRONT001` check for a missing `mode`, but it can never fire, since `mode`
  is never actually empty by the time the linter sees the AST. So a missing
  `mode` is a warning, not a build-blocking error — but always set it
  explicitly anyway, since silently defaulting to `auto` changes which
  grammar your content is parsed as.
- DocLang has **two** dialects and `mode` picks between them: `strict` selects
  the declared `SECTION`-based grammar, which is never normalized (see
  `doclang-strict.md`), and everything else — `flex`, `flex-full`, `flex-ai`,
  `auto`, or omitting the key — selects the inferred Markdown grammar. In
  documents those four are synonyms: there is one flex grammar and nothing to
  auto-detect. Note this differs from SlideLang, where `strict` means the
  `SLIDE`-based grammar; `SLIDE` blocks never parse in a `.doclang` file.

### `theme_mode` (both CLIs)

- Optional `light` or `dark` choice for a theme's visual color scheme. It is
  deliberately separate from `mode:`, which selects the document grammar.
- When present, HTML and PDF output use the declared scheme instead of the
  operating system preference. In SlideLang, a theme without a `dark`
  `colorSchemes` override keeps its base variables.
- Any other value emits parser error `FRONT008`. `fmt` preserves the authored
  value so the source can be repaired without silently changing it.

### Known-ignored keys (do NOT rely on these)

`doctype` — appears in some `doclang init` templates but is **not** part of
the parsed schema; nothing reads it. (`toc`, `page`, and `numbering` used to
be in this list too — see below, all three are now recognized.)

### `numbering` (DocLang only)

- Valid values: `true` or `false`. Omitting the key leaves it unset — not
  the same as `false`.
- Controls whether DocLang's document sections get an auto-numbered prefix
  (`1. `, `2. `, ...) on level-1 headings, the TOC, and the sidebar. A
  document whose section titles already carry their own numbering typed
  directly into the heading text (e.g. `# 1. Objetivo del Proyecto`) should
  set `numbering: false` to avoid doubling the number.
- The first level-1 heading is either the document's title or its first
  section. Without a `title:`, or with a `title:` that says the same, it is
  the title: it gets no number and the next section is `1.`. With a different
  `title:`, that title is shown on its own and the heading is section `1.`
  (unless it is the only level-1 heading, which stays unnumbered).
- Resolution order: **`--numbering`/`--numbering=false` CLI flag >
  frontmatter `numbering:` > default (`true`)** — the same three-level
  pattern as `theme`. If the flag is passed explicitly (in either
  direction), it wins regardless of what frontmatter says.
- Parsed by the same `core/parser/frontmatter.go` shared by both CLIs, but
  only `doclang build` reads it — section numbering is a DocLang-only
  concept, so it's a silently-inert key for `.slidelang` files.
- **Legacy map form still accepted**: `numbering:\n  enabled: true\n
  style: 1.1.1`, the shape older `doclang init` templates emitted before
  this key was recognized, still parses — `enabled` maps to the same
  true/false as the plain-bool form above, and `style` is accepted but has
  no effect (no code reads it). Prefer the plain `numbering: true` /
  `numbering: false` form in new documents; the map form exists only for
  backward compatibility with documents/templates written before it.
  `doclang fmt` canonicalizes it to the plain-bool form, dropping `style`
  along the way — the AST only models the bool, and `style` has no consumer.

### `toc` (DocLang only)

- Valid values: `true`/`false` (shorthand for `{enabled: <bool>}`), or a map
  with `enabled`/`depth`.
- Controls whether DocLang's HTML/PDF/DOCX output gets a table of contents
  (and, in HTML, the interactive sidebar viewer that comes with it). A
  bare-Markdown document's TOC only ever lists top-level sections — there's
  no notion of depth outside HTML/PDF.
- Resolution order: **`--toc`/`--toc=false` CLI flag > frontmatter
  `toc.enabled` > default (`true` when frontmatter is present)** — same
  three-level pattern as `numbering`/`theme`. So `toc: false` removes the
  table of contents from a document.
- `toc.depth` (int, 1-6, default `3`) has **no CLI flag equivalent** —
  `--toc` only talks about enabled/disabled — so it always resolves from
  frontmatter, independent of whether `--toc`/`--numbering` were passed on
  the command line.
- `depth: N` is the highest heading level shown, counting the section title
  itself as level 1 — `depth: 2` shows only `##` headings, `depth: 3` adds
  `###`, and so on up to `depth: 6`. (Fixed in `core/v2.8.1`, issue #123:
  before that release `extractSubsections` had an off-by-one and `depth: 2`
  also included `###` headings.)
- A bad shape or value (e.g. `toc: [a, b]`, `depth: "3"`, an out-of-range
  `depth`) degrades to a `FRONT005` warning instead of failing the build —
  see `core/parser/frontmatter.go`.

### `page` (DocLang PDF and DOCX)

- Valid values: a bare paper size string (`page: A4`, shorthand for
  `{size: A4}`), or a map with `size`/`margins`.
- `size` sets the paper size for PDF and DOCX. Recognized names are `A4`,
  `Letter` (8.5 × 11 in), `Legal`, `A3`, `A5`, and `Tabloid` (case-insensitive).
  Both formats default to A4; `doclang build --default-page-size Letter` (or
  `doclang mcp --default-page-size Letter`) changes that default without
  editing the source, and a recognized `size` in the front matter wins over
  it. HTML's page-view width comes from the theme's CSS.
- `margins` applies to PDF. It accepts a single length for all four sides or
  a map with `top`, `right`, `bottom`, and `left`. Recognized units are `cm`,
  `mm`, `in`, `pt`, and `px`. An undeclared side takes the theme or PDF
  default (0.4 in). DOCX gets its margins from the theme.
- An unrecognized `size` or margin value triggers a `FRONT006` warning and stays
  in the AST. PDF and DOCX keep A4 (or the `--default-page-size` value) for
  an unrecognized size. PDF keeps the resolved theme or default margin for an
  unrecognized margin value.

### `lint_policy` (both CLIs)

A linter policy embedded in the document itself, with the same YAML shape
as a `--lint-config` file: `rules` keyed by **diagnostic ID** (not rule
name) to disable or re-severify a diagnostic, and `layouts` keyed by layout
type to override element-count/forbidden-element limits.

```yaml
lint_policy:
  rules:
    IMG001:
      severity: warning   # error | warning | info
    SPECIAL001:
      enabled: false
  layouts:
    team:
      max_elements: 12
```

Resolution is **`--lint-config` flag > frontmatter `lint_policy:` >
default** (all rules on, original severities) — the same three-level
pattern as theme resolution. If `--lint-config` is passed, the frontmatter
block is not consulted at all. Unknown diagnostic IDs or layout types are
silently inert, not errors.

A rule can also be a time-limited **waiver**, and any rule can be limited
to some files with `scope`:

```yaml
lint_policy:
  rules:
    IMG001:
      expires_at: "2027-01-01T00:00:00Z"   # suppressed until then; required: reason
      reason: "logo pending from design"
      approved_by: "docs team"              # free text, not verified
      scope: ["parts/*", "appendix/**"]
```

`scope` is a list of path globs (`*` is anything but `/`, `**` is anything).
A glob is matched against the document's path as it was given to the CLI.
To suppress a finding (`enabled: false`, or a waiver that has not expired) a
glob is also matched against the file the finding came from when it came
through an `@include`: the included file's path relative to the document's
directory, joined to that directory. So with `slidelang build
decks/main.slidelang`, `scope: ["decks/parts/*"]` suppresses the findings of
`decks/parts/x.slidelang`. For that comparison both paths and the globs are
taken in the same form: `/` as the separator, without a leading `./` and with
`a/..` resolved, so `scope: ["./parts/*"]` works too. A glob that contains a
`..` segment is compared exactly as written: resolving it would widen it
(`parts/../**` would become `**`). Suppressing works the
same for a finding that is an error on its own: `QUIZ001: {enabled: false,
scope: ["parts/*"]}` lets a build pass whose only error was that finding in
`parts/x.slidelang`, since that is the author's own policy for that file. A
`severity:` override follows the document's path only, compared as written,
so a `scope` never raises the severity of a finding it did not cover before. When a waiver expires, the finding comes back with a
`POLICY001` warning. An empty `scope` covers everything; in a document that
has no path, a non-empty one does not cover the document itself.

Both `slidelang build` and `doclang build` honour this, as do the `lint`
tools of `slidelang mcp` and `doclang mcp`.

## `header` / `footer` / `layout_defaults` (rich configuration)

These are optional and mostly relevant to presentation/document chrome,
not content validity — full shape:

```yaml
header:
  enabled: true
  height: "60px"
  background: "#ffffff"
  text:
    left: "Left text"
    center: "Center text"
    right: "Right text"
  logo:
    source: "logo.png"
    alt: "Company logo"
    height: "40px"
    position: "left"
  border:
    enabled: true
    color: "#e0e0e0"
    width: "1px"
    style: "solid"
    position: "bottom"

footer:
  enabled: true
  height: "40px"
  text:
    left: "..."
    center: "..."
    right: "..."
  page_numbers:
    enabled: true
    format: "{{current}} / {{total}}"
    position: "right"
    exclude_title_slides: true
    exclude_closing_slides: true
    start_from: 1
    style: "default"
  border: { ... }

layout_defaults:
  title:
    header: { ... }
    footer: { ... }
```

**Shorthand forms.** Both `text:` and `page_numbers:` also accept a simpler
value instead of the full map:

```yaml
header:
  enabled: true
  text: "Centered title"   # same as text: { center: "Centered title" }

footer:
  enabled: true
  page_numbers: true       # same as page_numbers: { enabled: true }
```

A bare string under `text:` fills `center` only (`left`/`right` stay empty);
a bare `true`/`false` under `page_numbers:` fills `enabled` only, same as
`numbering:`'s bool-or-map tolerance above. This applies at all four sites
that accept `text:`/`page_numbers:` — `header`, `footer`, and both under
`layout_defaults`.

Only include these if you actually need custom header/footer chrome —
most decks and documents don't need them at all.

**doclang-specific limitations (issue #117).** slidelang renders this
config identically across every slide; doclang's four output formats each
hit a real limit of their own backend:

- **`layout_defaults`** only has two keys worth setting for a document:
  `title` (the document's opening section) and `content` (every other
  section) — a document's `ContentBlock.BlockType` is never anything else,
  unlike a presentation's richer set of slide types. A key other than
  those two is parsed but never matched against any section.
- **HTML (`page-view` chrome).** `header.enabled`/`footer.enabled` draw
  regardless of `theme:` — front matter always wins over the theme gate.
  `{{total}}` in `page_numbers.format` resolves to the number of visual
  `.document-page` containers HTML paginates into, which is not
  necessarily the same as how many sheets a browser's print dialog would
  actually produce for that content.
- **PDF.** `header`, `footer`, `text`, `page_numbers`, `logo` and `border` are drawn in
  the page margins, on every page. `{{current}}`/`{{total}}` are real: they
  are Chromium's own page counters, not a static count. `layout_defaults`
  applies: when a section's header or footer differs from the one before it,
  that section starts on a new page, so `layout_defaults.title.header:
  {enabled: false}` gives a cover without a header. What counts is what is
  drawn: a header that is disabled, empty, or whose variables resolve to
  nothing is the same as no header, and opens no page. The title block and the
  table of contents come before the first section and take its header. The
  count is not restarted: a cover without a footer is still page 1.
  A `logo` (PNG, JPEG, GIF, WebP or SVG) sits at the edge of its `position`
  with that zone's text next to it, or above the text when centered.
  `logo.height` takes `cm`, `mm`, `in`, `pt`, `px` or `rem` (default 10mm);
  it is capped at 25mm and a quarter of the text width, keeping its
  proportions (a JPEG's or PNG's EXIF orientation is applied). The page's top
  margin grows if the logo or a long text doesn't fit in it. The three zones
  share the width by what each text needs; the center stays in the middle of
  the page unless it would then need more than 2 lines. Text longer than 6
  lines is cut, with a warning. With a logo, a border or differing headers the
  text uses the theme's font, and a word wider than its zone is broken; without
  them such a word runs past its zone. `header.height` and `background` have no
  effect; use `page.margins.top`/`bottom` if you need more room.
- **`border` in PDF and DOCX.** A line across the text width. `position` is
  `top`, `bottom` or `both`; without it the line is on the side of the body:
  below the header, above the footer. `style` is `solid`, `dashed`, `dotted`,
  `double` or `none` (default `solid`), `width` a CSS border width (default
  `1px`, drawn between 0.25pt and 12pt) and `color` a CSS color (default
  `#CCCCCC`). A value that isn't understood falls back to its default, with a
  warning. The page margin grows if the line doesn't fit in it.
- **DOCX.** Same rules as PDF for `logo` and `layout_defaults` (each change of
  header starts a new Word section on a new page). `{{current}}`/`{{total}}`
  are Word's native page-number fields. `height`/`background` have
  no DOCX equivalent and are silently ignored. Without a logo, each non-empty
  `text:` zone (`left`/`center`/`right`) becomes its own aligned paragraph
  rather than one line, since `docxgo` (the underlying library) exposes no
  tab stops. A header with a logo, and a footer with both text and a page
  number, are one row (a borderless table) by the same rules as the PDF (its
  page margins differ, so the widths can too): the number shares the line with
  the texts, after the text of its own zone if there is one. A footer text is
  never cut; one in a header with a logo is, at 6 lines as in PDF, unless
  `--house-style` is used. An SVG logo is rasterized with Chromium, like any
  SVG image.
- **Missing logos (PDF and DOCX).** The logo follows the rules of the
  document's images: read only from inside `--asset-root`, never downloaded
  for DOCX, downloaded for PDF only with `--allow-remote-images`. One that
  can't be used (missing, damaged, over 40 megapixels) is left out with a
  warning, with no marker on the page, and counts for
  `--fail-on-unavailable` (the logo of `--house-style` doesn't). A remote logo is not checked: Chromium downloads it
  while printing, so one that answers 404 leaves its space empty, with no
  warning. Its proportions aren't known either, so it is fitted inside a 4:1
  box of `logo.height`.
- **`doclang build --house-style <file.json>` (PDF and DOCX).** Combines the
  header and footer of an organization with these ones, without editing the
  document: its logo and notice are on every page, and its texts, page numbers
  and borders are used where the document declares none. Only with this option,
  a `header:` or `footer:` without the `enabled` key counts as enabled: write
  `enabled: false` to turn off its texts and page number. It can also add a
  cover page with a table of data, only in a document whose `variables:` give
  a value to one of the variables the cover uses (`client: Example Client` for
  `{{client}}`). In a file with `"page": "auto"`, `toc: false` also puts the
  content below that table, on the same page. The file format and the rules
  are in doclang's README, "House style".
- **Markdown.** No page concept exists, so `header:`/`footer:`/
  `layout_defaults:` are round-tripped back into the front matter verbatim
  (so a build → re-parse cycle doesn't lose them) but nothing is rendered
  from them.
- **Section-level overrides.** `ContentBlock.HeaderFooterOverride` (a
  per-section override, distinct from `layout_defaults`) exists in the
  shared AST but has no frontmatter or DSL syntax that produces it in
  either slidelang or doclang — it's reachable only by constructing/
  decoding an AST directly (e.g. from JSON). Nothing you write in a
  `.slidelang`/`.doclang` file can set it today. doclang's PDF and DOCX
  output honour it, ahead of `layout_defaults`; its HTML output does not.

## `watermark` (repeating overlay, both CLIs)

A repeating, semi-transparent text overlay drawn on top of content, on
every slide (slidelang) or page (doclang) — issue #179. Full shape:

```yaml
watermark:
  enabled: true          # implicit true when the block is declared at all, even with no `enabled:` key
  text: "BORRADOR"       # goes through the same {{variable}} substitution as header/footer text
  color: "#000000"       # any CSS color slidelang/core/a11y.ParseColor accepts (hex, named, rgb(), ...)
  opacity: 0.08           # 0.0-1.0; out-of-range values clamp with a warning
  rotation: -45            # degrees, clockwise; normalized into (-360, 360) via modulo
  font_size: "72pt"       # cm | mm | in | pt | px — NOT rem/em/%, see below
  repeat: true            # tile diagonally vs. a single centered instance
```

**Shorthand form.** A bare string is shorthand for `{enabled: true, text:
"..."}`, the same "the interesting value is what a scalar means" pattern
`page: A4` uses:

```yaml
watermark: "BORRADOR"
```

**Declaring the block is itself "on."** Unlike `header:`/`footer:` (whose
`enabled` is a plain bool defaulting to `false` — a block declared without
`enabled: true` draws nothing), `watermark:` defaults `enabled` to `true`
the moment the block exists in any shape, scalar or map. Only an explicit
`enabled: false` turns it off. There's no per-block-type or
per-layout-override use case here the way there is for header/footer, so
there's no reason to let a document declare watermark config without
intending it to show.

**`font_size` units.** Same resolver as `page.margins`
(`core/util.ParseLengthInches`): `cm`, `mm`, `in`, `pt`, `px` only. A CSS
relative unit like `rem`/`em`/`%` degrades to a `FRONT007` warning and is
conserved verbatim — it would resolve fine in slidelang/doclang's own HTML
output, but PPTX and DOCX have no notion of "relative to the root font
size" to resolve it against, so the same input would silently mean two
different sizes depending on output format. Rejecting it uniformly avoids
that split.

Only include this if you actually need a repeating overlay — most decks
and documents don't.

**Fidelity varies by output format (issue #179's PR).** slidelang renders
this identically across html/pdf; doclang the same across html/pdf; PPTX
and DOCX each hit a real limit of their own underlying library:

- **HTML/PDF (both CLIs).** Full fidelity: real opacity, real rotation,
  tiled or single instance, author's `color`. Drawn on top of content
  (`pointer-events: none`, so nothing under it becomes unclickable) rather
  than behind it — the conventional placement for a document/print
  watermark, unlike PPTX below. In doclang, a single `position: fixed`
  overlay covers every printed page — including the table of contents and
  any page-view block that overflows onto more than one physical sheet —
  since Chromium repeats fixed-positioned elements per printed page.
- **PPTX.** `pptxgo`'s `drawingml.Color`/`Paragraph.Color` carry no alpha
  channel — `SrgbClr.Alpha` exists in the OOXML struct but has no public
  setter in the library as pinned today. The opacity is instead
  **pre-blended**: the author's color is mixed toward the slide's
  background (white, since `pptx.go` never calls `Slide.Background`) by
  the requested opacity, and the resulting flat color is drawn as the
  **first** shape on the slide — behind everything else, the only
  placement where a pre-blended flat color reads correctly (an opaque
  image or table on top of it looks exactly like it does over any other
  slide background). `repeat: true` is **ignored**: PPTX always draws a
  single centered instance, not a tile — a diagonal grid would mean dozens
  of individual shapes per slide (PowerPoint's own selection panel would
  list every one of them), and behind opaque content that reads as visual
  noise rather than a watermark the moment a table or image crosses it. A
  single centered mark is the conventional Office watermark shape and the
  only one that survives "behind content" placement cleanly. A `--format
  pptx` build with `watermark:` set logs a WARNING noting both
  divergences.
- **DOCX.** `docxgo` exposes no `w:pict`/VML/text-box API — the classic
  Word watermark mechanism — so there is no way to place a native,
  editable text watermark. Instead, the resolved watermark (tiled and
  rotated, exactly like HTML/PDF) is **rasterized to a PNG** at 150 DPI
  sized to the document's actual page dimensions
  (`section.PageSize()` after setting `page.size`), embedded
  as a floating image anchored in the header with `BehindText: true`, the
  same mechanism Word's own watermark feature uses internally. The
  tradeoff: the text renders in the embedded Go Regular font, not the
  document's theme font, and it's a bitmap, not editable/selectable text
  in Word — real opacity and rotation are preserved exactly, since they're
  baked into the pixels.
- **Markdown.** No page concept exists, so `watermark:` is round-tripped
  back into the front matter verbatim (a build → re-parse cycle doesn't
  lose it) but nothing is rendered from it — same treatment as
  `header:`/`footer:`/`layout_defaults:`.

## Theme resolution priority (both CLIs)

**CLI `--theme` flag > frontmatter `theme:` > default.** If you want a
specific theme to be guaranteed regardless of how the file is built,
prefer passing `--theme` at build time over relying on frontmatter alone.
