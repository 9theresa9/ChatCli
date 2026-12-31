"""Linux PTY test of the default two-window flow. Requires pexpect."""
import os
import sys
import tempfile

import pexpect


def start(folder):
    p = pexpect.spawn(sys.argv[1], ["-dir", folder, "-still"],
                      dimensions=(24, 80), encoding="utf-8", timeout=16,
                      env=dict(os.environ, TERM="xterm-256color"))
    p.expect("Type / for commands")
    p.send("/loc\t\r")
    p.expect("You are")
    return p


def choose(p):
    p.expect("Unverified")
    p.send("1\r")
    p.expect("Your fingerprint")
    fingerprint = r"[A-F0-9]{8}(?: [A-F0-9]{8}){3}"
    parts = []
    for _ in range(4):
        p.expect(fingerprint)
        parts.append(p.match[0])
    p.expect("N Decline")
    return parts


with tempfile.TemporaryDirectory() as folder:
    a = start(folder)
    b = start(folder)
    try:
        x = choose(a)
        y = choose(b)
        assert x == y[2:] + y[:2]
        a.send("n")
        a.expect("Declined")
        a.send("1\r")
        a.expect("N Decline")
        a.send("y")
        a.expect("Waiting for confirmation")
        b.send("y")
        for p in (a, b):
            p.expect("Enter to send")
        # Committed Unicode only. The PTY cannot drive an IME candidate window.
        a.send("你好朋友")
        a.expect("你好朋友")
        b.send("刷新测试\r")
        a.expect("刷新测试")
        assert b.expect(["你好朋友", pexpect.TIMEOUT], timeout=.5) == 1
        a.send("\r")
        b.expect("你好朋友")
        assert b.expect(["你好朋友", pexpect.TIMEOUT], timeout=.5) == 1
        b.send("我收到啦\r")
        a.expect("我收到啦")
        a.send("/never-send\r")
        a.expect("Unknown command")
        assert b.expect(["never-send", pexpect.TIMEOUT], timeout=.5) == 1
        a.send("//斜线测试\r")
        b.expect("/斜线测试")
        a.send("/home\r")
        a.expect("Type / for commands")
        b.expect("Chat ended")
        for p in (a, b):
            p.sendcontrol("c")
            p.expect(pexpect.EOF)
            p.close()
            assert p.exitstatus == 0
        assert not os.listdir(folder)
    finally:
        for p in (a, b):
            if p.isalive():
                p.terminate(force=True)
print("PASS menu, discovery, fingerprints, rejection, pairing, chat, exit")
