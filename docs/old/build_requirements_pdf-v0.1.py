#!/usr/bin/env python3
"""Build ../Requirements.pdf for the Remote Connect project.

Run with the system Python (it has ReportLab):
    /usr/bin/python3 docs/build_requirements_pdf.py
"""
import math
import os
from xml.sax.saxutils import escape

from reportlab.graphics.shapes import Circle, Drawing, Line, PolyLine, Polygon, Rect, String
from reportlab.lib import colors
from reportlab.lib.enums import TA_CENTER
from reportlab.lib.fonts import addMapping
from reportlab.lib.pagesizes import A4
from reportlab.lib.styles import ParagraphStyle
from reportlab.pdfbase import pdfmetrics
from reportlab.pdfbase.ttfonts import TTFont
from reportlab.pdfgen import canvas as rl_canvas
from reportlab.platypus import (BaseDocTemplate, CondPageBreak, Frame, KeepTogether, ListFlowable,
                                ListItem, PageTemplate, Paragraph, Spacer, Table, TableStyle,
                                XPreformatted)

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(os.path.dirname(HERE), "Requirements.pdf")

TITLE = "Remote Connect"
VERSION = "v0.1 (draft)"
DATE = "16 December 2026"

# ---------------------------------------------------------------- fonts ----
FD = "/usr/share/fonts/truetype/dejavu"
for name, file in [("Sans", "DejaVuSans"), ("Sans-Bold", "DejaVuSans-Bold"),
                   ("Sans-Oblique", "DejaVuSans-Oblique"), ("Sans-BoldOblique", "DejaVuSans-BoldOblique"),
                   ("Mono", "DejaVuSansMono"), ("Mono-Bold", "DejaVuSansMono-Bold")]:
    pdfmetrics.registerFont(TTFont(name, f"{FD}/{file}.ttf"))
addMapping("Sans", 0, 0, "Sans")
addMapping("Sans", 1, 0, "Sans-Bold")
addMapping("Sans", 0, 1, "Sans-Oblique")
addMapping("Sans", 1, 1, "Sans-BoldOblique")
addMapping("Mono", 0, 0, "Mono")
addMapping("Mono", 1, 0, "Mono-Bold")
addMapping("Mono", 0, 1, "Mono")
addMapping("Mono", 1, 1, "Mono-Bold")

# --------------------------------------------------------------- colours ---
NAVY = colors.HexColor("#1F3A5F")
BLUE = colors.HexColor("#1F4E79")
INK = colors.HexColor("#1F2328")
GREY = colors.HexColor("#5B6573")
LIGHT = colors.HexColor("#C9D3DE")
ZEBRA = colors.HexColor("#F5F8FB")
CODE = "#7A2E0E"

APP_F, APP_S = colors.HexColor("#E8F0F8"), colors.HexColor("#1F4E79")
CORE_F, CORE_S = colors.HexColor("#F2F4F7"), colors.HexColor("#4A5768")
SYS_F, SYS_S = colors.HexColor("#E9F4EC"), colors.HexColor("#2E7D4F")
NET_F, NET_S = colors.HexColor("#FBF1E6"), colors.HexColor("#B5651D")
BAD_F, BAD_S = colors.HexColor("#FBEAEA"), colors.HexColor("#A4262C")
DEC_F, DEC_S = colors.HexColor("#FFF7DC"), colors.HexColor("#9A7B12")
WHITE = colors.white

PRI_COL = {"Must": "#A4262C", "Should": "#1F4E79", "Could": "#6B7280"}

# ---------------------------------------------------------------- styles ---
body = ParagraphStyle("body", fontName="Sans", fontSize=9.5, leading=13.6, textColor=INK, spaceAfter=5)
li = ParagraphStyle("li", parent=body, spaceAfter=1.5)
h1 = ParagraphStyle("h1", fontName="Sans-Bold", fontSize=14, leading=18, textColor=NAVY,
                    spaceBefore=14, spaceAfter=6, keepWithNext=1)
h2 = ParagraphStyle("h2", fontName="Sans-Bold", fontSize=10.8, leading=14, textColor=BLUE,
                    spaceBefore=9, spaceAfter=3, keepWithNext=1)
cell = ParagraphStyle("cell", fontName="Sans", fontSize=8.2, leading=10.6, textColor=INK)
cellh = ParagraphStyle("cellh", parent=cell, fontName="Sans-Bold", textColor=WHITE)
caption = ParagraphStyle("caption", fontName="Sans-Oblique", fontSize=8.3, leading=11, textColor=GREY,
                         alignment=TA_CENTER, spaceBefore=5, spaceAfter=10)
tcaption = ParagraphStyle("tcaption", parent=caption, alignment=0, fontName="Sans-Bold", textColor=BLUE,
                          spaceBefore=4, spaceAfter=4, keepWithNext=1)
codestyle = ParagraphStyle("code", fontName="Mono", fontSize=7.8, leading=10.4, textColor=INK,
                           backColor=colors.HexColor("#F4F6F8"), borderColor=LIGHT, borderWidth=0.5,
                           borderPadding=6, spaceBefore=6, spaceAfter=10, leftIndent=6, rightIndent=6)
codecell = ParagraphStyle("codecell", fontName="Mono", fontSize=7.2, leading=9.6, textColor=INK)


def code(s, size=None):
    sz = f' size="{size}"' if size else ""
    return f'<font name="Mono"{sz} color="{CODE}">{escape(s)}</font>'


def tcode(s):
    return code(s, 7.4)


def P(text, style=body):
    return Paragraph(text, style)


def H1(text, need=110):
    return [CondPageBreak(need), Paragraph(text, h1)]


def H2(text, need=90):
    return [CondPageBreak(need), Paragraph(text, h2)]


def bullets(items, level=0):
    """items: list of str or (str, [sub-items])."""
    out = []
    for it in items:
        text, sub = (it if isinstance(it, tuple) else (it, None))
        content = [Paragraph(text, li)]
        if sub:
            content.append(bullets(sub, level + 1))
        out.append(ListItem(content))
    return ListFlowable(out, bulletType="bullet", start="•" if level == 0 else "–",
                        leftIndent=14 if level == 0 else 12, bulletFontName="Sans",
                        bulletFontSize=8.5 if level == 0 else 8, bulletColor=BLUE,
                        spaceBefore=1, spaceAfter=5 if level == 0 else 2)


def numbered(items):
    out = [ListItem(Paragraph(t, li)) for t in items]
    return ListFlowable(out, bulletType="1", leftIndent=16, bulletFontName="Sans-Bold",
                        bulletFontSize=8.5, bulletColor=BLUE, spaceAfter=6)


def table(header, rows, widths, extra=None, head_bg=BLUE):
    data = [[Paragraph(h, cellh) for h in header]]
    for r in rows:
        data.append([c if not isinstance(c, str) else Paragraph(c, cell) for c in r])
    t = Table(data, colWidths=widths, repeatRows=1, hAlign="LEFT", spaceAfter=12)
    st = [
        ("BACKGROUND", (0, 0), (-1, 0), head_bg),
        ("VALIGN", (0, 0), (-1, -1), "TOP"),
        ("GRID", (0, 0), (-1, -1), 0.4, LIGHT),
        ("LEFTPADDING", (0, 0), (-1, -1), 5),
        ("RIGHTPADDING", (0, 0), (-1, -1), 5),
        ("TOPPADDING", (0, 0), (-1, -1), 3.5),
        ("BOTTOMPADDING", (0, 0), (-1, -1), 4),
    ]
    for i in range(1, len(data)):
        if i % 2 == 0:
            st.append(("BACKGROUND", (0, i), (-1, i), ZEBRA))
    if extra:
        st.extend(extra)
    t.setStyle(TableStyle(st))
    return t


def pri(p, size=7.4):
    return f'<font size="{size}" color="{PRI_COL[p]}"><b>{p.upper()}</b></font>'


