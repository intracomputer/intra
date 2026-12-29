"""blood-lexers.py <highlights.wasm> <out folder>: the colourer's lexers as Blood source.

Pierre's Highlights ships 80 hand-written lexers as one WebAssembly module. This writes that module as
Blood: one function for each of its functions, over `Wasm`, its memory and globals. It knows only the
instructions the module uses and stops at any other, so a new release that needs more says so.

A value on wasm's stack stays an expression until something could change what it reads; then it goes to a
slot, `s<depth><type>`. Blood has no labelled break, so a block that is jumped to is a `loop` left with
`break`, and a jump past more than one of them says where it goes in `br`, which each loop on the way out
looks at. Where wasm would trap, the lexer is marked at fault instead: a trap ends a Blood process.
"""

import re
import sys

wasm_path, out_dir = sys.argv[1:]
with open(wasm_path, "rb") as file:
    WASM = file.read()

TYPES = {0x7F: "i", 0x7E: "l", 0x7B: "v"}
BLOOD = {"i": "u32", "l": "u64", "v": "simd<u8, 16>"}
ZERO = {"i": "0", "l": "0", "v": "splat(0)"}
FUNCTIONS_PER_FILE = 40


class Reader:
    def __init__(self, at=0, end=None):
        self.at, self.end = at, len(WASM) if end is None else end

    def byte(self):
        self.at += 1
        return WASM[self.at - 1]

    def unsigned(self):
        value = shift = 0
        while True:
            b = self.byte()
            value |= (b & 127) << shift
            shift += 7
            if b < 128:
                return value

    def signed(self, bits):
        """A signed number, as the unsigned one with the same bits."""
        value = shift = 0
        while True:
            b = self.byte()
            value |= (b & 127) << shift
            shift += 7
            if b < 128:
                return (value - (1 << shift) if b & 64 else value) & ((1 << bits) - 1)

    def name(self):
        n = self.unsigned()
        self.at += n
        return WASM[self.at - n : self.at].decode()

    def types(self):
        return [TYPES[self.byte()] for _ in range(self.unsigned())]

    def constant(self):
        op = self.byte()
        value = self.signed(32 if op == 0x41 else 64)
        assert op in (0x41, 0x42) and self.byte() == 0x0B, "an initial value that is not a constant"
        return value


class Module:
    def __init__(self):
        self.types, self.imports, self.funcs, self.globals = [], [], [], []
        self.exports, self.table, self.data, self.bodies, self.pages = [], [], [], [], 0
        r = Reader(8)
        while r.at < len(WASM):
            section, size = r.byte(), r.unsigned()
            self.section(section, Reader(r.at, r.at + size))
            r.at += size

    def section(self, section, r):
        if section == 5:
            assert r.unsigned() == 1
            r.byte()
            self.pages = r.unsigned()
        if section not in (1, 2, 3, 6, 7, 9, 10, 11):
            return
        for _ in range(r.unsigned()):
            if section == 1:
                assert r.byte() == 0x60
                self.types.append((r.types(), r.types()))
            elif section == 2:
                r.name()
                name, kind = r.name(), r.byte()
                assert kind == 0, f"import {name}"
                self.imports.append((name, r.unsigned()))
            elif section == 3:
                self.funcs.append(r.unsigned())
            elif section == 6:
                kind = TYPES[r.byte()]
                r.byte()
                self.globals.append((kind, r.constant()))
            elif section == 7:
                name, kind, ix = r.name(), r.byte(), r.unsigned()
                if kind == 0:
                    self.exports.append((name, ix))
            elif section == 9:
                assert r.unsigned() == 0
                at = r.constant()
                items = [r.unsigned() for _ in range(r.unsigned())]
                self.table += [None] * (at + len(items) - len(self.table))
                self.table[at : at + len(items)] = items
            elif section == 10:
                size = r.unsigned()
                self.bodies.append((r.at, r.at + size))
                r.at += size
            elif section == 11:
                assert r.unsigned() == 0
                at, size = r.constant(), r.unsigned()
                self.data.append((at, WASM[r.at : r.at + size]))
                r.at += size

    def signature(self, ix):
        n = len(self.imports)
        return self.types[self.imports[ix][1] if ix < n else self.funcs[ix - n]]


