# Portable hard line breaks

Status: opt-in AST capability `hard-breaks-v1` (schema version 2.28.0), for
presentations. Without the opt-in the lines of a paragraph are joined with a
space and a `<br>` in the text is shown as `<br>`, exactly as before.

## Authoring

Declare the capability in frontmatter, in `strict` or in any flex mode, alone or
with the others:

```yaml
---
mode: strict
ast_capabilities: [hard-breaks-v1]
---
```

A break is a `<br>` written inside the line, in a paragraph or in a list item at
any depth, bulleted or numbered:

```slidelang
SLIDE content
  title: "Offices"
  TEXT
    12 Main Street<br>Springfield
  POINTS
    - Support<br>Monday to Friday
      1. Phone<br>9:00 to 18:00
```

`<br/>` and `<br />` are the same, in any letter case. These are the spellings a
DocLang document already reads.

- A break can be the first or the last thing in the text, and several in a row
  leave empty lines.
- What follows a break is still the same line of the source: `<br>- x`, `<br>1. x`,
  `<br># x` or `<br>@notes: x` open nothing.
- A break can be inside bold, italics, highlight, strikethrough, a class or language
  span or the text of a link, and the format continues after it.
- Inside a code span, and in the destination or the title of a link or an image,
  `<br>` is text. In the alternative text of an image it is a space.
- `\<br>` is the text `<br>`. Backslashes right before a `<br>` pair up: `\\<br>`
  is a backslash and a break, `\\\<br>` is `\<br>` as text. A backslash anywhere else
  does not change, including one at the end of a line, which is still text.
- A `<br>` in the destination of a link that is not formed because a format crosses its
  text, as in `**[a**](u<br>)`, is text too. In a rare case a variable leaves the
  backslash visible: with `v: "x<br>y"`, `[a](<{{v}}\<br> "t")` shows `\<br>`.
- A break never makes or changes a link, an image or a format: `[a](<br>b)` is not a
  link without the capability, and with it is that same text with a break in it.
- A `<br>` in the value of a `{{variable}}` is text. A line break in the value is
  a break, as before.

It applies to paragraphs (`TEXT`, or a flex paragraph) and to list items, also inside
typed columns. A `<br>` in a title, subtitle, heading, table cell, quote,
checklist, quiz, poll, metric, `:::` body, untyped column or presenter note is still
text.

In a DocLang document the declaration is accepted and changes nothing that is
drawn: there `<br>` is a break without it (see "Hard line breaks (documents)" in the
[language specification](../core/spec/language-specification.md)).

### Why `<br>` and not a backslash at the end of the line

A backslash needs a next line. A strict `POINTS` item is one line, and the line
after it, when it starts with `- ` or `1. `, is another item: `a` and `- b` in
the same item could not be written. An inline `<br>` is written the same way in a
paragraph and in an item, does not depend on what comes after it, and needs no new
syntax.

## AST

No field is added. `content` keeps the source as written, so it is what an editor
reads and writes back; `contentHTML` has the breaks:

```json
{
  "schemaVersion": "2.28.0",
  "capabilities": ["hard-breaks-v1"],
  "contentBlocks": [{
    "elements": [{
      "type": "text",
      "content": "12 Main Street<br>Springfield",
      "contentHTML": "12 Main Street<br>Springfield"
    }]
  }]
}
```

The capability tells a consumer how to read `content`: with it, `<br>` is a break
and `\<br>` is text; without it, both are text. To write a literal `<br>`, or
a backslash that ends right before a break, an editor adds the backslashes above.

A `langRuns` entry that crosses a break has a space in its `text`.

A `:::` block keeps its body in `content`, which reads no breaks, and so do the
elements it may also list in `elements`.

The capability is declared in the JSON only when a paragraph or an item has a `<br>`
outside code and destinations. Declared and unused, the document keeps its lower
version, and `fmt` writes the declaration back only if no other source
capability is in use. A document that has a `<br>` and does not declare the capability
is not an error: its `<br>` is text.

An external filter that receives a 2.28.0 document must return the capability
while a `<br>` remains in a paragraph or an item; one that removes them all may leave
it out.

## Output

HTML and PDF write `<br>` inside the same `<p>` or `<li>`. PPTX writes `<a:br/>`
inside the same paragraph or bullet; the text on both sides keeps its format, but the
`<a:br/>` has no properties of its own, so the application that opens the file decides
the height of an empty line between two breaks. Spaces and tabs next to a break
are not drawn: PPTX leaves them out, HTML collapses them, and `content` keeps them.
`slidelang fmt` writes the text as it was authored and keeps the declaration.