def figure(drawing, cap):
    return KeepTogether([Spacer(1, 4), drawing, Paragraph(cap, caption)])


# ------------------------------------------------------- drawing helpers ---
def box(d, x, y, w, h, lines, fill, stroke, size=8, tcol=INK, r=4, dash=None, first_bold=True, sw=0.8):
    d.add(Rect(x, y, w, h, rx=r, ry=r, fillColor=fill, strokeColor=stroke, strokeWidth=sw,
               strokeDashArray=dash))
    n = len(lines)
    lh = size * 1.28
    cy = y + h / 2
    for i, t in enumerate(lines):
        fs = size if i == 0 else size - 0.9
        fn = "Sans-Bold" if (i == 0 and first_bold) else "Sans"
        while pdfmetrics.stringWidth(t, fn, fs) > w - 6 and fs > 5:
            fs -= 0.2
        base = cy + (n - 1) / 2 * lh - i * lh - fs * 0.35
        d.add(String(x + w / 2, base, t, fontName=fn, fontSize=fs, textAnchor="middle", fillColor=tcol))


def arrowhead(d, x1, y1, x2, y2, col, size=5):
    a = math.atan2(y2 - y1, x2 - x1)
    p1 = (x2 - size * math.cos(a - math.pi / 7), y2 - size * math.sin(a - math.pi / 7))
    p2 = (x2 - size * math.cos(a + math.pi / 7), y2 - size * math.sin(a + math.pi / 7))
    d.add(Polygon([x2, y2, p1[0], p1[1], p2[0], p2[1]], fillColor=col, strokeColor=col, strokeWidth=0.4))


def arrow(d, pts, col=GREY, w=0.9, dash=None, head=True, both=False):
    flat = [c for p in pts for c in p]
    d.add(PolyLine(flat, strokeColor=col, strokeWidth=w, strokeDashArray=dash))
    if head:
        arrowhead(d, pts[-2][0], pts[-2][1], pts[-1][0], pts[-1][1], col)
    if both:
        arrowhead(d, pts[1][0], pts[1][1], pts[0][0], pts[0][1], col)


def label(d, x, y, t, size=6.8, col=GREY, anchor="start", font="Sans-Oblique"):
    d.add(String(x, y, t, fontName=font, fontSize=size, fillColor=col, textAnchor=anchor))


# ---------------------------------------------------------------- figures --
def fig_architecture():
    W, H = 495, 372
    d = Drawing(W, H)
    X0 = 68
    CW = W - X0

    def layer(y, h, fill, stroke, title, sub):
        if fill is not None:
            d.add(Rect(X0, y, CW, h, rx=6, ry=6, fillColor=fill, strokeColor=stroke, strokeWidth=0.9))
        cy = y + h / 2 + 2 + 4.5 * len(sub)
        d.add(String(0, cy, title, fontName="Sans-Bold", fontSize=8.8, fillColor=stroke))
        for i, t in enumerate(sub):
            d.add(String(0, cy - 11 - i * 9, t, fontName="Sans", fontSize=7, fillColor=stroke))

    # Layer 1: the window
    layer(296, 72, APP_F, APP_S, "Window", ["GTK 4", "new code"])
    box(d, 78, 306, 129, 52, ["Server list", "saved profiles · status"], WHITE, APP_S)
    box(d, 217, 306, 129, 52, ["Terminal tabs", "one VTE terminal per tab"], WHITE, APP_S)
    box(d, 356, 306, 129, 52, ["Files pane", "browse · drag and drop", "transfer queue"], WHITE, APP_S)
    # Layer 2: core
    layer(190, 76, CORE_F, CORE_S, "Core", ["Python", "new code"])
    bw, step = 75.8, 82.8
    core = [["Profile store", "hosts.toml", "→ ssh config"],
            ["Secrets", "saved passwords", "(libsecret)"],
            ["Connection", "probe · reuse", "reconnect"],
            ["Transfers", "SFTP · tar stream", "queue · progress"],
            ["VPN control", "libnm (D-Bus)", "up · watch · down"]]
    for i, lines in enumerate(core):
        box(d, 78 + i * step, 200, bw, 56, lines, WHITE, CORE_S, size=7.8)
    # Layer 3: system
    layer(96, 64, SYS_F, SYS_S, "System", ["already", "installed"])
    box(d, 78, 104, 112, 48, ["GNOME Keyring", "encrypted password store"], WHITE, SYS_S, size=7.8)
    box(d, 200, 104, 165, 48, ["OpenSSH 10.2 client", "logins · keys · host-key checks",
                               "shared connection (ControlMaster)"], WHITE, SYS_S, size=7.8)
    box(d, 375, 104, 110, 48, ["NetworkManager", "+ OpenVPN plugin", "no sudo needed"], WHITE, SYS_S, size=7.8)
    # Layer 4: servers
    layer(10, 46, None, NET_S, "Servers", ["and network"])
    box(d, 78, 10, 140, 46, ["Lab servers", "direct: host, port, password"], NET_F, NET_S, size=8)
    box(d, 248, 20, 110, 26, ["VPN tunnel"], colors.HexColor("#FDF0E1"), NET_S, size=7.8, r=13, dash=[3, 2])
    box(d, 375, 10, 110, 46, ["External servers", "only via the VPN"], NET_F, NET_S, size=8)

    # window -> core
    for x in (115.9, 281.5, 380):
        arrow(d, [(x, 306), (x, 256)], col=APP_S)
    # core -> system
    for x in (175, 281.5, 350, 447):
        arrow(d, [(x, 200), (x, 152)], col=CORE_S)
    arrow(d, [(115.9, 200), (115.9, 176), (215, 176), (215, 152)], col=CORE_S, dash=[2, 2])
    # system -> servers
    arrow(d, [(230, 104), (175, 56)], col=NET_S)
    label(d, 196, 82, "SSH, direct", anchor="end", col=NET_S)
    arrow(d, [(310, 104), (310, 46)], col=NET_S)
    label(d, 315, 76, "SSH", col=NET_S)
    arrow(d, [(420, 104), (350, 46)], col=NET_S, dash=[3, 2])
    label(d, 394, 76, "opens", col=NET_S)
    arrow(d, [(358, 33), (375, 33)], col=NET_S)
    return d


def diamond(d, cx, cy, w, h, text, size=7.8):
    d.add(Polygon([cx, cy + h / 2, cx + w / 2, cy, cx, cy - h / 2, cx - w / 2, cy],
                  fillColor=DEC_F, strokeColor=DEC_S, strokeWidth=0.8))
    d.add(String(cx, cy - size * 0.35, text, fontName="Sans-Bold", fontSize=size, textAnchor="middle",
                 fillColor=INK))


