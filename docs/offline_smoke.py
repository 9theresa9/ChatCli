"""Linux PTY regression. Run with the binary path, pexpect and pyte."""
import tempfile
from pathlib import Path

from escape_smoke import Window, SECRET, HOME, private

with tempfile.TemporaryDirectory() as folder:
    root = Path(folder)
    a = private(root/"a", "Alice", 2)
    b = private(root/"b", "Bob", 7)
    for w, peer in ((a, b), (b, a)):
        w.line("/trust "+peer.peer+" Friend", "Trusted")
    a.line("/connect "+b.addr, "online #")
    b.wait("online #")
    b.line("first", "Delivered")
    a.wait("Bob: first")
    b.stop()
    a.stop()
    for i in range(2):
        w = Window(root/"a", "-color", "always")
        w.wait(HOME)
        w.line("", "Unlock private history")
        body = w.line(SECRET, "Bob")
        assert "offline" in body and "Wi-Fi off" in body
        w.send("\x1b[B", "> Enable Wi-Fi")
        w.line("", "Choose Wi-Fi adapter")
        w.back("Bob", "Choose Wi-Fi adapter")
        w.send("\x1b[A", "> Bob")
        w.line("", "Bob: first")
        if not i:
            w.line("offline-test", "Pending")
        w.wait("Pending")
        w.ink("Alice: offline-test", "ff5f5f")
        w.send("\x1bOQ", "Choose Wi-Fi adapter")
        w.back("Pending", "Choose Wi-Fi adapter")
        w.back("Saved contacts", "Pending")
        w.back("/lock", "Saved contacts")
        w.stop()
    for path in (root/"a").glob("data/*/Sent/Chat/*"):
        assert b"offline-test" not in path.read_bytes()
    print("PASS Private chat -> offline friend -> Pending -> restart, color, Esc")
