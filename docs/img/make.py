#!/usr/bin/env python3
"""Draws the diagrams in docs/img as plain SVG files. Run: python3 docs/img/make.py
Standard library only. Change a diagram here, run it, and commit the .svg files."""
import os
from xml.sax.saxutils import escape

HERE = os.path.dirname(os.path.abspath(__file__))
STYLE = """
text{font-family:-apple-system,'Segoe UI',Helvetica,Arial,sans-serif;fill:#1f2328}
.t{font-size:14px;font-weight:600}.s{font-size:12px;fill:#57606a}.l{font-size:12px;fill:#57606a}
.h{paint-order:stroke;stroke:#fff;stroke-width:5px;stroke-linejoin:round}
.b{fill:#f6f8fa;stroke:#8c959f}.a{fill:#ddf4ff;stroke:#0969da}.g{fill:#dafbe1;stroke:#1a7f37}
.w{fill:#fff8c5;stroke:#9a6700}.f{fill:none;stroke:#8c959f;stroke-dasharray:5 4}
.n{fill:#fff;stroke:#8c959f}.ln{stroke:#57606a;stroke-width:1.4;fill:none}.d{stroke-dasharray:5 4}
"""


class D:
    def __init__(self, name, w, h, title):
        self.name, self.w, self.h, self.title, self.e = name, w, h, title, []

    def box(self, x, y, w, h, title, sub=None, cls="b", r=8):
        self.e.append('<rect class="%s" x="%d" y="%d" width="%d" height="%d" rx="%d"/>' % (cls, x, y, w, h, r))
        subs = [sub] if isinstance(sub, str) else (sub or [])
        top = y + h / 2 - (len(subs) * 16) / 2 + 5
        self.text(x + w / 2, top, title, "t")
        for i, s in enumerate(subs):
            self.text(x + w / 2, top + 17 + i * 16, s, "s")

    def note(self, x, y, w, s):
        self.e.append('<rect class="n" x="%d" y="%d" width="%d" height="26" rx="4"/>' % (x, y, w))
        self.text(x + w / 2, y + 17, s, "s")

    def frame(self, x, y, w, h, title, sub=None, cls="f"):
        self.e.append('<rect class="%s" x="%d" y="%d" width="%d" height="%d" rx="10"/>' % (cls, x, y, w, h))
        self.text(x + 14, y + 22, title, "t", "start")
        if sub:
            self.text(x + 14, y + 40, sub, "s", "start")

    def text(self, x, y, s, cls="l", anchor="middle", halo=False):
        self.e.append('<text class="%s%s" x="%.0f" y="%.0f" text-anchor="%s">%s</text>'
                      % (cls, " h" if halo else "", x, y, anchor, escape(s)))

    def line(self, pts, label=None, dashed=False, head=True, lx=0, ly=-7):
        d = "M" + " L".join("%d %d" % p for p in pts)
        self.e.append('<path class="ln%s" d="%s"%s/>' % (" d" if dashed else "", d, ' marker-end="url(#ar)"' if head else ""))
        if label:
            (x1, y1), (x2, y2) = pts[len(pts) // 2 - 1], pts[len(pts) // 2]
            self.text((x1 + x2) / 2 + lx, (y1 + y2) / 2 + ly, label, "l", halo=True)

    def save(self):
        out = ['<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-label="%s">'
               % (self.w, self.h, self.w, self.h, escape(self.title)),
               "<title>%s</title>" % escape(self.title), "<style>%s</style>" % STYLE.replace("\n", ""),
               '<defs><marker id="ar" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">'
               '<path d="M0 0L10 5L0 10z" fill="#57606a"/></marker></defs>',
               '<rect width="%d" height="%d" rx="12" fill="#fff"/>' % (self.w, self.h)] + self.e + ["</svg>"]
        with open(os.path.join(HERE, self.name + ".svg"), "w") as f:
            f.write("\n".join(out) + "\n")


def parts():
    d = D("parts", 900, 440, "The parts of kickoff: three ways in, one local run, notices out")
    d.frame(20, 40, 230, 320, "Where you already work")
    d.box(40, 80, 190, 64, "Agent session", "\u201cschedule this for 4 Jan\u201d")
    d.box(40, 170, 190, 64, "Tracker item", "label + start date")
    d.box(40, 260, 190, 64, "Terminal", "kickoff add")
    d.frame(300, 40, 400, 370, "Your machine, VM or container")
    d.box(325, 170, 150, 64, "kickoff", "brief, date, options")
    d.box(530, 80, 150, 64, "cron", "one line per kickoff")
    d.box(530, 190, 150, 64, "Agent run", "claude, opencode, codex", "a")
    d.box(530, 300, 150, 58, "Your access", ["VPN, cluster,", "database, mounts"])
    d.box(325, 300, 150, 58, "kickoff watch", "every hour")
    d.box(760, 170, 122, 64, "Slack or ntfy", "notices to you", "g")
    d.line([(230, 112), (325, 188)])
    d.line([(230, 202), (325, 202)], "sync, hourly")
    d.line([(230, 292), (325, 216)])
    d.line([(475, 188), (530, 124)])
    d.line([(605, 144), (605, 190)], "on the date", lx=44, ly=4)
    d.line([(605, 254), (605, 300)], "uses", head=False, lx=22, ly=4)
    d.line([(680, 112), (800, 112), (800, 170)], "started / could not start", lx=28, ly=-8)
    d.line([(680, 214), (760, 206)])
    d.text(720, 250, "finished /", "l", halo=True)
    d.text(720, 265, "needs you", "l", halo=True)
    d.line([(400, 358), (400, 388), (822, 388), (822, 234)], "quiet, overdue, not ready")
    d.save()


def lifecycle():
    d = D("lifecycle", 900, 330, "The states of one kickoff")
    d.line([(20, 150), (80, 150)], "add")
    d.box(80, 125, 130, 50, "waiting", r=25)
    d.line([(210, 150), (370, 150)], "on or after the date")
    d.text(290, 172, "a failed start is tried", "l")
    d.text(290, 187, "again the next day", "l")
    d.box(370, 125, 130, 50, "running", cls="a", r=25)
    d.box(175, 250, 150, 50, "overdue", "not started, a day late", "w", r=25)
    d.line([(145, 175), (220, 250)])
    d.line([(300, 250), (405, 175)], "a later start works", lx=62, ly=8)
    rows = [(30, "finished", "the session reports it is done", "g"), (100, "blocked", "the session needs you", "w"),
            (170, "exited", "the process ended without a report", "w"), (240, "quiet", "no report after quiet_hours", "w")]
    for y, t, s, c in rows:
        d.box(620, y, 260, 54, t, s, c)
        d.line([(500, 150), (620, y + 27)])
    d.save()


def on_the_date():
    d = D("on-the-date", 900, 520, "What happens when cron runs a kickoff")
    xs = {"cron": 100, "kickoff": 330, "agent": 570, "you": 800}
    for k, t in (("cron", "cron"), ("kickoff", "kickoff"), ("agent", "Agent CLI"), ("you", "You (Slack or ntfy)")):
        d.line([(xs[k], 60), (xs[k], 500)], dashed=True, head=False)
        d.box(xs[k] - 80, 20, 160, 40, t, cls="a" if k == "agent" else "b")

    def msg(a, b, y, label, dashed=False):
        d.line([(xs[a], y), (xs[b], y)], label, dashed=dashed)

    msg("cron", "kickoff", 95, "kickoff run fix-export, every day")
    d.frame(30, 112, 840, 50, "")
    d.text(856, 130, "Before the date, or already started", "s", "end")
    msg("kickoff", "cron", 150, "nothing to do", dashed=True)
    d.frame(30, 172, 840, 336, "")
    d.text(856, 190, "On or after the date", "s", "end")
    d.note(340, 202, 120, "claims the run")
    msg("kickoff", "agent", 258, "starts a session in the repo, with the prompt")
    msg("kickoff", "you", 292, "started", )
    msg("kickoff", "cron", 326, "removes its own crontab line")
    d.note(580, 340, 200, "does the work, with your access")
    msg("agent", "kickoff", 396, "kickoff finished \u2026 or kickoff blocked \u2026")
    msg("kickoff", "you", 430, "finished, or needs you")
    d.line([(40, 452), (860, 452)], dashed=True, head=False)
    d.text(856, 470, "If the start fails", "s", "end")
    msg("kickoff", "you", 490, "could not start; it tries again tomorrow")
    d.save()


def prompt():
    d = D("prompt", 620, 370, "The prompt a scheduled session gets, top to bottom")
    rows = [("Opening line", "written by kickoff: what this is, where, and since when", "n"),
            ("The brief", "tasks/<name>.md: this piece of work", "a"),
            ("The repo profile", "profiles/<profile>.md: what is always true of this repo", "b"),
            ("The methodology", "methodology.md: how you work anywhere. Left out with --no-methodology", "b"),
            ("Closing notice", "written by kickoff: how to report at the end", "n")]
    for i, (t, s, c) in enumerate(rows):
        y = 20 + i * 68
        d.box(40, y, 540, 56, t, s, c)
        if i:
            d.line([(310, y - 12), (310, y)])
    d.save()


def sync():
    d = D("sync", 760, 580, "Which tracker items kickoff sync schedules")
    d.box(60, 20, 260, 40, "A tracker item", cls="n")
    qs = ["Has the kickoff label?", "Has a start date?", "Still open?", "Created by you, or assigned to you?", "Already known to kickoff?"]
    for i, q in enumerate(qs):
        y = 90 + i * 80
        d.line([(190, y - 30), (190, y)], None if i == 0 else "yes", lx=18, ly=4)
        d.box(40, y, 300, 50, q, r=25)
        if i < 4:
            d.line([(340, y + 25), (470, y + 25)], "no")
    d.box(470, 90, 250, 290, "Left alone", cls="n")
    d.line([(340, 435), (470, 435)], "yes, or removed")
    d.box(470, 400, 250, 70, "Left as it is", ["changes are reported,", "not applied"], "w")
    d.line([(190, 460), (190, 500)], "no", lx=16, ly=4)
    d.box(20, 500, 340, 60, "kickoff add", "name from the item's id, date from its start date", "a")
    d.save()


def permissions():
    d = D("permissions", 780, 390, "Three layers decide what a scheduled session may touch")
    d.frame(20, 20, 740, 350, "1. What the machine allows: the real limit",
            "A user, container or VM that cannot reach something cannot be talked into reaching it", "b")
    d.frame(55, 100, 670, 250, "2. The agent's own rules: grant_file and permission_mode",
            "Enforced by the agent on its own tool calls", "n")
    d.frame(90, 180, 600, 150, "3. The prompt: brief, profile and methodology",
            "Text. An instruction, not a lock", "b")
    d.box(300, 262, 180, 44, "The session", cls="a")
    d.save()


def watch():
    d = D("watch", 940, 430, "What kickoff watch checks each hour")
    d.box(20, 170, 150, 60, "kickoff watch", "every hour", "a")
    rows = [("Started, no report for quiet_hours?", "went quiet"),
            ("Supervised run: process gone, no report?", "stopped without reporting"),
            ("A day past its date, and not started?", "has not started"),
            ("Starts within preflight_days, cannot start?", "is not ready")]
    for i, (q, n) in enumerate(rows):
        y = 30 + i * 90
        d.line([(170, 200), (230, y + 28)])
        d.box(230, y, 380, 56, q, r=28)
        d.line([(610, y + 28), (690, y + 28)], "yes")
        d.box(690, y, 230, 56, "Notice", n, "w")
    d.text(470, 408, "Each notice is sent once per kickoff. watch also writes a heartbeat, state/watch.last.", "s")
    d.save()


if __name__ == "__main__":
    for f in (parts, lifecycle, on_the_date, prompt, sync, permissions, watch):
        f()
