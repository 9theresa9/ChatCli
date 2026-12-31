"""Run with python3 docs/smoke.py PATH_TO_BINARY [PRIVATE_IPV4]."""
import contextlib
import os
import queue
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

from picture_fixture import white_png


@contextlib.contextmanager
def device(path):
    args = [sys.argv[1], "-line", "-dir", path]
    if len(sys.argv) == 3:
        args += ["-lan", sys.argv[2]]
    with subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          text=True, encoding="utf8") as proc:
        output = queue.Queue()

        def collect():
            for line in proc.stdout:
                output.put(line.rstrip())

        threading.Thread(target=collect, daemon=True).start()

        def expect(fragment):
            for _ in range(20):
                line = output.get(timeout=12)
                if fragment in line:
                    return line
            raise AssertionError(fragment)

        def send(text):
            print(text, file=proc.stdin, flush=True)

        try:
            if not os.path.exists(os.path.join(path, "private.db")):
                expect("Set private")
                send("local test passphrase")
                expect("Repeat private")
            else:
                expect("Unlock private")
            send("local test passphrase")
            identity = expect("ID ").split()[1]
            address = expect("ADDR ").split()[1]
            expect("offline")
            yield identity, address, send, expect
            send("/exit")
            assert proc.wait(timeout=5) == 0
        finally:
            if proc.poll() is None:
                proc.kill()


with tempfile.TemporaryDirectory() as root:
    first = os.path.join(root, "a")
    with device(first) as (a, _, send, see), device(os.path.join(root, "b")) as (b, addr, reply, read):
        send("/connect " + addr)
        see("Untrusted")
        send("/trust " + b + " Blue")
        see("Trusted")
        send("/connect " + addr)
        read("Rejected untrusted")
        see("Peer refused")
        with device(os.path.join(root, "c")) as (c, _, _, _):
            send("/trust " + c + " Coral")
            see("Trusted")
            send("/connect " + addr.replace(b, c))
            see("identity check failed")
        reply("/trust " + a + " Amber")
        read("Trusted")
        send("/color 7")
        see("Saved")
        send("/connect " + addr)
        see("Online")
        read("Online")
        send("你好 terminal")
        read("你好 terminal")
        reply("收到")
        see("收到")
        send("z" * 4097)
        see("Invalid text")
        send("y" * 4096)
        read("y" * 4096)
        reply("/forget " + a)
        see("Disconnected")
    with device(first) as (again, _, send, see):
        assert again == a
        send("/status")
        see("me 7")
        send("/friends")
        see("Blue " + b)
print("PASS: trust, wrong identity, chat, limits, revocation, persistence, exit")

# A second fixture exercises the real line-mode entry point and restart paths.
with tempfile.TemporaryDirectory() as root:
    first, second = [os.path.join(root, x) for x in ("first", "second")]
    src = Path(root) / "离线 文件.bin"
    data = bytes(range(256)) * 256
    src.write_bytes(data)
    with device(first) as (a, _, send, see):
        with device(second) as (b, addr, reply, read):
            send("/trust " + b + " Peer")
            see("Trusted")
            reply("/trust " + a + " Peer")
            read("Trusted")
            send("/connect " + addr)
            see("Online")
            read("Online")
        see("Disconnected")
        send("离线内容")
        see("queued")
        send('/send "' + str(src) + '"')
        see("/confirm")
        send("/confirm")
        see("Queued:")
        src.unlink()
    with device(first) as (_, _, send, see), device(second) as (_, addr, reply, read):
        send("/chats")
        see("offline")
        send("/chats 1")
        see("Selected")
        send("/history")
        see("Pending")
        send("/connect " + addr)
        see("Online")
        read("离线内容")
        time.sleep(1)
        send("/history")
        see("Delivered")
        reply("/files")
        read("/accept 1")
        reply("/accept 1")
        reply("/read 1")
        read("Marked read")
        time.sleep(1)
        send("/history")
        see("Read")
        reply("/files")
        read("#1 ")
        picture = Path(root) / "白色 方块.PNG"
        png = white_png()
        picture.write_bytes(b"invalid picture fixture")
        send('/send "' + str(picture) + '"')
        see("Image rejected")
        send("/confirm")
        see("Image rejected")
        picture.write_bytes(png)
        send('/send "' + str(picture) + '"')
        assert f"({len(png)} bytes)" in see("/confirm")
        send("/confirm")
        see("Offering")
        read("Incoming file")
        reply("/files")
        read("/accept 2")
        reply("/accept 2")
        time.sleep(1)
        reply("/files")
        assert picture.name in read("#2 ")
    for folder, direction in ((first, "Sent"), (second, "Received")):
        for kind in ("Files", "Pictures"):
            paths = list(Path(folder).glob(f"data/*/{direction}/{kind}/*.enc"))
            assert len(paths) == 1, paths
            if os.name == "posix":
                assert paths[0].stat().st_mode & 0o077 == 0
                assert paths[0].parent.stat().st_mode & 0o077 == 0
    for path in (first, second):
        assert not (Path(path)/"Exports").exists()
        for p in Path(path).rglob("*"):
            if p.is_file():
                raw = p.read_bytes()
                assert png not in raw and b"invalid picture fixture" not in raw
                assert "离线内容".encode() not in raw and data[:1024] not in raw
    with device(second) as (_, _, reply, read):
        reply("/chats")
        read("offline")
        reply("/chats 1")
        read("Selected")
        reply("/view 2")
        read("@@@@@@@@")
        read(picture.name)
        assert not (Path(second)/"Exports").exists()
        reply("/export 2")
        read("Plaintext exported")
        assert [p.read_bytes() for p in Path(second).glob("Exports/*/*.PNG")] == [png]
        print("PASS invalid PNG rejection, encrypted Pictures, restart, preview, export")
        reply("/export 1")
        read("Plaintext exported")
        assert [p.read_bytes() for p in Path(second).glob("Exports/*/*.bin")] == [data]
    if os.getenv("CHATCLI_TEST_HOME"):
        import pexpect
        import pyte
        screen = pyte.Screen(80, 24)
        stream = pyte.Stream(screen)

        def rendered(label):
            # Bubble Tea updates changed cells only. Compare the composed frame.
            until = time.monotonic() + 15
            while time.monotonic() < until:
                try:
                    stream.feed(app.read_nonblocking(65536, timeout=.2))
                except pexpect.TIMEOUT:
                    continue
                if label in "\n".join(screen.display):
                    return
            raise AssertionError(label)

        app = pexpect.spawn(sys.argv[1], ["-dir", first, "-plain", "-still"],
                            encoding="utf8", dimensions=(24, 80), timeout=15,
                            env=dict(os.environ, TERM="xterm-256color"))
        try:
            app.expect_exact("How would you like to chat?")
            app.send("/chats\r")
            app.expect_exact("Unlock private history")
            app.send("local test passphrase\r")
            rendered("Select with /chats N")
            app.send("/chats 1\r")
            rendered("Selected #")
            app.send("下次再见\r")
            rendered("Pending")
            app.send("/home\r")
            rendered("/lock")
            app.send("/lock\r")
            rendered("Private history locked.")
            app.send("/quit\r")
            app.expect(pexpect.EOF)
        finally:
            app.close()
        assert app.exitstatus == 0
        with device(first) as (_, _, send, see):
            send("/chats")
            see("offline")
            send("/chats 1")
            see("Selected")
            send("/history")
            assert "下次再见" in see("Pending")
        print("PASS PTY home, contact selection, offline send, lock, restart")
print("PASS offline queue, archive, receipts, attachment consent, explicit export")
