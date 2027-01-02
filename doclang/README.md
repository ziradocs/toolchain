# doclang

The documents CLI: `.doclang` source in, HTML / PDF / DOCX / Markdown out.

Parsing, linting and rendering all live in [`core`](../core/); this module owns the DOCX and
Markdown generators, the document themes, and the CLI itself. For the language itself see the
[DocLang documentation](https://ziradocs.com/docs/doclang/overview/) and the [formal spec](../core/spec/).

## Install

With Homebrew:

```bash
brew install ziradocs/tap/doclang
```

With Go:

```bash
go install go.ziradocs.com/doclang/v2/cmd/doclang@latest
```

Or download an archive for Linux, macOS or Windows (amd64 and arm64) from
[Releases](https://github.com/ziradocs/toolchain/releases).

Or build from a checkout of this repo:

```bash
cd doclang
go build -o doclang ./cmd/doclang
```

Requires Go 1.26.12+. `--format pdf` and the offline rendering modes additionally need
Chrome/Chromium — see [Interactive elements](#interactive-elements).

## How `.doclang` differs from `.slidelang`

Same element vocabulary, different document model — worth knowing before you write:

- **Sections, not slides.** `#`/`##`/`###` form a nested section hierarchy; sub-levels nest
  inside their parent rather than starting a new top-level block.
- **Two modes, picked by `mode:` in the frontmatter.** `flex` (also `flex-full` and `auto`,
  which are synonyms for documents, and the default with no frontmatter) is Markdown.
  `strict` is the declarative dialect: `SECTION "Title"` blocks with indented elements,
  never rewritten by the normalizer. `doclang fmt --strict` transpiles flex to strict.
- **Frontmatter is optional.** A plain Markdown file with no `---` block builds as is:
  `FRONT003` and the slide layout rules don't run on documents. The output title follows
  the rule in [Document title](#document-title). Without
  frontmatter, TOC and numbering stay off unless you pass `--toc`/`--numbering`.
- **Nothing before the first `#` is dropped.** Text before the first `#` (or the whole file,
  if it only uses `##`/`###`) becomes a leading section with no heading, and `##`/`###`
  keep their level. A `#` heading with nothing under it is kept as an empty section, in
  any position. An empty document is still an error (`CORE001`).

## Commands

| Command | What it does |
|---|---|
| `doclang build <file>` | Parse, lint and generate output |
| `doclang init [name]` | Scaffold a new document |
| `doclang fmt [file]` | Rewrite a file as canonical source |
| `doclang mcp` | Run the MCP server over stdio, for editor/agent integration (`--root` confines `export`) |

## build

```bash
doclang build report.doclang
doclang build report.doclang --format docx --toc --numbering
doclang build report.doclang --render-mode offline-inline
doclang build report.doclang --lint-only          # diagnostics only, no output
```

### Output

| Flag | Default | Notes |
|---|---|---|
| `--format`, `-f` | `html` | `html`, `pdf`, `docx`, `markdown`. |
| `--output`, `-o` | `./output` | Output directory. |
| `--toc` | `true`¹ | Generate a table of contents. |
| `--numbering` | `true`¹ | Number sections. The first `#` counts as section 1 when `title:` says something else and more sections follow; otherwise it is the document's title and has no number. |
| `--page-breaks` | `false` | Break pages between sections. |
| `--update-fields-on-open` | `true` | DOCX only. With `true`, Word offers to update the document's fields when it opens the file, which fills in the table of contents page numbers. With `false` Word opens without asking: the footer keeps numbering the pages, and the table of contents shows the headings, without page numbers, until it is updated by hand (right click, Update Field). Covers the table of contents and the footer page numbers (PAGE, NUMPAGES). No effect on html, pdf or markdown. |
| `--embed-fonts` | `false` | DOCX only. Embeds the faces of the document's fonts that it uses (regular, bold, italic, bold italic) in the file, obfuscated as OOXML requires, so Word shows them on machines that do not have them. The font files are found with fontconfig (`fc-list`) on the machine that builds. A font that is not installed, or that cannot be embedded (CFF outlines, variable font, a license that forbids embedding), is left out with a warning and the build goes on. If the family has normal-width faces, only those are embedded: a condensed face that also declares the family is never taken as its regular. A font whose license allows embedding for preview and print only is embedded with a warning: Word may open the document read-only. Off by default so the output does not depend on the fonts installed where it is built and the file stays small: each face adds its whole font file. With or without it, the font table describes each font (family, pitch, alternate name) so Word picks a similar substitute. No effect on html, pdf or markdown. |
| `--title` | none | The document title, whatever the source declares.² |
| `--default-lang` | none (`es`) | Language of a document that declares no `lang:` in its front matter.³ |
| `--default-page-size` | none (`A4`) | PDF and DOCX paper size of a document that declares no page size in its front matter: `A4` or `Letter`.⁴ |

¹ The flag's own zero value is `false`, but any document that has a frontmatter block gets
`--toc`/`--numbering` defaulted to `true` unless the flag itself is passed explicitly (in
either direction) — pass `--toc=false`/`--numbering=false` to opt out. A document can also opt
out on its own with `toc: false` or `numbering: false` in its frontmatter.

² `--title` goes where a frontmatter `title:` goes, and nowhere else: in HTML the `<title>`
and the page-view header; in PDF the document title and the running header; in DOCX the
title property and the title paragraph (not repeated when the first `#` says the same); and
`{{title}}` in the body, the header and the footer. Through `{{title}}` the value is read as
a frontmatter `title:` is: in the body as Markdown. It wins over a frontmatter `title:`. On a
file without frontmatter it turns on no TOC, numbering or interactive viewer, and the
document is parsed and linted as without the flag, so the AST, the normalization and the
diagnostic lines don't change. The value is one line: line breaks and control characters become spaces and bidi
controls are removed. An empty or invisible-only value, one over 500 characters, and
`--title` with `--format markdown` (whose output writes the document's own frontmatter) are
usage errors, also with `--lint-only`. Known limit: heading ids are assigned when the source is
parsed, with the source's `title:`, and the flag does not reassign them. A section whose title
contains `{{title}}` takes the id derived from the flag's value, counted like any other section
title: the ids of level 2-6 headings are reserved first, and between two section titles the
earlier one keeps the id and the later one takes `-2`. So links can move on both sides:

- A heading whose id matched the source's title gets a suffix: with `title: Notas`,
  `# {{title}}` and `## Notas`, `--title Otra` gives `#otra` and `#notas-2`, so a link to
  `#notas` no longer reaches `## Notas`.
- A heading whose id matches the flag's value can lose it to the `{{title}}` section: add a
  later `# Otra` to that document and it becomes `#otra-2`, so a link to `#otra` reaches the
  `{{title}}` section instead, which reads Otra. A `## Otra`, or a `# Otra` before the
  `{{title}}` section, keeps `#otra`, and the `{{title}}` section takes `#otra-2`.

HTML, PDF and DOCX agree on these ids. They stay unique and every TOC entry reaches its
heading.

³ `--default-lang` takes a BCP 47 tag (`en`, `en-US`, `pt-br`, `zh-cn`; case doesn't matter,
an underscore is an error, also with `--lint-only`). A `lang:` in the front matter wins over
it. Without the flag a document with no `lang:` is Spanish, as always. With it, the value sets
`<html lang>` in HTML and PDF (and the PDF's `/Lang`) and the language DOCX declares. Generated
labels such as the table of contents, cross-references, equation captions and quiz and poll
response counts use the primary language subtag (`pt` in `pt-BR`). These labels support `es`,
`en`, `pt`, `fr`, `de`, `it`, `ca` and `nl`, with Spanish as the fallback.
Markdown writes a `lang:` field only when it appears in the source. The flag leaves the AST
language field unchanged for filters and lint rules. Resolved `\ref` text follows the effective
language.

⁴ `--default-page-size` takes `A4` or `Letter` (case and surrounding spaces don't matter; any
other value is an error, also with `--lint-only`). A recognized `page:` size in the front
matter (`page: Letter` or `page: {size: Letter}`) wins over it. A `page:` size that is not
recognized falls back to the flag's value, with a warning, as it falls back to A4 without the
flag. Without the flag a document with no page size is A4, as always. It sets the PDF paper
(the theme's page margins are measured against it) and the DOCX `w:pgSz`. HTML and Markdown are
unaffected, and the source and its diagnostics don't change.

Format caveats worth knowing up front: **DOCX** now honours `--toc`, `--numbering` and
`--page-breaks` (previously it emitted a TOC unconditionally and ignored the other two). A link
with a scheme (`https:`, `mailto:`) is a Word hyperlink,
and a link to `#anchor` is an internal hyperlink to the bookmark of the heading whose HTML id is
`anchor` (the id derived from its title, with `-2`, `-3`… when that derived id repeats, or a
strict `SECTION`'s `id:`). A relative link, or an
`#anchor` with no such heading, stays link-styled text. A `## `, `### ` or `#### ` line
inside a grid column (raw or typed) is a column subtitle in DOCX: Word shows its text in bold,
without the `#`, kept with the next paragraph, and it is not a heading (no heading style, no
outline level, no bookmark), so it is not in the table of contents or Word's navigation pane
and no `#anchor` link reaches it. HTML and PDF draw it the same way: a bold paragraph without
the `#` (`<p class="grid-column-subtitle">`), with no id, outside the table of contents; before,
they showed the line as written (`### Notas`). In a typed column the subtitle is the whole text element
the line starts: the line plus whatever the parser joins to it. In flex that is the lines that
follow up to a blank line; in strict it is the whole `TEXT`, blank lines included, so in strict
a subtitle stands alone only in its own `TEXT`. v2.62 and earlier wrote it as a Word heading with its own
bookmark, so `[x](#notas)` could reach a `### Notas` in a column in Word and the `## Notas`
outside it in HTML. **Markdown** is partial —
it skips PlantUML, maps and code groups, and emits charts as a placeholder fence.

A code block in DOCX (alone, in a `:::code-group`, in a special block or in a typed grid column) is
one paragraph per line, all with the same background and borders, and an empty paragraph after it
(inside a special block, not after the last one), 1pt high at the end of the document and before a
page or section break. So a program that reads the file can take each run of those paragraphs as one
block. Two cases leave no such paragraphs: a fence in a grid column that is not `typed` comes out as
plain text, with its ```` ``` ```` lines and without background or bookmark, and a block with no
content at the end of a special block is left out. The language is not visible, and goes in the name
of a bookmark on the first line: `_Code<n>_<language>`, where `n` goes up from 1 in document order
and only makes the name unique (it does not count blocks without the bookmark, and can skip a
number). Word does not list bookmarks that start with `_` unless asked to show hidden ones. In
`<language>`, ASCII letters and digits are as written, and every other byte of its UTF-8, `_`
included, is `_XX` in uppercase hexadecimal: `go` is `_Code1_go`, `c++` is `_Code2_c_2B_2B`,
`objective-c` is `_Code3_objective_2Dc`. To read it, take what follows `_Code<n>_`, replace `_` with
`%` and decode it as a URL component. The language is all that the fence says before a file name, so
```` ```python {1,3-5} ```` gives `_Code1_python_20_7B1_2C3_2D5_7D`. A bookmark name has at most 40
characters in Word (33 for the encoded language in the first nine blocks, one less for each further
digit of `n`). When all of it does not fit, the bookmark has only the first word: ```` ```python
{1,3-5} [app.py] ```` gives `_Code1_python`, with nothing to tell that the rest was left out. A
block without a language, or whose first word does not fit either, has no bookmark.

A heading with no Latin letters or digits gets the base id `seccion` (v2.61 gave it `id=""`)
and counts in document order like any other heading, so it can take the id of a later heading
titled `Seccion` or `Sección 2`. With `# 日本語` and `## Seccion`, the ids are `seccion` and
`seccion-2` (v2.61: `""` and `seccion`), so a link to `#seccion` written for v2.61 reaches
`# 日本語` instead of `## Seccion`. With `# 日本語`, `## Привет` and `## Sección 2`, the ids are
`seccion`, `seccion-2` and `seccion-2-2` (v2.61: `""`, `""` and `seccion-2`), so a link to
`#seccion-2` reaches `## Привет` instead of `## Sección 2`. The same holds in strict, and in
HTML, PDF, DOCX and Markdown.

Heading ids in **Markdown** are written as `{#id}` after the heading text, which is Pandoc and
kramdown syntax: those readers take it as the heading's id, so `[x](#notas-2)` reaches the
second `Notas`. GFM (GitHub, CommonMark) does not read it: it shows `{#id}` as part of the
heading and derives its own id from that text, so links to it don't resolve there. doclang does
not read it either: building the Markdown again leaves `{#id}` in the title (`# Notas {#notas-2}`
becomes a section titled `Notas {#notas-2}`, id `notas-notas-2`). A heading writes `{#id}`
when:

- it is a level 2-6 heading, unless its id is a fallback one (`seccion`, `seccion-N`, given to
  a heading with no Latin letters or digits; a strict `id:` is never one) and nothing below
  needs it;
- it is a section title whose id is not the one its title derives, and a link points to that
  id, or a `--toc` entry would not reach the section with the title in lowercase: the title
  repeats an earlier section title or an earlier level 2-6 heading written without `{#id}`
  (`## Введение` then `# Введение`), has `{{variables}}`, or has an id other than
  `seccion`/`seccion-N` with a suffix;
- without it, Pandoc would give it the id that a link or a `--toc` entry points to at a later
  heading. Pandoc gives a heading with no `{#id}` the id of its text and numbers repeats `-1`,
  `-2`, … (doclang numbers them `-2`, `-3`, …), and gives a heading with no letters the id
  `section`. In `# Anexo` (with a link to `#anexo-1`), `# Anexo` and `# Anexo 1`, Pandoc would
  give `anexo-1` to the second `Anexo`, so it is written `# Anexo {#anexo-2}` and the link
  reaches `Anexo 1`, as in HTML. With a link to `#section`, `## 🚀` and `## Section`, the first is
  written `## 🚀 {#seccion}`. A `{#id}` on the heading the link points to would not be enough:
  Pandoc sends a link to the first heading with that id.

A link counts when a Markdown reader sees it as one in the written file: `[x](#id)`,
`[x](<#id>)`, a definition `[x]: #id`, or the `href` of raw HTML, with the attribute in any
case, spaces around `=`, and double, single or no quotes. A target with `%XX` also counts
decoded, as a browser looks it up, so `[b](#notas%2D2)` reaches `notas-2`. A link inside a
fenced code block, a code span or an HTML comment does not count (doclang's HTML shows a comment
as text, with its links; a Markdown reader hides it). A code span counts as code only when it
closes on the same line, and so does a comment in the middle of a line; a comment that starts a
line runs to the first `-->`. A backtick or comment that does not close hides nothing. As in
CommonMark and Pandoc, the end of a link and an HTML tag win over a code span: a backtick in a
link title (`` [a](#x "el `") ``) or an attribute (`` <span title="`"> ``) opens nothing.
doclang only looks 1024 bytes ahead for that end; in a longer link title or tag, a backtick can
still open a code span and hide the links after it on the line. With `# Notas`, `# Notas` and a
link whose 1,100-character title ends in a backtick, followed on the same line by `[b](#notas-2)`
and a code span, the second `Notas` is written without `{#notas-2}`, and `[b]` does not reach it
in Pandoc.

Otherwise the heading has no `{#id}` and the TOC links its title in lowercase, as before #267,
so `# Введение` with no link to `#seccion` keeps `- [Введение](#введение)`, which GFM and Pandoc
resolve; `# 🚀` keeps `- [🚀](#🚀)`, which resolves in neither, also as before. A document gives
the same Markdown as before when no two headings get the same base id (a heading with no Latin
letters counts as `seccion`), no section title has `{{variables}}`, no link points to a
`seccion` id, and Pandoc would not give any heading the id that a link or `--toc` entry points
to at another one. Two `# Notas` with `--toc` give `- [Notas](#notas-2)` and
`# Notas {#notas-2}`, which resolve in Pandoc and not in GFM.

Where Pandoc and GFM disagree, the Markdown follows Pandoc, the reader `{#id}` is written for.
`## 🚀 {#seccion}` shows its braces in GFM, and a link that GFM resolved can stop resolving there:
with `# 2023 Resultados`, a link to `#2023-resultados`, `# Resultados` and a link to
`#resultados`, Pandoc gives the first heading `resultados` (it skips the leading number), so the
first heading is written `# 2023 Resultados {#2023-resultados}`. Both links then reach their
heading in Pandoc. In GFM, which keeps the number, the first link no longer does, because the
heading's id there becomes `2023-resultados-2023-resultados`.

Known limits, all in Pandoc too:

- The front matter `title:` is written as a first `#` heading, and `--toc` writes a
  `Table of Contents` heading; neither has an id in HTML. Pandoc gives them the id of their text
  first, so a link or `--toc` entry to a section with the same title reaches them, and the
  Markdown declares nothing for it. They do count when Pandoc numbers the headings after them.
- A `#` that the Markdown writes as text is a heading for Pandoc too: a heading inside a
  blockquote (`> ## Notas`) or an empty `##`, when a blank line comes before it (Pandoc's
  `blank_before_header`). It has no id in HTML, so if it takes the id a link points to, nothing
  can be declared for it; it still counts when Pandoc numbers the headings after it. doclang
  counts it even without the blank line, where Pandoc reads it as text: with `> cita`, then
  `> ## Anexo` on the next line, `# Anexo`, `# Anexo` with a link to `#anexo-1`, and `# Anexo 1`,
  the first section is written `# Anexo {#anexo}`, a `{#id}` nothing needs. Every link still
  reaches its heading in Pandoc.
- doclang predicts Pandoc's id from the heading text: letters with their accents, digits, `_`,
  `-` and `.`, from the first letter, with no `_emphasis_` underscores and no `--`, `---` or
  `...` (Pandoc turns them into dashes and an ellipsis). A link whose id Pandoc derives
  differently, like `#accion` to `# Acción` (Pandoc: `acción`), does not resolve there, as
  before, and the Markdown does not declare it.
- A heading written as raw text in a `::: grid` column is not counted.

### Document title

The title of a build is, in this order:

1. `--title`, or the frontmatter `title:` when it is not empty or only spaces (`title: ""`,
   `title: "   "` and no `title:` are the same), as written: `{{variables}}` in a `title:`
   are not substituted in any of the surfaces below, as before;
2. the text of the first top-level `#` heading, with the frontmatter `{{variables}}`
   substituted as the body shows that heading. It can come after other text or from an
   `@include`d file, but a `#` inside a `:::` block or a code block is not a section and does
   not count. In strict it is the first level-1 `SECTION`, or the second one when the first is
   `SECTION ""` followed by another level-1 `SECTION`, and only when its title is not empty:
   `SECTION ""`, `SECTION "Y"` is titled Y, and `SECTION ""`, `SECTION ""`, `SECTION "X"` has no
   title from its sections (X is a numbered section) and falls to the file name;
3. the input file name without its extension;
4. nothing, for an in-memory source (the MCP `preview` tool), whose `<title>` is then
   `Document` and whose page-view header and footer stay empty, also with a `title:` of only
   spaces (before, that one left the `<title>` blank).

The rule is the same with or without frontmatter, and the same in every format: it goes to the
`<title>` and the page-view header and footer in HTML, the document title (`/Title`) and the
default running header in PDF, and the title property (`dc:title`) in DOCX. Only a declared title
(`--title` or `title:`) is painted in the body: the DOCX title paragraph, the title block of HTML
and PDF (see below), `{{title}}` and the Markdown output's `title:` and `# title`. A `title:` of only spaces paints none of them,
although `{{title}}` still reads it as written. A title taken from the first `#` is already in the
body as that heading, and the file name only reaches the surfaces listed above (in HTML and PDF
with the `page-view` theme, that includes the header of every page, and in HTML its footer).
Neither changes a heading id. To title a temporary copy of a file (`/tmp/document.doclang`)
after the real document, pass `--title`.

#### Title block in HTML and PDF

A source with frontmatter starts its PDF, and its HTML when it has no interactive viewer
(`--toc=false`), with a title block: the title, then the author and the date on one line
(`Ana · 2026-12-10`), above the table of contents. It follows the rule the DOCX title paragraph
already follows:

- when the first section's heading says the same as `title:` (compared with `{{variables}}`
  substituted on both sides, ignoring case, repeated spaces and the `*`, `_` and `` ` `` marks)
  and nothing comes before it, that heading moves up into the block, with its id and its number,
  and is not repeated below; the table of contents still points to it;
- when the same heading comes after other content, the block has no title and the heading stays
  in its place;
- otherwise the block shows `title:` read as the body reads it: inline Markdown and
  `{{variables}}`, with its HTML escaped.

The author and the date are escaped as written; an empty one is left out, and a frontmatter with
neither and no title to show gives no block. A source without frontmatter has no block, also with
`--title` (which changes only the `<title>` there, as above). The interactive viewer, which
`doclang build` uses for HTML when the table of contents is on, does not change: its sidebar is
the table of contents and its body starts at the first section. The MCP `preview` tool does not
draw the block either. DOCX draws the same block with the same rule: the title (inline Markdown and
`{{variables}}`, left-aligned), then one `Author · Date` line in the light text color (the body
text color when the light one does not reach 4.5:1 on white).

### Themes

`professional` (default), `academic`, `technical`, `page-view`, selected with `--theme` or a
frontmatter `theme:` key; the flag wins.

#### Layout in HTML and PDF

Every theme shares one layout: text aligned left (`academic` justifies it), a table of contents as
a plain list that does not take a page of its own, a flat light-gray table header with a rule under
it that repeats with the header on every page a long table runs into, compact special blocks with a
3px bar and a mark drawn in CSS (a circle with `i`, `!` or `×` for `info`, `warning` and `danger`, a
check for `success`, a small diamond for `tip`, a dot for the rest; the emoji in the AST is not
painted, so the PDF needs no emoji font), blockquotes with a bar, and drawn checkboxes. These
variables tune it; each one falls back to another theme variable or to the value shown:

| Variable | What it sets | Fallback |
|----------|--------------|----------|
| `--doclang-text-align` | alignment of paragraphs | `left` |
| `--doclang-title-size` | size of the title in the title block | `2.5em` |
| `--doclang-title-weight` | weight of the title in the title block (not `--doclang-h1-weight`) | `700` |
| `--doclang-h1-weight` | weight of h1 | `700` |
| `--doclang-h2-weight`, `--doclang-h3-weight`, `--doclang-h4-weight` | weight of h2, h3 and h4 | `600` |
| `--doclang-toc-padding` | padding of the table of contents (set it when `--doclang-toc-bg` is not the page color; doclang sets it for an external theme whose index background shows) | `0 0 1.2em 0` |
| `--doclang-toc-rule` | rule under the table of contents | `--doclang-toc-border`, `--doclang-table-border`, `#e2e8f0` |
| `--doclang-toc-break-after` | page break after the table of contents in PDF (`page` gives it its own page) | `auto` |
| `--doclang-table-header-rule` | rule under the table header | `--doclang-table-border`, `#e2e8f0` |
| `--doclang-table-bottom-rule` | color of a 1.5px rule that closes the table under its last row (once, at the end of a table that runs over several pages) | none: no rule |
| `--doclang-code-inline-border`, `--doclang-code-block-border` | border of inline code and of code blocks | `--doclang-code-border`, `#e1e4e8`; `#333` |
| `--doclang-checklist-border`, `--doclang-checklist-checked` | border of an empty checkbox, fill of a checked one | `--doclang-text-light`, `#8a94a3`; `--doclang-link-color`, `#3498db` |
| `--doclang-print-padding`, `--doclang-print-font-size` | padding of the body and base font size in PDF | `15mm`, `11pt` |
| `--doclang-print-page-margin` | PDF page margins | `0.4in` on every side |
| `--doclang-callout-<kind>-mark` | color of a special block's mark | `--doclang-callout-<kind>-border`, the block's literal |
| `--doclang-title-meta-color` | author and date line of the title block | `--doclang-text-light`, `#718096` |

The static table of contents no longer reads `--doclang-toc-accent` or `--doclang-shadow-sm`
(before, an accent bar on its left and a shadow); the viewer's sidebar still reads
`--doclang-toc-accent`.

In PDF, a list item without a nested list, a special block and a table row do not split across
pages; a list item with a nested list, a blockquote and a paragraph do, keeping at least three
lines on each side. A list of four items or more does not leave its first or its last item alone on
a page. A special block taller than the page starts on a new page and is split there.

The weight variables are read with their fallback (`var(--doclang-h2-weight, 600)`), like any other
variable, so a program that calls core's renderer can also set them from its own CSS (the
`CustomCSS` option). A weight is any CSS `font-weight`; a weight the font
does not have is drawn the way the browser draws it (a heavier one synthesized from a lighter face).
An empty or invalid weight (`""`, `600px`) makes the declaration invalid, and the heading takes the
weight of the body (400), the same as `--doclang-h1-weight` already did. A CSS-wide keyword
(`initial`, `inherit`, `unset`, `revert`, `revert-layer`) leaves the variable without a value, and
the heading takes the fallback.

`--doclang-table-bottom-rule` only takes effect in a theme that sets it to a color: a hex color, a
color name (also `transparent` and `currentColor`), `rgb()`, `rgba()`, `hsl()`, `hsla()`, `hwb()`,
`lab()`, `lch()`, `oklab()` or `oklch()` (commas only in `rgb()`, `rgba()`, `hsl()` and `hsla()`;
otherwise three components and an optional `/ alpha`), or `var(--name)`, with or without a fallback,
where the fallback must be a color too. Anything else draws no rule: an empty value, something more
than a color (`4px red`, `red inset`, `var(--x, 4px red)`), a function CSS does not have (`hsv()`)
or a form the browser drops (`rgb(0 0 0 0)`). What `--name` holds when the page is drawn cannot be
checked: with `--name: 4px red` the table gets a 4px frame, so a theme that points the rule at
another variable is responsible for giving it a color. The CSS rule that reads it is written only
then, after the main style sheet and before the caller's own CSS (core's `CustomCSS`); the viewer's
dark mode gives it its own color, as it does the header rule. With
`--doclang-table-border: transparent` and both table rules set, a table has a rule under its header
and one at its end and no grid. With the grid visible, the rule is drawn under the grid's last line
in HTML and PDF, and replaces it in DOCX.

The table header colors are `--doclang-table-header-bg` and `--doclang-table-header-color`
(`#f3f5f8` and `#111827` when an embedded theme sets neither; an external theme gets them from its
own colors, see below). The mark of a special block takes `--doclang-callout-<kind>-mark`, or the
block's `--doclang-callout-<kind>-border` color, drawn over its `--doclang-callout-<kind>-bg`.

`--doclang-print-page-margin` takes one to four lengths, in the order of the CSS `margin`
shorthand (`20mm`, `20mm 24mm`, `20mm 22mm 18mm`, `20mm 22mm 18mm 24mm`), each with a unit
(`mm`, `cm`, `in`, `pt`, `px`) or a bare zero (`0`, `0.0`). The PDF margins are, from weakest to
strongest: the default `0.4in`, this variable, and the frontmatter `page.margins`, which wins side
by side. A value that does not parse, or that leaves no content area on the paper (left plus right,
or top plus bottom, as wide or as tall as the paper), is ignored with a warning and the default
stays. Themes set the margins
this way and not with `@page { margin }` in CSS, because Chromium prints with the CSS page size
and a CSS margin would override `page.margins`.

External themes are JSON files in `~/.doclang/themes`, `/usr/local/share/doclang/themes` or
`./themes`. HTML and PDF read their `--doclang-*` CSS variables directly.

#### Surfaces in HTML and PDF

Tables, grid columns, diagram and map panels, keys (`[x]{.kbd}`), blockquotes, special blocks,
links, the PDF page margin and the viewer's sidebar take their colors from the variables below.
Each one falls back to the value doclang has always used, so a theme that defines none of them
renders as before. Of the embedded themes, only `professional` defines some of them: its links
(body, blockquote, special blocks, table and table header), the blockquote, the special blocks, and
the status-color shades it needs on its table header
and its special blocks (`--doclang-table-header-ink-danger` and
`--doclang-callout-<kind>-ink-danger` for info, success, danger and tip).

For an **external** theme, doclang fills in the ones the theme does not define, from the theme's own
variables, and checks the contrast (WCAG) so that no text ends up less readable than with the old
fixed colors. A variable the theme defines itself always wins.

- **What the theme asks for explicitly is applied.** `--doclang-quote-bg` and
  `--doclang-alert-<kind>-bg` color the blockquote and the special blocks; `--doclang-quote-border`
  and `--doclang-alert-<kind>-border` their accent; `--doclang-page-bg` the PDF margin and, if the
  theme has no `--doclang-page-surface-bg`, the page-view sheet. A background is taken only together
  with a text color that reads on it at 4.5:1: the theme's own color for that block
  (`--doclang-quote-color`, `--doclang-alert-<kind>-color`), the block's usual color, or
  `--doclang-text-color`, the first that does. If none does, or the background is not a plain color
  that can be measured (a gradient, for instance), the block keeps its usual colors.
- **Everything else changes only when the usual color would not read with the theme's text.**
  Tables, table stripes and hover, panels, keys, quiz and poll, the page-view header and footer, the
  viewer's sidebar and table of contents, chart/diagram/map titles, captions and `h2` to `h4` keep
  their usual colors in a light theme. In a dark theme they take the page color (or the table
  stripe, for panels and keys) and the theme's text color (`--doclang-h1-color` for `h2` to `h4`).
  A new background is taken only if every text the theme defines for that surface reads on it: the
  viewer's sidebar and table of contents keep their light background when the theme's own
  `--doclang-toc-*-color` values are dark.
- **Links** take `--doclang-link-color` only where it reads at 4.5:1 on every background it sits on
  (the page and panels where the theme's text reads; each blockquote and special block
  separately, and only when that block takes its background from the theme). Otherwise they keep
  the browser's blue, and if that does not read either (a dark page), a light blue (`#8ab4f8`). If
  none of them reads on the page and the panels, the first one that reads on the page is taken, and
  only if none does, the page's text color (the link stays underlined). Tables do not lower the
  link of the whole document: a link in a table cell takes `--doclang-table-link-color` when the
  body link does not read on the table, and `--doclang-table-stripe-link-color` in a stripe row
  when the table's link does not read on the stripe (the theme's link color, the browser's blue,
  the light blue, the table's text color, or black or white, the first that reads on that
  background). A pressed link keeps the
  browser's red.
- **Content inside a surface.** A surface with its own background can hold text that has its own
  color, and that color is checked against that background, not only against the page:
  - **Status colors** (`[x]{.danger}`, `.info`, `.success`, `.warning`, `.accent`). Each surface
    can set its own: `--doclang-<surface>-ink-<color>`, for example
    `--doclang-callout-warning-ink-danger`. doclang fills one in only where the document's color
    does not read at 4.5:1 on that surface: a light theme color inside a special block that keeps its
    light background, or inside a table header. It takes the usual color, a darker or a lighter
    shade of the same color, the surface's text color or, as a last resort, black or white
    (whichever contrasts more). The innermost surface wins (a table inside a special block uses the
    table's). The document's own color (`--doclang-danger-color`, ...) is filled in only if the
    theme does not define it and the usual one does not read on the page.
  - **Text in a table.** When the table or its stripes take their background from the theme
    (its own or filled in), `--doclang-table-color` is set to the theme's text color instead of
    inheriting: inherited, a table inside a special block that keeps its light background took the
    block's dark text on the dark table.
  - **Links in a table header** take `--doclang-table-header-link-color`, filled in only when the
    body link does not read on the header (a header whose background is the link color, for
    instance): the theme's link color, the browser's blue, the light blue, the header text, or black
    or white, the first that reads.
  - **Keys** inherit the text of wherever they are, but always sit on `--doclang-kbd-bg`. If any of
    those texts (the page, a table, a table header, a blockquote, a special block, a panel, the
    quiz) would not read on it, the key gets `--doclang-kbd-color`: the theme's text color, or
    black or white. This includes a table header with a gradient background: the gradient cannot
    be measured, but the key paints its own background and would inherit the header's text.
    A theme's own `--doclang-kbd-color` is used when deciding whether the key's background has to
    change.
  - **Inline code** paints its own background, so only its pair is checked: if
    `--doclang-code-inline-color` does not read on `--doclang-code-inline-bg`, the half the theme
    did not set is filled in. A missing background takes the table stripe, the page, the code
    block's background, `#1e1e1e` or the theme's text color, the first the color reads on. A missing
    color takes the first of a darker pink (`#c2185b`), the theme's text color or the code block's
    color that reads on the background and does not read worse than before in the viewer's dark
    mode (see the limitation below); the theme's text color goes in as `var(--doclang-text-color)`,
    so that dark mode repaints it. With neither half, the pink `#e83e8c` (3.59:1 on its gray, 3.61:1
    in dark mode) becomes the theme's text color; in a dark theme, whose text does not read on the
    gray, the background becomes the page (or the code block's background) too. The code block,
    which also paints its own background, follows the same rule with `--doclang-code-bg` and
    `--doclang-code-color`. A pair the theme set completely is left as is.

  - **The table header** comes from the theme's own colors when it sets neither half: the table
    background (or the page, if that one cannot be measured) with 6% of the theme's text color mixed
    in, and the theme's text color (black or white if that does not read at 4.5:1). Before, it was a
    dark gradient with white text, and the common layout's light gray would be a light stripe with
    dark text in a dark theme's table. A theme that sets only one half of the pair and counted on
    the old other half gets the missing one: with only a background, the text is the old white when it
    reads there or when the background cannot be measured, and otherwise the theme's text color or
    black or white; with only a text color that does not read on the gray, the background is the
    first of the table, the page, the theme's link color or its text color where it reads, and
    black or white when none of them does. That text is measured as the browser paints it: a
    `var()` is resolved with the theme's variables (following chains of `var()`, and taking its
    fallback when the variable does not exist or is part of a cycle), and a color with
    transparency (`rgba()`, `hsla()`, an 8-digit hex) is composited over each candidate before
    measuring it. A very transparent text may reach 4.5:1 on neither black nor white; it gets the
    better of the two. A text that still cannot be measured (`inherit`, a function the contrast
    check does not know) or is fully transparent gets no background, and the theme's text is
    always emitted as written.
  - **The table of contents** gets `--doclang-toc-padding: 1.2em 1.5em` when its background
    (`--doclang-toc-bg`, or the literal `#f8f9fa`) is a color other than the page's, so its text
    does not touch the edge of its box.
  - **The mark of a special block** is a graphic, so it needs 3:1 on the block's background. When
    the border color does not reach it, `--doclang-callout-<kind>-mark` takes the block's text
    color, or black or white.
  - **The author and date line of the title block** takes `--doclang-title-meta-color`, the
    theme's text color (or black or white), when `--doclang-text-light` (or its literal) does not
    read at 4.5:1 on the page.

  A background that cannot be measured (a gradient the theme sets on the table header, for
  instance) is left alone.
- **Charts** keep their white card: Chart.js and the chart image draw on their own light background.
- **PDF header and footer.** Chromium prints them in the page margin, in black. When the margin is
  painted, their text takes `--doclang-text-light` or `--doclang-text-color` if one reads on it; if
  none does, the margin is left white, unless the theme set `--doclang-print-margin-bg` itself.

| Variable | Fallback |
|----------|----------|
| `--doclang-body-link-color` | the browser's link colors |
| `--doclang-body-link-active-color` | the browser's pressed-link color (not derived) |
| `--doclang-table-bg`, `--doclang-table-color` | `white`, inherited |
| `--doclang-panel-bg`, `--doclang-panel-border`, `--doclang-panel-color` (grid columns and PlantUML in every output; Mermaid and maps only in browser-mode HTML) | `#f8fafc`, `#e2e8f0`, inherited |
| `--doclang-kbd-bg`, `--doclang-kbd-border`, `--doclang-kbd-color` | `#f7f7f7`, `#ccc`, inherited |
| `--doclang-chart-bg` (browser-mode HTML only) | `white` |
| `--doclang-blockquote-bg`, `-color`, `-border`, `-footer-color`, `-link-color` | `#f7fafc`, `#4a5568`, `#3498db`, `#718096`, the browser's link colors |
| `--doclang-callout-<kind>-bg`, `-color`, `-border`, `-link-color` | each block's usual colors, the browser's link colors |
| `--doclang-element-title-color` (chart, diagram and map titles) | `#2d3748` |
| `--doclang-caption-color` (table and figure captions, unavailable-content notes) | `#718096` |
| `--doclang-code-tab-active-bg`, `-active-color`, `-accent` | `#1e1e1e`, `#fff`, `#3498db` |
| `--doclang-print-margin-bg` (PDF page margin) | not painted |
| `--doclang-table-link-color`, `--doclang-table-header-link-color` | the body link color |
| `--doclang-table-stripe-link-color` | the table's link color |
| `--doclang-<surface>-ink-<color>` | the document's status color (`--doclang-<color>-color`) |

`<kind>` is `info`, `warning`, `danger`, `success` or `tip`; a theme describes each special block with
`--doclang-alert-<kind>-bg`, `-border` and `-color`, `tip` included. `<surface>` is `table`,
`table-stripe`, `table-header`, `panel`, `blockquote`, `callout-<kind>` or `quiz`, and `<color>` is
`danger`, `info`, `success`, `warning` or `accent`. The CSS copies each of these into an internal
`--_doclang-ink-<color>` (and the table links into `--_doclang-table-link`), which is not part of
the theme contract: a theme variable whose name starts with `--_doclang-` is dropped with a
warning. doclang may also fill in these
contract variables for an external theme, under the same rules: `--doclang-danger-color`,
`--doclang-info-color`, `--doclang-success-color`, `--doclang-warning-color`,
`--doclang-accent-color`, `--doclang-kbd-color`, `--doclang-table-color`, `--doclang-code-inline-bg`,
`--doclang-code-inline-color`, `--doclang-code-bg`, `--doclang-code-color`,
`--doclang-page-surface-bg`,
`--doclang-table-stripe-bg`, `--doclang-table-hover-bg`, `--doclang-header-footer-bg`,
`--doclang-quiz-bg`, `--doclang-quiz-correct-bg`, `--doclang-quiz-correct-color`,
`--doclang-h2-color` to `--doclang-h4-color`, `--doclang-sidebar-bg`, `--doclang-toc-bg` and the
`--doclang-toc-*-color` text colors.

The new names are separate from `--doclang-link-color`, `--doclang-quote-*`, `--doclang-alert-*` and
`--doclang-page-bg` on purpose: the embedded themes define those with values that were never applied
to links, blockquotes, special blocks or the PDF margin, and reading them there would change how the
embedded themes look. The filled-in values are copies, not `var()` references, so what is checked
is exactly what is painted. The one exception is the code color, which may be
`var(--doclang-text-color)`. The viewer's dark mode replaces some of them with its own pairs; see
below.

**The viewer's dark mode** (the toggle, or `theme_mode: dark`) redefines contract variables on top
of the theme's: page, text, headings, `--doclang-link-color`, the status colors, and each surface
it repaints with its whole pair, measured at 4.5:1 or more: code blocks and inline code
(background and color), tables (background, text, stripes, hover, header and its rule),
blockquotes (no background, light text), keys (background, border and text), grid columns, quiz
and poll, the body, blockquote and table links, and the checkboxes. Before, it changed the code
backgrounds but not the code colors, and left tables, grid columns, quiz and poll light under light
text. Inside the surfaces it repaints (tables with their stripes and header, blockquotes, grid
columns, quiz and poll), the status colors go
back to the dark mode's own, whatever `--doclang-<surface>-ink-<color>` the theme sets or doclang
fills in. A quiz's correct answer keeps its light green pair. Special blocks keep their light
backgrounds, dark text and their own status colors, and
diagram, map and PlantUML panels keep their light background, since they are drawn with light
colors.

In PDF and `offline-*` HTML, Mermaid diagrams, maps and charts are inserted as images without a
panel around them: Mermaid follows the diagram colors of the theme, and charts and maps keep their
own light background. Their titles still follow `--doclang-element-title-color`.

**External themes that already exist change in HTML and PDF:**

- A **dark** theme gets dark tables, stripes, panels, keys, quiz, viewer sidebar and table of
  contents, readable headings and captions, its link color (or the light blue), its blockquote and
  special-block colors where defined, and a PDF margin in its page color. Before, several of these
  were white or light gray under light text.
- A **light** theme mostly keeps its look: tables, panels, keys, headings, captions and the
  sidebar do not change. What changes is what the theme asked for: blockquote and special-block
  backgrounds, text and borders where it defines `--doclang-quote-*` or `--doclang-alert-*`, the
  link color if it reads at 4.5:1 (a link color under 4.5:1 is ignored, so the links stay the
  browser's blue), and the PDF margin, painted with `--doclang-page-bg`. Besides that, a status
  color that falls under 4.5:1 on the page or inside a surface takes a darker shade of the same
  color; a key takes the theme's text color when a text it would inherit does not read on it (a
  table header with light text over a key); a table with its own stripes takes the theme's text
  color instead of inheriting it; a link in a table whose stripes do not let it read gets its own
  color; and the inline-code pink becomes the theme's text color when the theme sets no inline-code
  color.

Every theme variable goes into the page's CSS after a check, and a variable that fails it is dropped
with a warning. The check rejects a value that contains `{`, `}`, `<`, `>`, `;` or a line break, or
`/*` or `*/`; that leaves a string open (a quote with no closing quote of the same kind, so
`"O'Reilly Sans"` is fine); that leaves a parenthesis or bracket unclosed (`url(x`) or closes one
that was never opened; or that has a backslash before a quote or at the very end. Each of those
would break out of the declaration or swallow the variables after it. The check does not require a
color: any other CSS value passes as written, although only a value that parses as a color can
count as readable. doclang also refuses to copy a value with any backslash into the variables it
fills in.

#### DOCX

DOCX reads these:

| DOCX | Variables |
|------|-----------|
| Body font | `--doclang-font-main` (also the header and footer, at the PDF's 7.5pt) |
| Body size and line spacing | `--doclang-print-font-size` (`11pt`), `--doclang-line-height` (`1.7`) on the body size, as a minimum |
| Code font | `--doclang-code-font`, else `--doclang-font-code` |
| Headings h1 to h4 | `--doclang-font-heading` (else the body font); sizes `--doclang-h1-size` to `--doclang-h4-size` (`2.5em`, `2em`, `1.5em`, `1.2em` of the body); `--doclang-h1-color` to `--doclang-h4-color`; bold from `--doclang-h1-weight` to `--doclang-h4-weight` |
| Title | `--doclang-font-heading`, `--doclang-title-size` (`2.5em`), bold from `--doclang-title-weight` (its color is `--doclang-h1-color`) |
| Page margins | `--doclang-print-page-margin` (else `0.4in`, the PDF's), plus `--doclang-print-padding` (`15mm`) on the left and right; a padding in `em` is relative to the body size, `rem` to 12pt and `%` to the width inside the page margins, as in the print CSS |
| Table of contents | `--doclang-toc-title-color`, `--doclang-toc-link-color`, `--doclang-toc-subsection-color`; `--doclang-toc-break-after`: unset, DOCX starts the first section on a new page; `page`, `always`, `left`, `right`, `recto` or `verso` do too, and any other value (`auto`, `avoid`) keeps it on the same page, as in the PDF |
| Text, light text, links | `--doclang-text-color`, `--doclang-text-light`, `--doclang-link-color` |
| Code block | `--doclang-code-bg`, `--doclang-code-color` |
| Inline code | `--doclang-code-inline-color` |
| Table | `--doclang-table-header-bg`, `--doclang-table-header-color`, `--doclang-table-border`, `--doclang-table-stripe-bg`, `--doclang-table-header-rule` (else the border), `--doclang-table-bottom-rule` (the table's bottom border, as thick as the header rule; else the border; see below for the colors it takes) |
| Blockquote | `--doclang-blockquote-bg`, `-color`, `-border`, else `--doclang-quote-bg`, `-color`, `-border` |
| Special blocks | `--doclang-callout-<kind>-bg`, `-color`, `-border`, else `--doclang-alert-<kind>-bg`, `-color`, `-border` (`info`, `warning`, `danger`, `success`, `tip`) |

Rules, because these values end up in Word's XML:

- **Colors** must be `#rgb` or `#rrggbb`; anything else (`rgb()`, `var()`, names, gradients) is ignored.
- **Weights**: Word has only bold or not, and follows what the CSS does with the same value.
  `600` or more, `bold` and `bolder` are bold; less, `normal` and `lighter` are not; an empty or
  invalid value (`""`, `600px`) is not bold either, as the heading takes the body's 400 in CSS. A
  trailing `!important` is not part of the value (`900 !important` is bold). Where the CSS takes
  the fallback or works the value out (a value the CSS check rejects, any other `!`, a CSS-wide
  keyword such as `inherit` or `revert`, `var()`, `calc()` or any other function), DOCX takes the
  CSS fallback, which is bold (`700` for the title and h1, `600` for h2 to h4). Headings 5 and 6 have their own Word styles (Heading 5 and 6) with the format of h4 and follow its weight. A level
  without bold also loses the bold of Word's built-in heading style (Heading 1 to Heading 4), and
  the runs of a heading carry their bold explicitly (except the alternative text of an image that
  could not be inserted in a heading, which takes the style's); so with `--doclang-title-weight`
  under 600, the Heading 1 style has no bold even though the h1 headings keep theirs (the title
  and h1 share Heading 1).
- **Table bottom rule**: `--doclang-table-bottom-rule` goes through the same check as in CSS and
  then must be an opaque color: hex, a name, or one of the same color functions in the same forms
  (`hsv()` or `rgb(255 0 0 1)` give no rule in either format). A
  color with transparency (`transparent`, `rgba(..., 0.5)`), `currentColor` or a `var()` draws a
  rule in HTML and PDF but none in DOCX, which has no alpha and nothing to resolve them against.
- **Fonts**: the first usable family of the CSS stack. Generic families (`sans-serif`, `system-ui`,
  `ui-sans-serif`, `ui-serif`, `ui-monospace`, `ui-rounded`, `-apple-system`, ...) and emoji or symbol
  families (`Apple Color Emoji`, `Segoe UI Emoji`, `Segoe UI Symbol`, `Noto Color Emoji`, `Emoji`) are
  skipped, and so is any name that is not ASCII letters, digits, spaces and hyphens (1 to 64
  characters, so accented or CJK names are skipped too). `system-ui, 'Inter', sans-serif` gives
  `Inter`, `'游ゴシック体', YuGothic` gives `YuGothic`, and the default Tailwind stack gives
  `Segoe UI`. If no family qualifies, the font comes from `professional`.
- **DOCX is for white paper.** It does not paint the page background (Word does not print it by
  default), so text colors that would not read on white are ignored: body text, links and inline
  code need a WCAG contrast of at least 4.5:1 against `#ffffff`; light text and h1 to h4, at least
  3:1. A dark theme (light text, dark page) therefore comes out with the `professional` colors.
- **Pairs** resolve together: code block background and text, and table header background and text,
  must both be valid, defined and at least 4.5:1 against each other; otherwise both come from
  `professional`. A table stripe that leaves the body text under 4.5:1 is ignored too, and so is one that leaves the links under 4.5:1 when the theme defines an accepted `--doclang-link-color` (the fallback link color is not checked).
- Special blocks (`:::info`, `warning`, `danger`, `success`, `tip`) and blockquotes are a block
  with a bar on the left, the background and the text color of their kind: a one-column table,
  because Word draws a paragraph border without inner spacing. Lists, code and tables inside stay
  in the same block. A special block names its kind, since color alone does not: its title in bold
  on the first line or, without a title, the kind's label (`Advertencia`) in bold at the start of
  its first paragraph. Background and text resolve as a pair (4.5:1 between them, a missing
  background is white paper and `transparent` is no background), and a new background must also
  keep the document's links and inline code at 4.5:1; the bar needs 3:1 on white. A dark theme's
  dark blocks therefore come out with the `professional` ones. Inside a block, a heading, link or
  inline code color under 4.5:1 on its background takes the block's text color. `academic`,
  `technical` and `page-view` keep their bar colors; their label takes the same hue, darkened until
  it reads at 4.5:1 on the block. A short block (up to 6 paragraphs and 500 characters, with no
  table, code or image) does not split across pages; a longer one does. An empty blockquote draws
  nothing.

- **What stays on one page.** In Word, a data table with up to 10 rows or a list with up to 10 items
  (nested ones count) moves to the next page instead of splitting, if it takes up to a third of the
  page; in the default theme on A4, that is 8 one-line rows. A longer one splits. With four rows or
  items or more, it does not leave its first or its last one alone when the two that stay together
  are short. The last item of a list, and the first rows of a table, can still split between two of
  their own lines. The paragraph right before a figure stays with it, unless that paragraph is long
  (over a third of the page with its headings) or the two fill almost the whole page. The same goes
  for a last list item before a figure, or before a code block if the item ends in a colon; a list
  that stays on one page goes there whole with them, or without them if they do not fit. Code blocks
  of up to 20 lines do not split. These are Word's "keep with next" settings, so they can be changed
  in the document. The heights are estimated. Nothing of this applies
  inside a special block or a blockquote.

Sizes, line spacing, weights, margins and the heading font follow the CSS of the PDF: a variable
the theme does not define takes the CSS fallback shown above, so DOCX and PDF agree. Sizes in `em`
are relative to the body size, as in print. Line spacing is a minimum (Word's "at least"), so an
inline image or formula still fits. Each heading level, the title and code blocks keep their CSS
line height (1.2 to 1.35, 1.15 and 1.5). Other colors the theme does not define, or that are
ignored, come from `professional`. Page background, gradients and heading borders are not applied
in DOCX. A `::: details` block is neutral: bar and text in the text color, no background.

The table of contents lists the same levels as the PDF's (`toc.depth`, 3 by default), one
paragraph per entry in Word's TOC 1 to TOC 6 styles: indented 1.3em per level, the first level in
bold. In Word a page break separates it from the first section unless the theme sets
`--doclang-toc-break-after` to a value that does not force one (`auto`, `avoid`). This default is
Word-only: the PDF breaks after the table of contents only when the theme asks for it. The header and footer sit inside the page margins. The font table names every font the
document uses, with its family, pitch and an alternate name from its CSS stack, so Word can pick a
similar substitute; `--embed-fonts` also embeds them. Embedded themes keep their colors (except
`professional`, which has the approved palette) and take the same block structure.

### Parsing and linting

doclang runs the same linter and the same rule set as `slidelang` — `TABLE003`,
`CODEGROUP001`, `IMG001` and the rest all apply to `.doclang` source.

Two warnings are doclang's own. `INCLUDE001` is an `@include` line inside a code
block (a fence or a strict `CODE` body). That line is code: it stays as
written in every output and is not expanded, also when the path does not
exist. To include a file, write the `@include` outside the code block.
(`slidelang build` still expands an `@include` inside a code block.)
`INCLUDE002` is an included file that leaves a fence, a `:::code-group` or a
`$$` block open: an included file is a container, so the block ends where
that file ends and does not take in the lines after the `@include`. The
including document can no longer close it. The warning is on the `@include`
line and names the file and the line that opens the block; like any rule, the
lint policy can turn it off.

Findings in an `@include`d file carry that file (`file` in the `--report json`
findings, relative to the document's directory, and its own path in SARIF)
and the line in it, not the line of the expanded content.
`file` is meant to be joined to the directory of `document.path` lexically,
the way `path.Join` and SARIF URI resolution do. When the document was
reached through a symlinked directory it can start with `..` that crosses
that symlink: `document.path` `lnk/main.doclang` with `file`
`../inc/x.doclang` gives `lnk/../inc/x.doclang`, which a normalizing join
turns into `inc/x.doclang` but which fails if opened as written.

| Flag | Default | Notes |
|---|---|---|
| `--lint-only` | `false` | Run the linter and stop; generate nothing. |
| `--lint-config` | — | YAML lint policy (enable/disable rules, override severity by ID). Falls back to a `lint_policy:` block in the document's own frontmatter. |
| `--filter` | — | External binary that transforms the AST between parse and lint. Repeatable; communicates over JSON on stdin/stdout — see the [JSON/AST contract](https://ziradocs.com/docs/architecture/json-ast-contract/). |
| `--base-dir` | *(input file's dir)* | Directory relative image sources and `@include` paths resolve from. For building a temporary copy of a file (an editor buffer with unsaved changes, a generated file that `@include`s real ones): the input file is then only a carrier, so `--base-dir` also becomes the default of `--asset-root` and `--include-root`. It must exist, be a directory and sit inside `--asset-root`. A relative path resolves from the current directory, like `--asset-root` and `--include-root`. An explicit `--include-root` doesn't have to contain it: `@include` paths then resolve from the include root. Images are only read at build time for DOCX, PDF and `--render-mode offline-*` HTML; in the default `browser` mode HTML keeps each relative `src` as written, except images inside an `@include`d file, which are rewritten relative to `--base-dir`. |
| `--include-root` | *(`--base-dir`, else input file's dir)* | Directory `@include` paths resolve from and are confined to, at every nesting level (a nested `@include` resolves from this root, not from the file that contains it). Absolute paths and `..` escapes are rejected. Relative images *inside* an included file (block and inline `![alt](src)`) do resolve from that file's own directory, still confined to `--asset-root`; where the output keeps a relative `src` (browser and `offline-assets` HTML), it is rewritten relative to `--base-dir`, like an image written in the top-level file. |
| `--asset-root` | *(`--base-dir`, else input file's dir)* | Same confinement for local image sources. Relative sources resolve from `--base-dir` (by default, the input file's directory); the root only bounds what can be read (e.g. `--asset-root ..` allows `../shared/b.png`). |
| `--allow-remote-images` | off | Lets PDF and `--render-mode offline-*` HTML show `http(s)` images from the document. Off by default: those outputs are rendered on the machine that builds them, so a remote image in an untrusted document would make it fetch that URL. Without the flag such images are left as a marker with a warning, and the page's CSP only allows `data:` and same-origin images. Browser-mode HTML is unaffected (the reader's browser loads the image), and DOCX never downloads images. |
| `--fail-on-unavailable` | off | Exit with an error, and write no output, if anything would be left as a "not available" marker: an image that is missing, outside `--asset-root` or remote and not fetched, or a diagram, chart, map, equation or media item that could not be drawn (no Chromium, no network, a server error). The message lists each item with its line and type. A previous output with the same name is removed; with `--render-mode offline-assets` files already written under `assets/` stay. Browser-mode HTML resolves almost nothing at build time, so almost nothing can be missing there. A header logo that is missing or can't be used counts wherever an enabled header would draw it: DOCX, PDF and HTML page-view; the logo of `--house-style` doesn't count, it is only a warning. A map whose tiles mostly failed to download counts as not available. Not valid with `--format markdown`. |
| `--house-style` | — | PDF and DOCX only: JSON file with the page header, footer and cover of an organization, combined with the document's own. See [House style](#house-style). |
| `--max-size` | 10 MB | Input size cap. Also settable via `DOCLANG_MAX_SIZE`. |

### House style

`--house-style <file.json>` gives PDF and DOCX the page header, footer and cover of an organization
without editing the document. `--format html` and `markdown` reject it.

```json
{
  "header": {
    "logo": { "source": "logo.svg", "alt": "Example Inc.", "height": "10mm", "position": "left" },
    "text": { "left": "", "center": "", "right": "{{title}}" },
    "border": { "enabled": true, "color": "#CBD5E1", "width": "1px", "style": "solid", "position": "bottom" }
  },
  "footer": {
    "text": { "left": "", "center": "", "right": "" },
    "notice": "Confidential. Do not share outside Example Inc.",
    "page_numbers": { "enabled": true, "format": "Page {{current}} of {{total}}", "position": "right" },
    "border": { "enabled": true, "position": "top" }
  },
  "cover": {
    "page": "own",
    "eyebrow": "{{kind}}",
    "subtitle": "{{subtitle}}",
    "fields": [
      { "label": "Client", "value": "{{client}}" },
      { "label": "Date", "value": "{{date}}" }
    ],
    "summary": "{{summary}}",
    "border": { "enabled": true, "color": "#CBD5E1", "width": "1px", "style": "solid" }
  }
}
```

Every key is optional except `logo.source` inside a `logo`, and `label` and `value` in a field of
the [cover](#cover). The keys of `header` and `footer` mean the same as in the
`header:` and `footer:` front matter; `notice` exists only here. As there, `page_numbers` and
`border` need `"enabled": true` to be drawn. An unknown or repeated key, a value of the wrong
type or that isn't understood, and a file that can't be read or is over 64 KB are errors, and
nothing is written.

It is combined with what the document declares, section by section:

| Key | Rule |
|---|---|
| `logo`, `notice` | On every page, even if the document or the section declares another logo or `enabled: false`. |
| `text` | The document's three zones if it declares text in any of them; otherwise the organization's three. |
| `page_numbers` | The document's if it declares the key (`enabled: false` included); otherwise the organization's. |
| `border` | The document's if it declares the key; otherwise the organization's. |

- With `enabled: false` in the document, texts and page number are left out, and the border is
  drawn only if there is a logo or a notice for it. Only a written `enabled: false` does this:
  with a house style, a `header:` or `footer:` of the document without the key, also in
  `layout_defaults`, is an enabled one. Without a house style it is a disabled one, as always.
- A house style without a `logo` keeps the document's. Without `header` or `footer`, that part of
  the document is as it was.
- The `notice` is on the left of the footer; if a text or the page number is there, it goes on its
  own line below.
- The header and the footer are as wide as the text of the body, and in DOCX their three zones
  always share one row.
- There are at least 13pt between them and the body: a page margin without that room grows, one
  that has it stays.
- `{{title}}` in the organization's texts is the title of the output: `--title`, else the front
  matter's, else the first heading or the file name. It is not expanded again if it contains
  `{{...}}`. The document's other variables work too, and one the document doesn't define is
  printed as written.
- The JSON file can be anywhere, but `logo.source` follows the rules of the document's images: it
  is relative to the document (or `--base-dir`), not to the JSON file, and has to be inside
  `--asset-root`. If it can't be used there is a warning, also with `--fail-on-unavailable` (it
  isn't content of the document), and an enabled header of the document draws its own logo.
- A text of the organization, or its `notice`, that doesn't fit in 6 lines is cut, with a warning.
  The document's texts are cut only in PDF: in DOCX they are always complete.

#### Cover

`cover` draws, before the table of contents, `eyebrow`, the title, `subtitle`, a line (`border`), a
table with the `fields` (up to 20) and `summary`. Its page has the header and the footer of the
first section, with what `layout_defaults.title` says for it. The document gives the data in its front matter:

```yaml
title: Network renewal
date: January 12, 2027
variables:
  kind: Proposal
  client: Example Client
```

- **When there is one.** Only if the document gives a value, in its `variables:`, to at least one
  variable that the cover uses. `title`, `author`, `date` and `theme` don't count. Otherwise the
  output is the same as without the key, and a document without front matter never has a cover.
- **Missing data.** A text or a field that uses a variable without a value (missing, blank, a list
  or a map) is left out, with no warning: `Version {{version}}` too. One without variables is drawn
  whenever there is a cover.
- The texts are plain text: Markdown and HTML in them, or in the values, are printed as written, a
  value that contains `{{...}}` isn't expanded, and line breaks become spaces. In the file, double
  braces that aren't a variable, like `{{ client }}` or `{{client}`, are an error. `{{title}}` is the
  title of the document: `--title`, else the front matter's, else the first `#`. Without any of them
  it has no value; unlike in the header, the file name doesn't count.
- **Title.** The one the document has without a cover, and the same first `#` moves up. If there is
  content before that heading, the title is on the cover and the heading stays in its place.
  Without a `title:`, the cover uses the first `#`; the file name is never drawn.
- The line with the author and the date has only what the cover doesn't already say through
  `{{author}}` or `{{date}}`.
- **Page.** With `"page": "own"`, the default, the cover has a page of its own. With `"auto"` it
  has one only if the table of contents is on, even if no heading goes in it. If it is off
  (`toc: false` in the front matter, or `--toc=false`) the content follows below, on the same page,
  for short documents like a quote or a memo; a section with another header or footer still starts
  a new page.
- One list of `fields` can serve every kind of document: each one draws only those it has data for.

### Interactive elements

Diagrams (Mermaid, PlantUML), charts (Chart.js) and maps (Leaflet) are controlled by
`--render-mode`:

- `browser` (default) — reference CDNs and render client-side. Small files, needs internet.
- `offline-assets` — rasterize at build time into an assets folder. Portable.
- `offline-inline` — same, embedded in the HTML. One self-contained file, larger.

Related flags: `--chromium-path`, `--install-chromium`, `--image-format png|webp`,
`--webp-quality`, `--plantuml-server`, `--plantuml-format svg|png`.

The offline modes render at build time, so the build itself still reaches the diagram
and map tile servers: PlantUML goes to `--plantuml-server` (default `www.plantuml.com`) or,
with `--diagram-backend kroki`, to `--kroki-server`, in HTML, PDF and DOCX alike; maps
download tiles from OpenStreetMap (ArcGIS World Imagery for satellite maps).

| Flag | Default | Notes |
|---|---|---|
| `--tile-server` | — | Tile URL template for maps drawn at build time (DOCX, PDF, `offline-*` HTML), e.g. `https://tiles.example.com/{z}/{x}/{y}.png`; `{s}` expands to the `a`, `b`, `c` subdomains. Replaces OpenStreetMap and the satellite provider. Browser-mode HTML maps are unaffected. |
| `--tile-user-agent` | — | `User-Agent` for the requests to `--tile-server`. |
| `--tile-attribution` | — | Credit drawn in the corner of maps whose tiles come from `--tile-server` (plain text, up to 200 bytes). Without it those maps carry no credit; the default providers keep their own. |
| `--no-network` | off | Contact no diagram or tile server while building: PlantUML, Mermaid through Kroki and maps are left as a "not available" marker instead of being fetched. Charts, equations and Mermaid through Chromium are drawn locally, and Chromium, when needed, starts with no network access (no name resolution, no outbound connection, no component updates). Cannot be combined with `--allow-remote-images`, `--install-chromium` or `--tile-server`. |

Note that a single binary is enough for HTML and Markdown, but PDF, DOCX and the offline
modes reach for headless Chromium — `--install-chromium` fetches a pinned build if you
don't have one.

PDF, DOCX and the offline modes don't need network access for Mermaid, charts or math:
the binary carries its own copies of mermaid 10.9.6, Chart.js 4.5.1 (plus the treemap
plugin) and MathJax 4.1.3, the same builds browser mode loads from the CDN. Math also
accepts a fenced ` ```math ` (or `~~~math`) block, besides `<<math>>` and `$$`;
`doclang fmt` rewrites it as `<<math>>`. The TeX extensions that
need a font of their own besides mhchem (`\require{bbm}`, `bboldx`, `dsfont`) are not
embedded and still need network; without it they fail with a warning. As with the CDN,
`numcases` needs `\require{cases}` and `\rowcolor` needs `\require{colortbl}` in the
formula; the rest load on their own. `doclang licenses`
prints the license and third-party notices of everything the binary embeds. Every Chromium capture
has a deadline (30 s per capture of a chart, diagram or equation, 5 min to print the
PDF), so a resource that can't load ends in a warning instead of a hung build.

Maps still need the tile servers (and Leaflet from unpkg.com), and PlantUML its server.
Without network a map is left out with a warning: in under a second when connections are
refused, and at most after a 5 s probe plus the map's deadline (15 s, 20 s from zoom 7,
60 s from zoom 11) when they hang.

When a map, chart, diagram or equation can't be rendered, or a local image is missing or
outside `--asset-root`, HTML and PDF show a box with a short note in the document's
language ("Mapa no disponible", "Image not available", with the image's alt text) instead
of a broken-image icon or the internal error; the detail goes to the warning. SVG images
reach DOCX rasterized to PNG with Chromium, at the size the SVG declares
(`width`/`height`, else its `viewBox`); without Chromium they are left as a marker with a
warning.

## MCP server

`doclang mcp` speaks MCP over stdio and exposes five tools. Four work in memory and never
touch the disk: `lint`, `get_ast`, `list_themes` and `preview`. Its `lint` applies the
resolved lint policy, so it reports the same diagnostics `--lint-only` would.

The fifth, `export`, writes DOCX, PDF or HTML for a file on disk with the same pipeline as
`doclang build`: `@include` expansion, parsing, the document lint and the generator.

```json
{ "command": "doclang", "args": ["mcp", "--root", "/path/to/docs"] }
```

`--default-lang` (same values and rules as `build --default-lang`) sets the language of
documents that declare no `lang:` for `get_ast` (the `\ref` text), `preview` and `export`.
It is a server option, not a tool input: whoever starts the server knows the user's language
(an editor passes its interface language), and every tool then agrees on it.

`--default-page-size` (same values and rules as `build --default-page-size`) sets the paper
size of the PDF and DOCX files `export` writes for documents that declare no page size. It is
a server option too; `preview` and the other tools are unaffected.

With `--update-fields-on-open=false`, DOCX exports leave the table of contents and footer
page number fields unmarked for update on open. The footer still numbers the pages.
The table of contents shows headings without page numbers until you update the field
in Word. The default (`true`) marks these fields for update, as in `doclang build`.
The flag applies only to DOCX exports.

| Input | |
|---|---|
| `path` | `.md`, `.markdown` or `.doclang` file, relative to the root or absolute inside it |
| `format` | `docx`, `pdf` or `html` |
| `theme` | optional, a name from `list_themes` |
| `output` | optional; defaults to the input path with the format's extension. Its directory must exist and its extension must match `format` |
| `overwrite` | optional, default `false`: an existing file is never replaced unless it is `true` |
| `toc` | optional; without it the front matter decides, as in `build` |
| `title` | optional, like `build --title`: the document title, whatever the source declares, on the same surfaces. Left out, the source's title stays; an empty or invisible-only value, or one over 500 characters, is an error |
| `baseDir` | optional, like `build --base-dir`: the directory relative images and `@include` paths resolve from, inside the root. Defaults to the input file's directory. HTML export uses `browser` mode: it reads no image and keeps each relative `src` as written, except images inside an `@include`d file, which are rewritten relative to `baseDir` |
| `includeRoot` | optional, like `build --include-root`. Defaults to `baseDir` |
| `allowRemoteImages` | optional, like `build --allow-remote-images`; default `false`, so a PDF export leaves the document's `http(s)` images as a marker with a warning instead of fetching them. The client sets it, so it only takes effect when the server was started with `doclang mcp --allow-remote-images`; otherwise it is ignored with a warning in the diagnostics |

The result is `{outputPath, format, bytes, diagnostics}`, with `outputPath` relative to the
root. Lint errors come back as an error result carrying the diagnostics, as in `lint`.

- **Root.** `--root` (default: the current directory) is resolved once at startup. The
  input, the output, `@include` files and local images all have to stay inside it, also
  after resolving symlinks.
- **Chromium.** PDF always needs Chromium, and so does DOCX with mermaid diagrams, math,
  local SVG images or charts that can't be drawn natively. If it's needed and missing, `export` fails with an
  error that names what needs it. It never downloads anything: install Chrome, Chromium or
  Edge, or run `doclang build --install-chromium` once from a terminal. `--chromium-path`
  points the server at a specific binary.
- **Network.** HTML uses `build`'s default `browser` mode, so diagrams, charts and math
  load their scripts from a CDN when the page is opened. DOCX and PDF render Mermaid,
  charts and math without network. While exporting, the same hosts as `build` are
  contacted: PlantUML diagrams go to the public `plantuml.com` server, and map tiles come
  from OpenStreetMap or ArcGIS.
- **Limits.** Two exports at a time; a third concurrent call gets a "server busy" error
  instead of waiting. Three minutes per export, and the input size cap of `build`
  (10 MB, or `DOCLANG_MAX_SIZE`). The document is written to a temporary file and moved
  into place at the end, so a failed, cancelled or timed-out export never leaves a
  partial file at the output path. The temporary file is removed when the export
  finishes, or when the server shuts down, but not if the process is killed.

## Development

`doclang` depends on `core` through a `replace` directive, so a checkout with both
directories side by side picks up local `core` changes with no extra step. There is no
`go.work`, and `go build ./...` at the repo root fails by design — `cd` into the module
first. See [`CONTRIBUTING.md`](../CONTRIBUTING.md).

```bash
cd doclang
go build ./... && go vet ./... && go test ./...
```

DOCX output depends on a personal fork of `docxgo`; the rationale and what diverges from
upstream are documented in the fork itself: [github.com/mmonterroca/docxgo](https://github.com/mmonterroca/docxgo).

## License

Apache-2.0 — see [LICENSE](../LICENSE) at the repository root.
