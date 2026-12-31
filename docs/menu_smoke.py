"""Linux PTY test of the default two-window flow. Requires pexpect."""
import os
from pathlib import Path
import time
import socket
import base64
import re
import sys
import tempfile

import pexpect


def start(folder, name):
    p = pexpect.spawn(sys.argv[1], ["-dir", folder, "-still"],
                      dimensions=(24, 80), encoding="utf-8", timeout=16,
                      env=dict(os.environ, TERM="xterm-256color"))
    p.expect("How would you like to chat?")
    p.send("/name "+name+"\r")
    p.expect("Name saved")
    p.send("/local\r")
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
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as listener:
        listener.bind(("127.0.0.1", 47938))
        listener.settimeout(6)
        a = start(folder+"/a", "seele")
        beacon = listener.recv(256)
        assert re.fullmatch(rb"ChatCli-LAN/1 [a-zA-Z0-9]+ [0-9]+ [0-9]+", beacon)
        assert b"seele" not in beacon
    b = start(folder+"/b", "Luna")
    try:
        x = choose(a)
        y = choose(b)
        assert x == y[2:] + y[:2]
        a.send("n")
        a.expect("Declined")
        for waiting in (False, True):
            a.send("1\r")
            a.expect("N Decline")
            if waiting:
                a.send("y")
                a.expect("Waiting for confirmation")
            a.send("\x1b")
            a.expect("Canceled")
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
        b.expect("seele: 你好朋友")
        assert b.expect(["你好朋友", pexpect.TIMEOUT], timeout=.5) == 1
        b.send("我收到啦\r")
        a.expect("Luna: 我收到啦")
        a.send("/never-send\r")
        a.expect("Unknown command")
        assert b.expect(["never-send", pexpect.TIMEOUT], timeout=.5) == 1
        a.send("//斜线测试\r")
        b.expect("/斜线测试")
        source = Path(folder) / "测试 图片.bin"
        data = bytes(range(256)) * 1600
        source.write_bytes(data)
        a.send("/send\r")
        a.expect("Path >")
        a.send('"'+str(source)+'"\r')
        a.expect("409600 bytes")
        a.send("\x1b")
        a.expect("Cancelled")
        a.send('/send "'+str(source)+'"\r')
        a.expect("409600 bytes")
        assert b.expect(["测试 图片",pexpect.TIMEOUT],timeout=.5)==1
        a.send("/confirm\r")
        b.expect("File from")
        b.expect("/accept 1")
        assert not (Path(folder)/"b"/"Received").exists()
        b.send("/accept 1\r")
        a.send("并行消息\r")
        b.expect("seele: 并行消息")
        b.expect("Saved:")
        a.expect("1 delivered")
        assert not Path(folder+"/b/Exports").exists()
        b.send("/export 1\r")
        b.expect("Plaintext exported")
        assert [p.read_bytes() for p in Path(folder+"/b/Exports").glob("*/*.bin")]==[data]
        picture = Path(folder) / "一 像素.png"
        picture.write_bytes(base64.b64decode(
            "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="))
        time.sleep(.5)
        a.send('/send "' + str(picture) + '"\r')
        a.expect("/confirm or /cancel")
        a.send("/confirm\r")
        b.expect("File from")
        b.send("/accept 2\r")
        b.expect("Saved:")
        a.expect("1 delivered")
        assert not list(Path(folder+"/b/Exports").glob("*/*.png"))
        b.send("/view\r")
        b.expect("一 像素.png")
        b.send("/export 1\r")
        b.expect("Plaintext exported")
        for command in ["cancel","disconnect"]:
            time.sleep(.5)
            a.send('/send "'+str(source)+'"\r')
            a.expect("/confirm or /cancel")
            a.send("/confirm\r")
            b.expect("File from")
            b.send("/accept "+("3" if command=="cancel" else "4")+"\r")
            b.expect("Receiving")
            if command=="cancel":
                b.send("/cancel\r")
                b.expect("Cancelled")
                a.expect("interrupted")
        a.send("/home\r")
        a.expect("How would you like to chat?")
        b.expect("Chat ended")
        for p in (a, b):
            p.sendcontrol("c")
            p.expect(pexpect.EOF)
            p.close()
            assert p.exitstatus == 0
        assert len(list(Path(folder+"/b/Exports").glob("*/*")))==2
    finally:
        for p in (a, b):
            if p.isalive():
                p.terminate(force=True)
print("PASS menu, discovery, fingerprints, rejection, pairing, chat, exit")