def fig_flow():
    W, H = 495, 381
    d = Drawing(W, H)
    cx, bx, bw, dw = 170, 55, 230, 184
    sizes = [("start", 24), ("d1", 40), ("d2", 40), ("p1", 32), ("p2", 32), ("d3", 40), ("p3", 32), ("p4", 32)]
    top, c, bot = {}, {}, {}
    cur = H - 1
    for name, h in sizes:
        top[name], c[name], bot[name] = cur, cur - h / 2, cur - h
        cur -= h + 15

    box(d, bx, bot["start"], bw, 24, ["You click a server in the list"], NAVY, NAVY, tcol=WHITE, r=12)
    diamond(d, cx, c["d1"], dw, 40, "Does the profile need a VPN?")
    diamond(d, cx, c["d2"], dw, 40, "Is the VPN already up?")
    box(d, bx, bot["p1"], bw, 32, ["Start the VPN through NetworkManager", "no sudo · waits up to 30 s"],
        APP_F, APP_S)
    box(d, bx, bot["p2"], bw, 32, ["Check that host:port answers", "TCP probe · 2 s timeout"], APP_F, APP_S)
    diamond(d, cx, c["d3"], dw, 40, "Shared connection alive?")
    box(d, bx, bot["p3"], bw, 32, ["Terminal tab: VTE runs  ssh <name>", "reuses the connection, or logs in once"],
        APP_F, APP_S)
    box(d, bx, bot["p4"], bw, 32, ["Files pane:  ssh -s <name> sftp", "same connection · no second login"],
        SYS_F, SYS_S)
    # right column
    rx, rw = 330, 155
    box(d, rx, bot["p1"], rw, 32, ["Stop: “VPN failed”", "shows NetworkManager's reason"], BAD_F, BAD_S)
    box(d, rx, bot["p2"], rw, 32, ["Stop: “Host not reachable”", "check VPN or network"], BAD_F, BAD_S)
    box(d, rx, c["d3"] - 16, rw, 32, ["Remove the stale socket", "ssh -O exit <name>"], CORE_F, CORE_S)

    g = GREY
    flow = [("start", "d1", None), ("d1", "d2", "Yes"), ("d2", "p1", "No"), ("p1", "p2", "connected"),
            ("p2", "d3", "answers"), ("d3", "p3", "Yes"), ("p3", "p4", "when the Files pane opens")]
    for a, b, t in flow:
        arrow(d, [(cx, bot[a]), (cx, top[b])], g)
        if t:
            label(d, cx + 6, (bot[a] + top[b]) / 2 - 2.5, t)
    # skip-VPN routes on the left
    arrow(d, [(cx - dw / 2, c["d1"]), (28, c["d1"]), (28, c["p2"]), (bx, c["p2"])], g)
    label(d, 34, c["d1"] + 4, "No (lab server)")
    arrow(d, [(cx - dw / 2, c["d2"]), (40, c["d2"]), (40, c["p2"])], g, head=False)
    d.add(Circle(40, c["p2"], 1.8, fillColor=g, strokeColor=g))
    label(d, 46, c["d2"] + 4, "Yes")
    # failures / stale socket on the right
    arrow(d, [(bx + bw, c["p1"]), (rx, c["p1"])], BAD_S)
    label(d, bx + bw + 5, c["p1"] + 4, "fails", col=BAD_S)
    arrow(d, [(bx + bw, c["p2"]), (rx, c["p2"])], BAD_S)
    label(d, bx + bw + 3, c["p2"] + 4, "no answer", col=BAD_S)
    arrow(d, [(cx + dw / 2, c["d3"]), (rx, c["d3"])], g)
    label(d, cx + dw / 2 + 8, c["d3"] + 4, "No")
    arrow(d, [(rx + rw / 2, c["d3"] - 16), (rx + rw / 2, c["p3"]), (bx + bw, c["p3"])], g)
    return d


def fig_ui():
    W, H = 495, 312
    d = Drawing(W, H)
    dark = colors.HexColor("#2B2F36")
    d.add(Rect(0, 0, W, H, rx=6, ry=6, fillColor=WHITE, strokeColor=dark, strokeWidth=1))
    # title bar
    d.add(Rect(0, 289, W, 23, rx=6, ry=6, fillColor=dark, strokeColor=dark))
    d.add(Rect(0, 289, W, 8, fillColor=dark, strokeColor=dark))
    d.add(String(W / 2, 297, "Remote Connect", fontName="Sans-Bold", fontSize=8, textAnchor="middle",
                 fillColor=WHITE))
    for i, x in enumerate((459, 472, 485)):
        d.add(Circle(x, 300.5, 3.6, fillColor=colors.HexColor("#6B7280"), strokeColor=None))
    # sidebar
    d.add(Rect(0.5, 22, 121.5, 267, fillColor=colors.HexColor("#F1F3F6"), strokeColor=None))
    d.add(Line(122, 22, 122, 289, strokeColor=LIGHT, strokeWidth=0.8))
    d.add(Rect(8, 263, 106, 18, rx=4, ry=4, fillColor=WHITE, strokeColor=LIGHT))
    d.add(String(16, 269, "Search servers…", fontName="Sans", fontSize=7, fillColor=GREY))

    def item(y, name, on, vpn=False, active=False):
        if active:
            d.add(Rect(4, y - 4.5, 114, 14, rx=3, ry=3, fillColor=colors.HexColor("#DCE7F3"), strokeColor=None))
        d.add(Circle(14, y + 2.4, 2.7, fillColor=colors.HexColor("#2E9E5B") if on else colors.HexColor("#B8C0CA"),
                     strokeColor=None))
        d.add(String(22, y, name, fontName="Sans", fontSize=7.5, fillColor=INK))
        if vpn:
            d.add(Rect(92, y - 2.2, 22, 10, rx=3, ry=3, fillColor=colors.HexColor("#FDF0E1"), strokeColor=NET_S,
                       strokeWidth=0.5))
            d.add(String(103, y + 0.4, "VPN", fontName="Sans-Bold", fontSize=5.6, textAnchor="middle",
                         fillColor=NET_S))

    d.add(String(10, 248, "LAB", fontName="Sans-Bold", fontSize=6.6, fillColor=GREY))
    item(233, "lab-gpu-01", True, active=True)
    item(219, "lab-node-02", False)
    item(205, "lab-storage", False)
    d.add(String(10, 186, "EXTERNAL", fontName="Sans-Bold", fontSize=6.6, fillColor=GREY))
    item(171, "prod-api", True, vpn=True)
    item(157, "staging-db", False, vpn=True)
    d.add(Rect(8, 30, 106, 18, rx=4, ry=4, fillColor=WHITE, strokeColor=BLUE, strokeWidth=0.8))
    d.add(String(61, 36, "+ New server", fontName="Sans-Bold", fontSize=7, textAnchor="middle", fillColor=BLUE))

    # tabs
    d.add(Rect(122, 268, 373, 21, fillColor=colors.HexColor("#E6E9EE"), strokeColor=None))
    d.add(Rect(126, 268, 92, 18, fillColor=WHITE, strokeColor=LIGHT, strokeWidth=0.6))
    d.add(String(134, 274, "lab-gpu-01", fontName="Sans-Bold", fontSize=7.2, fillColor=INK))
    d.add(String(209, 274, "×", fontName="Sans", fontSize=8, fillColor=GREY))
    d.add(Rect(221, 268, 84, 18, fillColor=colors.HexColor("#DADFE6"), strokeColor=LIGHT, strokeWidth=0.6))
    d.add(String(229, 274, "prod-api", fontName="Sans", fontSize=7.2, fillColor=GREY))
    d.add(String(296, 274, "×", fontName="Sans", fontSize=8, fillColor=GREY))
    d.add(String(314, 273.5, "+", fontName="Sans-Bold", fontSize=10, fillColor=GREY))

    # terminal
    d.add(Rect(126, 74, 206, 190, fillColor=colors.HexColor("#1E2127"), strokeColor=None))
    green, txt = colors.HexColor("#8BD49C"), colors.HexColor("#D7DAE0")
    lines = [("me@lab-gpu-01:~/runs$ ls", green), ("exp1  exp2  logs  train.py", txt), ("results.csv", txt),
             ("me@lab-gpu-01:~/runs$ tail -n 3 logs/out.txt", green),
             ("epoch 41  loss 0.213  acc 0.941", txt), ("epoch 42  loss 0.207  acc 0.944", txt),
             ("epoch 43  loss 0.201  acc 0.946", txt), ("me@lab-gpu-01:~/runs$", green)]
    for i, (t, c) in enumerate(lines):
        d.add(String(132, 250 - i * 11, t, fontName="Mono", fontSize=6.6, fillColor=c))
    d.add(Rect(132 + 22 * 6.6 * 0.602, 250 - 7 * 11 - 1.5, 4, 7.5, fillColor=txt, strokeColor=None))

    # files pane
    d.add(Rect(336, 74, 155, 190, fillColor=WHITE, strokeColor=LIGHT, strokeWidth=0.8))
    d.add(Rect(336, 248, 155, 16, fillColor=colors.HexColor("#F1F3F6"), strokeColor=LIGHT, strokeWidth=0.5))
    d.add(String(342, 253, "↑  /home/me/runs", fontName="Mono", fontSize=6.6, fillColor=INK))
    d.add(String(342, 237, "Name", fontName="Sans-Bold", fontSize=6.4, fillColor=GREY))
    d.add(String(440, 237, "Size", fontName="Sans-Bold", fontSize=6.4, fillColor=GREY))
    d.add(Line(340, 233, 487, 233, strokeColor=LIGHT, strokeWidth=0.5))
    rows = [("exp1/", "—", True), ("exp2/", "—", True), ("logs/", "—", True),
            ("train.py", "4.2 KB", False), ("results.csv", "18 MB", False)]
    for i, (n, s, folder) in enumerate(rows):
        y = 222 - i * 12
        if n == "results.csv":
            d.add(Rect(338, y - 3.5, 151, 12, fillColor=colors.HexColor("#DCE7F3"), strokeColor=None))
        d.add(String(342, y, n, fontName="Sans-Bold" if folder else "Sans", fontSize=6.8,
                     fillColor=BLUE if folder else INK))
        d.add(String(440, y, s, fontName="Sans", fontSize=6.8, fillColor=GREY))
    d.add(Rect(342, 104, 143, 50, rx=4, ry=4, fillColor=colors.HexColor("#FAFBFC"), strokeColor=LIGHT,
               strokeDashArray=[3, 2]))
    d.add(String(413.5, 131, "Drop files here", fontName="Sans", fontSize=6.8, textAnchor="middle", fillColor=GREY))
    d.add(String(413.5, 121, "to upload", fontName="Sans", fontSize=6.8, textAnchor="middle", fillColor=GREY))
    for x0, x1, t in ((342, 380, "Upload"), (384, 432, "Download"), (436, 486, "New folder")):
        d.add(Rect(x0, 80, x1 - x0, 16, rx=3, ry=3, fillColor=colors.HexColor("#F1F3F6"), strokeColor=LIGHT))
        d.add(String((x0 + x1) / 2, 85.5, t, fontName="Sans", fontSize=6.3, textAnchor="middle", fillColor=INK))

    # transfer queue
    d.add(Rect(126, 26, 365, 44, fillColor=colors.HexColor("#F7F8FA"), strokeColor=LIGHT, strokeWidth=0.8))
    d.add(String(132, 59, "Transfers", fontName="Sans-Bold", fontSize=7, fillColor=INK))
    for y, name, frac, info in ((45, "↓  results.csv", 0.6, "11 of 18 MB · 12 MB/s"),
                                (32, "↑  dataset/  (tar)", 0.25, "1.2 of 4.8 GB · 35 MB/s")):
        d.add(String(132, y, name, fontName="Sans", fontSize=6.8, fillColor=INK))
        d.add(Rect(222, y, 150, 5.5, rx=2.5, ry=2.5, fillColor=colors.HexColor("#E1E5EA"), strokeColor=None))
        d.add(Rect(222, y, 150 * frac, 5.5, rx=2.5, ry=2.5, fillColor=BLUE, strokeColor=None))
        d.add(String(378, y, info, fontName="Sans", fontSize=6.3, fillColor=GREY))
        d.add(String(482, y, "×", fontName="Sans", fontSize=8, fillColor=GREY))

    # status bar
    d.add(Rect(0.5, 0.5, W - 1, 21.5, rx=6, ry=6, fillColor=colors.HexColor("#EEF1F4"), strokeColor=None))
    d.add(Rect(0.5, 14, W - 1, 8, fillColor=colors.HexColor("#EEF1F4"), strokeColor=None))
    d.add(Line(0, 22, W, 22, strokeColor=LIGHT, strokeWidth=0.8))
    d.add(Circle(12, 10.5, 2.7, fillColor=colors.HexColor("#2E9E5B"), strokeColor=None))
    d.add(String(19, 8, "VPN work-vpn: connected    •    lab-gpu-01: shared connection    •    2 transfers",
                 fontName="Sans", fontSize=7, fillColor=INK))

    # callouts
    acc = colors.HexColor("#C8702A")
    for n, (x, y) in enumerate([(108, 249), (330, 278), (320, 251), (480, 256), (480, 59), (480, 11)], 1):
        d.add(Circle(x, y, 6.5, fillColor=acc, strokeColor=WHITE, strokeWidth=1))
        d.add(String(x, y - 2.6, str(n), fontName="Sans-Bold", fontSize=7.4, textAnchor="middle", fillColor=WHITE))
    return d


