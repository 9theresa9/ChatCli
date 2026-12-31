"""Linux PTY regression. Requires pexpect and Node with @xterm/xterm. Optional JSON frames for review."""
import json
import os
from pathlib import Path
import sys
import tempfile
import time

import pexpect
import subprocess

parser = subprocess.Popen(["node", str(Path(__file__).with_name("terminal_frame.cjs"))],
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)

names = "Cat Robot Penguin Rabbit Fox Frog Yuki Kuro Momo Classic".split()
output = Path(sys.argv[2]) if len(sys.argv) > 2 else None
if output:
    output.mkdir(parents=True, exist_ok=True)


class App:
    def __init__(self, folder, plain=False):
        args = ["-dir", folder, "-still"] + (["-plain"] if plain else ["-color", "always"])
        self.cols,self.rows,self.reset = 122,30,True
        self.p = pexpect.spawn(sys.argv[1], args, dimensions=(30, 122), encoding="utf8",
                               env=dict(os.environ, TERM="xterm-256color", NO_COLOR=""))
        self.p.delaybeforesend = 0.01
        self.wait("How would you like")

    def wait(self, label, keys=""):
        if keys:
            self.p.send(keys)
        end = time.monotonic() + 8
        while time.monotonic() < end:
            chunks = []
            try:
                while True:
                    chunks.append(self.p.read_nonblocking(65536, timeout=.09))
            except pexpect.TIMEOUT:
                if not chunks:
                    continue
            print(json.dumps(dict(cols=self.cols, rows=self.rows, reset=self.reset,
                                  data="".join(chunks))), file=parser.stdin, flush=True)
            self.reset = False
            self.cursor, self.cells = json.loads(parser.stdout.readline())
            self.text = "\n".join("".join(c[0] for c in row) for row in self.cells)
            if label in self.text:
                return
        raise AssertionError((label, self.text))

    def resize(self, cols, rows, label):
        self.cols,self.rows = cols,rows
        self.p.setwinsize(rows, cols)
        self.wait(label)

    def frame(self, name, stage):
        frame = self.cells
        if output:
            path = output / f"{name}-{stage}-{self.cols}.json"
            path.write_text(json.dumps(frame), encoding="utf8")
        # Compare the actual rendered block grid, ignoring its page offset.
        cells = [(x, y, cell) for y, row in enumerate(frame) for x, cell in enumerate(row)
                 if x < 32 and cell[0] in "▀▄█▌▐"]
        assert cells, (name, stage, self.text)
        top = min(y for x, y, c in cells)
        # The black terminal default and explicit ANSI black are visually equal.
        return [(x, y-top, glyph, fg, 16 if bg == -1 else bg)
                for x, y, (glyph, fg, bg) in cells]

    def close(self):
        self.p.sendcontrol("c")
        self.p.expect(pexpect.EOF, timeout=6)
        self.p.close()
        assert self.p.exitstatus == 0


for i, name in enumerate(names):
    with tempfile.TemporaryDirectory() as folder:
        a = App(folder)
        a.wait("Name saved", "/name seele\r")
        a.wait("Choose an avatar", "/avatar\r")
        if i:
            a.wait(name, "\x1b[B" * i)
        original = a.frame(name, "preview")
        a.wait("Color", "\x1b[C")
        assert a.frame(name, "tint") != original, name
        a.wait("(auto)", "a")
        a.wait("Saved locally", "\r")
        assert a.frame(name, "saved") == original, name
        assert a.cursor == 27
        a.resize(80, 24, "Saved locally")
        assert a.frame(name, "saved") == original, name
        assert a.cursor == 21
        a.wait("How would you like", "\r")
        assert a.frame(name, "menu") == original, name
        a.resize(32, 10, "/local")
        assert "seele" in a.text
        a.resize(122, 30, "How would you like")
        assert a.frame(name, "menu") == original, name
        a.close()
        b = App(folder)
        assert b.frame(name, "restart") == original, name
        b.wait("Choose an avatar", "/avatar\r")
        assert name in b.text
        b.wait("Color", "\x1b[C")
        tinted = b.frame(name, "tint")
        b.wait("Saved locally", "\r")
        assert b.frame(name, "custom") == tinted
        b.close()
        c = App(folder)
        assert c.frame(name, "custom-menu") == tinted
        c.close()
        d = App(folder, True)
        d.resize(32, 10, "/local")
        d.wait(name, "/avatar\r")
        assert "▀" not in d.text
        d.wait("Avatar saved.", "\r")
        assert "seele" in d.text
        d.close()
        print("PASS", name, flush=True)

parser.stdin.close()
assert parser.wait(timeout=5)==0
