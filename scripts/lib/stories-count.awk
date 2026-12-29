# Counts what the parts of ui/judge say became of each story; every other line says how one differs.
# `passed` names the stories that have passed, each with its kept frame. A story that does not pass, new or old, or looks different, is named and
# fails the run. So does, when `whole` says that every story was played, one that passed before and is in no file any more: a story
# that stops being played goes by a decision (--keep, `keep`), never unnoticed. `later` is that list with what passed for the first time or was kept anew.
# `alone` is given on Linux: the list of the stories that only a Mac can pass (ui/judge/MAC_ONLY), a name and its reason a line. Those are
# counted as that, never as passed, and one of them that passes, or that no file has, fails the run: the list says no more than is true.
BEGIN { FS = "\t"; while ((getline line < passed) > 0) { split(line, p, " "); before[p[1]] = p[2]; gone[p[1]] = 1 }; close(passed)
  if (alone) { while ((getline line < alone) > 0) if (line !~ /^(#|$)/) { split(line, p, " "); why[p[1]] = substr(line, length(p[1]) + 2) }; close(alone) } }
$1 == "left" { if (!($2 in left)) { left[$2] = 1; keys = keys (keys ? "; " : "") $2 }; next }
$1 == "key" { next }
$1 != "=" { print; next }
{
  if (!($2 in seen)) { seen[$2] = 1; names[++n] = $2 }
  delete gone[$4]
  if ($4 in why) { met[$4] = 1; if ($3 == "pass") able[++a] = $4; else { mac[++m] = $4; count[$2, "mac"]++; next } }
  if ($3 == "pass") { before[$4] = $5; if ($6 == "other") { count[$2, "other"]++; others[++o] = $4 } }
  else broken[++b] = $4
  count[$2, $3]++
}
END {
  if (!whole) split("", gone)
  for (name in gone) if (keep) delete before[name]; else lost[++l] = name
  for (name in before) print name (before[name] == "" ? "" : " " before[name]) > later
  close(later)
  for (i = 1; i <= n; i++) {
    s = names[i]
    printf "%s: %d pass, %d of them look different, %d differ%s\n", s, count[s, "pass"], count[s, "other"], count[s, "differ"], count[s, "mac"] ? ", " count[s, "mac"] " Mac only" : ""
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
  if (o) printf "%d look different; --keep says that they should:\n", o
  for (i = 1; i <= o && i <= 40; i++) print "    " others[i]
  if (l) printf "%d passed before and are in no story any more; --keep says that they should be gone:\n", l
  for (i = 1; i <= l; i++) print "    " lost[i]
  if (!n) print "No story was played: name a screen (code), a whole file (99-drag-again) or words of a story's title"
  exit !n || b + o + l + a + w > 0
}
