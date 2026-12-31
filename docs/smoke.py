"""Run with python3 docs/smoke.py PATH_TO_BINARY [PRIVATE_IPV4]."""
import contextlib
import os
import queue
import subprocess
import sys
import tempfile
import threading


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
