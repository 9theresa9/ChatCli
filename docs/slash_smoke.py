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
        wait_for("How would you like to chat?")
        p.send("\x1b[B")
        wait_for("passphrase")
        p.send("\x1b[B")
        wait_for("two windows")
        p.send("\x1b")
        wait_for("Type / for commands")
        p.send("\r")
        wait_for("How would you like to chat?")
        p.send("\x1b[B")
        wait_for("Private chat connects")
        p.send("\r")
        wait_for("Choose Wi-Fi adapter")
        p.send("\x1b")
        wait_for("Type / for commands")
        p.send("/")
        wait_for("/wifi")
        p.send("\x1b[B\t")
        wait_for("❯ /room")
        p.send("\x1b")
        wait_for("Type / for commands")
        p.send("/wifi\r")
        wait_for("Choose Wi-Fi adapter")
        p.send("\x1b")
        wait_for("Type / for commands")
        p.send("/avatar\r")
        wait_for("Choose an avatar")
        p.send("\x1b[B")
        wait_for("Robot")
        p.send("\x1b[B")
        wait_for("Penguin")
        p.send("10\r")
        wait_for("Avatar selected")
        p.send("/name Luna\r")
        wait_for("Name saved")
        wait_for("Luna")
        p.send("/avatar\r")
        wait_for("Choose an avatar")
        wait_for("Penguin")
        p.send("\x1b[B")
        wait_for("Rabbit")
        p.send("\x1b")
        wait_for("Type / for commands")
        p.send("/avatar\r")
        wait_for("Penguin")
        p.send("2\r")
        wait_for("Avatar selected")
        wait_for("Luna")
        p.send("/name\r")
        wait_for("Name >")
        p.send("月亮 Fox\r")
        wait_for("Name saved")
        wait_for("月亮 Fox")
        p.send("/help\r")
        wait_for("/wifi Private chat")
        p.send("/advanced\r")
        wait_for("Set private")
        p.send("private demo\r")
        wait_for("Repeat private")
        p.send("private demo\r")
        wait_for("/friends")
        p.send("/color 7\r")
        wait_for("Saved")
        p.send("/home\r")
        wait_for("How would you like to chat?")
        p.send("/quit\r")
        p.expect(pexpect.EOF)
        p.close()
        assert p.exitstatus == 0
        screen = pyte.Screen(32, 10)
        stream = pyte.Stream(screen)
        p = pexpect.spawn(sys.argv[1], ["-dir", folder, "-plain"],
                          dimensions=(10, 32), encoding="utf-8")
        wait_for("月亮 Fox")
        p.send("/avatar\r")
        wait_for("Penguin")
        wait_for("Color 7")
        p.send("\x1b")
        wait_for("Type / for commands")
        p.send("/quit\r")
        p.expect(pexpect.EOF)
        p.close()
        assert p.exitstatus == 0
    finally:
        if p.isalive():
            p.terminate(force=True)
print("PASS home, filter, Tab, Esc, Wi-Fi picker, avatar, rename, restart, narrow screen, help, advanced, quit")
