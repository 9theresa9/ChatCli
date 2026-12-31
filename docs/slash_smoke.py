"""Linux PTY test of slash navigation. Requires pexpect and pyte."""
import os
import sys
import tempfile
import time

import pexpect
import pyte


def wait_for(label):
    end = time.monotonic() + 12
    while time.monotonic() < end:
        try:
            stream.feed(p.read_nonblocking(65536, timeout=.2))
        except pexpect.TIMEOUT:
            pass
        if label in "\n".join(screen.display):
            return
    raise AssertionError(label)


with tempfile.TemporaryDirectory() as folder:
    p = pexpect.spawn(sys.argv[1], ["-dir", folder, "-still"],
                      dimensions=(24, 80), encoding="utf-8",
                      env=dict(os.environ, TERM="xterm-256color", NO_COLOR=""))
    screen = pyte.Screen(80, 24)
    stream = pyte.Stream(screen)
    try:
        wait_for("输入 / 查看命令")
        assert "/wifi" not in "\n".join(screen.display)
        p.send("/")
        wait_for("/wifi")
        p.send("\x1b[B\t")
        wait_for("❯ /room")
        p.send("\x1b")
        wait_for("输入 / 查看命令")
        p.send("/wifi\r")
        wait_for("选择 Wi-Fi 网卡")
        p.send("\x1b")
        wait_for("输入 / 查看命令")
        p.send("/avatar\r")
        wait_for("选一个伙伴")
        p.send("10\r")
        wait_for("暮云")
        p.send("/help\r")
        wait_for("/wifi 私聊")
        p.send("/advanced\r")
        wait_for("/friends")
        p.send("/color 7\r")
        wait_for("Saved")
        p.send("/home\r")
        wait_for("本机待命")
        p.send("/quit\r")
        p.expect(pexpect.EOF)
        p.close()
        assert p.exitstatus == 0
    finally:
        if p.isalive():
            p.terminate(force=True)
print("PASS home, filter, Tab, Esc, Wi-Fi picker, avatar, help, advanced, quit")
