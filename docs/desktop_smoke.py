"""Linux isolated PTYs: python3 docs/desktop_smoke.py /absolute/path/to/chatcli"""
import concurrent.futures
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

import pexpect
import pyte
from escape_smoke import Window, HOME, SECRET

exe = Path(sys.argv[1]).resolve()
sys.argv[1] = str(Path(sys.argv[2]).resolve() if len(sys.argv)>2 else exe)


def cli(action):
    return subprocess.check_output(["chatcli", action], timeout=20, text=True)


class Desktop(Window):
    def __init__(self):
        self.proc = pexpect.spawn("chatcli", [],
                                  dimensions=(30,122), encoding="utf8",
                                  env=dict(os.environ, TERM="xterm-256color"))
        self.screen = pyte.Screen(122,30)
        self.stream = pyte.Stream(self.screen)
        self.capture = ""


def run(root):
    os.environ.update(PATH=str(exe.parent)+os.pathsep+os.environ["PATH"], XDG_CONFIG_HOME=str(root/"config"))
    project = root/"untrusted cwd"
    project.mkdir()
    (project/"companion.name").write_text("NotMyProfile")
    os.chdir(project)
    assert "stopped" in cli("status")
    with concurrent.futures.ThreadPoolExecutor(6) as pool:
        assert all("running" in s for s in pool.map(cli,["start"]*6))
    print("concurrent start OK", flush=True)
    a = Desktop()
    assert "NotMyProfile" not in a.wait(HOME)
    a.wait("chatcli stop")
    busy = Desktop()
    busy.proc.expect("Another terminal is attached")
    busy.proc.expect(pexpect.EOF)
    a.line("/name Alice","Name saved")
    a.line("/advanced","Set private")
    a.line(SECRET,"Repeat private")
    addr = re.search(r"ADDR (\S+)", a.line(SECRET,"ADDR ")).group(1)
    assert len(addr.split("/")[-1]) == 52
    from escape_smoke import private
    b=private(root/"peer","Bob",7)
    a.line("/trust "+b.peer+" Friend","Trusted")
    b.line("/trust "+addr.split("/")[-1]+" Friend","Trusted")
    a.line("/connect "+b.addr,"online #")
    b.wait("online #")
    a.line("initial","Delivered")
    a.proc.close(force=True)
    assert "private unlocked" in cli("status")
    b.line("detached-hello","Delivered")
    print("detached delivery OK",flush=True)
    a=Desktop()
    a.wait("Unlock private")
    a.line("wrong-fixture","Wrong passphrase")
    assert "detached-hello" not in a.capture and "Alice" not in a.capture
    a.line(SECRET,"Unlocked")
    a.line("/advanced","/friends")
    a.wait("detached-hello")
    a.line("reply-after-attach","Delivered")
    b.wait("Alice: reply-after-attach")
    b.stop()
    a.wait("offline #")
    a.line("outbound-while-detached","Pending")
    a.stop()
    b = Window(root/"peer","-plain")
    b.wait(HOME)
    b.line("/advanced","Unlock private")
    b.line(SECRET,"/friends")
    b.line("/connect "+addr,"online #")
    b.wait("Alice: outbound-while-detached")
    a = Desktop()
    a.wait("Unlock private")
    a.line(SECRET,"Unlocked")
    a.line("/advanced","outbound-while-detached")
    a.line("/send companion.name","absolute file path")
    a.back("reply-after-attach","absolute file path")
    a.line("/lock",HOME)
    b.wait("offline")
    a.stop()
    assert "private locked" in cli("status")
    a=Desktop()
    a.wait(HOME)
    a.line("", "Unlock private")
    a.line(SECRET,"Saved contacts")
    a.line("", "detached-hello")
    a.proc.send("/quit\r")
    a.proc.expect(pexpect.EOF)
    a=Desktop()
    a.wait("Unlock private")
    a.line(SECRET,"Unlocked")
    a.line("/chats","Saved contacts")
    a.line("", "outbound-while-detached")
    assert "stopped" in cli("stop")
    a.proc.expect(pexpect.EOF,timeout=8)
    assert "stopped" in cli("status")
    b.stop()
    a=Desktop()
    a.wait(HOME)
    a.line("", "Unlock private")
    a.line(SECRET,"Saved contacts")
    a.line("", "reply-after-attach")
    a.stop()
    a=Desktop()
    a.wait("Unlock private")
    a.line(SECRET,"Unlocked")
    a.line("/lock","Private history locked.")
    a.line("/room","Set a local")
    a.line(SECRET,"Repeat to confirm")
    a.line(SECRET,"Create a room")
    a.line("1","Room name >")
    a.line("Synthetic","Open offline")
    a.line("3","Esc Lock")
    a.line("room-fixture","room-fixture")
    a.proc.close(force=True)
    a=Desktop()
    a.wait(HOME)
    a.line("/room","Enter your local")
    a.line(SECRET,"1 saved")
    a.stop()
    assert sorted(x.name for x in project.iterdir())==["companion.name"]
    print("PASS reauth, private reply, lock, quit, stop, autostart, history, room closure, cwd")


with tempfile.TemporaryDirectory() as folder:
    old = Path.cwd()
    try:
        run(Path(folder))
    finally:
        cli("stop")
        os.chdir(old)
