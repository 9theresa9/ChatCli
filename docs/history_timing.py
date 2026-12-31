"""Run only via TestHistoryTiming with its synthetic fixture."""
import os
import sys
import time
import pexpect

app, folder, count = sys.argv[1:]
legacy = os.getenv("CHATCLI_BENCH_LEGACY")
for i in range(3):
    clock = time.perf_counter
    t = clock()
    p = pexpect.spawn(app, ["-dir", folder, "-plain"], encoding="utf8",
                      dimensions=(24, 80), timeout=20, env=dict(os.environ, TERM="xterm-256color"))
    p.delaybeforesend = 0
    p.expect_exact("How would you like to chat?")
    home = clock()
    p.send("/room\r")
    p.expect_exact("Passphrase >")
    ready = clock()
    p.send("synthetic benchmark\r")
    if not legacy:
        p.expect_exact("Last 50")
        p.send("\r")
    p.expect_exact("Open offline")
    unlocked = clock()
    p.send("3\r")
    p.expect_exact("record-%05d" % int(count))
    shown = clock()
    p.send("/history\r")
    p.expect_exact("Esc Latest")
    older = clock()
    p.send("/latest\r")
    p.expect_exact("Esc Lock")
    latest = clock()
    p.sendcontrol("c")
    p.expect(pexpect.EOF)
    end = clock()
    p.close()
    assert p.exitstatus == 0
    print("n", count, "home/room/unlock/first/history/latest/exit ms",
          [round(1000*(b-a), 1) for a,b in zip(
           (t,home,ready,unlocked,shown,older,latest),
           (home,ready,unlocked,shown,older,latest,end))], flush=True)