class Value:
    """A pending expression. `reads` names the locals and slots in it; `memory` says it reads the module's
    memory or globals; `test` is a Blood bool, worth 1 or 0; `whole` needs no brackets."""

    def __init__(self, text, kind, reads=frozenset(), memory=False, whole=False, test=False):
        self.text, self.kind, self.reads, self.memory, self.whole, self.test = text, kind, reads, memory, whole, test

    def number(self):
        return f"bit({self.text})" if self.test else self.text

    def tight(self):
        return self.number() if self.test or self.whole else f"({self.text})"

    def condition(self):
        return self.text if self.test else f"{self.tight()} != 0"

    def signed(self):
        if self.text.isdigit():
            n = int(self.text)
            return str(n) if n < 1 << 31 else f"({n - (1 << 32)})"
        return self.tight() + ".to_i32()"


class Block:
    """An open block: the stack below it, what it takes and leaves, and which blocks past it are jumped to."""

    def __init__(self, ix, kind, height, takes, leaves, jumped):
        self.ix, self.kind, self.height, self.takes, self.leaves = ix, kind, height, takes, leaves
        self.jumped, self.beyond = jumped, set()

    def go(self):
        return "continue" if self.kind == "loop" else "break"


LOADS = {0x28: ("i", "ld32"), 0x29: ("l", "ld64"), 0x2D: ("i", "ld8u"), 0x2E: ("i", "ld16s"), 0x2F: ("i", "ld16u")}
STORES = {0x36: "st32", 0x37: "st64", 0x3A: "st8", 0x3B: "st16"}
COMPARE = {0x46: "==", 0x47: "!=", 0x49: "<", 0x4B: ">", 0x4D: "<=", 0x4F: ">=", 0x51: "==", 0x52: "!="}
COMPARE_SIGNED = {0x48: "<", 0x4A: ">", 0x4C: "<=", 0x4E: ">="}
MATH = {0x6A: "+", 0x6B: "-", 0x6C: "*", 0x71: "&", 0x72: "|", 0x73: "^", 0x74: "<<", 0x76: ">>"}
MATH |= {0x7C: "+", 0x7D: "-", 0x7E: "*", 0x83: "&", 0x84: "|", 0x85: "^", 0x86: "<<", 0x88: ">>"}
ONE = {0x67: ("i", "clz"), 0x68: ("i", "ctz"), 0x69: ("i", "pop"), 0xA7: ("i", "to32"), 0xAD: ("l", "to64")}
TURN = {0x77: ("i", "rotl32"), 0x89: ("l", "rotl64")}
LANES_ONE = {15: ("v", "splat"), 83: ("i", "anytrue"), 100: ("i", "bitmask")}
LANES_TWO = {35: "v_eq", 36: "v_ne", 42: "v_le", 44: "v_ge", 39: "v_gts", 113: "v_sub", 78: "v_and", 80: "v_or", 81: "v_xor"}
BLOCKS = {2: "block", 3: "loop", 4: "if"}
END, ELSE = 0x0B, 0x05