def fig_shared():
    W, H = 495, 140
    d = Drawing(W, H)
    box(d, 0, 18, 92, 104, ["This PC", "Remote Connect", "+ OpenSSH"], APP_F, APP_S, size=8.5)
    box(d, 403, 18, 92, 104, ["Server", "sshd"], NET_F, NET_S, size=8.5)
    d.add(Rect(92, 26, 311, 88, rx=10, ry=10, fillColor=SYS_F, strokeColor=SYS_S, strokeWidth=0.9))
    d.add(String(247.5, 102, "One SSH connection  ·  one login  ·  encrypted", fontName="Sans-Bold",
                 fontSize=7.8, textAnchor="middle", fillColor=SYS_S))
    lanes = ["Terminal (shell)", "Files pane (SFTP)", "Folder copy (tar stream)", "Port forward (Jupyter :8888)"]
    for i, t in enumerate(lanes):
        y = 87 - i * 16
        arrow(d, [(104, y), (391, y)], col=SYS_S, w=1, both=True)
        tw = pdfmetrics.stringWidth(t, "Sans", 7) + 12
        d.add(Rect(247.5 - tw / 2, y - 5.5, tw, 11, rx=5.5, ry=5.5, fillColor=WHITE, strokeColor=SYS_S,
                   strokeWidth=0.5))
        d.add(String(247.5, y - 2.5, t, fontName="Sans", fontSize=7, textAnchor="middle", fillColor=INK))
    d.add(String(247.5, 6, "Without sharing, each of these would open its own connection and ask for its own login.",
                 fontName="Sans-Oblique", fontSize=7.3, textAnchor="middle", fillColor=GREY))
    return d


