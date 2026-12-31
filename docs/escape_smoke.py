"""Exercise the executable in isolated Linux PTYs (pexpect + pyte)."""
import os
import re
import secrets
import sys
import tempfile
import time
from pathlib import Path

import pexpect
import pyte

ESC = "\x1b"
HOME = "How would you like to chat?"
PROMPT = "Type / for commands"
SECRET = secrets.token_hex(12)


class Window:
    def __init__(self, path, *flags):
        self.path = path
        self.proc = pexpect.spawn(sys.argv[1], ["-dir", str(path), "-still", *flags],
                                  dimensions=(30, 122), encoding="utf8",
                                  env=dict(os.environ, TERM="xterm-256color", NO_COLOR=""))
        self.screen = pyte.Screen(122, 30)
        self.stream = pyte.Stream(self.screen)
        self.capture = ""

    def wait(self, text, absent=None):
        end = time.monotonic() + 10
        while time.monotonic() < end:
            try:
                data = self.proc.read_nonblocking(65536, timeout=.12)
                self.capture += data
                assert SECRET not in self.capture
                self.stream.feed(data)
            except pexpect.TIMEOUT:
                pass
            body = "\n".join(self.screen.display)
            if text in body and (not absent or absent not in body):
                return body
        raise AssertionError((text, absent, [s.rstrip() for s in self.screen.display if s.strip()]))

    def send(self, value, text, absent=None):
        self.proc.send(value)
        return self.wait(text, absent)

    def line(self, value, text):
        return self.send(value+"\r", text)

    def back(self, text, absent=None):
        return self.send(ESC, text, absent)

    def stop(self):
        self.proc.sendcontrol("c")
        self.proc.expect(pexpect.EOF, timeout=6)
        self.proc.close()
        assert self.proc.exitstatus == 0

    def ink(self, text, expected):
        self.wait(text)
        for y, row in enumerate(self.screen.display):
            if text in row:
                start = row.index(text)
                cells = self.screen.buffer[y]
                assert all(cells[x].fg == expected for x in range(start, start+len(text))), (text, cells[start].fg)
                return
        raise AssertionError(text)


def navigate(path):
    w = Window(path, "-plain")
    w.wait(HOME)
    for _ in range(2):
        w.back(PROMPT)
        w.back(HOME)
    for cmd, label in [("/","/avatar"), ("/avatar\r","Choose an avatar"),
                       ("/name\r","Name >"), ("/help\r","/wifi Private chat"),
                       ("/wifi\r","Choose Wi-Fi adapter")]:
        w.send(cmd, label)
        w.back(PROMPT, label)
    w.line("/chats", "Set private")
    w.line(SECRET, "Repeat private")
    w.send(SECRET, "*****")
    w.back("Set private", "*****")
    w.send(SECRET, "*****")
    w.back(PROMPT, "*****")
    assert not (path/"private.db").exists()
    w.line("/room", "Set a local")
    w.line(SECRET, "Repeat to confirm")
    w.send(SECRET, "*****")
    w.back("Set a local", "Repeat to confirm")
    w.back(HOME)
    w.line("/room", "Set a local")
    w.line(SECRET, "Repeat to confirm")
    w.line(SECRET, "Create a room")
    w.line("1", "Room name >")
    w.back("Create a room")
    w.line("2", "Same Wi-Fi")
    w.line("1", "Use trusted Wi-Fi")
    w.back("Same Wi-Fi")
    w.back("Create a room")
    w.line("1", "Room name >")
    w.line("EscTest", "Open offline")
    w.line("3", "Esc Lock")
    w.line("/members", "Remove member")
    w.back("Esc Lock", "Remove member")
    w.line("/help", "Commands")
    w.back("Esc Lock", "Commands")
    w.line("/send", "Path >")
    w.send("/quit", "Path > /quit")
    w.back("Esc Lock", "Path >")
    w.send("draft", "draft")
    w.back("Esc Lock", "draft")
    w.back(HOME)
    w.line("/room", "Enter your local")
    w.line(SECRET, "0 saved")
    w.send(ESC+"[B\r", "Count >")
    w.back("Custom count", "Count >")
    w.back(HOME)
    w.line("/local", "Device >")
    w.back(HOME)
    w.line("/advanced", "Set private")
    w.line(SECRET, "Repeat private")
    w.line(SECRET, "/friends")
    w.line("/help", "/trust ID")
    w.back("/friends", "/trust ID")
    w.line("/send", "Path >")
    w.back("/friends", "Path >")
    w.back(HOME)
    w.line("/chats", "Unlock private")
    w.send(SECRET, "*****")
    w.back(PROMPT, "*****")
    w.line("/chats", "Unlock private")
    w.line(SECRET, "No paired contacts")
    w.back("/lock")
    w.line("/advanced", "Unlock private")
    w.back("/lock", "Passphrase >")
    w.line("/lock", "Private history locked.")
    w.stop()
    for flag in ("-advanced", "-line"):
        w = Window(path, flag)
        w.wait("Unlock private")
        w.back(PROMPT)
        w.back(HOME)
        w.stop()