class Function:
    def __init__(self, module, ix, span, indirect):
        self.m, self.ix, self.r, self.indirect = module, ix, Reader(*span), indirect
        self.takes, self.leaves = module.signature(ix)
        self.locals = list(self.takes)
        for _ in range(self.r.unsigned()):
            n = self.r.unsigned()
            self.locals += [TYPES[self.r.byte()]] * n
        self.lines, self.depth, self.stack, self.slots, self.blocks, self.block_n = [], 1, [], set(), [], 1

    def line(self, text):
        self.lines.append("    " * self.depth + text)

    # The stack.

    def slot(self, depth, kind):
        self.slots.add((depth, kind))
        return f"s{depth}{kind}"

    def push(self, text, kind, of=(), **more):
        reads = frozenset().union(*[v.reads for v in of])
        memory = more.pop("memory", False) or any(v.memory for v in of)
        self.stack.append(Value(text, kind, reads, memory, **more))

    def push_long(self, *args, **more):
        self.push(*args, **more)
        if len(self.stack[-1].text) > 200:
            self.settle(len(self.stack) - 1)

    def push_slot(self, name, kind):
        self.stack.append(Value(name, kind, frozenset([name]), whole=True))

    def settle(self, i):
        """Puts the value at depth `i` in its slot."""
        value = self.stack[i]
        name = self.slot(i, value.kind)
        if value.text != name:
            self.before_write(name, i)
            self.line(f"{name} = {value.number()}")
        self.stack[i] = Value(name, value.kind, frozenset([name]), whole=True)

    def before_write(self, name, but=-1):
        for i, value in enumerate(self.stack):
            if i != but and name in value.reads:
                self.settle(i)

    def before_store(self):
        for i, value in enumerate(self.stack):
            if value.memory:
                self.settle(i)

    # Blocks and jumps.

    def block_type(self):
        b = WASM[self.r.at]
        if b == 0x40 or b in TYPES:
            self.r.at += 1
            return [], [] if b == 0x40 else [TYPES[b]]
        return self.m.types[self.r.signed(33)]

    def sequence(self):
        """Up to the block's `end` or `else`: which it was, and whether the end can't be reached."""
        dead = False
        while True:
            op = self.r.byte()
            if op in (END, ELSE):
                return op, dead
            if dead:
                self.skip(op)
            else:
                dead = self.step(op)

    def skip(self, op):
        r = self.r
        if op in BLOCKS:
            self.block_type()
            while (inner := r.byte()) != END:
                if inner != ELSE:
                    self.skip(inner)
        elif op in (0x0C, 0x0D, 0x10, 0x20, 0x21, 0x22, 0x23, 0x24, 0x3F, 0x40):
            r.unsigned()
        elif op == 0x0E:
            for _ in range(r.unsigned() + 1):
                r.unsigned()
        elif op == 0x11 or 0x28 <= op <= 0x3E:
            r.unsigned(), r.unsigned()
        elif op in (0x41, 0x42):
            r.signed(64)
        elif op == 0xFC:
            if r.unsigned() == 10:
                r.unsigned()
            r.unsigned()
        elif op == 0xFD:
            if r.unsigned() in (0, 11):
                r.unsigned(), r.unsigned()

    def is_jumped_to(self):
        """Whether anything jumps to the block that opens here."""
        r, start, depth, found = self.r, self.r.at, 0, False
        self.block_type()
        while True:
            op = r.byte()
            if op in BLOCKS:
                self.block_type()
                depth += 1
            elif op == END:
                if depth == 0:
                    r.at = start
                    return found
                depth -= 1
            elif op in (0x0C, 0x0D):
                found |= r.unsigned() == depth
            elif op == 0x0E:
                found |= depth in [r.unsigned() for _ in range(r.unsigned() + 1)]
            elif op != ELSE:
                self.skip(op)

    def jump(self, depth):
        """The statements that leave for the block `depth` out, with the values it keeps."""
        to = self.blocks[-1 - depth]
        keeps = to.takes if to.kind == "loop" else to.leaves
        base = len(self.stack) - len(keeps)
        if to.kind == "function":
            return [f"return {self.stack[base].number()}" if keeps else "return ()"]
        out = []
        for i, kind in enumerate(keeps):
            name, value = self.slot(to.height + i, kind), self.stack[base + i]
            if value.text != name:
                out.append(f"{name} = {value.number()}")
        inner = [b for b in self.blocks[len(self.blocks) - depth :] if b.jumped]
        for b in inner:
            b.beyond.add(to.ix)
        return out + ([f"br = {to.ix}", "break"] if inner else [to.go()])

    def block(self, kind):
        jumped = self.is_jumped_to()
        test = self.stack.pop() if kind == "if" else None
        takes, leaves = self.block_type()
        for i in range(len(self.stack)):
            self.settle(i)
        height = len(self.stack) - len(takes)
        b = Block(self.block_n, kind, height, takes, leaves, jumped)
        self.block_n += 1
        self.blocks.append(b)
        if jumped:
            self.line("loop {")
            self.depth += 1
        if test:
            self.line(f"if {test.condition()} {{")
            self.depth += 1
        before = list(self.stack)
        end, dead = self.arm(b)
        if test:
            self.depth -= 1
            if end == ELSE:
                self.stack = before
                self.line("} else {")
                self.depth += 1
                dead &= self.arm(b)[1]
                self.depth -= 1
            else:
                dead = False
            self.line("}")
        if jumped:
            if not dead:
                self.line("break")
            self.depth -= 1
            self.line("}")
        self.blocks.pop()
        self.stack = before[:height]
        for i, kind in enumerate(leaves):
            self.push_slot(self.slot(height + i, kind), kind)
        if jumped and b.beyond:
            self.pass_on(b)
        return dead and not jumped

    def arm(self, b):
        end, dead = self.sequence()
        if not dead:
            for i in range(len(b.leaves)):
                self.settle(b.height + i)
        return end, dead

    def pass_on(self, b):
        """After a loop that jumps leave through: go on to where they are going."""
        out = next(x for x in reversed(self.blocks) if x.jumped)
        here = f"if br == {out.ix} {{ br = 0; {out.go()} }}"
        if b.beyond == {out.ix}:
            self.line(here)
        else:
            self.line(f"{here} else if br != 0 {{ break }}" if out.ix in b.beyond else "if br != 0 { break }")

    # Instructions.

    def call(self, name, signature, first=""):
        takes, leaves = signature
        at = len(self.stack) - len(takes)
        args = "".join(f", {v.number()}" for v in self.stack[at:])
        del self.stack[at:]
        self.before_store()
        text = f"{name}(mut m{first}{args})"
        if not leaves:
            return self.line(text)
        slot = self.slot(len(self.stack), leaves[0])
        self.before_write(slot)
        self.line(f"{slot} = {text}")
        self.push_slot(slot, leaves[0])

    def step(self, op):
        """Writes one instruction. True when it always jumps, so nothing after it in its block runs."""
        r, stack = self.r, self.stack
        if op == 0x00:
            self.line("m.fault = true")
            self.line(f"return {ZERO[self.leaves[0]] if self.leaves else '()'}")
            return True
        if op in BLOCKS:
            return self.block(BLOCKS[op])
        if op in (0x0C, 0x0F):
            for text in self.jump(r.unsigned() if op == 0x0C else len(self.blocks) - 1):
                self.line(text)
            return True
        if op == 0x0D:
            test = stack.pop()
            self.line(f"if {test.condition()} {{ {'; '.join(self.jump(r.unsigned()))} }}")
        elif op == 0x0E:
            self.jump_table(stack.pop(), [r.unsigned() for _ in range(r.unsigned() + 1)])
            return True
        elif op == 0x10:
            ix = r.unsigned()
            self.call(f"env_{self.m.imports[ix][0]}" if ix < len(self.m.imports) else f"f{ix}", self.m.signature(ix))
        elif op == 0x11:
            kind = r.unsigned()
            r.unsigned()
            self.indirect.add(kind)
            at = stack.pop()
            self.call(f"indirect{kind}", self.m.types[kind], f", {at.number()}")
        elif op == 0x1A:
            stack.pop()
        elif op == 0x1B:
            test, b, a = stack.pop(), stack.pop(), stack.pop()
            text = f"if {test.condition()} {{ {a.number()} }} else {{ {b.number()} }}"
            self.push_long(text, a.kind, (a, b, test))
        elif op == 0x20:
            ix = r.unsigned()
            self.push_slot(f"l{ix}", self.locals[ix])
        elif op in (0x21, 0x22):
            name, value = f"l{(ix := r.unsigned())}", stack.pop()
            self.before_write(name)
            if value.text != name:
                self.line(f"{name} = {value.number()}")
            if op == 0x22:
                self.push_slot(name, self.locals[ix])
        elif op == 0x23:
            ix = r.unsigned()
            self.push(f"m.g{ix}", self.m.globals[ix][0], memory=True, whole=True)
        elif op == 0x24:
            ix, value = r.unsigned(), stack.pop()
            self.before_store()
            self.line(f"m.g{ix} = {value.number()}")
        elif op in LOADS:
            self.load(*LOADS[op])
        elif op in STORES:
            self.store(STORES[op])
        elif op == 0x3F:
            r.unsigned()
            self.push("mem_size(m)", "i", memory=True, whole=True)
        elif op == 0x40:
            r.unsigned()
            self.call("mem_grow", (["i"], ["i"]))
        elif op in (0x41, 0x42):
            self.push(str(r.signed(32 if op == 0x41 else 64)), "i" if op == 0x41 else "l", whole=True)
        elif op in (0x45, 0x50):
            a = stack.pop()
            self.push(f"!({a.text})" if a.test else f"{a.tight()} == 0", "i", (a,), test=True)
        elif op in COMPARE:
            b, a = stack.pop(), stack.pop()
            self.push_long(f"{a.tight()} {COMPARE[op]} {b.tight()}", "i", (a, b), test=True)
        elif op in COMPARE_SIGNED:
            b, a = stack.pop(), stack.pop()
            self.push_long(f"{a.signed()} {COMPARE_SIGNED[op]} {b.signed()}", "i", (a, b), test=True)
        elif op in MATH:
            self.math(MATH[op], "i" if op < 0x7C else "l")
        elif op == 0x75:
            b, a = stack.pop(), stack.pop()
            self.push(f"({a.tight()}.to_i32() >> {b.signed()}).to_u32()", "i", (a, b), whole=True)
        elif op in ONE:
            a = stack.pop()
            self.push(f"{ONE[op][1]}({a.number()})", ONE[op][0], (a,), whole=True)
        elif op in TURN:
            b, a = stack.pop(), stack.pop()
            self.push(f"{TURN[op][1]}({a.number()}, {b.number()})", TURN[op][0], (a, b), whole=True)
        elif op == 0xFC:
            kind = r.unsigned()
            r.unsigned()
            if kind == 10:
                r.unsigned()
            self.call({10: "mem_copy", 11: "mem_fill"}[kind], (["i"] * 3, []))
        elif op == 0xFD:
            self.lanes(r.unsigned())
        elif op != 0x01:
            raise SystemExit(f"blood-lexers: function {self.ix}: unknown instruction {op:#x}")
        return False

    def jump_table(self, at, targets):
        cases = {}
        for i, target in enumerate(targets[:-1]):
            cases.setdefault(target, []).append(str(i))
        self.line(f"match {at.number()} {{")
        self.depth += 1
        for target, numbers in cases.items():
            if target != targets[-1]:
                self.line(f"{' | '.join(numbers)} => {{ {'; '.join(self.jump(target))} }}")
        self.line(f"_ => {{ {'; '.join(self.jump(targets[-1]))} }}")
        self.depth -= 1
        self.line("}")

    def load(self, kind, name):
        self.r.unsigned()
        offset, a = self.r.unsigned(), self.stack.pop()
        self.push_long(f"{name}(m, {a.number()}, {offset})", kind, (a,), memory=True, whole=True)

    def store(self, name):
        self.r.unsigned()
        offset, value, a = self.r.unsigned(), self.stack.pop(), self.stack.pop()
        self.before_store()
        self.line(f"{name}(mut m, {a.number()}, {offset}, {value.number()})")

    def math(self, sign, kind):
        b, a = self.stack.pop(), self.stack.pop()
        if a.test and b.test and sign in "|&":
            return self.push_long(f"({a.text}) {sign}{sign} ({b.text})", "i", (a, b), test=True)
        left = f"{a.text}{BLOOD[kind]}" if a.text.isdigit() and b.text.isdigit() else a.tight()
        self.push_long(f"{left} {sign} {b.tight()}", kind, (a, b))

    def lanes(self, kind):
        if kind == 0:
            self.load("v", "ld128")
        elif kind == 11:
            self.store("st128")
        elif kind in LANES_ONE:
            a = self.stack.pop()
            self.push_long(f"{LANES_ONE[kind][1]}({a.number()})", LANES_ONE[kind][0], (a,), whole=True)
        elif kind in LANES_TWO:
            b, a = self.stack.pop(), self.stack.pop()
            self.push_long(f"{LANES_TWO[kind]}({a.number()}, {b.number()})", "v", (a, b), whole=True)
        else:
            raise SystemExit(f"blood-lexers: function {self.ix}: unknown vector instruction {kind}")

    def source(self):
        self.blocks = [Block(0, "function", 0, [], self.leaves, False)]
        _, dead = self.sequence()
        if not dead and self.leaves:
            self.line(self.stack[-1].number())
        body = "\n".join(self.lines)
        used = set(re.findall(r"\b(?:l\d+|s\d+[ilv]|br)\b", body))
        out = [f"@overflow(wrap)\nfn f{self.ix}(mut m: Wasm{params(self.takes)}){result(self.leaves)} {{"]
        for i, kind in enumerate(self.locals):
            if f"l{i}" in used:
                out.append(f"    let l{i} = a{i}" if i < len(self.takes) else f"    let l{i}: {BLOOD[kind]} = {ZERO[kind]}")
        for depth, kind in sorted(self.slots):
            if f"s{depth}{kind}" in used:
                out.append(f"    let s{depth}{kind}: {BLOOD[kind]} = {ZERO[kind]}")
        if "br" in used:
            out.append("    let br: u32 = 0")
        return "\n".join(out) + f"\n{body}\n}}\n"


