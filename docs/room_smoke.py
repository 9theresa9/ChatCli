"""Linux PTY regression. Use in an isolated test environment with pexpect and pyte."""
import os
import re
import secrets
import sys
import tempfile
import time

import pexpect
import pyte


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
        self.wait("输入 / 查看命令")
        self.line("/room")
        self.wait("口令 >")
        self.line(self.secret)
        if new:
            self.wait("再输入一次")
            self.line(self.secret)
            self.wait("创建群")
        else:
            self.wait("离线打开")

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
    new.wait("同一 Wi-Fi")
    new.line("2")
    new.wait("选择群主")
    owner.line("/invite")
    owner.wait("选择要邀请")
    time.sleep(3)
    owner.line("1")
    first = owner.wait("对方指纹")
    pattern = r"[A-F0-9]{8}(?: [A-F0-9]{8}){3}"
    x = re.findall(pattern, first)
    assert len(x) == 4
    for i in range(1, 4):
        new.line(str(i))
        y = re.findall(pattern, new.wait("对方指纹"))
        if x == y[2:] + y[:2]:
            break
        new.proc.send("n")
        new.wait("选择群主")
    else:
        raise AssertionError("fingerprints")
    owner.proc.send("y")
    new.proc.send("y")
    for w in [new, owner]:
        w.wait("F3 成员")


with tempfile.TemporaryDirectory() as root:
    a = Window(os.path.join(root, "a"))
    a.line("1")
    a.wait("群名 >")
    a.line("小伙伴")
    a.wait("同一 Wi-Fi")
    a.line("2")
    a.wait("F2 邀请")
    a.line("入群前内容")
    a.wait("入群前内容")
    b = Window(os.path.join(root, "b"))
    invite(a, b)
    c = Window(os.path.join(root, "c"))
    invite(a, c)
    for w in [a, b, c]:
        assert ("入群前内容" in w.wait("3/3 在线")) == (w is a)
    a.line("/members")
    a.wait("移除成员编号")
    a.proc.send("\x1b")
    a.wait("F2 邀请")
    a.stop()
    b.wait("2/3 在线")
    c.wait("2/3 在线")
    b.proc.send("你好朋友")
    b.wait("你好朋友")
    c.line("群主离线")
    assert "你好朋友" in b.wait("群主离线")
    b.proc.send("\r")
    c.wait("你好朋友")
    b.line("/private-test")
    b.wait("未知命令")
    b.line("//测试斜线")
    assert "private-test" not in c.wait("/测试斜线")
    b.stop()
    c.stop()
    a.open()
    a.line("2")
    b.open()
    b.line("2")
    a.wait("你好朋友")
    a.wait("群主离线")
    a.stop()
    b.stop()
    print("PASS three windows, cross-check, owner offline, draft, restart, catch-up")
