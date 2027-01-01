# Counts what the parts of ui/judge say became of each story; every other line is passed on. A story that does not pass is named
# with why, and fails the run.
# `alone` is given on Linux: the list of the stories that only a Mac can pass (ui/judge/MAC_ONLY), a name and its reason a line. Those are
# counted as that, never as passed, and one of them that passes, or that no file has when `whole` says that every story was played, fails
# the run: the list says no more than is true.
BEGIN { FS = "\t"; if (alone) { while ((getline line < alone) > 0) if (line !~ /^(#|$)/) { split(line, p, " "); why[p[1]] = substr(line, length(p[1]) + 2) }; close(alone) } }
$1 == "left" { if (!($2 in left)) { left[$2] = 1; keys = keys (keys ? "; " : "") $2 }; next }
$1 == "key" { next }
$1 != "=" { print; next }
{
  if (!($2 in seen)) { seen[$2] = 1; names[++n] = $2 }
  if ($4 in why) { met[$4] = 1; if ($3 == "pass") able[++a] = $4; else { mac[++m] = $4; count[$2, "mac"]++; next } }
  if ($3 != "pass") broken[++b] = $4 ": " $5
  count[$2, $3]++
}
END {
  for (i = 1; i <= n; i++) {
    s = names[i]
    printf "%s: %d pass, %d do not%s\n", s, count[s, "pass"], count[s, "fail"], count[s, "mac"] ? ", " count[s, "mac"] " Mac only" : ""
  }
  for (name in why) if (whole && !(name in met)) nowhere[++w] = name
  if (m) printf "Mac only: %d, not judged here (ui/judge/MAC_ONLY):\n", m
  for (i = 1; i <= m; i++) printf "    %s: %s\n", mac[i], why[mac[i]]
  if (a) printf "%d pass here and are on the list of the Mac only; take them off it:\n", a
  for (i = 1; i <= a; i++) print "    " able[i]
  if (w) printf "%d are on the list of the Mac only and in no story:\n", w
  for (i = 1; i <= w; i++) print "    " nowhere[i]
  if (keys) printf "Pressed on a Mac alone: %s\n", keys
  if (b) printf "%d do not pass:\n", b
  for (i = 1; i <= b; i++) print "    " broken[i]
  if (!n) print "No story was played: name a screen (code), a whole file (99-drag-again) or words of a story's title"
  exit !n || b + a + w > 0
}
