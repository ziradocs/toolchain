# Prepares a Markdown file with one "# Title" and "##" sections for numbered
# sections: the title goes to a front matter block, with which DocLang numbers
# the sections and adds a table of contents, and each heading goes up one level.
# Usage: awk -f raise-headings.awk report.md > build/report.md
# It changes nothing inside code blocks. It stops with exit code 1 when the file
# has front matter, another "#" heading, or underlined (===, ---) headings.
function stop(why) {
  print "raise-headings: line " NR ": " why ". Edit the headings by hand in a copy." > "/dev/stderr"
  bad = 1
  exit 1
}
function out(text) {
  if (title) print text
  else lead = lead text "\n"
}
{ line = $0; sub(/\r$/, "", line) }
NR == 1 { sub(/^\357\273\277/, "", line); sub(/^\357\273\277/, "") }
NR == 1 && line ~ /^(---|\+\+\+)[ \t]*$/ { stop("the file has front matter") }
match(line, /^ *(```+|~~~+)/) {
  mark = substr(line, 1, RLENGTH); gsub(/ /, "", mark)
  if (fence == "") fence = mark
  else if (index(mark, fence) == 1 && line ~ /^ *(`+|~+)[ \t]*$/) fence = ""
  out($0); before = ""; next
}
fence != "" { out($0); next }
line ~ /^ ? ? ?(=+|--+)[ \t]*$/ && before != "" { stop("underlined heading") }
line ~ /^ ? ? ?#[ \t]/ {
  if (title++) stop("second \"#\" heading")
  sub(/^ *#[ \t]+/, "", line); sub(/[ \t]+#*[ \t]*$/, "", line)
  name = ""
  for (i = 1; i <= length(line); i++) {
    c = substr(line, i, 1)
    name = name (c == "\\" || c == "\"" ? "\\" : "") c
  }
  print "---\nmode: flex\ntitle: \"" name "\"\n---\n" lead
  before = ""; next
}
line ~ /^ ? ? ?##+[ \t]/ {
  if (!title) stop("section before the \"# Title\"")
  sub(/#/, ""); print; before = ""; next
}
{ out($0); before = line ~ /^[ \t]*$|^ *[|>]/ ? "" : line }
END { if (!bad && !title) { print "raise-headings: no \"# Title\"." > "/dev/stderr"; exit 1 } }