# ----------------------------------------------------------- requirements --
# (id, priority, full text, short text, fulfilled by, milestone)
REQS = [
    ("C1", "Must", "Save server profiles: name, host or IP, port, user name, login method (password or key), "
                   "group (Lab / External), the VPN it needs, an optional jump host, and a starting folder.",
     "Saved server profiles", "Profile store: hosts.toml plus generated ssh config (5.1)", "M1"),
    ("C2", "Must", "Connect with one click (or Enter) from the saved list.",
     "One-click connect", "Server list; click or Enter starts the connect flow (Figure 2, 6)", "M2"),
    ("C3", "Must", "Lab servers: log in with only host or IP, port and password.",
     "Lab login with host, port, password", "Password profile; OpenSSH login; password from Keyring (5.3, 5.6)", "M1"),
    ("C4", "Must", "External servers: start the right VPN automatically, then log in over SSH.",
     "VPN first, then SSH, automatically", "VPN controller runs before ssh (Figure 2, 5.2)", "M1"),
    ("C5", "Must", "Keep several sessions open at the same time, in tabs.",
     "Several sessions in tabs", "One VTE terminal per tab (5.4, 6)", "M2"),
    ("C6", "Should", "Notice a dropped connection quickly and reconnect with one click.",
     "Fast drop detection, one-click reconnect", "Keep-alives, stale-socket check, reconnect button (5.3)", "M4"),
    ("C7", "Could", "Reach servers through a jump (bastion) host.",
     "Jump host", f"{tcode('ProxyJump')} in the generated ssh config (5.1)", "M5"),
    ("C8", "Could", "One-click port forwarding, for example to open Jupyter or TensorBoard from a lab machine in "
                    "the local browser.",
     "One-click port forwarding", f"{tcode('ssh -O forward')} on the shared connection (5.3)", "M5"),
    ("V1", "Must", "Check whether the VPN is already connected; start it if not, without sudo.",
     "Detect and start VPN, no sudo", "libnm state check and activation (5.2)", "M1"),
    ("V2", "Must", "Lab traffic must not go through the VPN (split tunnel).",
     "Split tunnel", f"{tcode('ipv4.never-default')} plus explicit routes (5.2, 12)", "M0"),
    ("V3", "Should", "Show VPN status in the window; optionally disconnect when the last session that needs it closes.",
     "VPN status; optional auto-disconnect", "Status bar listens to NetworkManager events; reference count (5.2, 6)", "M2"),
    ("T1", "Must", "Full interactive terminal: colours, vim, htop, tmux, window resize, Unicode.",
     "Full interactive terminal", "VTE runs ssh in a real pseudo-terminal (5.4)", "M2"),
    ("T2", "Must", "Password and one-time-code prompts work inside the terminal.",
     "Password and OTP prompts", "Prompts handled by OpenSSH inside the terminal (5.4)", "M1"),
    ("T3", "Should", "Copy and paste, scrollback, search, font zoom.",
     "Copy/paste, scrollback, search, zoom", "Built into VTE (5.4)", "M2"),
    ("F1", "Must", "Browse remote folders in a GUI pane: name, size, date, permissions.",
     "Browse remote folders", "SFTP listing in the files pane (5.5)", "M3"),
    ("F2", "Must", "Upload and download files and folders with buttons and with drag and drop to and from the "
                   "GNOME Files app.",
     "Upload/download, drag and drop", "Buttons plus drag and drop with GNOME Files (5.5)", "M3"),
    ("F3", "Must", "File transfer must not ask for a second login.",
     "No second login", f"{tcode('ssh -s <name> sftp')} over the shared connection (5.5, Figure 4)", "M3"),
    ("F4", "Must", "Transfer queue showing progress, speed and a cancel button.",
     "Transfer queue", "Queue with progress, speed and cancel (5.5, 6)", "M3"),
    ("F5", "Should", "Fast for both large files and folders with many small files.",
     "Fast for big and many-small files", "Pipelined SFTP for big files; tar stream for many small files (5.5, 7)", "M3"),
    ("F6", "Should", "New folder, rename, delete, change permissions.",
     "Basic file operations", "SFTP mkdir, rename, remove, chmod (5.5)", "M3"),
    ("F7", "Could", "Edit a remote file in a local editor; saving uploads it back.",
     "Edit remote file locally", "Temp copy, file watcher, upload on save (5.5)", "M5"),
    ("F8", "Could", "The files pane follows the terminal's current folder.",
     "Files pane follows terminal", "OSC 7 folder reports from the remote shell (5.5)", "M5"),
    ("S1", "Must", "Passwords are never stored in plain text.",
     "No plain-text passwords", "GNOME Keyring via libsecret (5.6)", "M4"),
    ("S2", "Must", "Server identity (host key) is checked; unknown or changed keys are shown, never silently accepted.",
     "Host keys verified", f"OpenSSH {tcode('known_hosts')} check; clear warning on change (5.6)", "M4"),
    ("S3", "Should", "One-click switch from password login to key login for a server.",
     "Easy move to key login", "“Install my key” button (5.6)", "M4"),
    ("S4", "Must", "Daily use needs no root or sudo.",
     "No root for daily use", "NetworkManager permissions; only user-level files (5.2)", "M1"),
    ("N1", "Must", "Lightweight: no bundled browser engine; starts in about 1 second; under 150 MB of memory with "
                   "5 sessions open (targets, measured at M2).",
     "Lightweight (targets)", "GTK 4 and VTE from the system; no bundled browser (7)", "M2"),
    ("N2", "Must", "The window never freezes while waiting on the network.",
     "UI never freezes", "Network work runs off the UI thread (7)", "M2"),
    ("N3", "Must", "Errors say which step failed: VPN, network, login or host key.",
     "Clear, step-specific errors", "Step-by-step connect flow, one error per step (Figure 2)", "M1"),
    ("N4", "Should", f"Saved servers also work as {code('ssh <name>')} in any terminal.",
     "Profiles usable from plain ssh", f"Generated {tcode('~/.ssh/config.d')} entries (5.1)", "M1"),
    ("N5", "Should", "Easy to maintain: small Python codebase, plain-text settings, no database.",
     "Easy to maintain", "Small Python modules; TOML settings (8)", "all"),
    ("N6", "Must", "Runs on this Ubuntu GNOME (Wayland) machine. Other systems: see open questions.",
     "Runs on this machine", "Built and tested here (3)", "M2"),
]
GROUPS = {"C": "2.1  Connecting", "V": "2.2  VPN", "T": "2.3  Terminal", "F": "2.4  File transfer",
          "S": "2.5  Security", "N": "2.6  Quality"}


# ---------------------------------------------------------- page drawing --
class NumberedCanvas(rl_canvas.Canvas):
    def __init__(self, *a, **k):
        super().__init__(*a, **k)
        self._pages = []

    def showPage(self):
        self._pages.append(dict(self.__dict__))
        self._startPage()

    def save(self):
        total = len(self._pages)
        for st in self._pages:
            self.__dict__.update(st)
            self._decorate(total)
            super().showPage()
        super().save()

    def _decorate(self, total):
        w, h = A4
        n = self._pageNumber
        self.setFont("Sans", 7.5)
        self.setFillColor(GREY)
        if n > 1:
            self.drawString(50, h - 36, f"{TITLE}  ·  Requirements and how they will be met")
            self.drawRightString(w - 50, h - 36, f"{VERSION}  ·  {DATE}")
            self.setStrokeColor(LIGHT)
            self.setLineWidth(0.5)
            self.line(50, h - 41, w - 50, h - 41)
        self.drawCentredString(w / 2, 30, f"Page {n} of {total}")