def private(path, name, color):
    w = Window(path, "-color", "always")
    w.wait(HOME)
    w.line("/name "+name, "Name saved")
    w.line("/avatar", "Choose an avatar")
    w.line(str(color), "Avatar selected")
    w.line("/advanced", "Set private")
    w.line(SECRET, "Repeat private")
    body = w.line(SECRET, "ADDR ")
    w.addr = re.search(r"ADDR (\S+)", body).group(1)
    w.peer = w.addr.split("/")[-1]
    return w


def colors(root):
    a = private(root/"a", "seele", 2)
    b = private(root/"b", "Luna", 7)
    for w, other in ((a,b), (b,a)):
        w.line("/trust "+other.peer+" Friend", "Trusted")
    a.line("/connect "+b.addr, "online #")
    b.wait("online #")
    a.line("rose", "Delivered")
    b.line("blue", "Delivered")
    a.line("/color 4", "Saved")
    a.line("gold", "seele: gold")
    for w in (b,a):
        w.ink("seele: rose", "ff5f5f")
        w.ink("Luna: blue", "00afff")
        w.ink("seele: gold", "ffd75f")
        w.stop()
        w = Window(w.path, "-color", "always")
        w.wait(HOME)
        w.line("/chats", "Unlock private")
        w.line(SECRET, "Saved contacts")
        w.line("/chats 1", "Selected #")
        w.ink("seele: rose", "ff5f5f")
        w.ink("Luna: blue", "00afff")
        w.ink("seele: gold", "ffd75f")
        w.back("Saved contacts", "Selected #")
        w.back("/lock")
        w.stop()


def room_colors(root):
    nodes = []
    for name, color in (("seele", 2), ("Luna", 7)):
        w = Window(root/name, "-color", "always")
        nodes.append(w)
        w.wait(HOME)
        w.line("/name "+name, "Name saved")
        w.line("/avatar", "Choose an avatar")
        w.line(str(color), "Avatar selected")
        w.line("/room", "Set a local")
        w.line(SECRET, "Repeat to confirm")
        w.line(SECRET, "Create a room")
    a, b = nodes
    a.line("1", "Room name >")
    a.line("Colors", "Same Wi-Fi")
    a.line("2", "F2 Invite")
    b.line("2", "Same Wi-Fi")
    b.line("2", "Select the owner")
    a.line("/invite", "Select someone")
    for w in nodes:
        w.wait("  1   ", "Looking for nearby devices")
    for w, label in ((a, "Select someone"), (b, "Select the owner")):
        w.line("1", "Their fingerprint")
        w.back(label)
        w.line("1", "Their fingerprint")
    a.send("y", "Waiting for confirmation")
    a.back("Select someone")
    checked = a.line("1", "Their fingerprint")
    pattern = r"[A-F0-9]{8}(?: [A-F0-9]{8}){3}"
    own = re.findall(pattern, checked)
    other = re.findall(pattern, b.wait("Their fingerprint"))
    assert len(own) == 4 and own == other[2:]+other[:2]
    a.proc.send("y")
    b.proc.send("y")
    for w in nodes:
        w.wait("2/2 online")
    a.line("room-red", "seele: room-red")
    b.line("room-blue", "Luna: room-blue")
    for w in nodes:
        w.ink("seele: room-red", "ff5f5f")
        w.ink("Luna: room-blue", "00afff")
    members = a.line("/members", "Remove member #")
    target = next(s.split()[0] for s in members.splitlines()
                  if "online" in s and " Me" not in s and s.strip()[0].isdigit())
    a.line(target, "Y Remove")
    a.back("Remove member #")
    a.back("2/2 online")
    for w in nodes:
        w.stop()
    for old in nodes:
        w = Window(old.path, "-color", "always")
        w.wait(HOME)
        w.line("/avatar", "Choose an avatar")
        w.line("4", "Avatar selected")
        w.line("/room", "Enter your local")
        w.line(SECRET, "Last 50")
        w.line("", "Open offline")
        w.line("3", "Esc Lock")
        w.line("new-gold", "new-gold")
        w.ink("seele: room-red", "ff5f5f")
        w.ink("Luna: room-blue", "00afff")
        w.ink("new-gold", "ffd75f")
        w.stop()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as root:
        navigate(Path(root)/"nav")
        print("PASS layered Esc, no password echo, no accidental submission", flush=True)
        colors(Path(root))
        print("PASS private message colors both directions, change and restart")
        room_colors(Path(root))
        print("PASS room colors, enrollment cancellation, remove cancellation, restart")
