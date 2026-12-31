"""Linux PTY regression. Use in an isolated test environment with pexpect and pyte."""
import os
from pathlib import Path
import re
import secrets
import sys
import tempfile
import time

import pexpect
import pyte
from picture_fixture import white_png


class Window:
    def __init__(self, path):
        self.path = path
        self.secret = secrets.token_hex(12)
        self.open(True)

    def open(self, new=False):
        self.proc = pexpect.spawn(sys.argv[1], ["-dir", self.path, "-plain"],
                                  dimensions=(24, 80), encoding="utf-8",
                                  env=dict(os.environ, TERM="xterm-256color"))
        self.screen = pyte.Screen(80, 24)
        self.stream = pyte.Stream(self.screen)
        self.wait("How would you like to chat?")
        if new and self.path.endswith("/b"):
            self.line("/name seele")
            self.wait("Name saved")
            self.line("/room")
        else:
            self.line("\x1b[B" if new else "/room")
        self.wait("Passphrase >")
        self.line(self.secret)
        if new:
            self.wait("Repeat to confirm")
            self.line(self.secret)
            self.wait("Create a room")
        else:
            self.wait("Last 50")
            self.line("")
            self.wait("Open offline")

    def line(self, text):
        self.proc.send(text+"\r")

    def wait(self, text):
        end = time.monotonic()+18
        while time.monotonic() < end:
            try:
                data = self.proc.read_nonblocking(65536, timeout=.2)
                assert self.secret not in data
                self.stream.feed(data)
            except pexpect.TIMEOUT:
                pass
            body = "\n".join(self.screen.display)
            if text in body:
                return body
        raise AssertionError((text, body.replace(self.secret, "***")))

    def stop(self):
        self.proc.sendcontrol("c")
        self.proc.expect(pexpect.EOF)
        self.proc.close()
        assert self.proc.exitstatus == 0


def invite(owner, new):
    new.line("2")
    new.wait("Same Wi-Fi")
    new.line("2")
    new.wait("Select the owner")
    owner.line("/invite")
    owner.wait("Select someone to invite")
    time.sleep(3)
    owner.line("1")
    first = owner.wait("Their fingerprint")
    pattern = r"[A-F0-9]{8}(?: [A-F0-9]{8}){3}"
    x = re.findall(pattern, first)
    assert len(x) == 4
    for i in range(1, 4):
        new.line(str(i))
        y = re.findall(pattern, new.wait("Their fingerprint"))
        if x == y[2:] + y[:2]:
            break
        new.proc.send("n")
        new.wait("Select the owner")
    else:
        raise AssertionError("fingerprints")
    owner.proc.send("y")
    new.proc.send("y")
    for w in [new, owner]:
        w.wait("F3 Members")


with tempfile.TemporaryDirectory() as root:
    a = Window(os.path.join(root, "a"))
    a.line("1")
    a.wait("Room name >")
    a.line("小伙伴")
    a.wait("Same Wi-Fi")
    a.line("2")
    a.wait("F2 Invite")
    a.line("入群前内容")
    a.wait("入群前内容")
    b = Window(os.path.join(root, "b"))
    invite(a, b)
    c = Window(os.path.join(root, "c"))
    invite(a, c)
    for w in [a, b, c]:
        assert ("入群前内容" in w.wait("3/3 online")) == (w is a)
    runs = 3 if "--bench" in sys.argv else 1
    data = bytes(range(256)) * (8192 if runs > 1 else 1024)
    for n in range(1, runs+1):
        file = Path(root) / f"群 文件{n}.bin"
        file.write_bytes(data)
        b.line('/send "'+str(file)+'"')
        b.wait("2 online peer")
        b.line("/confirm")
        for w in [a, c]:
            assert root not in w.wait(f"/accept {n}")
        c.line(f"/decline {n}")
        start = time.monotonic()
        a.line(f"/accept {n}")
        a.wait("Saved:")
        end = time.monotonic()
        b.wait("1 delivered, 1 declined")
        assert not (Path(c.path)/"Received").exists()
        for w, direction in [(a,"Received"), (b,"Sent")]:
            paths = list(Path(w.path).glob("data/*/"+direction+"/Files/*.enc"))
            assert len(paths) == n and all(data[:1024] not in p.read_bytes() for p in paths)
        assert not list(Path(c.path).glob("data/*/Received/Files/*"))
        assert not (Path(a.path)/"Exports").exists()
        print(f"run={n} bytes={len(data)} accept_to_saved={end-start:.3f}s", flush=True)
    if runs > 1:
        for w in (a,b,c):
            w.stop()
        sys.exit(0)
    png = white_png()
    picture = Path(root) / "群 图片.png"
    picture.write_bytes(b"invalid picture fixture")
    b.line('/send "' + str(picture) + '"')
    b.wait("Image rejected")
    b.line("/confirm")
    b.wait("Image rejected")
    picture.write_bytes(png)
    b.line('/send "' + str(picture) + '"')
    assert f"({len(png)} bytes)" in b.wait("2 online peer")
    b.line("/confirm")
    for w in (a, c):
        w.wait("/accept 2")
    c.line("/decline 2")
    a.line("/accept 2")
    a.wait("Saved: Encrypted #2")
    b.wait("1 delivered, 1 declined")
    for w, direction in ((a, "Received"), (b, "Sent")):
        paths = list(Path(w.path).glob(f"data/*/{direction}/Pictures/*.enc"))
        assert len(paths) == 1 and png not in paths[0].read_bytes()
        assert len(list(Path(w.path).glob(f"data/*/{direction}/Files/*.enc"))) == 1
    assert not list(Path(c.path).glob("data/*/Received/Pictures/*"))
    a.line("/members")
    a.wait("Remove member #")
    a.proc.send("\x1b")
    a.wait("F2 Invite")
    a.stop()
    b.wait("2/3 online")
    c.wait("2/3 online")
    b.proc.send("你好朋友")
    b.wait("你好朋友")
    c.line("群主离线")
    assert "你好朋友" in b.wait("群主离线")
    b.proc.send("\r")
    c.wait("seele: 你好朋友")
    b.line("/private-test")
    b.wait("Unknown command")
    b.line("//测试斜线")
    assert "private-test" not in c.wait("/测试斜线")
    b.stop()
    c.stop()
    a.open()
    a.line("2")
    b.open()
    b.line("2")
    a.wait("seele: 你好朋友")
    a.wait("群主离线")
    a.line("/files")
    a.wait("群 文件1.bin")
    a.line("/view 2")
    a.wait("@@@@@@@@")
    assert not (Path(a.path) / "Exports").exists()
    a.line("/export 2")
    a.wait("Plaintext exported")
    assert [p.read_bytes() for p in Path(a.path).glob("Exports/*/*.png")] == [png]
    a.line("/files")
    a.wait("群 文件1.bin")
    a.line("/export 1")
    a.wait("Plaintext exported")
    assert [p.read_bytes() for p in Path(a.path).glob("Exports/*/"+file.name)] == [data]
    a.stop()
    b.stop()
    print("PASS three windows, cross-check, owner offline, draft, restart, catch-up")