# ------------------------------------------------------------------ story --
def build():
    s = []
    # ---- title block
    s.append(Paragraph(TITLE, ParagraphStyle("t", fontName="Sans-Bold", fontSize=26, leading=30,
                                             textColor=NAVY)))
    s.append(Paragraph("Requirements and how they will be met",
                       ParagraphStyle("st", fontName="Sans", fontSize=13.5, leading=18, textColor=BLUE,
                                      spaceAfter=4)))
    s.append(Paragraph("A small personal tool for SSH terminals and GUI file transfer to lab servers and "
                       "VPN-protected external servers, without remote desktop.",
                       ParagraphStyle("sd", parent=body, textColor=GREY, spaceAfter=10)))
    meta = [[Paragraph("<b>Version</b>", cell), Paragraph(VERSION, cell),
             Paragraph("<b>Date</b>", cell), Paragraph(DATE, cell)],
            [Paragraph("<b>Platform</b>", cell), Paragraph("Ubuntu, GNOME on Wayland", cell),
             Paragraph("<b>Status</b>", cell), Paragraph("Before development", cell)],
            [Paragraph("<b>Project folder</b>", cell), Paragraph(tcode("~/remote-connect"), cell),
             Paragraph("<b>Command name</b>", cell), Paragraph(tcode("rconnect"), cell)]]
    mt = Table(meta, colWidths=[90, 157, 90, 158], hAlign="LEFT")
    mt.setStyle(TableStyle([("GRID", (0, 0), (-1, -1), 0.4, LIGHT),
                            ("BACKGROUND", (0, 0), (0, -1), ZEBRA), ("BACKGROUND", (2, 0), (2, -1), ZEBRA),
                            ("TOPPADDING", (0, 0), (-1, -1), 3.5), ("BOTTOMPADDING", (0, 0), (-1, -1), 4)]))
    s += [mt, Spacer(1, 10)]

    glance = [P("<b>At a glance</b>", ParagraphStyle("g", parent=body, textColor=NAVY, spaceAfter=2)),
              bullets([
                  "One window: pick a saved server and get a terminal and a file browser for it.",
                  "External servers: the app starts the VPN first, automatically, without sudo.",
                  "One login per server: the terminal, file browsing and transfers all share it.",
                  "Light: built on tools already on this machine (OpenSSH, NetworkManager, GTK, VTE). "
                  "No bundled browser, no encryption or VPN code of its own.",
                  "Plan: 6 milestones (M0–M5); a usable command-line version comes first (M1).",
              ])]
    gt = Table([[glance]], colWidths=[495])
    gt.setStyle(TableStyle([("BACKGROUND", (0, 0), (-1, -1), APP_F), ("BOX", (0, 0), (-1, -1), 0.6, APP_S),
                            ("LEFTPADDING", (0, 0), (-1, -1), 10), ("RIGHTPADDING", (0, 0), (-1, -1), 10),
                            ("TOPPADDING", (0, 0), (-1, -1), 7), ("BOTTOMPADDING", (0, 0), (-1, -1), 3)]))
    s.append(gt)

    # ---- 1 purpose
    s += H1("1. Purpose and scope")
    s += H2("<b>Purpose</b>")
    s.append(bullets([
        "Replace the manual routine: start the VPN in one place, run ssh in another, move files with "
        "sftp or scp in a third.",
        "Give a MobaXterm-style experience (saved sessions, terminal and file browser side by side), "
        "but small and native to Linux.",
        "Personal tool: one user, one machine.",
    ]))
    s += H2("<b>In scope</b>")
    s.append(bullets([
        "SSH terminal sessions in tabs.",
        "GUI file transfer (SFTP) with drag and drop and a transfer queue.",
        "Starting the VPN automatically for servers that need it.",
        "Saved server profiles and secure password storage.",
        "Reconnecting after network or VPN drops.",
    ]))
    s += H2("<b>Out of scope</b>")
    s.append(bullets([
        "Remote desktop of any kind (RDP, VNC, running remote GUI apps).",
        "Sharing profiles with a team or syncing them across machines.",
        "Windows and macOS builds in version 1 (see section 13).",
        "Writing our own SSH or VPN implementation.",
    ]))

    # ---- 2 requirements
    s.append(CondPageBreak(160))
    s += H1("2. Requirements")
    s.append(bullets([
        f"Priority: {pri('Must')} = needed for version 1;  {pri('Should')} = wanted for version 1 if time "
        f"allows;  {pri('Could')} = later.",
        "Each requirement has an ID; section 9 maps every ID to how it is met and in which milestone.",
    ]))
    for g, title in GROUPS.items():
        items = [f"<b>{r[0]}</b>  {pri(r[1])}  {r[2]}" for r in REQS if r[0].startswith(g)]
        s.append(KeepTogether([P(title, h2), bullets(items)]))
    counts = {p: sum(1 for r in REQS if r[1] == p) for p in ("Must", "Should", "Could")}
    s.append(P(f"In total: {len(REQS)} requirements — {counts['Must']} Must, {counts['Should']} Should, "
               f"{counts['Could']} Could.", ParagraphStyle("tot", parent=body, textColor=GREY)))

    # ---- 3 environment
    s.append(CondPageBreak(200))
    s += H1("3. Starting point: what is already on this machine")
    s.append(bullets([
        "Checked on " + DATE + ". Almost everything needed is already installed.",
        "Two one-time actions remain: install the GTK 4 terminal widget and import the VPN into NetworkManager "
        "(section 12).",
    ]))
    ready = '<font color="#2E7D4F"><b>Ready</b></font>'
    act = '<font color="#B5651D"><b>Action needed</b></font>'
    note = '<font color="#1F4E79"><b>Note</b></font>'
    env = [
        ["Operating system", "Ubuntu, GNOME desktop on Wayland, Linux kernel 7.0", ready],
        ["SSH client", "OpenSSH 10.2p1", ready],
        ["SSH connection sharing", f"{tcode('ControlMaster auto')}, {tcode('ControlPersist 24h')} in "
                                   f"{tcode('~/.ssh/config')}; sockets in {tcode('~/.ssh/sockets')}", ready],
        ["VPN", "NetworkManager with the OpenVPN plugin; no VPN connection imported yet",
         act + "<br/>import the .ovpn file"],
        ["Python", f"System Python 3.14.4 at {tcode('/usr/bin/python3')}", ready],
        ["GUI libraries", "PyGObject with GTK 4, libadwaita, libnm (NetworkManager), libsecret (Keyring)", ready],
        ["Terminal widget", "VTE 3.91 (the GTK 4 version) is not installed",
         act + "<br/>" + tcode("gir1.2-vte-3.91")],
        ["SFTP library", "paramiko (system package)", ready],
        ["Anaconda Python", f"{tcode('python3')} on PATH is Anaconda (base) and has no GTK bindings",
         note + "<br/>launch with " + tcode("/usr/bin/python3")],
    ]
    s.append(KeepTogether([Paragraph("Table 1 — Current environment", tcaption), table(["Component", "Found", "Status"], env, [108, 277, 110])]))

    # ---- 4 solution overview
    s.append(CondPageBreak(150))
    s += H1("4. Solution overview")
    s.append(bullets([
        "<b>Main idea:</b> do not build an SSH client or a VPN client. The app is a thin layer that drives "
        "tools already installed and widely tested: OpenSSH, NetworkManager, GNOME Keyring and VTE.",
        "This keeps the code small, the app light, and the security-critical parts in proven hands.",
    ]))
    s += H2("4.1  Architecture")
    s.append(bullets([
        "<b>Window:</b> server list, terminal tabs, and a files pane with a transfer queue.",
        "<b>Core:</b> five small Python modules. Its only network code of its own is a quick port check.",
        "<b>System:</b> OpenSSH does encryption, logins, keys, host-key checks and connection sharing. "
        "NetworkManager runs the VPN. GNOME Keyring stores passwords.",
        "<b>Servers:</b> lab servers are reached directly; external servers through the VPN tunnel.",
    ]))
    s.append(figure(fig_architecture(),
                    "Figure 1 — Architecture. Blue and grey: new code. Green: already installed, reused as is. "
                    "Orange: servers and the VPN tunnel."))
    s += H2("4.2  What happens when you click a server")
    s.append(bullets([
        "Lab servers skip the VPN steps entirely.",
        "Each step fails on its own, with its own message (N3), instead of one vague “connection failed”.",
        "The terminal's ssh becomes the shared connection. The files pane, transfers and port forwards ride on it.",
        "The stale-socket check matters because connections are kept for 24 hours: after sleep or a VPN drop, "
        "an old socket can be dead.",
    ]))
    s.append(figure(fig_flow(), "Figure 2 — Connect flow"))

    # ---- 5 components
    s.append(CondPageBreak(200))
    s += H1("5. How each part works")
    s += H2("5.1  Profile store")
    s.append(bullets([
        f"Profiles live in {code('~/.config/remote-connect/hosts.toml')}: plain text, no passwords (C1, N5).",
        f"The app writes matching entries to {code('~/.ssh/config.d/remote-connect.conf')}, included from the top "
        f"of {code('~/.ssh/config')}. So {code('ssh <name>')} works in any terminal (N4), and OpenSSH reads "
        f"port, user, key and jump host ({code('ProxyJump')}, C7) from one place.",
    ]))
    toml = ('[lab-gpu-01]\nhost  = "10.0.4.21"\nport  = 22\nuser  = "me"\n'
            'auth  = "password"   # kept in Keyring\ngroup = "Lab"\n\n'
            '[prod-api]\nhost  = "203.0.113.10"\nuser  = "deploy"\nkey   = "~/.ssh/id_ed25519"\n'
            'vpn   = "work-vpn"   # NetworkManager name\ngroup = "External"\nstart_dir = "/srv/app"')
    sshc = ('# written by the app\nHost lab-gpu-01\n    HostName 10.0.4.21\n    Port 22\n    User me\n\n'
            'Host prod-api\n    HostName 203.0.113.10\n    User deploy\n    IdentityFile ~/.ssh/id_ed25519')
    ct = Table([[Paragraph("<b>hosts.toml</b>  (example)", cell),
                 Paragraph("<b>~/.ssh/config.d/remote-connect.conf</b>", cell)],
                [XPreformatted(escape(toml), codecell), XPreformatted(escape(sshc), codecell)]],
               colWidths=[247.5, 247.5], hAlign="LEFT")
    ct.setStyle(TableStyle([("GRID", (0, 0), (-1, -1), 0.4, LIGHT), ("BACKGROUND", (0, 0), (-1, 0), ZEBRA),
                            ("BACKGROUND", (0, 1), (-1, 1), colors.HexColor("#F8F9FA")),
                            ("VALIGN", (0, 0), (-1, -1), "TOP"),
                            ("TOPPADDING", (0, 0), (-1, -1), 4), ("BOTTOMPADDING", (0, 0), (-1, -1), 5),
                            ("LEFTPADDING", (0, 0), (-1, -1), 7)]))
    s += [Spacer(1, 3), ct, Spacer(1, 6)]

    s += H2("5.2  VPN controller")
    s.append(bullets([
        f"Each VPN is imported once into NetworkManager: {code('nmcli connection import type openvpn file work.ovpn')}.",
        f"Split tunnel: {code('ipv4.never-default yes')} sends only the VPN's own networks through it (V2). If the "
        f"VPN server does not push routes for the external servers, add them with {code('ipv4.routes')}.",
        "The app talks to NetworkManager through libnm (D-Bus): it checks the state, starts the VPN, and gets "
        "connect and disconnect events (V1, V3).",
        "No sudo: NetworkManager's own permission rules let the logged-in user start saved VPNs (S4).",
        "The VPN stays up while any open session needs it; optional auto-disconnect when the last one closes (V3).",
    ]))
    s += H2("5.3  Connection manager")
    s.append(bullets([
        f"Before ssh, a TCP check of host:port with a 2-second timeout gives a fast, clear “not reachable” error (N3).",
        "Uses the connection sharing already set up (ControlMaster): the first ssh logs in, later ones reuse it.",
        f"Stale sockets: {code('ssh -O check <name>')}; if dead, {code('ssh -O exit <name>')} before reconnecting (C6).",
        f"Keep-alives {code('ServerAliveInterval 15')} and {code('ServerAliveCountMax 3')}: a dead link is noticed "
        f"in about 45 seconds instead of hanging (C6).",
        f"Port forwards are added to the live connection with {code('ssh -O forward -L 8888:localhost:8888 <name>')}, "
        f"with no new login (C8).",
    ]))
    s += H2("5.4  Terminal")
    s.append(bullets([
        f"Each tab is a VTE widget running {code('ssh <name>')} in a real pseudo-terminal, so colours, resize, "
        "vim, tmux and Unicode behave as in GNOME Terminal (T1).",
        "Password, one-time-code and host-key prompts appear in the terminal and are handled by OpenSSH (T2, S2).",
        "Copy and paste, scrollback, search and zoom come with VTE (T3).",
    ]))
    s += H2("5.5  Files pane and transfer engine")
    s.append(bullets([
        f"Opens {code('ssh -s <name> sftp')}: the SFTP protocol over the shared connection. No second login, "
        "and it opens almost instantly (F3).",
        "paramiko's SFTP client runs over that pipe through a small adapter. It provides listing, file details, "
        "read, write, rename, delete, new folder and permissions (F1, F6).",
        "Large files: many SFTP requests in flight at once, so VPN latency does not cap the speed (F5).",
        "Folders with many small files: one tar stream over the shared connection instead of one request per "
        "file (F5). Accounts that allow only SFTP fall back to per-file copies.",
        "Drag and drop to and from the GNOME Files app, plus Upload and Download buttons; a queue shows progress, "
        "speed and cancel. Transfers run in the background (F2, F4, N2).",
        "Edit a remote file: copy to a temp folder, open in the default editor, watch for saves, upload back (F7).",
        "Follow the terminal: the remote shell reports its folder with the standard OSC 7 escape code at each "
        "prompt; the files pane follows it (F8).",
    ]))
    s += H2("5.6  Secrets and security")
    s.append(bullets([
        "Passwords are stored in GNOME Keyring through libsecret, never in files (S1).",
        f"Auto-fill: a tiny helper set as {code('SSH_ASKPASS')} (with {code('SSH_ASKPASS_REQUIRE=force')}) hands "
        "the saved password to OpenSSH. Only the first login to each server needs it.",
        f"Host keys are checked by OpenSSH against {code('~/.ssh/known_hosts')}. A changed key blocks the "
        "connection with a clear warning (S2).",
        "“Install my key” button: adds your public key to the server's authorized_keys over the open session. "
        "From then on, no password (S3).",
    ]))

    # ---- 6 UI
    s.append(CondPageBreak(420))
    s += H1("6. User interface")
    s.append(figure(fig_ui(), "Figure 3 — Main window (wireframe). Numbers match the points below."))
    s.append(numbered([
        "<b>Server list:</b> grouped into Lab and External; green dot = connected; VPN tag = needs a VPN; "
        "search box; “+ New server” opens the profile editor.",
        "<b>Tabs:</b> one per session, so lab and external servers can be open side by side.",
        f"<b>Terminal:</b> VTE running {code('ssh <name>')}.",
        "<b>Files pane:</b> the current remote folder; drop files in from GNOME Files; Upload, Download, New folder.",
        "<b>Transfer queue:</b> progress, speed and cancel; folders are sent as one tar stream.",
        "<b>Status bar:</b> VPN and connection state, updated live from NetworkManager and ssh.",
    ]))

    # ---- 7 efficiency
    s.append(CondPageBreak(250))
    s += H1("7. Efficiency and lightness")
    s.append(figure(fig_shared(), "Figure 4 — One shared connection carries everything for a server"))
    s += H2("<b>Efficiency</b>")
    s.append(bullets([
        "One login and one encrypted connection per server, shared by the terminal, files pane, transfers and "
        "port forwards (Figure 4).",
        "Many small files go as one tar stream; large files use pipelined SFTP.",
        "Compression is set per profile: off on the lab network, on for slow VPN links.",
        "The files pane connects only when first opened. File lists draw only the visible rows (GTK 4 list views), "
        "so folders with 10,000+ files stay fast.",
        "All network work runs off the UI thread, so the window never freezes (N2).",
    ]))
    s += H2("<b>Lightness</b>")
    s.append(bullets([
        "No Electron or bundled browser: GTK 4 and VTE already come with GNOME.",
        "No encryption or VPN code of our own: OpenSSH and NetworkManager do that work.",
        "One process and one window with tabs; no background service.",
        "Plain-text settings, no database.",
        "Nothing to bundle: a few Python files and a .desktop launcher.",
    ]))

    # ---- 8 technology
    s.append(CondPageBreak(390))
    s += H1("8. Technology choices")
    tech = [
        ["Window", "GTK 4 + libadwaita (PyGObject)", "Native on GNOME and Wayland; already installed",
         "Electron (bundles a browser, heavy); Qt (large extra install)"],
        ["Terminal", "VTE 3.91", "Same engine as GNOME Terminal; complete terminal support",
         "xterm.js (needs a web view)"],
        ["SSH", "System OpenSSH 10.2", "Already configured; handles keys, agent, one-time codes, host keys "
                                       "and connection sharing",
         "Own SSH code with asyncssh or paramiko (more code, separate login, re-implements ssh config)"],
        ["File transfer", "SFTP via paramiko over the shared connection; tar for folders",
         "No second login; all file operations",
         "Separate paramiko connection (second login); sshfs (can freeze the app when the link drops)"],
        ["VPN", "NetworkManager via libnm + OpenVPN plugin", "No sudo; state-change events; remembers VPN passwords",
         f"Running {tcode('openvpn')} directly (needs sudo, no events)"],
        ["Passwords", "GNOME Keyring via libsecret", "Encrypted; unlocked when you log in",
         "Plain text, or our own encryption"],
        ["Settings", "TOML file", "Readable and hand-editable; Python reads it natively", "A database (not needed)"],
        ["Language", "System Python 3.14", "Every library above is already present; quick to build",
         "Go or Rust (more code; worth it only if Windows is needed)"],
    ]
    s.append(KeepTogether([Paragraph("Table 2 — Technology choices", tcaption), table(["Part", "Choice", "Why", "Not chosen (and why)"], tech, [62, 128, 150, 155])]))

    # ---- 9 traceability
    s.append(CondPageBreak(200))
    s += H1("9. Traceability: how each requirement is met")
    s.append(bullets([
        "Every requirement from section 2, the part of the design that meets it, and the milestone that delivers it.",
        "Numbers in brackets point to sections and figures in this document.",
    ]))
    rows = [[f"<b>{r[0]}</b>", f"{r[3]}<br/>{pri(r[1], 6.6)}", r[4], f"<b>{r[5]}</b>"] for r in REQS]
    s.append(CondPageBreak(150))
    s.append(Paragraph("Table 3 — Traceability matrix", ParagraphStyle("tc3", parent=tcaption, keepWithNext=0)))
    s.append(table(["ID", "Requirement", "How it is met", "Milestone"], rows, [30, 158, 249, 58],
                   extra=[("ALIGN", (3, 1), (3, -1), "CENTER")]))

    # ---- 10 milestones
    s.append(CondPageBreak(250))
    s += H1("10. Milestones")
    s.append(bullets([
        "Each milestone ends with something usable; the command-line version (M1) already removes most of the "
        "daily hassle.",
        "“Done when” is the test that closes the milestone.",
    ]))
    ms = [
        ["<b>M0</b><br/>One-time setup (no code)",
         "Install the VTE package; import the VPN; split tunnel; keep-alives; Include line in ssh config",
         "V2", f"{tcode('nmcli connection up work-vpn')} works without sudo; ssh to a lab and an external server works"],
        ["<b>M1</b><br/>Core + command line",
         f"Profile store, VPN controller, port check, stale-socket check; {tcode('rconnect <name>')} runs ssh in "
         "the current terminal",
         "C1, C3, C4, V1, T2, S4, N3, N4",
         f"{tcode('rconnect prod-api')} starts the VPN and logs in with one command"],
        ["<b>M2</b><br/>Window + terminal tabs",
         "GTK window, server list, VTE tabs, status bar, error dialogs",
         "C2, C5, V3, T1, T3, N1, N2, N6",
         "Several lab and external sessions open in tabs; start-up time and memory measured against N1"],
        ["<b>M3</b><br/>Files pane",
         "SFTP over the shared connection; browse, upload, download, drag and drop, queue, tar for folders, "
         "file operations",
         "F1–F6",
         "A 1 GB file and a 10,000-file folder copied both ways with no second login"],
        ["<b>M4</b><br/>Security + convenience",
         "Keyring passwords with the askpass helper, host-key dialog, “Install my key”, reconnect",
         "C6, S1–S3",
         "Lab login with a saved password and no typing; a VPN drop recovered with one click"],
        ["<b>M5</b><br/>Extras",
         "Edit a remote file, follow the terminal's folder, port forwarding, jump host in the profile editor",
         "C7, C8, F7, F8",
         "Jupyter on a lab machine opens in the local browser with one click"],
    ]
    s.append(KeepTogether([Paragraph("Table 4 — Milestones", tcaption), table(["Milestone", "Delivers", "Covers", "Done when"], ms, [86, 170, 74, 165])]))

    # ---- 11 risks
    s.append(CondPageBreak(250))
    s += H1("11. Risks and how they are handled")
    risks = [
        ["External servers use a different VPN (Cisco, Fortinet, GlobalProtect, WireGuard)",
         "VPN setup changes",
         "NetworkManager has plugins for most of these, and WireGuard is built in. The VPN controller only "
         "talks to NetworkManager, so only the one-time import step changes."],
        ["The VPN sends all traffic through itself (default route)", "Lab servers become unreachable or slow",
         f"{tcode('never-default')} plus explicit routes for the external servers (V2)"],
        ["Stale shared-connection socket after sleep or a VPN drop", "ssh hangs or fails",
         f"{tcode('ssh -O check')} / {tcode('-O exit')} before connecting, plus keep-alives"],
        ["A server allows SFTP only (no shell)", "No tar streaming for folders",
         "Detect it and fall back to per-file SFTP"],
        ["The VPN or a server asks for a one-time code", "Fully automatic login is impossible",
         "Server codes are typed in the terminal (T2); NetworkManager asks for VPN codes in its own dialog"],
        ["Lab servers refuse key login", "Passwords have to stay", "Keyring storage plus the askpass helper (S1)"],
        [f"Anaconda's {tcode('python3')} comes first on PATH", "The app cannot load GTK",
         f"The launcher calls {tcode('/usr/bin/python3')} explicitly"],
    ]
    s.append(KeepTogether([Paragraph("Table 5 — Risks", tcaption), table(["Risk", "Effect", "How it is handled"], risks, [160, 110, 225])]))

    # ---- 12 setup
    s.append(CondPageBreak(300))
    s += H1("12. One-time setup before coding (M0)")
    s.append(numbered([
        "Install the GTK 4 terminal widget, the only missing library.",
        "Import the VPN into NetworkManager, give it a short name, and make it a split tunnel.",
        f"Add an {code('Include')} line to the top of {code('~/.ssh/config')}, and keep-alives to its "
        f"existing {code('Host *')} block.",
        f"Test: {code('nmcli connection up work-vpn')} without sudo, then ssh to one lab and one external server.",
    ]))
    s.append(XPreformatted(escape(
        "sudo apt install gir1.2-vte-3.91\n\n"
        "nmcli connection import type openvpn file ~/Downloads/work.ovpn\n"
        "nmcli connection modify <imported-name> connection.id work-vpn\n"
        "nmcli connection modify work-vpn ipv4.never-default yes ipv6.never-default yes\n"
        "nmcli connection up work-vpn            # must work without sudo"), codestyle))
    s.append(Spacer(1, 6))
    s.append(XPreformatted(escape(
        "# ~/.ssh/config: first line of the file\n"
        "Include ~/.ssh/config.d/*\n\n"
        "# inside the existing \"Host *\" block\n"
        "    ServerAliveInterval 15\n"
        "    ServerAliveCountMax 3"), codestyle))

    # ---- 13 open questions
    s.append(CondPageBreak(200))
    s += H1("13. Assumptions and open questions")
    s += H2("<b>Assumed for version 1</b>")
    s.append(bullets([
        "Linux only: this Ubuntu GNOME machine.",
        "External servers use OpenVPN (.ovpn files), as the installed NetworkManager plugin suggests.",
        f"Project folder {code('~/remote-connect')}; command name {code('rconnect')}.",
    ]))
    s += H2("<b>To be answered</b>")
    s.append(bullets([
        "Is Windows support needed? If yes, the stack changes to Go + Wails + xterm.js with our own SSH code, "
        "which is a larger effort.",
        "Which VPN do the external servers use, and does it or the server ask for a one-time code?",
        "Do the lab servers allow key login, so that passwords can be retired?",
        "Roughly how many servers? This decides whether search and groups matter in version 1.",
    ]))
    return s


def main():
    doc = BaseDocTemplate(OUT, pagesize=A4, leftMargin=50, rightMargin=50, topMargin=56, bottomMargin=50,
                          title=f"{TITLE} — Requirements and how they will be met",
                          author="Remote Connect project", subject="Requirements and solution plan")
    frame = Frame(50, 50, A4[0] - 100, A4[1] - 106, leftPadding=0, rightPadding=0, topPadding=0,
                  bottomPadding=0, id="main")
    doc.addPageTemplates([PageTemplate(id="page", frames=[frame])])
    doc.build(build(), canvasmaker=NumberedCanvas)
    print(OUT)


if __name__ == "__main__":
    main()
