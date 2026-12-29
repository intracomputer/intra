"""Deals the kinds of part, whose keys the stories press once, to the parts of a run (scripts/blood.sh stories ui).

  deal <told>...               a line of `story<tab>kind` for each kind they showed: the next run's deal
  left <dealt> <rest> <told>...  names each story that showed a kind nobody pressed, as the story it was dealt to no longer shows it,
                               and writes to <rest> the deal without those

The parts run at once, so each meets most kinds; without a deal each would press them all. A run is dealt from what the last green one
showed, never from who comes first, so a story that fails does so again in the same place.
"""
import sys


def told(files):
    """Each kind: the stories that showed it, by the part they are in, and whether it was pressed."""
    shown, pressed = {}, set()
    for part, name in enumerate(files):
        for line in open(name, encoding="utf-8", errors="replace"):
            if line.startswith("key\t"):
                _, what, story, kind = line.rstrip("\n").split("\t", 3)
                shown.setdefault(kind, {}).setdefault(part, story)
                if what == "pressed":
                    pressed.add(kind)
    return shown, pressed


def main():
    if sys.argv[1] == "deal":
        shown, _ = told(sys.argv[2:])
        many = {}
        # Those few parts show go first; each goes to the part that has the fewest.
        for kind in sorted(shown, key=lambda k: (len(shown[k]), k)):
            part = min(shown[kind], key=lambda p: (many.get(p, 0), p))
            many[part] = many.get(part, 0) + 1
            print(f"{shown[kind][part]}\t{kind}")
        return
    dealt, rest, files = sys.argv[2], sys.argv[3], sys.argv[4:]
    shown, pressed = told(files)
    lost = {kind: min(by.values()) for kind, by in shown.items() if kind not in pressed}
    with open(rest, "w", encoding="utf-8") as out:
        for line in open(dealt, encoding="utf-8"):
            if line.rstrip("\n").split("\t", 1)[1] not in lost:
                out.write(line)
    for story in sorted(set(lost.values())):
        # The boards of the kit are drawn all or none.
        print("kit" if story.startswith("kit/") else story.split("/", 1)[1].removesuffix("-dark"))


main()
