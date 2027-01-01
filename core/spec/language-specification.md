# SlideLang Language Specification

This document provides the formal technical specification for the SlideLang Domain-Specific Language (DSL) syntax. It is part of [Spec v0.1](README.md); for the exact, versioned shape of the AST that this syntax parses into, see the [JSON/AST contract](https://ziradocs.com/docs/architecture/json-ast-contract/) and [`schema/ast.schema.json`](../../schema/ast.schema.json) — the TypeScript interfaces below are illustrative of the AST's general shape, not the authoritative reference.

## Language Overview

SlideLang is a presentation markup language that supports two syntax modes:
- **Strict Mode**: Keyword-driven, structured syntax
- **Flex Mode**: Markdown-extended syntax with embedded elements

### Explicit node identities (AST schema 2.14.0)

In either mode, a standalone `<!-- node-id: Name -->` line attaches `Name` to
the AST node beginning on the next nonblank line. The annotation may precede
a slide, section, heading, or typed element, including a typed nested element.
It does not attach to frontmatter, delimiters, or text inside code/diagrams.
The name is case sensitive, document-wide unique, 1–128 ASCII characters,
starts with a letter, and then uses letters, digits, `.`, `_`, or `-`.

`nodeId` is an optional editorial identity and does not replace the existing
`id`/`label` fields used for cross references or HTML anchors. A duplicate
node needs a fresh explicit ID. Invalid, duplicate, orphan, or ambiguous
annotations are errors. No ID is generated from content or source position.
See [the identity contract](../../docs/portable-node-identities.md).

### AST capabilities

Extensions to the JSON AST are versioned by capability. A document declares
exactly the capabilities it uses, and its `schemaVersion` is the version of
the newest one; a document that uses none stays at 2.14.0. Whether the author
has to opt in follows one rule:

- **New syntax infers its capability.** Syntax that did not exist before
  (`tableRows:`, `poster=`/`caption=` on media, a filename on `CODE`,
  `results:`/`responses:` on quiz and poll) cannot change the meaning of an
  existing document, so using it is the opt-in: `table-rows-v1`,
  `media-figure-v1`, `code-filename-v1` and `quiz-poll-results-v1` are never
  written in frontmatter, and declaring them there is an error.
- **Changing the meaning of existing syntax needs an explicit opt-in.** When the
  same source would produce a different AST (typed child list types, typed
  headings), the author declares it with `ast_capabilities` in frontmatter:
  `nested-list-types-v1` and `typed-headings-v1`. Without the declaration the
  source keeps its previous meaning. `hard-breaks-v1` is one of these: it makes
  the `<br>` of a slide's paragraph or list item a line break (see
  [Hard line breaks (presentations)](#hard-line-breaks-presentations)).

## 📋 **Formal Grammar**

### Common Elements

All SlideLang documents begin with optional YAML frontmatter:

```ebnf
presentation ::= frontmatter? slide+
frontmatter  ::= "---" yaml_content "---"
```

#### Line endings

A source, presentation or document, in any mode, may end its lines with LF,
CRLF or a mix of both, and so may a file it `@include`s. A line ends at `\n`,
and the run of `\r` that ends at that `\n`, or at the end of the file, is
part of the line ending, not of the line: a CRLF source reads like its LF
version, with the same AST, the same positions (line and column) and the same
diagnostics. That holds for what is read verbatim too: the content of a code
block (a fence or a `CODE`), of each block of a `:::code-group`, of a
`<<mermaid>>` or `<<plantuml>>` diagram, of a formula (`$$`, `~~~math` or
`<<math>>`, with or without `math-source-v1`), the text of an untyped column
and presenter notes. `fmt` writes LF.

A UTF-8 byte order mark (U+FEFF) at the very start of a source, presentation or
document, or of a file it `@include`s, is not part of the text, and neither is a
run of them (a tool that adds its own to a file that had one leaves two): the source
reads like its version without it, with the same AST, positions and
diagnostics, so the `---` that follows it opens the frontmatter. A U+FEFF
anywhere else is text. `fmt` (in both CLIs) writes the source without it, so
`fmt --check` reports a source that starts with one as not canonical. A
presentation still needs its `---` on the first line; a document may have
blank lines before it.

A `\r` in the middle of a line is not a line ending and stays in its line: a
file that uses only `\r` is a single line (without the `\r` at its end), so
its front matter is not recognized.

**This is a behavior change.** Up to v2.62.0, in a CRLF source each line with
text kept its `\r` in the AST in a code block, a `:::code-group`, a mermaid
diagram, the text of an untyped column and, with `math-source-v1`, a
formula, in a presentation and in a flex document (a strict document did not
compile with CRLF). The `\r` reached the `<pre>` of the HTML and, as `&#xD;`,
the end of each line of code in the DOCX. Now the content is the one of the
LF source. A `<<plantuml>>` diagram, a formula without `math-source-v1` and
presenter notes already dropped it. Only sources with CRLF line endings
change, and sources that end in `\r` (next paragraph). A line with more than
one `\r` before its `\n` (`x\r\r\n`) loses all of them, so that `fmt`, which
writes LF, reads back what it wrote.

**This is a behavior change.** A source that ends in one or more `\r` with no
`\n` after them, also one that otherwise uses only LF, loses them, as in
CommonMark. Up to v2.62.0 they stayed at the end of the last line: in a
block read verbatim they were part of its content, and `fmt` wrote them with
it: before the `\n` it adds after that line (a `<<mermaid>>`, an untyped
column, a `:::code-group`, a fence), or as the last characters of the file
(a `CODE`). Now that content is the one of the source without them, and `fmt`
does not write them. A source that does not end in `\r` does not change.

#### Frontmatter Schema
```yaml
mode: "strict" | "flex" | "flex-full" | "auto"  # "flex-ai" is a deprecated alias for "flex-full"
title: string
author: string  
date: string
theme: string
lang: string  # BCP 47 language tag (e.g. "es", "en-US", "zh-Hans-CN"); no top-level default
numbering: boolean  # DocLang only; see below — no top-level default
variables: object
watermark: string | object  # repeating overlay, both CLIs — see llm-kit/reference/frontmatter.md
```

`lang` declares the document's *default* language. A passage in a different language can be
marked inline, in flex-mode prose, with a pandoc-style span: `[texto]{lang=xx}` (e.g.
`[bonjour]{lang=fr}` renders `<span lang="fr">bonjour</span>`). `xx` must be a well-formed
BCP 47 tag (`core/a11y.IsValidLangTag`); a malformed tag degrades to literal text rather than
emitting an invalid attribute. See `core/renderer.InlineLangSpanPattern` for the implementation
and `core/ast.LangRun` for how a marked passage is exposed on the AST — as of SchemaVersion 2.4.0,
`langRuns` is populated on `TextElement`, `PointItem`, `ChecklistItem`, `QuoteElement.Content`,
`SpecialBlockElement.Content`, `GridElement.Content`, and `ColumnElement.Content`.

`numbering` (as of SchemaVersion 2.5.0, `ast.FrontMatterNode.Numbering`) is a tri-state
override for DocLang's section auto-numbering: `true`/`false` for an explicit opinion, or
the key omitted entirely for "no opinion," which is distinct from `false` — `doclang build`'s
`--numbering`/`--numbering=false` CLI flag wins over either. It has no effect on `.slidelang`
output; section numbering is a DocLang-only concept. The first level-1 heading is numbered
only when the frontmatter declares a different `title:` and another level-1 section follows;
otherwise it is the document's title and does not count. The frontmatter parser also accepts a
legacy map form (`numbering:\n  enabled: true`) for backward compatibility with older
`doclang init` templates — see `llm-kit/reference/frontmatter.md` for the full resolution
order and both accepted shapes.

### Strict Mode Grammar

```ebnf
presentation ::= frontmatter? slide+
slide        ::= slide_type property* element*
slide_type   ::= "SLIDE" identifier
property     ::= identifier ":" value
element      ::= text_element | points_element | checklist_element |
                 quote_element | image_element | code_element | table_element |
                 heading_element | directive_element | special_block |
                 embedded_element

text_element      ::= "TEXT" (":"? line_text)? (INDENT content_lines DEDENT)?
heading_element   ::= "SECTION" quoted_string NEWLINE
                      (INDENT heading_property+ DEDENT)?
heading_property  ::= "level" ":" ("3" | "4" | "5" | "6") | "id" ":" identifier
points_element    ::= "POINTS" INDENT point_item+ DEDENT
point_item        ::= ("-" | "*" | "+" | DIGIT+ ".") text_content NEWLINE
checklist_element ::= "CHECKLIST" INDENT checklist_item+ DEDENT
checklist_item     ::= ("-" | "*" | "+")? "[" ("x" | "X" | " ") "]" text_content NEWLINE
image_element     ::= "IMAGE" INDENT property+ DEDENT
quote_element     ::= "QUOTE" (":"? line_text)? (INDENT quote_line (BLANK* quote_line)*
                      ("AUTHOR:" text)? ("SOURCE:" text)? DEDENT)?
code_element      ::= "CODE" "{verbatim}"? (language (filename | info)?)? INDENT code_content DEDENT
table_element     ::= "TABLE" INDENT table_data DEDENT

directive_element ::= "@" directive_name ":" directive_value
special_block     ::= ":::" block_type ("{" attributes "}")? title? NEWLINE block_content ":::"
embedded_element  ::= "<<" element_type (":" element_subtype)? ">>"
                      NEWLINE element_data element_terminator
element_terminator ::= "<<end>>" | block_boundary | EOF
block_boundary    ::= ("SLIDE" | "SECTION") (" " | TAB | NEWLINE)   (* at column 0 *)
                    | slide_line                                    (* presentations *)

identifier ::= LETTER (LETTER | DIGIT | "_")*
value      ::= STRING | NUMBER | BOOLEAN
```

In a strict `SLIDE`, `heading_json:`, `title_json:`, `subtitle_json:`,
`kicker_json:` and `logo_json:` are explicit JSON-string forms of the
corresponding properties. For example, `title_json: "A \"short\" quote: \"yes\""`
reads as `A "short" quote: "yes"`. The value is one complete JSON string on
the property line, with valid Unicode and no decoded CR or LF. It goes into the
same AST field and follows the usual inline rendering rules. When using a JSON
form, declare its field only once, including any equivalent legacy spelling.
The legacy property forms keep their existing interpretation of backslashes.
`fmt` uses the JSON form for a value containing a literal double quote or a
control character below U+0020. The JSON property names apply only to strict
SlideLang slide properties.

A `block_boundary` is a line that opens the next slide or section: `SLIDE` or
`SECTION` at column 0 followed by the end of the line, a space or a tab, in
both dialects. In a presentation a `slide_line` is one too: any line that the
slide separator reads as a `SLIDE`, that is, one that is not indented two
spaces or more and whose first word, split at any Unicode space (a no-break
space, an em space, VT and FF included), is `SLIDE` (` SLIDE content`,
`<tab>SLIDE content`, `SLIDE<no-break space>content`). An indented `SECTION`
is not a boundary (a document rejects it with an error), and neither is a
word that only starts with the keyword (`SLIDEfoo`). A block boundary ends the
element before it without being consumed, and the next slide or section
starts there.

The exception is a body that has an end of its own and reaches it. In it a
`slide_line` is content, and only the column-0 form ends the element, as it
always did. Those bodies are the literal ones, a `CODE` or `CODE{verbatim}`
(every line indented deeper than the `CODE` line, see below) and a
`<<mermaid>>` (up to its `<<end>>` or, by convention, its indentation), and
the ones with a closer, when the closer is there: a `<<math>>`, `<<chart>>`,
`<<grid>>`, `<<quiz>>`, `<<poll>>` or `<<metric>>` with its `<<end>>`, a
`<<plantuml>>` with its `@enduml`, and a `:::` block or `:::code-group` with
its `:::`. A Go constant written by gofmt (`<tab><tab>SLIDE TokenType = iota`)
inside a `CODE` or a code fence, or a `SLIDE -> API: render` participant inside
a `<<plantuml>>`, is part of the diagram or the code. One of those elements
that does not reach its closer ends at the `slide_line`, like any other: a
`<<plantuml>>` without `@enduml` too, so a `<tab>SLIDE -> API: render` line in
it opens a slide.

A closer after a `slide_line` belongs to the element above only if no element
opened after that line reaches it. Read as the slide the `slide_line` opens, a
`<<chart>>` with its `<<end>>` after an unclosed `<<math>>` or `<<grid>>`, the
next `<<plantuml>>` with its `@enduml`, or a block with its `:::` after an
unclosed `:::code-group`, owns that closer, so the element above ends at the
`slide_line` and the slide below is read as it would be after a `SLIDE` at
column 0. Only an element whose own closer is of the same kind can own it: a
`:::` belongs to a `:::` block or a `:::code-group`, and an `<<end>>`, a
`<</x>>` or an `@enduml` to one of the `<<…>>` elements. The element must be in
the body of that slide (indented two spaces) and not inside a code fence that
closes before it (its first fence line is a bare ```` ``` ````), and a
`slide_line` inside a nested element that closes before the closer (the Go of
gofmt in a `:::code-group`, a `<<mermaid>>` with its `<<end>>`) belongs to that
element and opens nothing. An element that opens after the `slide_line` and
closes before the closer above (a `:::tip` inside a `:::note`, a `<<chart>>`
inside a `:::note{typed}`) leaves that closer to the element above, and so does
a `CODE` or a `<<mermaid>>` that ends by indentation, which has no closer. So
slidelang written in a fence of a `:::code-group`, with a `<tab>SLIDE content`
line and a `<<math>>` or a `:::tip` below it, is code. Up to v2.63.0 the
element above took the closer of the slide below and kept that slide inside
it, with no diagnostic.

Up to v2.62.0 only the column-0 form ended an element; a `slide_line` started
the next slide only when no element took it first. A `QUOTE`, an `@notes`, an
unclosed `:::` block and an unclosed `<<plantuml>>` or `<<math>>` took any form
of it; a `TEXT`, an unclosed `<<metric>>`, `<<quiz>>` or `<<poll>>` took one
indented with a tab; and a `TEXT`, `POINTS`, `CHECKLIST`, `IMAGE` or `TABLE`
with nothing below it took one indented with a space or a tab. The slide below
was lost with no diagnostic, and after a `TEXT` its `title:` replaced the one
of the slide above. Now each of them ends there. A `CODE` or a `<<mermaid>>`
still takes a `slide_line` indented deeper than it as content, so the slide
that line meant to open does not start, and the `title:` below it replaces
the one of the slide above: write the `SLIDE` line at column 0.

In a `TABLE` block (strict, and the same block in flex), `rows:` takes its
rows on the lines below it, one `[…]` array per line, or, on its own line, a
nested array:
`rows: [["a", "b"], ["c", "d"]]`. In the nested form every cell is in double
quotes with no other quote inside, or has no quotes, so the cut between rows
never depends on where a quote closes. A value that does not read that way
(single quotes, an unquoted cell that starts or ends with an apostrophe
such as `'90s`, stray quotes, text between rows or after the array other
than a `#` comment) gives no rows and the `TABLE007` warning. An empty row
(`rows: [[]]`) counts as no row. If a row of the nested array does not have
as many cells as the headers (or, without headers, as its first row), the
array gives no rows and the `TABLE007` warning names that row; the rows
below `rows:` are read as usual. Any other value on the
`rows:` line (`[]`, a comment) is ignored, as before, and the rows below are
read.

A row below `rows:` is a line that starts with `[`, indented more than
`rows:`, and every row of the block is indented like the first one. Up to
v2.58.0 a row was read only when it started exactly six spaces from the
beginning of the line, and the first row that did not start there ended the
block. Those rows are still read the same way, also when `rows:` itself is
six spaces in or more. A row that v2.58.0 did not read (at another indentation, or after a
row that cut the block) is read only when it fits the table: one cell per
header, no cells, or a table without headers. Otherwise it is skipped with a
`TABLE008` warning that quotes it, as before, so that no document that built
stops building (a row with more cells than the header is `TABLE003`, an
error). A row indented differently from the first row of its block is
skipped with `TABLE008`. In a typed grid column the rows are measured after
the column's own indentation is removed.

The nested array can also span several lines: `rows: [` alone on its line,
one row per line below it, and a `]` on its own line or at the end of the
last row (`["c", "d"]]`); or the first rows on the `rows:` line
(`rows: [["a", "b"],`) and the rest below. The rows below follow the rules
of the previous paragraph, and the rows on the `rows:` line the rules of the
nested form. The `]` that closes the array is syntax, not part of the last
cell: up to v2.58.0 the last cell kept it (`d"]`), and the rows on the
`rows:` line were ignored with `TABLE007`.

A row of a `cells:` block with no cells (`- []`) in a table with no columns
is an empty row (`[]`) in the AST, like a bare `|` row of a pipe table or a
`[]` row below `rows:`; up to v2.58.0 it was `null`.

With frontmatter `ast_capabilities: [nested-list-types-v1]`, a `point_item`
may own an indented list of child `point_item`s at any depth. Each child
list has one marker type, ordered or unordered. The AST records that type on
its parent as `subListType`; mixed ordered/unordered siblings in one list are
diagnosed. `1)` is an ordered marker like `1.` here too (and with
`list-start-v1`); in flex a change of delimiter between outer items starts a
new list. See [portable nested list types](../../docs/portable-nested-list-types.md).

Without that declaration a nested list keeps the depth the author wrote, at
any depth, in `subPoints` (and `CHECKLIST` items in `subItems`). In flex the
rule is CommonMark's: an item is the child of the item above it only when its
marker starts at or past that item's content column (the column after the
marker and its space: 2 under `- `, 3 under `1. `); otherwise it is a sibling
or returns to an outer level, so a one-space "staircase" is a flat list. Tabs
advance to the next multiple of 4 columns. A line without a marker continues
the item when it is indented to that column or, right after the item's text,
at any indentation (lazy continuation); a line that starts another block (a
chart, `$$`, a fence, a heading, `---`, a table, a quote...) never does. Inside
an item's text a nested ordered list starting at a number other than 1 is
text, as at paragraph level. `1)` is an
ordered marker like `1.`, and a change of delimiter starts a new list. In
strict, whose grammar is indentation-based, any item indented deeper than the
item above it is its child, as it always was. In a flex paragraph, a line
starting with a number other than 1 (`1998. It grew`) does not start a list. The JSON keeps the legacy shape: `subPoints`/`subItems` were
already recursive in the schema, no `subListType`, `start` or `subListStart` is
written, and the document stays at schema 2.14.0 with no capability. The kind of
each sublist (bullets or numbers), the marker of each item and the number the
author wrote before an ordered item are kept in memory only. Core HTML uses
them: each sublist is drawn as `<ol>` or `<ul>` from its own marker, a change of
marker between siblings starts a new list, and an ordered list starts where the
author started it (`<ol start="3">`). An AST read back from JSON has none of
that: a sublist takes the kind of its parent and numbering starts at 1.
`slidelang fmt` and `doclang fmt` write each item with the marker and starting
number the author used, so the output builds to the same AST.

A checklist item indented less than the first one is its sibling, in documents
and in presentations; up to v2.76.0 its text was lost. In a DocLang document the
same holds for any list, as in CommonMark; in a presentation a less indented
bullet or number ends the list and starts another one.

In a DocLang document a task (`- [ ] text`, `- [x] text`) is an item of a bullet
list, as in GFM: it may be mixed with plain bullets, nest at any depth and
continue on the next line. The AST has no list that holds both, so a mixed list
is written as consecutive elements that keep the order: each run of items that
hold only tasks, at every depth, is a `checklist`, and each run of the others is
a `points`. A task under a plain bullet or under a number, or a task with plain
items under it, stays in the `points` list, with its box as text at the start of
`content` (`[ ] text`); core HTML draws that box, and a consumer of the JSON AST
sees the text. `- [x](url)` and `- [x][ref]` are items with a link, not tasks.
`doclang fmt` writes the runs of a mixed list together, as the author did. A strict
`POINTS` of a document reads its tasks the same way. In a
presentation, a list that starts with a task holds only tasks and one that starts
with a bullet holds no box, as before.

One blank line between two items does not end a list, and two do. (CommonMark
keeps one list however many there are.) `doclang fmt` relies on it: it leaves
two blank lines between two consecutive lists that would otherwise read back as
one.

Inside a quote (`>` in flex, `QUOTE` in strict) and inside a `:::` block, a list
item keeps, in `content`, the indentation it has beyond the first line of the
body, so the nesting survives in the AST; prose lines are trimmed as before.
Core HTML renders those lists nested, outside any `<p>`.

In the prose of a `:::` block (its `content`, or the prose between its
`elements`), a blank line between two lines of text separates paragraphs, as
in Markdown. Core HTML writes each paragraph in its own `<p>` when there is
more than one; a body with a single paragraph keeps its prose without `<p>`, as
before, and a list between two lines of text does not by itself make them two
paragraphs. A blank line inside a code fence (three or more backticks or
tildes, which a strict block without `typed` keeps as prose) does not separate
paragraphs: the fence stays whole in one paragraph. DOCX writes them as separate paragraphs. With
`InlineHTMLOptions.BlockProse`, which DocLang uses, the `contentHTML` of the
block and of each text element between its `elements` is that same core HTML:
numbered and nested lists, and the paragraphs. Off, the default and what
SlideLang uses, those `contentHTML` fields are the one-paragraph inline
Markdown that the SlideLang slide template draws: a numbered list stays as
lines joined with `<br>`, a nested list is flat and paragraphs are joined.

**Code fences (flex).** One rule decides where every flex fence opens and
closes, the same for a code block, a code-group tab and a ```` ```mermaid ````,
```` ```plantuml ````, ```` ```chart ```` or ```` ```map ```` fence, and for
the prepasses and the normalizer that need to know what is code:

- A line of three or more backticks, or three or more tildes, opens a fence.
  The info string (the language, a filename, a `[label]`) is what follows all
  the fence characters: ```` ````python ```` is `python`.
- As in CommonMark, the fence closes on a line of only its own character, at
  least as many as the opening: a fence of four backticks does not close on
  ```` ``` ````, so it can hold a fence of three, and a fence of three closes
  on ```` ``` ```` or on ```` ```` ````.
- A backtick fence with no such line closes on the first line that is exactly
  ```` ``` ````, as before, or runs to the end. A tilde fence with no closing
  line is not a fence: its line is text, as before. A tilde fence that closes
  interrupts a paragraph, as a backtick fence does.
- A short close: inside the fence, an opening with an info string (a
  ```` ```js ```` inside a ```` ````md ````) is an inner fence. The first line
  of only the fence character that is not the close of such an inner fence
  closes the outer fence (a stray ```` ``` ```` inside a ```` ```` ````): the
  author closed a four-backtick fence with three, and the closing line further
  down belongs to another fence, with or without an info string. So
  ```` ```` ````, `a`, ```` ``` ````, `---`, `## Two`, ```` ``` ````, `b`,
  ```` ``` ````, `---`, `## Three`, ```` ```` ````, `c`, ```` ```` ```` is three
  slides with the code blocks `a`, `b` and `c`, as before. The exception is a
  line that starts inner fences without an info string that, read one after
  another, end right at the closing line (```` ```` ````, ```` ``` ````, `x`,
  ```` ``` ````, ```` ```` ```` is a fence of four that holds a fence of three,
  as in CommonMark). A line of only the character whose own close comes after
  an opening with an info string at least as long as the line is not read as
  an inner fence: in
  ```` ```` ````, `a`, ```` ``` ````, `t`, ```` ```python ````, `b`,
  ```` ``` ````, … , ```` ```` ```` the four-backtick fence is `a`. An opening
  with an info string that does not close before the closing line is content
  of the outer fence, as in CommonMark.
- A backtick fence that its author left open after a complete inner block
  closes on the fallback, the first line that is exactly ```` ``` ````, as
  before, when it runs into another slide or section and its CommonMark
  closing line belongs to another fence. It runs into another slide or
  section when a line between that ```` ``` ```` and the closing line is `---`
  or a heading (`#`, `##`, … followed by a space). Its closing line belongs to
  another fence when, between that ```` ``` ```` and the closing line, there
  is an opening with an info string at least as long as the fence (the closing line
  is its close), or when, reading the fences that follow one after another,
  closing on the CommonMark line leaves one of them open and closing on the
  ```` ``` ```` leaves none, or leaves one only further down. So
  ```` ````markdown ````, ```` ```python ````, `print(1)`, ```` ``` ````,
  `---`, `## Two`, … , `## Three`, ```` ```` ````, `b`, ```` ```` ```` is
  three slides: the four-backtick fence holds the Python block, and `b` is the
  code of the third slide. A well-formed fence of four that holds Markdown
  with ```` ``` ```` inside still reads as in CommonMark when no slide or
  section ends inside it after that ```` ``` ````, or when what follows
  closes.
- `~~~math` and ```` ```math ```` are math fences, read by their own rule (see
  Math).

**This is a behavior change.** Up to v2.63.0 a fence closed on the first line
that was exactly ```` ``` ````, whatever its opening: a ```` ````python ````
fence closed on its ```` ```` ```` only by luck and otherwise took the rest of
the document; a fence of four that held a ```` ``` ```` closed there, and its
```` ```` ```` opened another fence; its language kept the extra backtick
(`` `python ``); and a ```` ~~~ ```` line was text (```` ~~~mermaid ```` was a
paragraph). A visible consequence of the tilde fences: a ```` ~~~ ```` line
used as a decorative separator is now the opening of a code fence when another
line of tildes, at least as long, comes further down, as in CommonMark and on
GitHub. Everything between the two is code, and in a deck the slides between
them are lost: `## One`, `~~~`, `---`, `## Two`, `text`, `~~~` is one slide
whose body is a code block. Write the separator as `***` or `---`, or escape it.
`fmt` writes a code block or a code-group tab with a fence one
backtick longer than the longest line of only backticks in its content, so it
reads back the same. When a stray ```` ``` ```` in the content would short-close
that fence, it writes a tilde fence by the same rule (one tilde longer than the
longest line of only tildes). Content with a lone line of backticks and a lone
line of tildes has no fence that reads it back the same, and `fmt` rejects it
by name.

`CODE typescript renewals.ts` records `renewals.ts` as the block's filename
(`CodeElement.filename`, schema 2.19.0, inferred capability
`code-filename-v1`); a flex fence takes it after the language or as
`title="…"`. See [code block filenames](../../docs/portable-code-filenames.md).

The body of a `CODE` block is every line indented deeper than its `CODE` line,
blank lines included, whatever the line says: one that starts with `SLIDE`
(`<tab><tab>SLIDE TokenType = iota`, a tab counting as four spaces) is code,
and only a line indented as much as the `CODE` line or less ends the body. The indentation that structures the body is the whitespace
that all of its non-blank lines have in common (compared as a string, so a tab is
one character), and it is removed; anything a line has beyond it is code. That
common whitespace cannot be told apart from indentation that belongs to the code,
so a body whose lines are all indented, or whose first line is the most indented,
needs `CODE{verbatim}` to be written exactly. With the attribute the structural
indentation is fixed as that of the `CODE` line plus two spaces, and everything
beyond it is code; a line with less than that loses only the indentation it has.
The attribute follows the keyword with no space (`CODE{verbatim} typescript
renewals.ts`), changes nothing in the AST or the schema, and is written by
`slidelang fmt` and `doclang fmt` only when a body needs it. See
[code body indentation](../../docs/portable-code-indentation.md).

If the second word of a `CODE` line starts with `{` or `[`, it is not a filename:
the whole text after `CODE` is the language (`CodeElement.language` is
`python {1,3-5}`), with its spacing exactly as written and no filename. This rule
exists only to reproduce what a flex fence already stores, because the flex parser
keeps the whole info string as the language when what follows the first word starts
with `{` or `[` (highlighted lines, or a code-group label); it lets
`slidelang fmt` write such a fence as strict. The highlighted-lines text has no
meaning of its own in strict, and no renderer reads it from there. Before this rule
such a header was an error, because the code-filename contract rejects a filename
that starts with `{` or `[`. Code groups are unaffected: in strict they are
`:::code-group` blocks with fenced code and `[label]`.

A strict `:::code-group` that reaches a `block_boundary` without its closing
`:::` (also from inside a fence with no closing ```` ``` ````) ends there. A
group with no `:::` gets the warning `CODEGROUP004` on its `:::code-group`
line, which names where the group ends: the boundary line, or the end of what
contains it at the end of the file. Up to v2.62.0 the group took the boundary
line and everything after it, with or without a blank line before it, and the
build stopped with `internal error: :::code-group element consumed past the
next SLIDE/SECTION boundary`; at the end of the file it had no diagnostic.

Text after `TEXT` or `QUOTE` on its own line, after a space or a colon
(`TEXT hola`, `TEXT: hola`, `QUOTE una cita`), is the first line of the
element's content: in `TEXT` it starts the paragraph and the body lines follow
it, joined by a space as always (`TEXT hola` / `mundo` is "hola mundo"); in
`QUOTE` it is the first line of the quote and the body lines, `AUTHOR:` and
`SOURCE:` follow it. The lines the element takes do not change: a `TEXT` with
text on its line and no indented body still takes what follows it at its own
indentation (below), and a blank line after `QUOTE una cita` ends the quote
unless the body already has text, as when the quote had none. `fmt` writes that
text as the first line of the indented body, so the output reads back the same.
Some text on the line is not read, and is reported with `STRICT004` as before:
letters glued to the keyword (`TEXTO citado`, `QUOTEado`), text with a `\ref{…}`
(before this rule that text never reached the AST, and an unresolved `\ref`
stops the build, so reading it would stop documents that built), a
`<!-- node-id: … -->` or an `@include …` (on a line of their own they are
directives removed before parsing, so `fmt` could not write them in the body),
and, in `QUOTE`, what the quote body would not read as quote text: `---`,
`AUTHOR:` or `SOURCE:`, and a line that opens another element (`TEXT hola`,
`@center`, `| a |`, `<<math>>`, `:::note`). A `TEXT` with text on its line is
never empty, so it does not get `TEXT001`.

A `TEXT` body is the lines that follow it with indentation: usually deeper than
`TEXT`, or, as always accepted, at its own indentation. The body starts at the
first line with text and runs up to the first line indented less than that one.
So a `TEXT` with no indented body of its own takes what follows it at its own
indentation as its paragraph, elements included: `TEXT` / `POINTS` / `- uno`
is the paragraph "POINTS - uno". That reading does not change, but it is
reported with `TEXT002`, a warning, when the first line of the body is at the
indentation of `TEXT` or less (the body starts at the first indented line even
when it is indented less than `TEXT`) and opens an element in a form that
element accepts: `TEXT`, `POINTS`, `CHECKLIST`, `QUOTE` and `TABLE` alone on
the line or with a bare `:` (`TABLE:`), `TEXT` and `QUOTE` with text they read on
their line (`TEXT hola`, `QUOTE de Ana`), `IMAGE` alone or with a source that
looks like a path or URL and at most its alt text (`IMAGE "logo.png" "alt"`),
`CODE` alone or with `{verbatim}`, a language and at most a filename (a bare
`:` after `IMAGE` or `CODE` counts too), `SECTION "…"` inside a
`SLIDE`, a `:::type` block (not a lone `:::`, nor `::: grid` or `::: column`), a
`<<…>>` tag that an element recognizes, a known directive (`@notes`,
`@include`, `@center`…) or a `| … |` table row. A word that only starts with a
keyword (`TEXTO`, `POINTSX`), a keyword with text its element does not read
(`POINTS uno`, `QUOTE AUTHOR: Ana`, `IMAGE of the year`), `MERMAID`, `<<foo>>`,
`@usuario` or `| hola` is not reported: there is no well-formed element to
name. `TEXT002` covers the `TEXT` line through the last line of the absorbed
paragraph and names the element by its keyword and its line by its content; to
fix it, indent the paragraph under `TEXT`, or delete the empty `TEXT`. A `TEXT`
with text on its line and no indented body (`TEXT hola` / `POINTS`) gets the same
`TEXT002`, which then quotes that text: the text on the `TEXT` line does not end
the `TEXT`. A `TEXT`
with no content at all is `TEXT001`. Both are warnings in both dialects (a
strict document included), so they do not stop the build, and they never fire
together: a `TEXT` that absorbed something is not empty. A `<!-- node-id -->`
on the `TEXT` line does not change any of this.

A Markdown pipe table finds its separator row with the same rule in both
dialects: in flex, inside a `:::` block and in a strict body. A line is the
separator row when it has nothing but dashes, colons, spaces and `|`, and it
has `---`, or it starts with `|` and has `:--`, `--:` or `:-:` (`|---|`,
`|:--|--:|`, `| :-: | --- |`, `| --- | ---` without the closing `|`). Two more
shapes of GFM are separators when they have one cell per column of the
header: a row of short dashes with at least two dashes per cell (`|--|--|`,
`| -- | :--: |`), and, in flex and a `:::` block, a line with `|` that does
not start with `|` (`--- | ---`, `:-- | --:`, `--|--`). A cell of a single
dash (`| - | - |`) is not a separator in a pipe table: a `-` often marks an
empty cell.

Only the line right after the header can be the separator, in every dialect.
Up to v2.58.0 flex and a `:::` block skipped a separator row anywhere in the
table, with no diagnostic; now a row of only dashes and colons below the
separator (`| --- |`, `| --- | --- |`, `| :-- | --: |`, a second separator)
is a data row when it has one cell per column, as strict always read it. When
it does not fit, flex and a `:::` block skip it as before, now with a
`TABLE008` warning that quotes it; a strict body keeps it as a data row, as
before (with its `TABLE003`).

**This changes what a flex document shows.** A row of dashes written in the
middle of a table as a visual divider between groups (`|---|---|`), or a
second separator right after the first, is now a data row whose cells are
`---` or `:--`, as in GFM and as strict already read it. When the first
separator declared no alignment, the second one used to supply the column
alignment (`table-align-v1`); it no longer does. A `lint_policy:` that raises
`TABLE008` to error now fails a document with a dash row that does not fit,
a row flex used to drop with no diagnostic (the same trade-off as the other
`TABLE008` cases). `TABLE009` is new and is a warning; a policy changes it
only by naming it.

A separator without a leading `|` used to cut the table in flex, in a `:::`
block and in a typed callout: the line stayed a paragraph and the rows below
it were a second table with their first row as its header. It now joins the
table only when every row below it has one cell per column of the header, or
none, and no row below is skipped; otherwise the table reads as before. A line of dashes with no `|`
(`---`) right after the header still does not join a flex table. A strict
body and a typed grid column already took `--- | ---` as the separator, and
they do not check the rows below, so there a line without a leading `|` still
needs `---` to be the separator, as before: `:-- | --:` and `--|--` still cut
the table.

A row with other text and dashes in a cell (`| 2019 | --- |`,
`| a --- b | c |`) is not a separator. Where it used to be taken for one (any
row in flex and a `:::` block, the line right after the header in strict), it
is now a data row **only when it fits the table**, so that no document that
built stops building (a row with more cells than the header is `TABLE003`, an
error):

- As a data row, it needs one cell per column of the header.
- As the first line of a flex or `:::` table, it is the header only when the
  next line is a separator row with the same number of cells (the shape GFM
  requires) and every row below it has that many cells, or none.
- Otherwise it is skipped as a separator, as before, with a `TABLE008`
  warning that quotes it and says why.

In strict, a line with `---` right after the header that does not start and
end with `|` (`x --- y`, `| x --- y`) is still taken as the separator, because
strict cannot read it as a row; its text is lost with `TABLE008`. Rows after
the separator were always data in strict, and they do not change.

A data row that is a bare `|` has no cells and is not a separator: strict now
keeps it in the AST as an empty row, as flex and a `:::` block already did (it
used to drop it with no diagnostic), and `fmt` writes it back as `|`. An empty
row does not count for `TABLE003`: it has no cells that could fail to match.

`TABLE003` (an error) checks the tables of a slide or a section. A table
inside a typed grid column (`<<column typed>>`) was not checked; making it
`TABLE003` would stop documents that build. There the same check is the
`TABLE009` warning, which a `lint_policy:` raises or turns off by its own ID.

A row with fewer cells than the header is completed with empty cells, as in
GFM, with a `TABLE010` warning on the line of the row. This holds for every
table the parser reads: a pipe table in either dialect of either language, a
`TABLE` with `headers:` and `rows:`, a `TABLE` with `cells:`, and a table inside
a typed grid column or a `:::` block, also in a Markdown content fragment
(`parser.ParseMarkdownContent`, `slidelang fmt --content-fragment`). A row of
`cells:` covers the columns of its cells' `colspan` plus those that a `rowspan`
from a row above brings down to it; a row that covers the header that way is
not short and is left alone. `cells:` does not record the line of each row, so
its `TABLE010` is on the line of the `TABLE`. In v2.60.0 a short `cells:` row
without spans was completed only in `rows`, with no warning, and `cells` (what
the HTML writes) kept it short; and a content fragment with any other short
row was rejected. The AST, and so HTML, PDF, DOCX and Markdown, carry the row with
one cell per header column; a row with no cells (`|`) stays empty. Which lines
a table reads (the separator row, the `TABLE008` and `TABLE007` cases above)
is still decided with the cells the author wrote, before the row is
completed. A row with more cells than the header is still `TABLE003`, an error
(`TABLE009` inside a typed grid column): GFM drops the extra cells, and that
would lose text without a word. An AST that reaches the linter and the
writers through `ast.DecodeAST` (the output of a `--filter`, an AST read from
JSON) gets the same treatment: a short row is completed with empty cells and
the linter gives `TABLE010` on its line. Only an AST built in Go that went
through neither the parser nor `DecodeAST` still carries a short row; there
the writers show it short, and it is still `TABLE003` (`TABLE009` in a typed
grid column).

**This is a behavior change.** Up to v2.59.1 a short row was `TABLE003` (or
`TABLE009` in a typed grid column), so one short row stopped the whole
document from building; it now builds, with a `TABLE010` warning, and the
row comes padded in the AST (`rows` and `cells`), in `fmt` and in every
output. The text of `TABLE003` also changed: it now ends in `: it has more
cells than the header`. A `lint_policy:` that raised, lowered or turned off `TABLE003`, or
`TABLE009` in a typed grid column, no longer reaches a short row: name
`TABLE010` (`severity: error` restores the old failure).

Up to v2.61.0 the normalizer, where it runs in full (a source in any dialect
but strict that the detector scores, as one with `Action Items` in it, a
document without frontmatter that starts with `# `, or a presentation in
`auto` mode whose body does), could take three or more rows of a table like
`| r0 |` (one cell) or `| a | b` (no closing pipe) for the start of a new
table and rewrite them, with the lines below them that it also read as rows,
as a table of its own, with a header and a separator. When the rows had one
cell it replaced them with an empty line instead: they were lost, and a table
left with no rows got a `TABLE002` warning. Otherwise the separator it added
stayed in the table as a row of dashes or, when its number of cells differed
from the header, was dropped with a `TABLE008` warning on the wrong line,
and the rows below it got their `TABLE010` on the wrong line too. It now
leaves the rows of a table as written: they are short rows of that table,
with `TABLE010` on their line. A row of a table is a line that starts with
`|` below the header of a table that the parser already reads; the header is
the first line of the table that the parser does not skip (a separator row,
a line of dashes or a line with no cells before it are skipped), and there
the normalizer still converts as before. A run of one-cell rows with text
under no table, which it also replaced with an empty line, is left as
written too; one-cell rows with no text (`||`) are still dropped. As before,
it builds at most one table each time it runs, and the first candidate ends
the run even when it is left as written. Strict never runs the normalizer.

**This is a behavior change.** A row with more cells than the header that
the normalizer used to move out of its table is now read in its table, and
it is `TABLE003`, an error, so a document that built may now fail. It happens
in three shapes:

- Ten or more one-cell rows with no blank line before a wider row. The
  normalizer dropped the first ten (it reads at most ten), and the wider row
  started a table of its own. Now they are all one table, which the parser
  reads from the first row, and the wider row is `TABLE003`:

  ```
  | r |        (ten of these)
  | A | B |    TABLE003: 2 cells where the header has 1
  | 1 | 2 |
  ```

- A `TABLE` block with rows of one cell (or with no closing pipe) below the
  header, then one wider than the header. The normalizer gave them a header
  and a separator of their own, which ended the `TABLE` and made them a
  separate table as wide as the widest row; the `TABLE` was usually left with
  no rows (`TABLE002`):

  ```
  TABLE
    | H0 |
    |---|
    | a |
    | b |
    | v | v |  TABLE003: 2 cells where the header has 1
  ```

- Rarely, a first line with dashes in a cell, followed by a separator row
  with as many cells, when the rows below do not fit it. The parser reads the
  table again without taking that first line as the header (it is skipped
  with `TABLE008`), so the header is the line after the separator, and the
  normalizer no longer converts the rows below it:

  ```
  | x | --- |      TABLE008
  |---|---|
  | c | d
  | e | f | g    TABLE003: 3 cells where the header has 2
  | h | i
  ```

Up to v2.62.0 the same rule, where the normalizer runs in full, also
rewrote the lines of a block formula: three or more lines that start with `|`
and have two pipes (`|a| = 1`), or that are `key: value` or tab-separated,
became a Markdown table with a header and a separator inside the formula. It
happened in a `$$ … $$` block, a `~~~math` fence and a `<<math>>` block with
a blank line in it. With legacy math, `fmt` then failed with `legacy math
cannot preserve whitespace`, and when the rewritten line was the one that
closes the `$$` block, the formula ran on to the next `---` or the end of the
file. The normalizer now leaves a formula as written where the parser reads
one, that is, where the formula starts an element:

```
# Notas

$$
|a| = 1
|b| = 2
|c| = 3
$$
```

Three places where the parser reads a formula still get the old conversion:
a `::: column typed`; in a document, a `$$` right below a `# ` heading, a
`---` or a `***` that follows a paragraph line with no blank line in
between; and, in a document, a `$$` right below a line of seven or more `#`
and text (`####### siete`), which a document reads as a level-6 heading. In
a presentation those lines are text of a paragraph, and the `$$` is not a
formula there; the normalizer does not know the dialect.

Where the parser does not read a formula, the normalizer converts the lines
as before: a `$$` or `~~~math` line right below a paragraph line (a line of
text, a `key: value` line, `#1 en ventas`, `##Resumen`, `***Nota:***`) is
text of that paragraph, and a `$$` in the body of a `:::` block, a grid
column included, is not a formula. The normalizer follows the parser's
headings and breaks to the letter: a heading needs a space after its `#`
characters and text after it, a thematic break is three or more `*` or `_`
and nothing else, and only `## `, `### ` to `###### `, a list that starts at
1 and the lines that open another element cut a paragraph in both dialects.
A `:::` block ends where the parser ends it, also when its `:::` comes right
after the `<<end>>` of a `<<chart>>`, `<<mermaid>>` or `<<math>>` in it, and an
unclosed `:::note` ends at `---`.

Where a formula is the first candidate, the run still ends there, so a list
further down stays as written. A run of rows that goes on, with no blank line,
into a formula now ends before the first line of the formula, and with fewer
than three rows above it there is no table. With `math-source-v1` the
normalizer closes a `$$` block as the parser does, on the line as written: a
line with spaces after `x $$` does not close it, a line with spaces after a
bare `$$` does, and `$$$$` is an empty one-line formula.

Up to v2.62.0 other rules of the normalizer also rewrote the lines of a
block formula that look like their syntax. Where the parser reads a formula,
by the same marking as the table rule above, they now leave it as written:

- a `***`, `___`, `* * *` or `- - -` line became `---`, which ended the
  formula, so the closing `$$` opened another, empty one, and in a formula
  with no close the line was lost;
- in a presentation, a `## ` line became `**bold**` when the slide already
  had a `## ` title, and a `---` was inserted before it when a `#` and
  several `##` were split into slides, which cut the formula in two;
- inline HTML (`a<sub>2</sub>`), `Graph:`, `Chart:` or `TABLE:` placeholders,
  image paths (in a presentation) and `::::code-group` were rewritten;
- a ` ```mermaid ` fence, a `<<chart:>>` with comments in its JSON, or a
  `<<mermaid>>`, `<<chart:>>` or `<<map>>` line was taken for that block, and
  the lines after it were converted, reindented (visible with
  `math-source-v1`) or, for a mermaid `gantt`, given full dates;
- a ` ``` ` line at the end of a formula was removed when a `---`, some
  lines, another `---` and a ` ``` ` came next, as if it wrapped a front
  matter.

The rules still read those lines as before when they decide what to do
elsewhere: a `## ` in a formula still counts as content of the slide and
toward splitting a presentation into slides. When a formula line opens a
block, a ` ```mermaid ` fence, a `<<chart:>>` with JSON, a `<<chart:>>` or a
`<<map>>` keeps all its lines as written; a `<<mermaid>>` block and a
`::::code-group` keep only the lines of the formula, and the rule rewrites
the lines after the formula as before (a `::::code-group` there still opens
the group). A chart or map block that runs on into a formula is formatted
only up to it. Up to v2.63.0, when a rule rewrote a line right
above a formula so that the parser no longer read one there (a `## ` glued
to a `$$` that became bold text), that rule rewrote the lines below as
before, but a rule that ran earlier had already left them as written: a
`***` there stayed `***`, as if that rule were off. That line now stays as
written (see below).

`InlineHTMLTags`, `CodeGroupFormatter` and `MermaidFormatter` also run on
sources the normalizer does not score, so there too a formula now keeps
these lines. In a presentation in auto mode, the default, when those three
changed nothing but lines of a formula, the body is now normalized in full,
as in a source without those lines: before, their change counted as the
normalization of the whole file.

The marking itself, which the table rule also uses, now follows the parser
in three more places. A ` ``` ` line or a `<<...>>` tag inside a formula is
part of the formula: for the marking, it no longer opens a code fence or a
tag region for the lines below it, which hid the next formulas or, worse,
took the closing `$$` of one for the opening of another. The rules that keep
their own count of code fences still see one open there and skip the lines
below it, as before: the table rule, the inline HTML rule and the two rules
for `<<mermaid>>` blocks. A `<!-- ... -->` line right below a list
item ends the list, as in the parser, so a `$$` glued to it is text. And where
the normalizer cannot tell whether the parser reads a formula (right below a
tag, or below a `# ` or `---` that follows a paragraph line), it still
leaves the lines unmarked, and the rules rewrite them as before, as long as
the rewrite does not move where that possible formula starts or ends (see
below). For the marking, that possible formula runs to its close in the text
the rule leaves, so the closing line is not taken for the opening of another.
Up to v2.63.0 a rewrite there could end it earlier: a `***` that became `---`
ended it, and in the output the `$$` that closed it in the source opened
another formula; `SeparatorsRule` left that formula unmarked and converted in
it, and any other formula that a rewrite above moved (a `## B` that became
`**B**`, so that a later `$$` opened one, or a `***` that became `---` and
ended a `:::note`) was marked. Those rewrites now stay as written.

The rule that quotes front matter values with YAML-unsafe characters leaves
as written the inline list or map of a key that takes one (every front matter
key whose value is not text: `ast_capabilities`, `variables`,
`layout_defaults`, `numbering`, `toc`, `page`, `watermark`, `header`,
`footer`), when the whole line reads as that list or map
(`ast_capabilities: [math-source-v1]`). Up to v2.63.0 it quoted it, which
turned the list into a string: in a document the detector scores,
`ast_capabilities: [math-source-v1]` failed with `ast_capabilities must be a
nonempty list`. The value of a text key that looks like a list or a map
(`title: [Q3]`, `title: [Borrador] Informe [v2]`, `author: [Ana, Luis]`) is
quoted as before.

The front matter can move too: a `***` on the first line becomes `---` and
opens a front matter the source does not have, and a `***` inside one closes
it earlier. When the front matter of a rule's output (or its
`math-source-v1`) is not that of the source, the rule rewrites the source
again with the marks read after the front matter of its output.

What a rule rewrites in place no longer changes which lines are a formula.
This holds for `SeparatorsRule`, `HeadersRule`, `TitleSubtitleRule`,
`InlineHTMLTagsRule`, `GraphicsRule` and `ImagesRule`, which rewrite lines
without adding or removing any. A line whose rewrite would make a line of the
source that is not part of a formula part of one, or the other way round,
stays as written, and so does one that would end up inside a formula of the
output. A possible formula counts in both directions: its first and last
lines do not move either. The cases, up to v2.63.0:

- a `* * *` that became `---` closed an unclosed `::::` or `:::note`, and a
  `$$` below it, text of the block in the source, opened a formula with no
  close that took in the rest (`::::`, `* * *`, a blank line, `$$`, `Texto.`,
  `- - -`, `1. x`: `build` passed and `fmt` failed);
- a `***` that became `---` inside a possible formula ended it earlier, and
  the `$$` that closed it in the source opened another formula, which ran on
  to a later `y $$` and took in the paragraph between;
- a `## B` glued to a `$$` that became `**B**` left the `$$` in a paragraph,
  and the formula below disappeared (the exception described above);
- a `***` on the first line that became `---` opened a front matter that took
  in a formula below it.

Where the rewrite does not move a formula, the rule rewrites as before. The
other lines that the rule had left as written because it read them in a
formula that the rewrite moved are rewritten again when that no longer moves
one. Each check reads the whole output again; a source where the checks
add up to more than about two million lines (more than 48 readings in any
case), such as thousands of `## X` glued to a `$$`, is left as written by
that rule.

A blank line decides some of these: a `## X` glued to a `$$` that opens a
formula stays a heading (as `**X**` the `$$` would be text of its
paragraph), while a `## X`, a blank line and the `$$` becomes `**X**`, since
the formula opens either way.

The marking also follows the parser in three more places: a thematic break
(`***`, `___`, `* * *`) right below a paragraph line ends the paragraph in
both dialects, so a `$$` below it opens a formula (up to v2.63.0 that was a
possible formula); a `~~~math` with no closing fence at the start of an
element is dropped (`FLEX001`), so a `$$` right below it opens a formula; and
a `<<math>>` right below a paragraph line opens one in both dialects.

**This is a behavior change.** Where a rewrite moved a formula, the line it
rewrote now reaches the AST, every output and `fmt` as written: a `***` or a
`## B` instead of `---` or `**B**`, so a deck can get one more slide (the
`## B` opens it) and a `***` stays a thematic break.

**This is a behavior change.** A formula with these lines now reaches the
AST, every output and `fmt` as written. Where a `***` used to end a formula
early, the formula now runs to its own close or, with no close, to where an
unclosed formula ends (see Math blocks), as the parser reads the source
without the normalizer.

**Line endings.** The normalizer now recognizes the front matter of a
source with CRLF line endings (`---\r`) as the parser does, so a CRLF source
with front matter is normalized like its LF version. Up to v2.62.0 it did
not see that front matter: the table rule could turn three or more of its
`key: value` lines into a table at the top of the body (in a document that
left the YAML invalid, an `Invalid YAML` error), the other rules read it as
body, and the table rule did not see `math-source-v1`.

With `math-source-v1`, a formula in a CRLF source reads like its LF version:
the `\r` of a line that opens or closes a `$$` block is part of the
line ending, so `k $$\r` closes the block like `k $$`, `$$x$$\r` is a
one-line formula and `$$\r` opens one with no content. No line of the
formula keeps its `\r` in the AST, in a `$$` block or in a `<<math>>` block,
in flex and in strict (see Line endings under Common Elements).

**This is a behavior change.** With `math-source-v1` and CRLF, the AST of a
formula changes: the `<<math>>` of a strict presentation with `x`, a blank
line and `y` was `"x\r\n\r\ny\r"` and is now `"x\n\ny"`, the one of its LF
version, and the same holds for a flex `<<math>>` or `$$` block. Up to v2.62.0
a `$$` block that opened with `$$\r` also began with a `"\r"` line, a closing
line like `k $$\r` did not close the block, and `$$x$$\r` was not a one-line
formula.

**This is a behavior change.** A formula with these lines now reaches the
AST, every output and `fmt` as written. Where the rewrite hid a problem,
turning the formula into a table or letting it run on past its closing line,
the source now reads as written, and one that built or formatted can fail:
an empty slide that the formula used to swallow, a later `$$` line that now
opens a formula with no close (`literal math requires a closing delimiter`
with `math-source-v1`), or, in `fmt`, a legacy formula with a blank line in
it or a grid in a document, which `fmt` already could not write.

**This is a behavior change.** Flex and a `:::` block used to skip every line
with `---`, `:--`, `--:` or `:-:` in it as a separator, so the cells of
`| 2019 | --- |` did not reach the AST (with a `TABLE008` warning). Strict read
that row as data, except on the line right after the header, where it took it
as the separator (also with `TABLE008`), and it only recognized a separator by
`---`, so `|:--|--:|` was a data row with the cells `:--` and `--:`. Now those
rows are data rows wherever they fit, and `|:--|--:|` is the separator in
strict too, with its column alignment (`table-align-v1`). `fmt` writes a
recovered row after its own separator row, so it reads back as the same row.

In `fmt`, two Markdown pipe tables in a row are written with a blank line
between them, at the top level of a section or slide and inside a typed grid
column, because the strict parser reads a pipe table up to the first line that
does not start with `|`.

A `QUOTE` body is the lines that follow it, up to a blank line, a `---`, the
start of another element, or the next `block_boundary` (see the grammar
above), with no blank line needed before it. Up to v2.62.0 a quote took a
column-0 boundary into its body when nothing separated them, and the build
stopped with `internal error: QUOTE element consumed past the next
SLIDE/SECTION boundary`: before any `SLIDE` in a presentation, and in a
document before a `SECTION` with no space after it (`SECTION`,
`SECTION<tab>"B"`) or a `SLIDE` at column 0. Now the next slide or section
starts there. In a document, a boundary that is not valid there (`SLIDE`,
`SECTION` with no title) gets the same errors, on the same lines, as after a
`TEXT`. A `SLIDE …` line indented two spaces or more inside the quote is still
quote text, and so is `SLIDEfoo` at column 0, as before (after a `TEXT` the
same line is the `expected SLIDE` error). A blank line does not end the quote
when the next line with text is indented deeper than the `QUOTE` keyword: it
stays inside as an empty line, so a quote can have several paragraphs, the way a `CODE` body
keeps its blank lines (every blank line counts, not only the first):

```
SLIDE content
  QUOTE
    First paragraph.

    Second paragraph.
    AUTHOR: Someone
```

reads as the content `First paragraph.\n\nSecond paragraph.` with author
`Someone`. A body that starts with a blank line, or a blank line followed by
text that is not indented deeper than `QUOTE`, ends the element as before. A
quote cannot start or end with an empty line. `slidelang fmt` writes a flex
quote with an empty `>` line this way.

In the body of a `QUOTE` or a `CHECKLIST`, a line indented deeper than the
`QUOTE` or `CHECKLIST` line starts another element only when the keyword is a
whole word: followed by the end of the line, a space or tab, `:` or `{`.
`TEXTO citado`, `TEXT-heavy slides` or `MAPA norte` there are body text, not a
`TEXT` or `MAP` that ends the body. A line at the indentation of the `QUOTE`
or `CHECKLIST` line, or less, is in element position: it ends the body and is
dispatched as before, so `TEXTO` with a body there is still a `TEXT`. Before
the first item of a `CHECKLIST` there is no item body to protect, so a line
that starts with the letters of a keyword ends the checklist as before, at
any indentation. Any other line of a `CHECKLIST` body before its first item
is discarded with the `CHECKLIST001` warning.

An `IMAGE` may carry `context:` with one of `title`, `hero`, `gallery`,
`content` or `standalone` (`ImageElement.context`). Without it the parser
infers the value from where the image sits, and the two dialects read that
position differently: a cover image under `# Title` in flex is `title`, while
the same `IMAGE` inside a `SLIDE` is not. `slidelang fmt` writes `context:` only
on the images whose inferred value would otherwise change, so a formatted flex
deck builds to the same AST. Any other value is the `IMG003` warning and the
inferred context is used. The field itself remains historical metadata, not a
way to frame the image (use `fit`, `focus` and `bleed`).

A `heading_element` is a subsection heading inside a slide, the strict form of
flex `###`–`######`. `level:` defaults to 3; `id:` overrides the anchor, which
is otherwise `heading-` plus the anchor derived from the title, suffixed when
already used earlier in the deck (flex headings inside `:::` blocks also take
a place in that sequence).

The keyword is shared with the Document Strict Mode Grammar below, but the
construct is different. In a document, `SECTION` is a top-level container: it
starts at column 0, its body elements are indented under it, and level 1 opens
a new section. Inside a slide, `SECTION` is a leaf element: it sits at the
slide's element indentation, only `level:` (3–6) and `id:` may be indented under
it, and the elements after it stay at the slide's element indentation, never
under the heading. Indenting an element under a slide heading is an error. Flex and strict produce the same AST for headings
that are direct children of a slide. With frontmatter `ast_capabilities: [typed-headings-v1]`,
headings in either dialect become typed `heading` nodes (schema 2.17.0)
instead of raw-HTML text; without it they keep the legacy form. See
[portable typed headings](../../docs/portable-typed-headings.md).

`element_data` for an `embedded_element` is **not** delimited line-by-line —
it runs until whichever `element_terminator` comes first: an explicit
`<<end>>`, the next top-level `block_boundary` (see above: a `SLIDE`/`SECTION`
keyword at column 0, closing the element without consuming it, or a
`slide_line` in a presentation, except inside a body that reaches its own end),
or end of file. This
is what lets `<<mermaid>>`, `<<plantuml>>`, `<<chart:type>>`, and `<<map>>`
omit a closing tag by convention (see "Embedded Elements" below) without an
unclosed block silently absorbing the rest of the document — each reaches
this guarantee through its own parser (indentation tracking, an explicit
allowlist, or a direct boundary check), not a single shared mechanism, but
the outcome the grammar promises is the same for all four.

#### Lines an element does not read

In both strict dialects, a non-blank line inside a `SLIDE` or `SECTION` body, a
typed column or a typed block that an element takes ends up in the element's
content, in a property the element reads, or in a diagnostic on that line that
quotes it (or says the block it is in was ignored) and says why. The parser
still reads the same lines as before and builds the same AST; the diagnostics
below are **warnings**, so a document that builds keeps building. A diagnostic
that covers a run of lines (an ignored YAML or JSON body, an `options:` block,
the value of an unknown key) starts at its first line, or at the element's
opening line, and carries an `endPosition` at its last one.

The element parsers are shared by both dialects, so the IDs of a block that
flex reads the same way (the `TABLE` block, `<<chart>>`, `<<math>>`,
`<<metric>>`, `<<quiz>>`, `<<poll>>`, `<<map>>`, `<<video>>`/`<<audio>>`, `:::code-group`, the elements
inside a `:::` block, the rows of a Markdown table read inside a `:::` block or
in flex, and directives) are reported in flex documents too. The ones tied
to strict syntax (`STRICT003`, `STRICT004`, `STRICT005`, `POINTS001`,
`CHECKLIST001`, `CHECKLIST002`, `QUOTE001`, `IMG005` and the strict Markdown
table rows of `TABLE008`) are strict only.

A property an element or a container keeps only one of (`caption:`, `label:`, a
chart's `data:`, a `SLIDE`'s `title:`, a `SECTION`'s `level:`…) that appears
twice keeps the later one, as before; the earlier line is reported, quoting
both. A value that is rejected with an error (`level: 9`) replaces nothing. In
a `<<metric>>`, `<<quiz>>` or `<<poll>>` body a repeated key makes the YAML
invalid, so no value wins: the whole body is ignored, as before, with
`METRIC002`, `QUIZ004` or `POLL006`, whose text no longer carries the YAML
reader's line numbers (they count from the body, not the file), and the
earlier key is reported on its line. A key repeated in the frontmatter is an
error, as before; it is reported on the line of the repeated key, at any depth,
and quotes the earlier one.

| ID | Line that is not read |
| --- | --- |
| `STRICT003` | A line of a `SLIDE` body that is not an element or a property, and a lone `:::` that opens and closes nothing (also in a `SECTION` body) |
| `STRICT004` | Text on the keyword line of an element that takes none (`POINTS: uno`, `CHECKLIST`, `TABLE`), text on the line of a `TEXT` or `QUOTE` that it does not read (a `\ref`, a node-id or `@include`, and in `QUOTE` a line its body would not read as quote text, see `TEXT` above), letters glued to a keyword that the prefix dispatch reads as that keyword (`TEXTO citado`, `CODEX python`, `IMAGEN`), a third argument of `IMAGE`, and words after `SLIDE <type>`. A bare `:` after the keyword (`POINTS:`, `CODE: python`) loses nothing and is not reported |
| `STRICT005` | A property of a `SLIDE` (`title:`, `heading:`, `subtitle:`, `kicker:`, `logo:`, an option of its layout such as `columns:` or `align:`), of a `SECTION` of a document (`level:`, `id:`) or of a `SECTION` inside a `SLIDE` (`level:`, `id:`) that a later one replaces |
| `POINTS001` | A line of a strict `POINTS` body that is not a list item. A strict list has no continuation lines |
| `CHECKLIST001` | A line of a strict `CHECKLIST` body before its first item |
| `CHECKLIST002` | A strict `CHECKLIST` item with no text (`[ ]`) |
| `QUOTE001` | An `AUTHOR:` or `SOURCE:` line of a strict `QUOTE` that a later one replaces |
| `MATH001` | A `caption:` or `label:` line of a `<<math>>` block that a later one replaces |
| `MATH002` | A flex `$$` or `<<math>>` block with no closing `$$` or `<<end>>`: it names where the formula ends (the next `# ` or `## ` heading, the next `---`, or the end of what contains it). Without `math-source-v1`; with it, the same block is the error `literal math requires a closing delimiter` |
| `IMG005` | A line of a strict `IMAGE` body that is not `caption:`, `title:`, `label:`, `fit:`, `focus:`, `context:` or `bleed:` (for example `alt:`, `src:`, `width:`, `height:`), a line with no key, a `bleed:` that is not `true` or `false`, and one of those properties that a later one replaces |
| `TABLE008` | A line of a `TABLE` body that is not a row or a property it reads, a `headers:` value that is not an array, a `rows:` row that does not end in `]`, that is not indented more than `rows:` or comes after a blank line, that is indented differently from the first row of its block, or that v2.58.0 did not read and does not fit the headers, a `caption:` or `label:` that a later one replaces; in a strict Markdown table a first row that does not end in `\|`, a row with no cells, a line right after the header read as the separator row only because it contains `---` and does not start and end with `\|` (`x --- y`) or does not have one cell per column, and a line of dashes with no `\|` (`---`, `:---:`) read as the separator row of a table with more than one column. In a Markdown table in flex or a `:::` block, a row with dashes in a cell, or a row of only dashes below the separator, that does not fit the table (a different number of cells than the header, or a first line that cannot be the header) and is skipped, as described above |
| `TABLE008` (YAML) | The lines of a `cells:` or `tableRows:` block that the YAML reader leaves out without an error because they are indented less than the rows above them (a `---` at the key's indentation is one) |
| `TABLE004` | (existing) the `cells:` block is not valid YAML; it now covers the whole block, and so does the existing error for an invalid `tableRows:` block |
| `TABLE010` | Not a lost line: a table row with fewer cells than the header, in either dialect. The row is read and completed with empty cells (see the tables section above); the warning names its line |
| `CHART007` | A line of a `<<chart>>` body nested under a key that does not read nested lines, a key of the Chart.js vocabulary the parser does not translate (also summed up by `CHART005`), each key of a `<<chart: combo>>` YAML body it does not read, an `options:` block that is not valid YAML or not a mapping, a `data:`, `series:`, `labels:`, `type:` or `yAxisID:` value that is not an array, and a `data:`, `series:`, `labels:`, `title:`, `type:`, `yAxisID:`, `options:`, `unit:` or `showDataLabels:` that a later one replaces (from its line to the end of its value), a `width=` or `height=` repeated on the `<<chart>>` line, of which one is read, and a key of an object of a JSON body that a later one in the same object replaces (the JSON is valid and reaches the AST as written; what reads it keeps the last one) |
| `CHART002` | (existing) a JSON chart body that is not valid JSON; it now covers the whole body |
| `METRIC006`, `QUIZ007`, `POLL007` | Each top-level key of a `<<metric>>`, `<<quiz>>` or `<<poll>>` body that the block does not read, from the key to the end of its value (the per-block `METRIC003`, `QUIZ005` and `POLL004` stay as they are), and each earlier occurrence of a key the body repeats, quoting the later one (a repeated key makes the whole body invalid YAML). An invalid YAML body keeps `METRIC002`, `QUIZ004` or `POLL006`, which now cover the whole body |
| `MAP003` | A `<<map>>` property (`type:`, `zoom:`, `center:`, `heatmap:`, `title:`, `showValues:`, `clustering:`, the last three also under `options:`) or a marker property (`lng:`, `label:`, `value:`, `color:`, `size:`, `details:`) that a later one replaces, a `type="…"` or `zoom="…"` attribute of the `<<map>>` line that a body property replaces, and a `type=`, `width=`, `height=` or `zoom=` repeated on the `<<map>>` line, of which one is read (the first in double quotes, or else the first in single quotes) |
| `MAP004` | A `<<map>>` line whose value is not read as written; the map stays as before: a `zoom:` that is not a whole number (the map uses zoom 2), a marker property (`lng:`, `label:`, `value:`, `color:`, `size:`, `details:`) before the first `- lat:`, which has no marker to go to, a `center:` without two coordinates, which is dropped, a `center:` with more than two, of which the first two are read, and a `center:` coordinate that is not a number, which is 0. A `zoom:` or `center:` that a later one replaces gets only `MAP003`: the map uses the later one |
| `MEDIA002` | A `src=`, `poster=` or `caption=` repeated on a `<<video>>` or `<<audio>>` line, of which one is read (the first in double quotes, or else the first in single quotes) |
| `CODEGROUP003` | Each line of a `:::code-group` outside a code fence, on its own line (the error on the `:::code-group` line stays) |
| `SPECIAL003` | An element inside a `:::` block (closed or not) whose parser reports a problem with part of it: a `CODE` with more than a language and a filename, a code fence whose info is more than that, a `<<mermaid>>` or `<<plantuml>>` attribute other than `title`, a `<<map>>` marker without valid coordinates, a `:::code-group` problem. The element is kept without that part, as before; the problem, which in a strict body is an error, was dropped inside the block |
| `DIRECTIVE004` | A lone `@`, the part of a directive that reads `key=value` parameters that is not one (`@transition fade`, a trailing word), and a parameter that a later one with the same key replaces (`type="fade" … type="slide"`) |
| `DIRECTIVE005` | A strict multi-line `@notes` that takes in, as notes, a line at its indentation or less that opens an element (`TEXT`, `POINTS`, `:::note`, `<<grid>>`, a `\| … \|` row…). It covers the `@notes` line through the last note and names the element's line by its content. The lines stay in the notes, as before |

Comments are not author text the element drops: a `#` comment in a YAML body
(`<<metric>>`, `<<quiz>>`, `<<poll>>`, `<<map>>`, `options:`) stays a comment.
A `]` line that closes a multi-line `rows: [` is syntax.

### Document Strict Mode Grammar

The grammar above describes *presentations*, whose unit is the slide. A **document**
(`.doclang`) in strict mode has the same element vocabulary and the same indentation rule,
but its unit is the **section**:

```ebnf
document     ::= frontmatter? section+
section      ::= "SECTION" quoted_string NEWLINE INDENT section_property* element* DEDENT
section_property ::= ("level" ":" level_value | "id" ":" identifier)
level_value  ::= "1" | "2" | "3" | "4" | "5" | "6"

quoted_string ::= '"' character* '"'
```

Differences from the presentation grammar, all deliberate:

- **The title is part of the opening line** and must be quoted (`SECTION "Introduction"`),
  rather than being a `title:`/`heading:` property. A section has exactly one title, so
  giving it two possible homes would create two sources of truth. The `title`, `heading`,
  `subtitle` and `logo` properties are SLIDE-only and are rejected inside a `SECTION`.
- **Properties are never inline.** `SECTION "Intro" level: 2` is an error; properties go on
  indented lines below the opening line, exactly as in a `SLIDE`.
- **`level:` declares the hierarchy, indentation does not.** Sections are never nested
  syntactically; a `SECTION` indented under another one is an error, not a subsection.
- **`id:` is only accepted on levels 2-6.** It overrides the anchor that would otherwise be
  derived from the section's title, so a reference survives a title change. A level-1 section
  maps to a `ContentBlock`, which has no id field in the AST, so accepting one there would
  be accepting-and-ignoring. The value is **normalized to anchor form** — lowercased, spaces
  to hyphens, then narrowed to `[a-z0-9_-]` — and that normalized form is canonical: it is
  the only form stored in the AST, so it is also what a formatter emits. The normalization
  is idempotent, which is what makes that round-trip stable. An `id:` with no surviving
  characters (say, only emoji) is an error rather than an empty anchor.
- `numbered:` and `pagebreak:`, which appeared in early design sketches of this dialect, are
  **not** part of the grammar: no renderer implements per-section numbering or page breaks,
  and a property that parses but does nothing is worse than one that errors.

**AST shape.** A level-1 `SECTION` opens a `ContentBlock` — the first one is the document's
`title` block (its text lands in `Heading`), the rest are `content` blocks (text in `Title`),
the same positional rule the flex dialect uses. Levels 2-6 are **not** blocks: they become
`<hN id="…">` heading elements inside the currently open block, carrying their depth in
`TextElement.Level` (or, with `ast_capabilities: [typed-headings-v1]`, typed
`heading` nodes with `level`, authored `text` and `anchor`). This mirrors what
`#`/`##` produce in flex, which is what lets the
document renderer, the TOC generator and the transform stages (`xref`, numbering) consume
either dialect without a single per-dialect branch.

**Anchors of a document** (both dialects). This is the complete rule for the `id` of every
heading and labeled object DocLang draws.

- *Heading anchor.* An anchor is derived from the heading's text, trimmed of surrounding
  whitespace, by replacing each U+0020 space with `-`, lowercasing, removing `.` `,` `:` `;`
  `!` `?` `(` `)` `[` `]` `{` `}` `/` `\` `'` `"` and the backtick, transliterating (NFD with
  the combining marks dropped, then `ß`→`ss`, `æ`→`ae`, `œ`→`oe`, `ø`→`o`, `đ`→`d`, `ł`→`l`,
  `þ`→`th`, `ð`→`d`, applied after lowercasing, so `Æ` gives `ae`) and keeping only
  `[a-z0-9_-]`. Any other whitespace is not a space: a no-break space or a tab is removed
  (`## Eq<NBSP>Euler` gives `eqeuler`). Closing `#` characters are part of the text
  (`## Notas ##` gives `notas-`). Hyphens are neither collapsed nor trimmed: `## A - B` gives
  `a---b` and `## -x-` gives `-x-`. If nothing is left (another script, only emoji), the base
  anchor is `seccion`.
- *Label anchor.* The anchor of a `label:` (on an image, a table or an equation, the only
  elements the cross-reference pass numbers) trims spaces, lowercases, replaces each run of
  characters outside `[a-z0-9-]` with `-`, collapses repeated `-` and trims `-` at both ends.
  It does not transliterate and turns `_` into `-`: `label: "Ecuación_1"` gives `ecuaci-n-1`,
  while a heading `Ecuación` gives `ecuacion`. A label whose anchor is empty reserves nothing.
- *Base anchors.* A section (the title of a top-level block; a block without a title draws no
  heading and does not count) uses its title with its inline markup and with the front matter
  variables substituted, except inside a code span: `title`, `author`, `date` and `theme`, and
  each key of `variables:` (not `lang`, so `# {{lang}}` gives `lang`). A level 2-6 heading
  uses the text of its line as written, also with its inline markup, without substituting
  variables: with `p: Notas`, `# {{p}}` gives `notas` and `## {{p}}` gives `p`, and
  `# [Eq](http://x.y) Euler` gives `eqhttpxy-euler`. A strict `id:` (levels 2-6 only) goes
  through the whole heading anchor rule above, transliteration included
  (`id: Acción Æ` gives `accion-ae`), and is declared.
- *Which headings count.* Each section title (level 1) and each level 2-6 heading: flex `##`
  to `######`, a strict `SECTION` with `level:` 2 to 6, and flex `###` to `######` inside a
  `:::` block at any depth, including a `:::` block inside a typed grid column or inside
  another `:::` block. A `##` inside a `:::` block is text, and so is a `###` written directly
  in a grid column, outside a `:::` block.
- *Reservation.* First, without renaming any of them, every strict `id:` and the anchor of
  every label in the document are reserved, wherever the label is (in a block, a `:::` block
  or a typed grid column).
- *Assignment.* Then, in document order (each block's title, then its headings, depth first),
  each section and each heading without `id:` takes its base anchor if nothing uses it, or
  `base-N` with the smallest free N >= 2, and marks it used. A suffix is checked against every
  anchor already used, base anchors and reserved ones included, by exact string comparison:
  `# Setup` then `## Setup` give `setup` and `setup-2`, and `Notas`, `Notas`, `Notas 2` give
  `notas`, `notas-2`, `notas-2-2`.
- *Declared anchors do not move.* A strict `id:` and a label keep their anchor, so a strict
  `id:` equal to a label's anchor, two equal `id:` values, and two labels with the same anchor
  (`fig:a` and `Fig: A!`) are left repeated.
- *Repeated anchors are warned.* The document still builds and no output changes, but the
  linter (`doclang build`, also with `--lint-only` and in `--report json` / `sarif`) gives a
  warning on the second of the two elements, naming the first (by its label or its heading
  text), which is the one a link reaches. After any `--filter` the AST has gone through JSON,
  which does not carry the source text of a legacy level 2-6 heading, so that heading is named
  "a heading". A typed heading (`ast_capabilities: [typed-headings-v1]`) keeps its `text` in the
  JSON and is still named by it. It compares the anchors as they are drawn: the level 2-6 heading anchors in the
  AST and the anchors of the labels the cross-reference pass numbered (section titles always
  avoid both, so they never repeat). `ANCHOR001`: a heading and a label share an anchor (a
  strict `id: eq-euler` and an equation labeled `eq:euler`); `\ref{eq:euler}` reaches the
  heading when the heading comes first. `ANCHOR002`: two labels with the same anchor; the
  second `\ref` reaches the first object. `ANCHOR003`: two headings with the same anchor (two
  equal `id:` values). `ANCHOR004`: a label whose anchor is empty (`label: 日本`, `label: "---"`): the object is
  drawn with `id=""` and its `\ref` links to `#`. The fix is to change the `id:` or the
  `label:`. Like any rule, a `lint_policy:` can turn them off or make them errors.
- *Where each one lives.* Level 2-6 anchors are stored in the AST (`<hN id>` / `anchor`),
  assigned when the source is parsed. A section title has no id field: every output (HTML
  body, TOC, sidebar, PDF, DOCX bookmarks and links, Markdown) computes it when it draws, by
  reserving the AST's level 2-6 anchors and the anchors of the labels the cross-reference pass
  numbered, then assigning the sections in order, with their titles at that moment (`--title`
  fixes `{{title}}`, a `\ref` is already resolved). With the same titles and labels this gives
  the anchors of the parse-time counting. A `\ref` in a section title is the case where they
  differ: the parse-time counting uses the raw title and the drawing uses the resolved one.
  With `# Ver \ref{eq:a}`, an equation labeled `eq:a` and `## Ver \ref{eq:a}`, the parser
  counts the section as `ver-refeqa` and gives the level 2 heading `ver-refeqa-2`, and the
  section is drawn as `ver-ecuacion-1eq-a`. A labeled object is drawn with `id` equal to its
  label's anchor only when the cross-reference pass numbered it, and `\ref{l}` links to that
  anchor.
- *Filters.* A `--filter` runs after the cross-reference pass, so a label it adds is not
  numbered, is drawn without `id` and changes no anchor. If the filter also gives it a number,
  the object is drawn with its `id` and the sections avoid it, but the level 2-6 headings,
  already in the AST, do not, and one of them can repeat it. A label a filter removes is no
  longer reserved for the sections, but stays reserved for the level 2-6 headings: with
  `# Eq Euler`, `## Eq Euler` and an equation labeled `eq:euler` that a filter unlabels, the
  anchors are `eq-euler` and `eq-euler-3`, where without the label they would be `eq-euler`
  and `eq-euler-2`. They stay unique.

SlideLang heading anchors use the same suffix counting, with the `heading-` prefix, without
reserving label anchors. A deck draws a numbered labeled object (a figure, a table or an
equation whose label the cross-reference pass numbered) with the same `id` a document gives
it: on the `<img>` (or the blocked-image marker), the `<table>` and the equation block. An image
with `bleed: true` is drawn in the slide's background layer, and its `<img>` carries the `id`
there (with no drawable source, an empty marker in that layer does). A label whose anchor is
empty draws no `id`. A label whose anchor is an `id` the slide viewer uses for itself, or one a
library it loads puts in the page, draws no `id` either, so the viewer and its diagrams keep
working: `slidelang build` (and the MCP `lint` tool) warns with `ANCHOR005` on the label, and does
not report that label as a repeated anchor (`ANCHOR001`, `ANCHOR002`), since nothing is repeated.
The viewer's ids are read from its own template and scripts: fixed ones (the slide counter, a menu
button such as `next-slide-btn`) and the shape of the ones it builds (`slidelang-slide-<n>`,
`slidelang-element-math-<n>-<element>`, `code-block-<n>`, `mermaid-diagram-` followed by another
viewer id), so `label: "code block ejemplo"` keeps its `id`. The library ids are those of the
Mermaid build the template loads that a label can give (a label's anchor has no uppercase letters
and no `_`): fixed ones such as `arrowhead`, `crosshead`, `sequencenumber`, `database` (an SVG
marker or symbol the diagram points to with `url(#…)`; a table labeled `arrowhead` used to take
the arrows of a `sequenceDiagram` on its slide) and numbered ones such as `edge<n>`, `actor<n>`,
`task<n>`, `node-<n>` and `flowchart-<node>-<n>`, plus the `ctxt-selection<n>` items of MathJax's
context menu; MathJax's other ids are uppercase (`MJX-…`). They count only when the deck can put
them in the page: Mermaid's only in a deck with at least one Mermaid diagram,
`flowchart-<node>-<n>` only for a node of one of its flowcharts (`flowchart:login-1` with a node
`login`), and MathJax's only in a deck with math MathJax draws (an equation, or `\(…\)`, `\[…\]`
or `$$…$$` in its text). In a deck without diagrams, `label: "database"` keeps its `id`. Ids Mermaid builds from the names the
author writes in a diagram (a gantt task id, a state or block name) are not covered: no
`url(#…)` points to them, so the diagram still draws, but the `id` repeats. Only one slide is shown at a time, so the viewer follows a
link to an `id` on another slide (a `\ref`, or a link to a heading) by going to that slide and
scrolling it to the target; a
link to an `id` on the current slide, or to one that is on no slide, behaves as before. In the
PDF the link goes to the page of that slide. Because headings do not reserve label anchors, a
label whose anchor is a heading's (`### Intro` and `label: "heading:intro"` both give
`heading-intro`) repeats that `id`, and a link reaches whichever comes first: `slidelang build`
warns with `ANCHOR001` on the label, also when no `\ref` points at it yet. Two labels with the
same anchor also repeat it, and the second `\ref` reaches the first object: `ANCHOR002`, on the
second label. Only the headings a deck draws with an `id` count: those of the slide and of a
grid column. A `### x` inside a `:::` block is drawn as text of the block, without `id`, so it
does not count. A label whose anchor is empty gets `ANCHOR004`, with its own message, since a
deck draws that object without an `id` rather than with `id=""`: its `\ref` links to `#`.
`ANCHOR003` is document-only. The text of a `\ref` is the same
as in a document (`Figura 1`, `Tabla 1`, `Ecuación 1`), while a deck shows a number only on
the equation (`(1)`), not on the caption of a figure or a table. In PPTX a `\ref`
is its text (`Ecuación 1`), with no destination: the PPTX writes no jump to a slide.

Before, a deck drew no `id` on a labeled object, so a `\ref` linked to an `id` that was not in
the HTML, and only reached something when a heading shared it.

What makes two headings collide is their base anchor, not their text: `# Hola, Mundo`,
`## Hola Mundo` and `## Hola-Mundo` all derive `hola-mundo` and become `hola-mundo`,
`hola-mundo-2`, `hola-mundo-3`. The uniqueness rule (introduced in issue #267) changed where two
kinds of existing links land. With `## Notas`, `## Notas`, `## Notas 2`, a link to `#notas-2`
used to reach "Notas 2" and now reaches the second "Notas" ("Notas 2" is `#notas-2-2`). In
strict, a level-2 `id: notas` and a section titled "Notas" used to share `notas`, so `#notas`
reached the section; now the `id:` keeps `notas` and the section is `notas-2`. `doclang fmt`
writes back an `id:` where the author wrote it, unless the counting derives the same anchor
without it.

Reserving the label anchors (issue #554) is what keeps a `\ref` on its object. Before, a
heading and a label could share an anchor: with `## Eq Euler` and an equation labeled
`eq:euler`, both were `eq-euler`, and `\ref{eq:euler}` and a link to `#eq-euler` written by
hand reached whichever came first in the document, the heading when it came first. Now the
heading is `eq-euler-2`, and in the HTML and the PDF both links reach the equation, wherever
each one is. The heading is the one that moves because the label's anchor is the only one that
does not depend on the rest of the document: readers of the AST derive it from the label,
which has no anchor field. A heading's anchor changes only in a document where a label's
anchor equals the anchor that heading had before, its base anchor or a suffixed one (with a
label `notas-2` and two `## Notas`, the second `Notas` becomes `notas-3`). Later headings can
move with it, as when a repeated heading is added before them: with `## Eq Euler`,
`## Eq Euler 2` and that equation, the second heading becomes `eq-euler-2-2`, because the first
one now takes `eq-euler-2`. A document where no label's anchor is the anchor of a heading keeps
every anchor. Where a strict `id:` equals a label's anchor, the HTML repeats that id and a
`\ref` to the label reaches whichever of the two comes first, with an `ANCHOR001` warning.

`doclang fmt` keeps an `id:` that the counting derives only because a label holds an earlier
anchor of its family (an `id: eq-euler-2` on `Eq Euler` with that equation), as it did before
issue #554, so the heading's anchor does not come to depend on the label. The Go formatter API
can also format an AST decoded from JSON, which does not carry which anchors an `id:` declared:
there, an `id:` equal to a label's anchor is not told apart from a repeated anchor and is
dropped, so the reformatted source gives that heading a suffix, and an `id:` the counting
derives only past a label is dropped as derivable, so the heading keeps its anchor but it now
depends on the label. `doclang fmt` always formats the source and is not affected.

In DOCX a link to a label's anchor, a `\ref` or one written by hand, is a hyperlink to a
bookmark on the paragraph where that object starts: the paragraph of the equation or the image
(or of its unavailable-content marker) and, in a table, the first paragraph of its first cell
(a table with no columns is written as its caption alone, and the bookmark goes there). It is
written only when a link points at the object. It is named `_Lbl<n>`, a hidden bookmark that
cannot be a heading's `_Toc<n>`, and its `w:id` comes after those of the headings. When a heading
and a label share an anchor, the link goes to whichever comes first in the document, as in the
HTML. As in a browser, a link's anchor is looked up as written and then percent-decoded
(`#eq%2Deuler` and `#%65q-euler` reach `eq-euler`, a heading's or a label's, whichever comes
first; a `%` not followed by two hex digits stays as it is, and a decoding that is not valid
UTF-8 matches nothing). A link whose anchor is still no one's is also matched against a
heading's derived anchor (`#Sección-Dos` reaches `seccion-dos`), but never against a label's
anchor, which is not lowercased or transliterated, as in the HTML. Before, a labeled object had no bookmark: such a link stayed
link-styled text with a warning, and when a heading shared that anchor it was a hyperlink to
the heading. In Markdown, where a labeled object has no anchor
either, a level 2-6 heading writes its new `{#id}`, and so does a section with `--toc`; a
section without `--toc` writes no `{#id}`, so a Markdown reader still gives that section the
label's anchor and takes a `\ref` there, as before.

A section is kept whether or not it has elements, in both dialects and in any position: a
declared `SECTION`, or a flex `#` with heading text, opens a block even when the next line is
another section or the end of the file. The author wrote it on purpose, and a section added
before it is filled is still part of the document. A flex `#` with no heading text does not
open a section.

**Normalization never runs on a strict document**, in either dialect. That is the property
the mode exists to provide: what you read is what gets parsed.

**Line endings.** A strict document, like a strict presentation, may end its lines with LF,
CRLF or a mix of both, also in a file it `@include`s, and reads like its LF version (see
Line endings under Common Elements). The `\r` before a line's `\n` is not indentation: a
`SECTION` at column 1 followed by CRLF is at column 1, and diagnostics carry the same line
and column as in the LF file. Trailing spaces are not part of the line ending, so a
`SECTION "A"` line ending in spaces is the same error with LF and with CRLF. What is read
verbatim (a `CODE` block, a `:::code-group`, a diagram, a `<<math>>` block, the text of an
untyped `<<column>>`) has the content of the LF file, with no `\r`, and `doclang fmt` (with
or without `--strict`) writes LF, like `slidelang fmt`. A file that uses only `\r` is a single
line, so its front matter is not recognized and it is not read as strict.

### Flex Mode Grammar

Flex mode extends CommonMark Markdown with SlideLang-specific elements:

```ebnf
presentation   ::= frontmatter? slide+
slide         ::= slide_content ("---" | EOF)
slide_content ::= (markdown_element | slidelang_extension)*

slidelang_extension ::= directive | special_block | embedded_element
directive          ::= "@" directive_name ":" directive_value
special_block      ::= ":::" block_type NEWLINE block_content NEWLINE ":::"  
embedded_element   ::= "<<" element_type (":" element_subtype)? ">>"
                       NEWLINE element_data

markdown_element ::= heading | paragraph | list | code_block | 
                     image | table | blockquote
```

Flex normalization may rewrite lines before the parser reads them (a
```` ```mermaid ```` fence becomes `<<mermaid>>` … `<<end>>`; a run of
tab-separated lines becomes a table with a header and a separator). The
normalizer reads fences with the rule above: it does not rewrite anything
inside a code fence (a ```` ```mermaid ```` inside a ```` ````markdown ```` is
code, and a `## comment` inside a ```` ```bash ```` stays as written), and
every fence the parser reads as mermaid (```` ```mermaid ````, ```` ````mermaid ````,
`~~~mermaid`) is converted the same way. Up to v2.63.0 the converted block had
no `<<end>>`, so a paragraph right after it with something like `A-->B` became
part of the diagram.
Positions in the AST (`position`, `endPosition`, `rowPositions`) and in every
diagnostic count the lines of the source, not those of the normalized text:
the parser maps each line it read back to the source line it came from. A
line the normalizer kept as written maps to its own line; a line it rewrote
maps into the source lines it replaced.

**This is a behavior change.** Up to v2.59.1 every position after the first
line the normalizer added or removed pointed at the normalized text, so a
diagnostic could land several lines away from its source line (one line per
```` ```mermaid ```` fence before it). Documents that the normalizer does not
rewrite keep the same positions.

## 🔧 **Data Type Specifications**

### AST Node Types

#### Base Node
```typescript
interface BaseNode {
  type: NodeType
  position: Position
  endPosition: Position
  comments?: string[]
}

interface Position {
  line: number
  column: number
}
```

`line`/`column` are 1-based and count from the first line of the source
file, front matter included (issue #245) — never from the body a given
parser happened to receive.

#### Presentation Node
```typescript
interface PresentationNode extends BaseNode {
  type: "presentation"
  frontMatter?: FrontMatterNode
  slides: SlideNode[]
  filePath?: string
}
```

#### Slide Node  
```typescript
interface SlideNode extends BaseNode {
  type: "slide"
  slideType: string
  title?: string
  elements: ElementNode[]
  notes: string[]
  properties: Record<string, any>
}
```

#### Element Nodes
```typescript
interface ElementNode extends BaseNode {
  content: string | object
  properties: Record<string, any>
}

interface TextElement extends ElementNode {
  type: "text"
  content: string
}

interface PointsElement extends ElementNode {
  type: "points"
  items: PointItem[]
}

interface PointItem extends BaseNode {
  content: string
  nestedItems?: PointItem[]
}

interface CodeElement extends ElementNode {
  type: "code"
  content: string
  language?: string
}

interface ImageElement extends ElementNode {
  type: "image"
  source: string
  caption?: string
  alt?: string
}

interface ChartElement extends ElementNode {
  type: "chart"
  chartType: "bar" | "line" | "pie" | "doughnut" | "radar" | "polarArea"
           | "scatter" | "bubble" | "combo" | "treemap"
  data: ChartData
  configuration: ChartConfig
}

interface MermaidElement extends ElementNode {
  type: "mermaid"
  diagramType: string
  content: string
}

interface TableElement extends ElementNode {
  type: "table"
  headers: string[]
  rows: string[][]
  caption?: string
}

interface SpecialBlockNode extends ElementNode {
  type: "special_block"
  blockType: string
  content: string | ElementNode[]
}

interface GridElement extends ElementNode {
  type: "grid"
  columns: ColumnElement[]
}

interface ColumnElement extends ElementNode {
  type: "column"
  content: string          // raw body; empty in a typed column
  elements?: ElementNode[] // typed body (see "Typed columns")
}
```

#### Directive Node
```typescript
interface DirectiveNode extends BaseNode {
  type: "directive"
  name: string
  parameters: Record<string, any>
}
```

## 📝 **Syntax Elements**

### Variables and Expressions

Both modes support variable substitution:
```
{{ variable_name }}
${expression}
{{ variable | filter:argument }}
```

Substitution inside code depends on the renderer's literal-code option
(`RenderContext.LiteralCode` for HTML/PDF, `InlineHTMLOptions.LiteralCode` for
the `contentHTML` fields of the AST). Off, the default and what SlideLang uses,
`{{name}}` in code is substituted like in prose. On, code is literal, the same
text the AST's `content` holds: the body of a `CODE` block or a code-group tab,
and, in prose that goes through Markdown (text, quotes, list items, table
cells, headings, the content of an untyped `:::` block), code spans and code
fences written inside it. The label of a code-group tab (the `[label]` of its
fence) is not code: it is a one-line field like an image's alt text or a
caption, substituted outside its code spans and shown as plain text, without
Markdown, the same in the HTML tab, the DOCX and the AST's `labelHTML`. The
language and the filename of a code block name the code and are not
substituted. What is literal is decided by the source syntax. A
code span is matched within the unit the renderer passes to Markdown: a line,
or a list item of a quote or a `:::` body joined with its continuation lines. A
fence follows CommonMark with backticks, which is how a Markdown viewer shows
it: it opens on a line of three or more backticks whose info string has no
backtick (```` ```code``` inline ```` is a code span, not a fence), closes on a
line of only backticks, at least as many, and an unclosed fence runs to the end
of the field. A fence only exists in a field that can hold several lines (a
text, a quote, an item, a `:::` body); in a one-line field (a table cell, a
heading, a section title) a line that starts with ```` ``` ```` is prose.
A substituted value cannot change the source's code spans: with the option on, a backtick in a value is shown as a backtick but never pairs with one in the source, and a line break in a value is shown as a line break (`<br>`) without splitting the line or the list item. The `langRuns` derived with the option on describe the same text. A code sample is shown as written, and template
languages (Handlebars, Jinja, Go templates) use `{{ }}` themselves. DocLang is
meant to turn it on for every output; to show a variable's value next to a
command there, write it outside the code.

**A value with line breaks in a heading.** A heading is one line: in a section
title, a level 2-6 heading (flex `##` to `######`, a strict `SECTION`, typed or
not) and their table-of-contents entries, a value with line breaks (LF, CRLF or
CR) is written on one line, in the HTML, the PDF, the DOCX, the PPTX, the AST's
`contentHTML`, `textHTML` and `langRuns`, with or without `--filter`: the line
breaks at its start and end are dropped (the one a YAML block scalar `|` or `>`
leaves at its end included), with the spaces and tabs at the start of its
first line and at the end of its last one, and each line break or run of them
inside it, with the blank lines between them and the spaces around them, is
one space. A value with no line break is written as it is.
With `v: |` holding `uno` and `dos`, `## H {{v}}` is `H uno dos` and
`## H {{v}} más` is `H uno dos más`, also with a blank line between `uno` and
`dos`. A list or a map is written as always (`[a b]`, `map[k:v]`) with each text
in it on one line, keys included: with `l: ["uno\ndos"]`, `## H {{l}}` is
`H [uno dos]`. Two keys of a map that become the same on one line (`"a\n"` and
`"a"`) keep the value of the last one in the order of the original keys, so
the result is the same in every build and every output. The document title
taken from the first `#`, the DOCX section titles, the PPTX one-line fields and
a slide's `title:`, `heading:`, `subtitle:` and `kicker:` (in the HTML, the
PPTX and the AST's `titleHTML`, `headingHTML`, `subtitleHTML` and
`kickerHTML`) use the same rule. In v2.63.0 a level 2-6 heading wrote a line
break (`<br>`, and a Word line break in the DOCX), a raw line break with
`--filter`, and a section title a raw line break in the HTML; from #589 each
line break was a space, so a final one left a trailing space and a blank line
two spaces; until this change the spaces at the end of the last line stayed and
a slide's `title:` kept the line breaks in the HTML. The anchors do not change: a section title's anchor
still drops the break (`# Cap {{v}}` gives `cap-unodos`), and a level 2-6
heading's anchor does not substitute variables. The Markdown output writes
`{{v}}` as written, as before.

**How a value that is not text is written.** A value under `variables:` is
written the same way in every output (HTML, PDF, DOCX, the `*HTML` fields of
the AST) and in the id derived from a section title, with or without
`--filter`, whose JSON round trip used to change it:

- A number is written as JSON writes it, which is JavaScript's `String(n)`: an
  integer with all its digits (`1000000`), a decimal in the shortest form that
  reads back as the same value, without an exponent from 1e-6 up to 1e21
  (`0.00001`, `2.5`) and with one outside that range (`1.5e-7`, `1e+21`). A
  decimal with no fractional part is written as an integer (`1000000.0` is
  `1000000`), and `-0.0` is `0`, also in the AST's `frontMatter.variables`.
  `.nan`, `.inf` and `-.inf`, which JSON cannot carry (a build with `--filter`
  fails on them), are written `NaN`, `+Inf` and `-Inf`.
- "All its digits" holds for an integer within the range of a 64-bit integer
  (signed, or unsigned for a positive one). YAML reads a larger one as a decimal,
  so `99999999999999999999` is written `100000000000000000000`. An integer
  beyond ±2^53 keeps all its digits through `--filter` only if the filter does
  not lose them: a filter that reads the AST's JSON into a double-precision
  number (JavaScript's `JSON.parse`, Node) rounds it, and so does any consumer
  of the JSON that does the same. The core's own JSON reader
  (`FrontMatterNode`'s `UnmarshalJSON`, used by `json.Unmarshal` and by a Go
  filter linked to the core) keeps them.
- A boolean is `true` or `false`.
- An unquoted YAML date is text from the moment the front matter is parsed, in
  any list or map and behind an alias, as a value or as a map key. A date alone
  is written as the author wrote it (`2026-01-01`, `2026-1-1`). A date with a
  time is written in RFC 3339 with its fraction only when it has one, the form
  Go calls `RFC3339Nano`, so it is normalized: `T` between date and time (a
  space becomes `T`), two-digit hours, minutes and seconds
  (`T1:2:3Z` becomes `T01:02:03Z`), the fraction without trailing zeros
  (`.500Z` becomes `.5Z`, `.000Z` is dropped), a zero offset as `Z`
  (`+00:00` becomes `Z`) and a time without a zone as UTC
  (`2026-01-01 10:30:00` becomes `2026-01-01T10:30:00Z`). The AST's
  `frontMatter.variables` carries that string. A quoted date is a string and is
  written as is, except one tagged `!!timestamp` (`!!timestamp "2026-01-01
  10:00:00"`), which is a date and follows these rules. The text no longer
  depends on the time zone of the process: before, with `TZ=America/Mexico_City`,
  `2026-01-01T10:30:00-06:00` was written `2026-01-01 10:30:00 -0600 CST`.
- A list is written `[a b c]` and a map `map[a:1 b:2]` with its keys sorted, each
  value written by these rules. A null value is written `<nil>`.

Changed by issue #560, in DocLang and SlideLang. Without `--filter`, an
unquoted date was written `2026-01-01 00:00:00 +0000 UTC`, a decimal below 1e-4
or a float with seven or more integer digits with an exponent (`1e-05`,
`1e+06`), and `-0.0` as `-0`. With `--filter`, an integer with seven or more
digits was also written with an exponent (`1e+06`), and a date in RFC 3339
(`2026-01-01T00:00:00Z`). The text of a section title that uses such a variable
changes accordingly, and so does its id: a link written against the old id
(`#n-1000000-1e-05-2026-01-01-000000-0000-utc`) no longer reaches it. The id of
a heading of level 2 to 6 comes from its text before substitution and does not
change. A map with a date as a key, which made a build with `--filter` fail
(the key could not be serialized), now builds with and without it. `fmt` now
writes an unquoted date of `variables:` quoted (`d: "2026-01-01"`, before
`d: 2026-01-01T00:00:00Z`) and `-0.0` as `0`, and both read back the same.

A source that went through `fmt` of core v2.62.0 or earlier carries the rewrite
that version made: `d: 2026-01-01` became `d: 2026-01-01T00:00:00Z`. Both wrote
`2026-01-01 00:00:00 +0000 UTC` before; now the original writes `2026-01-01`
and the rewritten one `2026-01-01T00:00:00Z`, so their text and section ids
differ. To get the date alone back, write it again as `2026-01-01`.

**Supported Filters:**
- `currency:code` - Format as currency
- `date:format` - Date formatting
- `upper` - Uppercase
- `lower` - Lowercase
- `title` - Title case

### Emphasis delimiters

`*italic*`, `**bold**`, `***both***`, `==highlight==` and `~~strikethrough~~`
open only when the delimiter is followed by something other than a space (a
Unicode space such as NBSP counts) or the end of the line, so `2 * 3 * 4` and
`a == b == c` stay as text. Closing has no such condition: `**Label: **value`
is bold. A backslash makes a delimiter character literal: `\*`, `\=` and `\~`
show the character without the backslash, except inside a code span or a link
destination. `\_` is not an escape (`_` is not a delimiter in this dialect),
`\\` is kept as written, and `` \` `` is not an escape either. In a DocLang
document every CommonMark escape applies: see
[Inline Markdown in documents](#inline-markdown-in-documents).

### Links and images

Prose fields (paragraphs, list and checklist items, table cells, quotes,
special blocks, columns, metrics, quiz and poll text, headings) accept inline
links and images. In SlideLang the slide's own header lines (title, heading,
subtitle and kicker, in flex and strict) are one-line prose too: they accept
the same inline formatting as a heading, never a list or a block. A DocLang
section title is drawn like a heading; in the TOC, the `<title>` and the page
header it is text without the marks. Its anchor still comes from the source.

```
[link text](destination)
![alt text](destination)
![alt text](destination "title")
![alt text](<path with spaces.png>)
```

Destinations follow CommonMark. A bare destination has no spaces and runs to
the `)` that balances the parentheses opened inside it, so
`[Foo](https://es.wikipedia.org/wiki/Foo_(bar))` keeps its full URL. A
destination between `<` and `>` may contain spaces (and `)`); the brackets are
not part of it. An optional title follows after a space, in `"…"`, `'…'` or
`(…)`; it becomes the `title` attribute, never part of the path (a block image
keeps it as `ImageElement.title`, capability `image-title-v1`). Backslash
escapes (`\)`, `\"`) keep a character from closing the destination or title;
in a title they are resolved, in a destination the backslash is kept as
written. The destination must close on the same line with balanced
parentheses, and `()` is not a link; otherwise the text is not a link and is
kept literally.

Compatibility: a bare destination with spaces that do not start a valid title
(`![a](my photo.png)`, `[a](page one.html)`) is not a link in CommonMark, but
earlier versions read everything up to the balancing `)` as the path. It is
still read that way, with a `LINK001` warning suggesting `<…>` or `%20`.

A block image is a line that is exactly one image, optionally followed by its
`{fit=… focus=… bleed=…}` attributes. A line with two images, or an image and
more text, is a paragraph with inline images. A `{…}` block attached to an
inline image has no inline meaning and is ignored, with an `IMG004` warning.
In the strict dialect the title is the `title:` property of `IMAGE`.

A destination is a URL: a local image path is read from disk percent-decoded
(`my%20dir/a.png` is the file `my dir/a.png`; a `%` that does not start a
valid escape is kept), and an emitted `src`/`href` has its spaces encoded as
`%20`. Complete character references in
the destination, ending in `;` (`&#106;`, `&colon;`, `&amp;`), are decoded
before it is checked; a bare `&name` without `;`, as in a query string
(`?a=1&section=2`), is left as written.

Only `http:`, `https:`, `mailto:`, `tel:`, `ftp:` and scheme-less (relative
or `#anchor`) destinations are emitted. Any other scheme (`javascript:`,
`data:`, `vbscript:`, `file:`, or an unknown one), or a destination that is
not a valid URL, is dropped: a link renders as its text alone, an inline image
as its alt text, and a block image is not drawn. The linter reports each such
destination as `LINK001` (warning). Destinations built from `{{variables}}` are
resolved at render time and are not checked by the linter.

### Inline Markdown in documents

A DocLang document reads its prose as CommonMark with the GitHub extensions. The
rules below apply when it is drawn: `content` keeps what the author wrote, and
`contentHTML` describes the drawn text. An element that is not drawn, because it
only holds a comment or link definitions, has `content` and no `contentHTML`: a
consumer of the JSON AST must not fall back to `content` for it. In a SlideLang
presentation all of this is text, as before. The Go package `core/inline` holds these rules, so every
generator can share them.

- *Comments.* `<!-- … -->` is not drawn, in the middle of a line or as a
  paragraph of its own, and does not reach a heading id, the TOC or an alt text.
  The space beside it goes too. A paragraph, list item, heading or quote that
  only held a comment is not drawn; a table cell stays, empty. A comment in code
  or in the destination of a link is kept, and `<!--` without `-->` is text.
- *Line breaks.* A backslash at the end of a line, and `<br>`, `<br/>` or
  `<br />` in any case, are a line break. In the TOC, the `<title>` and the page
  header they are a space. No other HTML is accepted: `<br class="x">` is text.
- *Autolinks.* `<https://…>` and `<name@example.com>` are links, and so are
  `https://…`, `http://…` and `www.…` on their own. Final punctuation, a `)`
  without its pair and a final entity are left out, as in GitHub. Inside code,
  another link or an image they are text. A host without a dot is accepted
  (`http://localhost:3000`), as GitHub does.
- *Reference links.* `[text][label]`, `[label][]` and `[label]`, and the same
  with an image, take their destination from `[label]: destination "title"`.
  Labels are compared without regard to case or repeated spaces, and the first
  definition wins. `[text][label]` with a label that is not defined is text, and
  so is `[x]`.
- *Escapes.* A backslash before any ASCII punctuation character makes it
  literal. In a formula, `$$…$$` or `\(…\)` in one line or `\[…\]` in one or
  several lines of a paragraph, the backslash belongs to LaTeX and only `\*`, `\=`
  and `\~` are escapes. A defined label such as `a[1]` is not a link there.
- *`\[…\]`.* It is a formula when it closes in the same paragraph, cell or list
  item and what it holds looks like one: it has a LaTeX command (`\frac`,
  `\alpha`) or a power (`x^2`), or it has `=` or `+` and is separated from both
  brackets by a space or a line break (`\[ y = 2 \]`). Otherwise the backslashes
  are escapes, as in CommonMark: `\[Note\]` shows `[Note]`, `\[key=value\]` shows
  `[key=value]`, and `\[^1]` and `\[text](url)` are text.
- *Character references.* `&nbsp;`, `&copy;`, `&#8212;` and the like are drawn
  as their character, never as HTML or as a delimiter: `&lt;b&gt;` shows `<b>`
  and `&#42;a&#42;` shows `*a*`. In code they are text.
- *Formatting and links.* A format contains a whole link or stays inside its
  text: `[Basic*](a) and [Pro*](b)` is two links with an asterisk. The text of a
  link may hold one level of brackets.

A definition that no link uses is hidden only if its destination is certainly an
address: an `http`, `https`, `ftp` or `mailto` URL, `www.…`, a path that starts
with `/`, `./` or `../`, or the lone `#` of a comment, `[//]: # (a comment)`.
Anything else is drawn as the author wrote it: `[Note]: important`,
`[Client]: N/A`, `[Date]: 01/02/2026`, `[Ticket]: #1234`. If a link uses the
label, the definition is hidden whatever its destination is. For a definition
that is not certainly an address, `[TODO]: something else` repeats the label and
does not use it.

A definition is written at the start of a paragraph of a section, one per line.
Consecutive definitions are one `TextElement`, with a line break between them;
its `contentHTML` holds the lines that are drawn, if any. `fmt` writes them back
in place. In strict they are the whole
body of a `TEXT`.

Differences from CommonMark: an unused definition whose destination is not
certainly an address is text, as said above. A definition in a list, a quote, a `:::` block or a
column is text, and so is one whose title is on the next line. An
`[[x](a)]{.class}` span does not hold a link with its own text, only an autolink.
A bare address without `<…>` (`name@example.com`) is not a link.
The titles of diagrams, charts and maps, the labels of a code group and the data
of a map marker are not Markdown: they are drawn as written.

### Footnote definitions (documents)

In a DocLang document, `[^label]: text` defines a footnote. Each definition is
its own paragraph in the AST: a `TextElement` whose `content` starts with
`[^label]:`. There is no footnote node, and the schema does not change.

```
Sales grew 12%[^1] in the north[^north].

[^1]: Audited figures.
[^north]: Three states.

    A second paragraph of the same note.
```

- *Label.* One or more characters other than spaces, control characters,
  brackets and backticks: `1`, `north`, `Ñandú-2`.
- *Definition line.* Up to three columns of indentation, then `[^label]:` and
  the text, which may start on the next line. It opens its own paragraph even
  right after a paragraph, a list or another definition, without a blank line.
  `[^1](url)` is still a link and `[^1]{.danger}` a styled span.
- *Next to a list.* A definition right after a list item, indented less than
  the text of the outermost item, does not break the list: it becomes a
  paragraph after the list, and the items below it keep their level and their
  number (`1.`, definition, `2.` is one list). The text of that definition ends
  at the next line that the list reads as an item, whatever its number.
- *More paragraphs.* After a blank line, a paragraph indented four columns or
  more (a tab counts as four) continues the note. They are kept in the same
  `content`, without the indentation and separated by a blank line. An
  indented list, table, code block or any other block is not part of the note:
  it stays in the body, as before.
- *Where.* Only in the body of a section. Inside a `:::` block, a column, a
  quote, a list item or a table cell the line is text. In a list item that
  includes a line indented to the text of the item: in `1. Step[^1]` followed
  by three spaces and `[^1]: Note`, that line continues the text of the step.
  Task lists, and lists of a document that declares `nested-list-types-v1`,
  have no continuation lines, so there the definition is always the one of
  *Next to a list*, also when it is indented four columns or more under an item
  of a nested list.
- *Strict.* Inside `TEXT`, a line that starts with `[^label]:` opens its own
  note, so one `TEXT` can give several paragraphs. After a blank line, four
  more columns than the `TEXT` body continue the note, and the body's own
  indentation closes it and opens another paragraph. A `TEXT` without
  definitions is one paragraph, blank lines included, as always. Outside
  `TEXT` the line is an error.

`fmt` writes each definition as its own paragraph and restores the indentation
of the ones that follow the first. SlideLang does not read footnotes: there the
line is text.

**This is a behavior change** for documents that already had definitions: up to
v2.76.0 consecutive definitions were joined into one paragraph, together with
the text above them, and `fmt` wrote them on one line.

### Footnote references (documents)

`[^label]` refers to a definition with the same label. Only a complete pair is
a footnote: a reference without a definition, or a definition without a
reference, stays as text. So does a pattern such as `[^abc]` or `[^0-9]+`.

- *Label.* Compared without regard to case (`[^North]` refers to `[^north]:`).
  When two definitions share a label the first one is used and the other stays
  as text.
- *Number.* Notes are numbered from 1 in the order of their first reference,
  whatever their labels and wherever they are defined. Another reference to the
  same note repeats its number.
- *Where.* In paragraphs, headings of any level, lists, tables, quotes, columns,
  and the title and text of a `:::` block. In code, in an equation, in the alt
  text or caption of an image, in the destination of a link and in the author or
  source of a quote, `[^label]` is text.
- *Headings.* The mark is not part of the table of contents or of the page
  title. The id of the heading does not change: the label still counts in it, as
  in any heading.
- *Inside a footnote.* A reference in the text of a definition is text: a note
  does not hold another one.
- *Links and spans.* `[^1](url)` is a link and `[^1]{.danger}` a styled span. A
  reference in the text of a link is written as a number that is not a link in
  HTML, since a link cannot hold another.
- *Escapes and comments.* `\[^1]` and a mark inside a comment are not
  references.
- *Variables.* References are read before `{{variables}}` are replaced: a
  `[^1]` in the value of a variable is text.

The linter warns about what stays as text. None of these stop a build:

| Rule | Meaning |
|---|---|
| `FOOTNOTE001` | A reference without a definition. A mark that looks like a pattern is not reported |
| `FOOTNOTE002` | A definition without a reference |
| `FOOTNOTE003` | A definition whose label is already taken |
| `FOOTNOTE004` | A reference inside a definition |
| `FOOTNOTE005` | A reference in a plain text field, such as an alt text, a caption or the author of a quote |
| `FOOTNOTE006` | A definition inside a list item or another block |
| `FOOTNOTE007` | A list, table, code block or other block indented under a definition (flex) |

The AST keeps references and definitions as text, `contentHTML` included. The
pairs come from the Go package `core/footnotes`, so every output gives a note the
same number. The document HTML draws them when `DocumentHTMLOptions.Footnotes`
is on, which it is not by default: each reference is a numbered link, and the
notes go at the end of the document in a `doc-endnotes` section, each with a link
back to every reference.

### Comments

In a document `<!-- … -->` is not drawn (see
[Inline Markdown in documents](#inline-markdown-in-documents)). There is no
line-comment syntax. A line that starts with `//` is text in flex.
In strict it is not an element: a `SLIDE` body discards it with the
`STRICT003` warning and a `SECTION` body reports it as an error.

A DocLang document has HTML comments. One that starts its line and ends a line is
a **block comment**, a `text` element of its own whose `content` is the comment
as written, blank lines included, without the indentation of its first line.
Nothing inside it is read: no heading, list, fence, footnote definition, `:::` or
`---`. Text after the `-->` of a comment of several lines is part of the element.
`doclang fmt` keeps comments.

```markdown
<!-- Reviewed by legal.

## Pending section
-->
```

- A block comment ends a paragraph, as in CommonMark.
- Next to a list item, or separated from one by a single blank line and either
  indented to its text or followed by another item, it does not end the list or
  restart its numbers: the element goes after the list, as a footnote definition
  does. With a blank line on each side and no indentation it separates two lists,
  the usual Markdown idiom.
- In a `:::` block it stays in the `content` of the block, and a `:::` inside it
  does not close the block. In a strict `TEXT`, `POINTS` or `CHECKLIST`, or
  between two elements of a `SECTION`, it is a `text` element of its own.
- A comment with text before it, or after it on the same line (`<!-- a --> b`),
  is part of its paragraph or list item. A `<!--` without a `-->` is text, and so
  is one in a strict document that would only end in another `SECTION`.
- In code, a comment is code. An `@include` line is expanded before comments are
  read, also inside one.
- A comment does not cross the limit of a file. A `<!--` without its `-->` in an
  included file is text, as in that file alone, whatever the document that
  includes it has below; the same holds for one in the root. In a block comment
  that opens and closes in its own file, a `-->` of a file included inside it does
  not end it. The expanded text writes them as `\<!--` and `--\>`, on the same
  line.

In a presentation `<!--` is text, as before.

### Underlined headings (documents)

In the body of a section of a flex DocLang document, a line of only `=` or only
`-` under a paragraph makes it a heading, as in CommonMark: `=` is a `#` (it
opens a section) and `-` is a `##`. `doclang fmt` writes the `#` form.

```markdown
Quarterly report
================

Results
-------
```

- The whole paragraph is the heading, joined with spaces, also when it has several
  lines. The underline may be of any length and has at most three columns of
  indentation.
- Up to v2.76.0 a `---` right under a paragraph was ignored as a separator. Now it
  is a heading; leave a blank line above a separator. Under a list, a quote, a
  table, an image, a heading or a footnote definition it is still ignored.
- On its own, a line of three or more `-` is ignored, as `---` and `***` are. Up to
  v2.76.0 four or more were text.
- Only `=` and `-` underline. `***` or `___` right below a paragraph ends it and
  is dropped, like any horizontal rule. v2.77.0 read it as an underline.
- A text in a column or in a `:::` block, and a presentation, have no underlined
  headings.

### Quotes with several paragraphs (documents)

The HTML of a document draws every paragraph of a quote in its own `<p>`, in flex
(an empty `>` line) and in strict (a blank line). Lines that start with another
`>` are a quote inside the quote, up to 16 levels, and the lines after them
without a `>` continue its last paragraph, as in CommonMark. A list or a code
fence inside the nested quote reads as in the outer one. The AST does not change:
the whole quote is one `QuoteElement` whose `content` keeps the blank lines and
the inner `>`, and its `contentHTML` is still the one-paragraph inline Markdown.
Up to v2.76.0 the paragraphs were joined with nothing between them and the inner
`>` was drawn. A presentation still draws a quote in one `<p>`.

### Hard line breaks (documents)

The lines of a paragraph, a list item, a task or a footnote are joined with a
space. In a DocLang document a line that ends in two or more spaces, or in a
backslash, breaks there, as in CommonMark:

```markdown
12 Main Street\
Springfield
```

`content` carries the break as a backslash and a newline, whichever way it was
written: `"12 Main Street\\\nSpringfield"` in JSON. `doclang fmt` writes the
backslash. `<br>` stays in `content` as written.

- The break needs another line of the same block below it. At the end of a
  paragraph, or before a line that opens a list or another block, two spaces are
  dropped and a backslash is text.
- Inside a code span there is no break, and an escaped backslash (`\\`) is not one.
- A quote already keeps its line breaks in `content`; a hard break adds the
  backslash to its line, except inside a code block. A `:::` body does not need
  one: each of its lines is already a line of its own.
- In a strict `TEXT` or `CHECKLIST` the same rule applies to the lines of the
  body. A strict `POINTS` item, and an item of a flex list with
  `nested-list-types-v1` or `list-start-v1`, has one line; after a hard break it
  goes on in the next one.
- A line that ends in a backslash and spaces (`a\  `) does not break. CommonMark
  breaks there and keeps the backslash.

In a presentation these lines are joined with a space, and the backslash stays,
as before.

### Hard line breaks (presentations)

With frontmatter `ast_capabilities: [hard-breaks-v1]`, a `<br>` written inside a
paragraph (`TEXT`) or a list item of a slide, at any depth and in any mode,
breaks the line there, in the HTML, the PDF and the PPTX:

```slidelang
SLIDE content
  title: "Offices"
  TEXT
    12 Main Street<br>Springfield
  POINTS
    - Support<br>Monday to Friday
```

- `<br/>` and `<br />` are the same, in any letter case. What follows the break is
  still the same source line, so `<br>- x` or `<br>1. x` opens no list.
- `\<br>` is the text `<br>`, and `\\<br>` a backslash and a break. Inside a code
  span, and in the destination or title of a link or an image, `<br>` is text.
- `content` keeps the `<br>` as written and `contentHTML` carries it as a
  break; `schemaVersion` is 2.28.0. `fmt` writes it back unchanged.
- Titles, headings, table cells, quotes, checklists, `:::` bodies and presenter
  notes do not read it, nor does a `<br>` in the value of a `{{variable}}`.

Without the declaration `<br>` is text in a presentation. See
[Portable hard line breaks](../../docs/portable-hard-breaks.md).

### Directives

Directives control slide and element behavior:

| Directive | Syntax | Description |
|-----------|--------|-------------|
| `@notes` | `@notes: content` | Presenter notes |
| `@background` | `@background: color\|image` | Slide background |
| `@transition` | `@transition type="fade"` | Slide transition |
| `@timer` | `@timer: seconds` | Slide timing |

In one-line notes, quotes around the text are optional: one pair is dropped
when the text begins and ends with `"`. Any other quote is part of the text, so
notes that themselves begin and end with a quote need a second pair
(`@notes ""One" and "two""`) or the multi-line form, whose lines keep their
quotes.

`@notes:` or `@notes` alone on its line opens multi-line notes: the lines
that follow it, trimmed, up to a blank line (after the first note), a line
that starts with `@`, `---` or `#`, or the end of the container. Indentation
does not end them, so in strict an element written right after the notes, at
their indentation, is read as notes text. That reading does not change, but it
is reported with `DIRECTIVE005`, a warning, when the notes take in a line at
the indentation of `@notes`, or less, that opens an element in the form that
element accepts, with the same test as `TEXT002`: `TEXT`, `POINTS`,
`CHECKLIST`, `QUOTE`, `TABLE`, `IMAGE` or `CODE` in that form (`TEXT hola`
and `QUOTE de Ana` included, since those read the text on their line), a `:::type`
block, a `<<…>>` tag an element recognizes, a `| … |` table row, or
`SECTION "…"` inside a `SLIDE`. A line indented deeper than `@notes` (the form
`fmt` writes), prose, `- item`, `key: value`, `TEXTO` or `POINTS uno` is not
reported. `DIRECTIVE005` covers the `@notes` line through the last note and
names the element's line by its content; to fix it, indent the notes under
`@notes`, or leave a blank line between the notes and the element. When the
notes start after a blank line (`@notes`, a blank line, the notes), the count
of their lines skips that blank line, so the last notes are also read again
after them, as before and as in flex.

**This is a behavior change**: in strict, a `SLIDE` or `SECTION` at column 0
also ends the notes. Before, the notes took it in and the parser stopped with
an internal error, so no document that built changes. Flex does not change.
`fmt` writes a blank line after multi-line notes, also inside a typed column.

`@include path` on a line of its own is replaced by the content of that file
before the source is parsed (`slidelang build`, `doclang build`; `fmt` and the
MCP `get_ast`/`lint` tools keep the line as written). By default the line is
expanded wherever it is, inside code too. With `include.ExpandOptions`'s
`KeepIncludesInCode`, a line inside a code body (a strict `CODE` block, a fenced
code block, a `:::code-group`) is code, as the parser reads it, and is left as
written. What counts as a code body is what the document's AST holds as code,
read as `doclang` reads it (`get_ast`, `lint`, `build`: the document grammar,
with flex normalization): an `@include` is kept if that AST has it inside a
code block. Each file decides its own `@include` lines on its own text,
unexpanded, as `get_ast` would read it with the root's dialect: the root
document on its source, an included file on its content (without its
frontmatter) read with the root's dialect (in strict, as the body of a section when it does not start
with `SECTION`). What a sibling file or the including document opens or closes
does not change a file's decisions.

A code body ends where the parser ends it: a strict `CODE` body is the lines
indented deeper than `CODE`, so an `@include` at column 0, or at the
indentation of `CODE`, is not code and is expanded; an `@include` line that is
part of the code is indented under `CODE` like the rest of the body.

With `KeepIncludesInCode` and `Presentation` the source is a presentation:
code is what the presentation AST (the `slidelang` grammar, `SLIDE` blocks)
holds as code, and an included file that does not start with `SLIDE` is read
as the body of a `SLIDE`. An `@include` without the two spaces of a `SLIDE`
body cuts the `SLIDE` in the unexpanded text, so when one of those is not code,
the file is read again with them as blank lines to decide what is code below
them; they are still expanded. Before, the classification read a `.slidelang`
source with the document grammar, which has no `SLIDE`, so the `@include` of a
`CODE` body was expanded, and a file without the body's indentation cut the
`CODE` ("unexpected content"). With `Presentation`, an included file is not a
container: what it leaves open is not closed, as in the default expansion, and
every other `@include` expands as before. `slidelang build` does not set these
options yet, so it still expands an `@include` inside code.

With the option, an included file is also a container: a block whose body is
read literally (a code, diagram, chart or map fence; a native `@startuml`
PlantUML block; a `$$` block; a `:::code-group`, with its open tab and its
legacy `:::code-item` blocks) that the file opens and does not close ends where
the file ends, as an unclosed fence ends with its container block in CommonMark
(§4.5). The expansion adds the closing lines that what is open needs
(the fence's own run, ```` ``` ```` or ```` ```` ```` or `~~~`, for a code,
diagram, chart or map fence; `@enduml`; `$$`; the tab's run for an open tab,
`:::` for each open `:::code-item` and `:::` for the group, in that order). Their origin is the `@include` line. **This is a
behavior change: the including document no longer closes a block that an
included file opens.** A file that opens a fence for the lines after its
`@include` to fill and close now gets that fence closed at its own end, and
those lines are read on their own; `doclang build` warns with `INCLUDE002` on
the `@include` line, naming the file and the line that opens the block. A math
fence is never left open: the parser reads it as math only when a closing
fence follows, so an unclosed ```` ```math ```` or ```` ````math ```` is a code
fence and an unclosed `~~~math` is text, which takes in nothing. A `~~~` code
fence that does not close in the file can close in the including document, so
the file is parsed. A `$$` line right after a paragraph line is text of that
paragraph.

What a file leaves open is read on that file alone, without the parser, with
the parser's opening and closing rules for these blocks. When those rules
find something open, the parser checks it in the expanded text, once for all
files: a prose line after the file has to fall inside the body that the file's
opening line opens, and a prose line after the closing lines has to fall in
prose. If the first does not, the file leaves nothing open there (what
surrounds it reads it differently) and gets no closing lines; if the second
does not, the closing lines are looked for with the parser on the file alone.
A file right after a paragraph line of the including document, with no blank
line between, is read after that line, since the paragraph takes in a `$$`
first line. Where the rules cannot tell (a `<<...>>` tag, an indented fence, a
`$$` after a paragraph line, a math fence inside a `:::` block, where the
parser does not look for its closing fence), the file alone is parsed: once
without closing lines to find which body takes in a line after the file and
which line opens it, and once with them. When the rules find nothing open,
nothing is checked: if the parser would read something open there, the file
behaves as without the option. A block that no closing line closes stays as it
was, and `INCLUDE002` says so on its opening line. A `:::` prose block (a
callout, a column) left open is not closed: its content is prose and does not
change what is code. A file whose `@include` line is inside a diagram, chart,
map or math body of the including document (the line is expanded there and the
file becomes part of that body) is not closed either; one inside a `:::` prose
block is closed, as content of that block. In strict nothing is closed: a
strict `CODE` body ends by indentation. Flex normalization runs on the whole
expanded text, so where it reads a construct differently in context, the
result can still differ.

`@include` lines in the root's frontmatter are expanded first, and the dialect
comes from the expanded frontmatter. There is one parse per distinct file
with `@include` lines; one of the expanded text when some file was closed,
plus one per round that corrects closing lines that change what follows (every
copy of the same file is corrected in the same round; at most eight rounds,
and closing lines still unchecked then are removed and the block is reported
as not closed); and two of a file alone only when the rules cannot tell what
it leaves open. The lines kept that way are reported to the caller, and
a kept line's path is never opened. This "code" is not the same as the literal-code option's: a fence
written inside a quote is code for `LiteralCode`, but the AST has no code block
there, and an `@include` line between two `> ```` lines ends the quote and is
expanded. The option uses the document grammar, so it is for DocLang: a
`.slidelang` source is not classified correctly. Diagram, chart, map and math
bodies are not code: an `@include` line there is always expanded. DocLang is
meant to use this option; SlideLang keeps expanding everywhere.

### Special Blocks

Special blocks provide structured content:

| Block Type | Usage | Description |
|------------|-------|-------------|
| `info` | `::: info` | Information callout |
| `warning` | `::: warning` | Warning callout |
| `success` | `::: success` | Success callout |
| `danger` | `::: danger` | Danger callout |
| `tip` | `::: tip` | Tip callout |
| `left` | `::: left` | Left column |
| `right` | `::: right` | Right column |
| `highlight` | `::: highlight` | Highlighted content |
| `code-group` | `::: code-group` | Grouped code blocks |

In a DocLang document a GitHub alert, a quote whose first line is only its type,
is one of these blocks. `[!NOTE]` is `note`, `[!TIP]` is `tip`, `[!IMPORTANT]` is
`info`, `[!WARNING]` is `warning` and `[!CAUTION]` is `danger`, in any case.
`doclang fmt` writes the `:::` form:

```markdown
> [!WARNING]
> Back up the database first.
```

Any other type, a type with text on its line or with no body, and an alert whose
body has a `:::` or `---` line that would end the block, stay a quote. In a
presentation all of them are quotes, as before.

A block ends at its own `:::` line. A block that is never closed takes
everything up to the next `---`, the next `SLIDE`/`SECTION` at column 0, or the
end of the file as its content, exactly as before; that is the `SPECIAL002`
diagnostic on the line that opened it. It is an error in a strict document and a
warning in a slide (strict or flex) and in a flex document. In strict, the message
names the first element keyword written at the block's own indentation inside
the swallowed content, which is usually where the closing `:::` was meant to go.
A closed block may still contain such a keyword: `CODE` between `:::info` and its
`:::` is a nested code element, not a hint.

#### Typed special blocks

A flex block fills two views of its body: `content` (the trimmed raw lines) and,
when a line is recognized as a heading, fenced code, a pipe table, an image, a
chart or a nested block, `elements` (with the loose prose between them as text
elements). The recognizers are flex's. A strict block reads its body with strict's
own, which do not include headings or fences, so the same lines give an empty
`elements`.

A `typed` attribute on the opening line of a **strict** block (`:::card{typed}`,
`:::details{typed} Advanced settings`, `:::card{type="success" typed}`) reads the
body with the flex recognizers, so that `content` and `elements` equal what the
flex block with that body produces. There is no general attribute reader: the text
inside the braces stays in the block type, as it always did, and the flag is
detected as a word inside the braces. Words are separated by spaces or commas
outside quotes, so `{ typed }`, `{typed}` and `{type="x",typed}` are all the flag;
`typed` has to be the whole word (`untyped`, `typed-x`, `typed=false` and `TYPED`
are not) and not inside quotes. The block type is what is left, with the other
attributes separated by one space: `:::card{type="success" typed}` has the block
type `card{type="success"}`, the same as the flex block. `slidelang fmt` writes it
where strict would otherwise lose the nested elements, and only if the text then
reads back with the same elements.

The typed reading removes from the lines that follow only the indentation of the
opening line. A body indented deeper than its opening line keeps the extra
indentation inside nested code, which a flex block (whose body is flush with its
opening) never has, so `slidelang fmt` writes the body flush with the opening line.
`fmt` refuses a flex block whose type already contains the word `typed` inside
braces, since writing it would read back as the flag.

It is an attribute and not a word of the title so that it never meets one: a title
such as "Dynamically typed" is a title with or without nested elements, and no
existing source reads differently.

This is deliberately not the same form as a typed grid column (`::: column typed`,
`<<column typed>>`). A column has no title, so a trailing word is unambiguous there,
and only `elements` is filled while `content` is empty: a flex column never had
`elements`, so its typed form is a new shape. A flex block has always filled both
views, so the strict form has to reproduce both to build the same AST, and it
carries the marker in the block's attribute list, which is where block options
already live (`:::card{type="success"}`).

The attribute applies to any strict `:::` block, because they share one parser, and
matters for the ones whose body holds nested elements: `card` (and its `type`
variants), `columns`, `tabs`, `accordion`, `details`, `reveal`, and the callouts
`info`, `warning`, `danger`, `success`, `tip`, `note`, `example`, `left`, `right`
and `highlight`. Flex needs no marker: there `{typed}` stays part of the block type
like any other attribute.

Grid and column are **not** special blocks — despite sharing the `:::` sigil
in flex mode, they parse into their own typed `GridElement`/`ColumnElement`,
not a generic special block, and have a different strict-mode spelling. See
"Grid and Column Layouts" below.

#### Grid and Column Layouts

Grid layouts provide flexible content organization with automatic responsive
behavior. **The spelling is mode-specific — this is the one place strict and
flex genuinely disagree on syntax for the same element:**

**Flex** uses the `:::`-delimited form, sharing its sigil with special blocks:
```slidelang
::: grid
::: column
Content for first column
:::
::: column
Content for second column
:::
:::
```

The markers can also be written without the space, `:::grid` and `:::column`
(and `:::column typed`), the way `:::info` is the same block as `::: info`;
they give the same `GridElement`/`ColumnElement`. Without the space the word
has to be whole: `:::columns`, `:::gridlock` and `:::grid-note` are still
special blocks.

**Strict** uses the `<<...>>` delimited-block form, consistent with the
other strict embedded elements (`<<mermaid>>`, `<<chart>>`, `<<map>>`), with
`<<column>>` introducing each column and `<<end>>` closing the block:
```slidelang
<<grid>>
<<column>>
Content for first column
<<column>>
Content for second column
<<end>>
```

The flex `::: grid` / `::: column` form is a syntax error in strict mode —
it is not recognized, translated, or accepted there. Both forms produce the
same typed `GridElement`/`ColumnElement` pair.

##### Typed columns

By default a column body is raw text, stored in `ColumnElement.content`, so an
element inside it cannot carry a `<!-- node-id: Name -->` identity. A column
opts into a typed body with its own opening marker: `<<column typed>>` in
strict and `::: column typed` in flex. The marker must be exactly that text
(after trimming); any other suffix leaves the column raw. Raw and typed columns
can be mixed in one grid.

```slidelang
<<grid>>
<<column typed>>
  <!-- node-id: ColTextA -->
  TEXT
    Left side.
<<column>>
Right side.
<<end>>
```

In strict, the body of a typed column is the run of lines indented deeper than
the marker, parsed with the grammar of a `SLIDE` body; because it is delimited by
indentation, an element inside it (a chart, a quiz) closes with its own
`<<end>>` without closing the grid. In flex the body is ordinary flex content,
ending at `:::`, the next `::: column` or a strict slide boundary (a `## Heading` or `---` inside it stays in the column as text).
The parser fills `ColumnElement.elements` and leaves `content` empty. A
property line, a `SECTION` heading or a nested grid inside a typed column is an
error, and a heading line is plain text (`TextElement`), never a typed heading.
In the HTML, the PDF and the DOCX of a document, an unindented `## x`, `### x`
or `#### x` line in a column, raw or typed, is a column subtitle: its text
without the `#`, in bold, as a paragraph of its own (`<p
class="grid-column-subtitle"><strong>x</strong></p>`). It is not a heading: it
has no id, it is not in the table of contents and a `#id` link does not reach
it. Whether a line is a subtitle is decided on the source, before `{{variables}}`
are substituted. A line with five `#`, a `<h3>` written in the source, a `###`
followed only by spaces, a line inside a code fence of the column (the
`## comment` of a ```` ```bash ````, by the code-fence rule) and, in a raw
column, an indented line stay text as written (in a typed column the parser
drops a line's indentation, so an indented `### x` is a subtitle there). In a
typed column the subtitle is the whole text element the line starts (the parser
joins to it the lines that follow up to a blank line in flex, and the whole
`TEXT` in strict). A SlideLang deck draws the line as written.
`slidelang fmt` writes a column with `elements` as `<<column typed>>` and
round-trips it, `nodeId` included. This adds no schema field or version:
`ColumnElement.elements` is part of the 2.14.0 contract. See
`docs/portable-typed-columns.md` for the full design.

**Features:**
- Automatic equal-width columns
- Responsive breakpoints (collapses to single column on mobile)
- Support for nested content (lists, text, images, etc.)
- CSS Grid implementation with `.slidelang-grid` and `.slidelang-grid-cols-*` classes

**Use Cases:**
- Before/after comparisons
- Feature comparisons
- Multi-step processes
- Organized information display

### Embedded Elements

Embedded elements add rich content:

| Element | Syntax | Description |
|---------|--------|-------------|
| Charts | `<<chart: type>>` or `<<chart` … `<<end>>`, or a fenced ` ```chart ` block (flex only, JSON body) | Data visualizations |
| Diagrams | `<<mermaid>>` or `<<mermaid title="…">>`, or a fenced ` ```mermaid ` block (flex only) | Mermaid diagrams; `title` is the figure caption |
| Maps | `<<map>>` or `<<map attr="…">>`, or a fenced ` ```map ` block (flex only, JSON body) | Geographic maps; the body ends at `<</map>>` or at the first line the map parser does not recognize (a `<<end>>` is not read by the map parser) |
| Grid | `<<grid>>` / `<<column>>` / `<<end>>` | Column layouts — see "Grid and Column Layouts" above |
| Quiz | `<<quiz>>` … `<<end>>` | Multiple-choice question with a correct answer — see "Quiz and Poll" below |
| Poll | `<<poll>>` … `<<end>>` | Question without a correct answer — see "Quiz and Poll" below |

A chart's type goes after a colon. `<<chart>>` and the attribute form
`<<chart type="bar">>` are not charts: in flex the line is dropped with the
`FLEX001` warning, as any line no element reads, and its message says how to
write it (`<<chart: bar>>`, with the type the attribute named); the lines
below it are read as what they are on their own.

`<<plantuml>>` accepts the same `title="…"` caption; a chart's caption is its
existing `title:` property. The only attribute either
diagram tag accepts is `title`; anything else is an error. `<<video …>>` and
`<<audio …>>` accept `src`, `poster` (video), `caption`, `controls`,
`autoplay`, `loop` and `muted` (`src` and `poster` are references that the
toolchain never downloads); any other attribute is reported as warning
`MEDIA001`, and `poster`/`caption` move the document to schema 2.18.0 with the
inferred capability `media-figure-v1`. In chart `data`, `null` is a missing
value kept in its column. A map marker without usable coordinates is an error,
reported on the marker's line (the `- lat:` line of a marker with no `lng:`);
inside a `:::` block it is the `SPECIAL003` warning, on the same line. Only the
first such marker of a map is reported. In the fenced JSON form the error stays
on the opening line.
See [figures and media](../../docs/portable-figures-media.md).

The fenced form (`` ```lang `` … `` ``` ``, with any fence of the code-fence
rule: four or more backticks, or tildes) exists so a markdown-savvy author or an LLM writing loose
markdown can drop in a code fence instead of learning the native tag — it is
recognized in **flex mode only** (strict is keyword-driven and has no fence
syntax at all). For charts and maps, the fenced body must be a single JSON
object — it is the only body shape the fence supports, unlike the native tags,
which additionally accept a YAML-ish `key: value` property block (charts) or
`key: value`/`marker:` lines (maps). A chart's fenced JSON becomes its raw
Chart.js config, same as `<<chart` followed directly by a `{`-prefixed JSON
block; a map's fenced JSON is a plain data serialization (`center`, `zoom`,
`markers: [{position: [lat, lng], popup: "…"}, …]`, `type`, `heatmap`, `title`,
`width`, `height`) translated into the same fields the native `<<map>>`
properties populate (in the native body, `center:` takes `lat, lng` or, as in
the JSON, `[lat, lng]`: `center: [39.8283, -98.5795]`; before, the bracketed
form read neither coordinate and the map was centered at 0, 0) — a map has no raw-passthrough mode, since it carries no
third-party config to preserve verbatim. Invalid JSON in either fenced form is
reported (`CHART002`/`MAP002`) and the element renders with no data, same
severity as its native-tag equivalent.

**Tag boundaries.** A tag that takes no attributes — `<<quiz>>`, `<<poll>>`,
`<<grid>>` — must be written **alone on its line**. `<<quiz>>anything` is not a
quiz in either dialect: it is ordinary content, and in `strict` the line is
reported as unrecognized (a warning in presentations, an error in documents,
which is the same severity split every unrecognized line gets).

A tag that does take attributes — `<<map …>>`, `<<chart: …>>`, `<<video …>>` —
matches only on a **whole-word** tag name. `<<mapa>>`, `<<charts>>` and
`<<videofoo …>>` are not mistyped tags that get parsed anyway; they are ordinary
content. This matters more than it looks: a tag matched on a loose prefix
consumes the lines under it, so a mistyped `<<mapa>>` above a `title:` used to
absorb the slide's title and leave the slide untitled, with nothing reported.

The same tags must also **close exactly once, on the line they open**. All
three of these are ordinary content, not charts: `<<chart: bar` (no `>>`),
`<<chart: bar>>trailing` (text after the close), and `<<chart: bar>>junk>>`
(a second `>>`). The one exception is the multi-line opener `<<chart`, written
alone on its line and closed by `<<end>>`: it carries no `>>` by definition.

A tag that takes **no** attributes closes by being the whole line:
`<<mermaid>>`, `<<plantuml>>` and `<<math>>` match only when nothing follows
them, the same rule `<<quiz>>`, `<<poll>>` and `<<grid>>` already had in the
strict dialect.

### Math blocks

Block equations use raw LaTeX. The portable, canonical form is an explicitly
closed `<<math>>` block. It may include a prose `caption:` and a cross-reference
`label:` after the LaTeX body, using the same quoted metadata syntax as images
and tables:

```
<<math>>
E = mc^2
caption: "Mass-energy equivalence"
label: "eq:einstein"
<<end>>
```

`caption:` is not part of the LaTeX content. A labeled equation receives its
equation number during the cross-reference pass; an unlabeled equation remains
unnumbered. In the flex dialect, `$$ ... $$` remains supported for backwards
compatibility, and a fenced ` ```math ` or `~~~math` block (the form GitHub and
GitLab render) is also an equation, in documents and in flex decks alike; neither
can carry `caption:` or `label:` metadata. The fence's info string must be exactly
`math` (` ```mathematica ` is a code block). As in CommonMark, it closes on a line
of the same fence character at least as long as the opening one. A fence that is
never closed is not an equation: ` ``` ` stays a code block (whose language,
`math`, `fmt` of a flex document cannot write back, since a closed ` ```math `
fence is an equation: it asks for `--strict`), and a `~~~math`
line at the start of an element is dropped with `FLEX001` (right below a
paragraph line it is text of the paragraph).
Formatters canonicalize block equations, the fence included, to the `<<math>>`
form so that metadata is retained.

A `$$` line that has another `$$` after the opening one is a one-line
formula, closed by its last `$$`, and the text after that `$$` is read as if
it started the line: almost always a paragraph, which goes on on the next
lines like any paragraph up to a blank line, a line that starts with `$$`
(another formula), a `---` or a `# ` or `## ` heading (the next slide or
section). `$$E = mc^2$$.` is the formula `E = mc^2` followed by a paragraph
`.`; `$$E = mc^2$$, donde` and the line below it are the formula and the
paragraph `, donde …`; `$$a = b$$,` and `$$c = d$$.` on the next line are two
formulas, each followed by its punctuation. Text that opens another element
is that element (`$$x$$ - a` is a formula and a list), a `---` or `***` there
is dropped, and a heading there (`$$x$$ ## B`) stays as text, which `fmt` of a
document then writes back as a heading. What follows the `$$` starts on the
formula's line, in its own column, so a `<!-- node-id -->` above the line
belongs to the formula. The last `$$` of the line closes it, so `$$a$$, $$b$$.`
is the formula `a$$, $$b` followed by `.`, and a `$$` inside inline code on
that line counts too.

Inside an open `$$` block (without `math-source-v1`), a line that starts with
`$$` closes it the same way: `$$.`, `$$, donde`, `$$ (1)` or
`$$ \begin{aligned}` close the block, and what follows the `$$` is read as
above, prose or not. Neither its first word nor its characters tell
`$$ E = energía, m = masa.` (prose) from `$$ E = mc^2` (a formula of its own),
and an open block above it is already broken input, so the line always
closes. A line ending in `$$` still closes it, `$$ $$` and `$$$$` included. A
line that is itself a one-line formula (`$$ F $$`, `$$x$$.`) does not close
it: the block above has no close (`MATH002`) and ends before that line, which
is a formula of its own. This is how Markdown with math and MathJax read a
`$$ … $$` in running text, and how browser-mode HTML already typeset that
line when it was a paragraph. A line that is only `$$$$` without
`math-source-v1` still opens a block, as before. With `math-source-v1` the line
is read as written, like a closing line: it is a one-line formula only if it
ends in `$$`, so `$$E = mc^2$$.` opens a block, which is an error with no
close.

A flex `$$` or `<<math>>` block that never reaches its close (a line ending in
`$$`, a `<<end>>`) ends before the first `# ` or `## ` heading below it, which
in a deck opens the next slide and in a document the next section or
subsection (LaTeX has no such lines), or else at the next `---` or the end of
what contains it, without the blank lines before that point, and gets the
warning `MATH002` on its opening line, in the column of its `$$` or
`<<math>>`. A block that reaches its close keeps
every line up to it, headings included, as a strict body that reaches its
close does: a close of a formula further down can not be told from the
block's own. So an unclosed `$$` on one slide still runs on to a slide further
down that has a formula, and stops at that formula's first line that ends in
`$$`.

**This is a behavior change.** Up to v2.63.0 the line had to end in `$$`:
`$$E = mc^2$$.` opened a block with no close, and an unclosed block ran on to
the next `---` or the end of the file with no diagnostic, so it took in every
slide or section below it, and `fmt` then failed with `legacy math cannot
preserve whitespace`. The AST of those sources changes: the formula, a new
paragraph after it, and the slides or sections that were text of the formula.

An equation can also carry an already-rendered image in the AST
(`MathElement.image`, capability `math-image-v1`, schema 2.27.0). It has no
source syntax: an external filter (`doclang build --filter`) that draws the
equations itself sets it. The element is still an equation, so its number,
anchor, caption and every `\ref` to its label are unchanged, and `content`
keeps the LaTeX, which is the image's alternative text. HTML, PDF and DOCX
draw the image instead of typesetting the LaTeX, so DOCX needs no Chromium
for it (unless the image is an SVG). The image resolves like a block image's
`source`, relative to the source file. Outputs that read the file at build
time (PDF, `offline-inline` HTML, DOCX) confine it to the asset root and
inline or embed it; `offline-assets` HTML does not show a path that escapes
the asset root; browser-mode HTML keeps the `src` as written, like any image.
A remote image is not fetched by build-time outputs unless remote images are
allowed, and DOCX never fetches it. An image that cannot be shown leaves the
"equation not available" marker, with the equation number. The render is
sized by its physical resolution: a local PNG with a `pHYs` chunk is drawn at
pixels × 96 / DPI CSS pixels in HTML and PDF (so a 400×80 render at 192 DPI
is 200 CSS px, 2.08 in), the same size DOCX gives it, and still capped at
the column width; without `pHYs` it is drawn at its pixel size. This applies
only to equation images, not to block images. Formatters reject an equation
with an image, since writing it back to source would lose the render.

This section is about the `<<…>>` family only. The `:::` blocks match their
name on a loose prefix and have no boundary of their own — `::: gridJUNK` is
still parsed, and consumes the lines under it exactly as a mistyped `<<…>>` tag
used to. That is tracked separately in
[toolchain#307](https://github.com/ziradocs/toolchain/issues/307).

The three halves of the rule exist for the same reason and are worth naming
separately, because closing one and calling the boundary done is how the other
two survived: the opening boundary decides whether a *mistyped* tag is reparsed
as something else, the terminator decides whether an *unfinished* one is, and
requiring the terminator to be unique decides whether a *well-formed tag with
text glued after it* is. A tag that gets reparsed anyway consumes the lines
below it, which in a slide are its properties.

### Layout options

A slide's layout can carry **options** that change how its content is arranged.
They are declared per layout — an option written on a layout that does not
accept it is reported, not silently ignored.

| Option | Layouts | Values |
|---|---|---|
| `columns` | `comparison`, `stats`, `dashboard`, `call_to_action` | an integer from 1 to 4 |
| `align` | `hero`, `testimonial`, `call_to_action` | `left` or `center` |

**Flex** puts them in the same block as `layout:`; the order inside the block
does not matter.

```slidelang
---
layout: comparison
columns: 2
---
## Two side by side
```

Consecutive metadata blocks before the same slide are one declaration. A block
that does not write `layout:` inherits the layout the previous one set, and its
options are **added** to those already declared:

```slidelang
---
layout: call_to_action
columns: 2
---
---
align: left
---
## Both options apply
```

A block that **does** write `layout:` starts over: the options carried so far
belonged to the previous layout, and applying them to the new one would invent a
declaration nobody wrote. Inheritance never crosses a slide — the layout and its
options are consumed by the block that follows them.

**Strict** puts them as properties under the `SLIDE` line, like `title:`:

```slidelang
SLIDE comparison
  title: "Two side by side"
  columns: 2
```

A value outside its range is reported (`FLEX004` in flex, a parse error in
strict) and the option is dropped — never applied halfway. They travel in the
AST as `layout_config`, and the HTML emits them as `data-layout-*` attributes,
so a theme can react to them in pure CSS.

### Quiz and Poll

`<<quiz>>` and `<<poll>>` carry a **YAML body**, unlike the other embedded
elements. They are valid in both dialects and in both modes.

```slidelang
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
options: ["Beginner", "Intermediate", "Advanced", "Expert"]
multiple: false
<<end>>
```

| Key | Element | Meaning |
|---|---|---|
| `question` | both | The prompt. |
| `options` | both | A YAML list or an inline array — both forms are accepted. |
| `answer` | quiz | **0-based** index of the correct option: `answer: 1` selects the *second* option. |
| `explanation` | quiz | Shown with the answer. Optional. |
| `multiple` | poll | Allows selecting more than one option. Optional, defaults to `false`. |

A key outside that set is reported and ignored rather than dropped silently
(`QUIZ005` / `POLL004`), and a body that is not valid YAML is reported as
`QUIZ004` / `POLL006` — the block is still consumed, so nothing after it is
reprocessed as prose.

**`question`, each `option` and `explanation` are prose**, and carry the same
inline formatting as any paragraph: `**bold**`, `*italic*`, `` `code` ``, links
and the `[x]{.class}` spans. They are rendered, not printed verbatim — so a `*`
that is meant literally has to be escaped, exactly as in a paragraph. Which
formats honour which token is a property of the output, not of the element; see
the per-format table in the inline-formatting reference.

`<<end>>` is the canonical closer. `<</quiz>>` and `<</poll>>` are also
accepted, the same way `<</chart>>` is.

**Both are static.** There is no backend and no collection of answers: a quiz
renders with the correct option marked and its explanation visible, and a poll
renders as a list. Any interaction is local to whoever opens the HTML.

Both blocks accept `results` (one percentage from 0 to 100 per option, in
order; the values need not add up to 100) and `responses` (a non-negative
integer). They are new syntax, so the capability `quiz-poll-results-v1` is
inferred from them (see "AST capabilities"). Documents that use them emit
schema 2.20.0. See
[quiz and poll results](../../docs/portable-quiz-poll-results.md).

## 🔍 **Validation Rules**

### Structural Validation

1. **Slide Requirements:**
   - Each slide must have at least one element or a title
   - Slide types must be valid identifiers
   - Column layouts require balanced left/right blocks
   - Grid containers must contain at least one column element

2. **Element Validation:**
   - Chart elements must have valid data structure
   - Image elements must have valid source paths
   - Link and image destinations must use an allowed scheme (`LINK001`, see
     [Links and images](#links-and-images))
   - Code elements should specify language for highlighting
   - Grid blocks must contain only column elements as direct children
   - Column elements should only be used within grid containers
   - A typed column (`<<column typed>>` / `::: column typed`) accepts elements only; a
     nested grid, a property line or a heading is an error
   - An anchor a document draws twice, or a label with no characters for an anchor, is a
     warning (`ANCHOR001` to `ANCHOR004`, see "Anchors of a document")
   - In a document, a footnote reference or definition that stays as text is a
     warning (`FOOTNOTE001` to `FOOTNOTE007`, see "Footnote references")

3. **Directive Validation:**
   - Required parameters must be present
   - Parameter values must match expected types
   - Directive placement must be contextually appropriate

### Semantic Validation

1. **Variable Resolution:**
   - All variable references must be defined
   - Variable types must match usage context
   - Filter parameters must be valid

2. **Reference Validation:**
   - Theme references must exist
   - Layout references must be valid
   - Asset paths must be accessible

## 🎨 **Layout Specifications**

### Specialized Layouts

SlideLang provides 17+ predefined layouts:

**Impact Layouts:**
- `hero` - Full-screen impact slide
- `testimonial` - Customer testimonial
- `call_to_action` - Action-driving slide

**Business Layouts:**
- `stats` - Statistics presentation
- `dashboard` - Data dashboard
- `pricing` - Pricing table
- `comparison` - Feature comparison

**Technical Layouts:**
- `code_example` - Code demonstration
- `feature_showcase` - Feature highlights
- `process` - Process flow

**Corporate Layouts:**
- `team` - Team introductions
- `timeline` - Timeline visualization
- `before_after` - Transformation stories

### Layout Syntax

**Strict Mode:**
```slidelang
SLIDE content
  layout: "hero"
  
  TEXT
    Main content here
```

**Flex Mode:**
```markdown
---
layout: hero
---
# Slide Title

Main content here
```

## 📊 **Output Specifications**

### HTML Structure

Generated presentations follow this structure:
```html
<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <title>{{presentation.title}}</title>
  <link rel="stylesheet" href="theme.css">
</head>
<body>
  <div class="presentation">
    <section class="slide" data-slide-type="{{type}}">
      <!-- Slide content -->
    </section>
  </div>
  
  <script type="application/json" id="slidelang-metadata">
    {
      "title": "{{title}}",
      "slides": [...]
    }
  </script>
  
  <script src="presentation.js"></script>
</body>
</html>
```

### CSS Classes

**Core Classes:**
- `.presentation` - Main container
- `.slide` - Individual slide
- `.slide-title` - Slide title
- `.slide-content` - Slide content area
- `.element` - Generic element
- `.text-element` - Text content
- `.points-element` - Bullet points
- `.code-element` - Code blocks
- `.image-element` - Images
- `.chart-container` - Chart wrapper
- `.special-block` - Special block wrapper

**Layout Classes:**
- `.layout-{name}` - Applied to slides with specific layouts
- `.two-column` - Two-column layout
- `.full-width` - Full-width content

## 🔧 **Extension Points**

### Custom Elements

Parsers can be extended with custom element types:
```typescript
interface CustomElementParser {
  canParse(element: ElementNode): boolean
  parse(element: ElementNode): ParsedElement
  validate(element: ParsedElement): ValidationResult
  render(element: ParsedElement): string
}
```

### Custom Directives

New directives can be registered:
```typescript
interface DirectiveHandler {
  name: string
  parameters: ParameterSchema[]
  apply(context: SlideContext, parameters: any): void
}
```

### Theme Extensions

Themes can extend base functionality:
```json
{
  "name": "custom-theme",
  "extends": "default",
  "customElements": [...],
  "customDirectives": [...],
  "assets": {...}
}
```

## 📝 **Compliance and Standards**

### Web Standards
- HTML5 semantic markup
- WCAG 2.1 accessibility guidelines
- Progressive Web App capabilities
- Mobile-responsive design

### Markdown Compatibility
- CommonMark specification compliance (Flex mode)
- GitHub Flavored Markdown extensions
- Standard image and link syntax

### Data Format Standards
- YAML 1.2 for frontmatter
- JSON for embedded data
- CSS3 for styling
- JavaScript ES2020 for interactivity

---

**Spec version:** v0.1
**Tracks:** `ast.SchemaVersion` 2.5.0
**Status:** Living document — see [Spec v0.1 index](README.md) for scope and versioning policy
