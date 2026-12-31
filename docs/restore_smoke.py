"""Use two real executables and a temporary v1 room. Needs pexpect, pyte."""
import os
import secrets
import sys
import tempfile
import time
import pexpect
import pyte

new, old = sys.argv[1:3]
secret = secrets.token_hex(16)

def start(app, folder):
    global proc, screen, stream
    proc = pexpect.spawn(app, ["-plain", "-dir", folder], encoding="utf8",
                         dimensions=(24, 80), env=dict(os.environ, TERM="xterm-256color"))
    proc.delaybeforesend = 0.03
    screen = pyte.Screen(80, 24)
    stream = pyte.Stream(screen)
    wait("How would you like to chat?")
    line("/room")
    wait("Passphrase >")
    line(secret)

def wait(phrase, absent=""):
    limit = time.monotonic() + 15
    while time.monotonic() < limit:
        try:
            data = proc.read_nonblocking(65536, timeout=.2)
            assert secret not in data
            stream.feed(data)
        except pexpect.TIMEOUT:
            pass
        view = "\n".join(screen.display)
        if phrase in view and (not absent or absent not in view):
            return
    raise AssertionError((phrase, view.replace(secret, "***")))

def line(s):
    proc.send(s+"\r")

def stop():
    proc.sendcontrol("c")
    proc.expect(pexpect.EOF)
    proc.close()
    assert proc.exitstatus == 0

with tempfile.TemporaryDirectory() as folder:
    start(old, folder)
    wait("Repeat to confirm")
    line(secret)
    wait("Create a room")
    line("1")
    wait("Room name >")
    line("迁移")
    wait("Open offline")
    line("3")
    wait("Esc Lock")
    for i in range(1, 6):
        line("legacy-%d" % i)
        wait("legacy-%d" % i)
    stop()
    start(new, folder)
    wait("> Last 50")
    proc.send("\x1b[B")
    wait("> Custom count")
    line("")
    wait("Count >")
    proc.send("\x1b")
    wait("> Custom count")
    line("")
    wait("Count >")
    line("2")
    wait("Open offline")
    line("3")
    wait("legacy-4", "legacy-3")
    line("/history 0")
    wait("Esc Lock", "legacy-5")
    line("new-entry")
    wait("new-entry", "legacy-5")
    line("/tail -n 2")
    wait("legacy-5", "legacy-4")
    line("/history --all")
    wait("legacy-1")
    for cmd, text in [("/history", "No argument"), ("/tail", "Show the last"), ("/send", "Preview a local")]:
        line(cmd+" --help")
        wait(text)
    line("/history 1; whoami")
    wait("No argument")
    line("/home")
    wait("How would you like to chat?")
    line("/room")
    wait("Passphrase >")
    line(secret)
    wait("6 saved")
    proc.send("\x1b[A")
    wait("> Show no history")
    line("")
    wait("Open offline")
    line("3")
    wait("Esc Lock","new-entry")
    line("/history all")
    wait("legacy-1")
    wait("new-entry")
    stop()
    start(new, folder)
    wait("> Last 50")
    proc.send("\x1b")
    wait("How would you like to chat?")
    stop()
print("PASS legacy -> selector -> custom/zero/new/tail/all/help -> reopen -> Esc")