def params(kinds):
    return "".join(f", a{i}: {BLOOD[k]}" for i, k in enumerate(kinds))


def args(kinds):
    return "".join(f", a{i}" for i in range(len(kinds)))


def result(kinds):
    return f" -> {BLOOD[kinds[0]]}" if kinds else ""


def literal(data):
    shown = {34: '\\"', 92: "\\\\"}
    return "".join(shown.get(b) or (chr(b) if 32 <= b < 127 else f"\\x{b:02x}") for b in data)


def snake(name):
    return re.sub("[A-Z]", lambda c: "_" + c[0].lower(), name)


def state(m, indirect):
    out = [f"const PAGES: u64 = {m.pages}\n", "pub struct Wasm {", "    pub mem: Vec<u8>"]
    out += ["    /// Set by an access past the end or an unreachable step, where WebAssembly would stop.", "    pub fault: bool"]
    out += [f"    pub g{i}: {BLOOD[kind]}" for i, (kind, _) in enumerate(m.globals)] + ["}\n"]
    first = "".join(f", g{i}: {value}" for i, (_, value) in enumerate(m.globals))
    out += ["pub fn Wasm.new() -> Wasm {", f"    let m = Wasm {{ mem: Vec.filled(PAGES * PAGE, 0), fault: false{first} }}"]
    out += [f"    put(mut m, {at}, DATA{i})" for i, (at, _) in enumerate(m.data)] + ["    m", "}\n"]
    out += [f'const DATA{i}: [u8; {len(data)}] = b"{literal(data)}"' for i, (_, data) in enumerate(m.data)] + [""]
    for name, ix in m.exports:
        takes, leaves = m.signature(ix)
        out.append(f"pub fn Wasm.{snake(name)}(mut m: Wasm{params(takes)}){result(leaves)} {{ f{ix}(mut m{args(takes)}) }}")
    for kind in sorted(indirect):
        takes, leaves = m.types[kind]
        out += ["", f"fn indirect{kind}(mut m: Wasm, at: u32{params(takes)}){result(leaves)} {{", "    match at {"]
        same = [(i, ix) for i, ix in enumerate(m.table) if ix is not None and m.signature(ix) == m.types[kind]]
        out += [f"        {i} => f{ix}(mut m{args(takes)})" for i, ix in same]
        out += [f"        _ => {{ m.fault = true{'; 0' if leaves else ''} }}", "    }", "}"]
    return "\n".join(out) + "\n"


def write(name, body):
    with open(f"{out_dir}/{name}", "w") as file:
        file.write(f"// Generated from highlights.wasm by scripts/lib/blood-lexers.py.\nnamespace lexers\n\n{body}")


module, indirect = Module(), set()
functions = [Function(module, len(module.imports) + i, span, indirect).source() for i, span in enumerate(module.bodies)]
write("gen_state.blood", state(module, indirect))
for i in range(0, len(functions), FUNCTIONS_PER_FILE):
    write(f"gen_{i // FUNCTIONS_PER_FILE:02}.blood", "\n".join(functions[i : i + FUNCTIONS_PER_FILE]))
