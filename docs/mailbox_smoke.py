"""Linux loopback PTY + HTTPS. Args: chatcli mailbox-lab. Requires openssl, pyte, pexpect."""
import os
import subprocess
import sys
import tempfile
import time
from pathlib import Path

from escape_smoke import Window, HOME, SECRET, private
from picture_fixture import white_png


def reopen(path):
    w = Window(path, "-plain")
    w.wait(HOME)
    w.line("", "Unlock private")
    w.line(SECRET, "Saved contacts")
    w.line("", "F2 Enable Wi-Fi")
    return w


def run(root):
    key, cert = root/"tls.key", root/"cert.pem"
    subprocess.run(["openssl","req","-x509","-newkey","rsa:2048","-nodes","-days","1",
                    "-subj","/CN=localhost","-addext","subjectAltName=IP:127.0.0.1",
                    "-keyout",key,"-out",cert], stderr=subprocess.DEVNULL, check=True)
    os.environ["SSL_CERT_FILE"] = str(cert)
    a = private(root/"a","Alice",2)
    b = private(root/"b","Bob",7)
    for w,peer in ((a,b),(b,a)):
        w.line("/trust "+peer.peer+" Friend","Trusted")
    a.line("/connect "+b.addr,"online #")
    b.wait("online #")
    db = root/"relay.db"

    def start(port):
        global relay
        relay = subprocess.Popen([sys.argv[2],"-db",db,"-cert",cert,"-key",key,
                                  "-port",str(port),"-pair",pair],
                                 text=True, stdout=subprocess.PIPE)
        url = relay.stdout.readline().strip()
        assert url.startswith("https://127.0.0.1:")
        return url

    pair = a.peer+","+b.peer
    url = start(0)
    for w in (a,b):
        w.line("/mailbox on "+url, "Mailbox requested")
    time.sleep(.9)
    for w in (a,b):
        w.line("/mailbox","Mailbox enabled")
    b.stop()
    a.wait("offline")
    marker = "private-message-10357"
    start_at = time.monotonic()
    a.line(marker,"Pending")
    a.wait("Queued")
    print("text_queued_seconds",round(time.monotonic()-start_at,3), flush=True)
    for n, name in enumerate(("私聊图片.png","私聊附件.bin")):
        payload = white_png() if not n else os.urandom(512*1024)
        src = root/name
        src.write_bytes(payload)
        if n:
            a = reopen(root/"a")
        a.line('/send "'+str(src)+'"',"/confirm or /cancel")
        a.line("/confirm","Pending:")
        a.wait("Queued: "+name)
        a.stop()
        src.unlink()
        relay.terminate()
        relay.wait(timeout=5)
        raw = db.read_bytes()
        assert marker.encode() not in raw and name.encode() not in raw and payload not in raw
        assert start(url.rsplit(":",1)[1])==url
        b = reopen(root/"b")
        b.wait("Alice: "+marker)
        b.wait("/accept 1")
        assert len(list((root/"b").glob("Exports/*/*")))==n
        b.line("/accept 1","Saved: Encrypted")
        b.line("/export "+str(n+1),"Plaintext exported")
        assert [p.read_bytes() for p in (root/"b").glob("Exports/*/"+name)]==[payload]
        assert sum(marker in row for row in b.screen.display)==1
        if n:
            b.line("/read 1","Marked read")
            time.sleep(3)
        b.stop()
        a = reopen(root/"a")
        a.wait("Read" if n else "Delivered")
        a.wait("File: Delivered")
        a.stop()
    print("PASS both opted in, sender exited, TLS restart, text once, consent, PNG + binary, receipts")


relay = None
with tempfile.TemporaryDirectory() as folder:
    try:
        run(Path(folder))
    finally:
        if relay and relay.poll() is None:
            relay.terminate()
            relay.wait(timeout=5)
