#!/usr/bin/env python3
"""Build ../Requirements.pdf (v0.12) for the Remote Connect project.

Run with the system Python (it has ReportLab and Pillow):
    /usr/bin/python3 docs/build_requirements_pdf.py

Screenshots come from ../templates/screenshots (made by make-screenshots.sh) and are
converted to JPEG in docs/img/ on every run. Earlier versions of this script and of the PDF are in
docs/old/.
"""
import math
import os
from xml.sax.saxutils import escape

from PIL import Image as PILImage
from reportlab.graphics.shapes import Circle, Drawing, PolyLine, Polygon, Rect, String
from reportlab.lib import colors
from reportlab.lib.enums import TA_CENTER
from reportlab.lib.fonts import addMapping
from reportlab.lib.pagesizes import A4
from reportlab.lib.styles import ParagraphStyle
from reportlab.pdfbase import pdfmetrics
from reportlab.pdfbase.ttfonts import TTFont
from reportlab.pdfgen import canvas as rl_canvas
from reportlab.platypus import (BaseDocTemplate, CondPageBreak, Frame, Image, KeepTogether, ListFlowable,
                                ListItem, PageTemplate, Paragraph, Spacer, Table, TableStyle,
                                XPreformatted)

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
OUT = os.path.join(ROOT, "Requirements.pdf")
SHOTS = os.path.join(ROOT, "templates", "screenshots")
IMG = os.path.join(HERE, "img")

TITLE = "Remote Connect"
VERSION = "v0.12 (draft)"
DATE = "27 December 2026"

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

# Page names that carry an ampersand (Paragraph text needs &amp;)
QH = "Queue &amp; history"
FT = "Files &amp; transfers"
VL = "VPN &amp; logs"
KP = "Keys &amp; passwords"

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
note = ParagraphStyle("note", parent=body, textColor=GREY, fontSize=8.8, leading=12.4)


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


def table(header, rows, widths, extra=None, head_bg=BLUE):
    data = [[Paragraph(h, cellh) for h in header]] if header else []
    for r in rows:
        data.append([c if not isinstance(c, str) else Paragraph(c, cell) for c in r])
    t = Table(data, colWidths=widths, repeatRows=1 if header else 0, hAlign="LEFT", spaceAfter=12)
    st = [
        ("VALIGN", (0, 0), (-1, -1), "TOP"),
        ("GRID", (0, 0), (-1, -1), 0.4, LIGHT),
        ("LEFTPADDING", (0, 0), (-1, -1), 5),
        ("RIGHTPADDING", (0, 0), (-1, -1), 5),
        ("TOPPADDING", (0, 0), (-1, -1), 3.5),
        ("BOTTOMPADDING", (0, 0), (-1, -1), 4),
    ]
    first = 1 if header else 0
    if header:
        st.append(("BACKGROUND", (0, 0), (-1, 0), head_bg))
    for i in range(first, len(data)):
        if (i - first) % 2 == 1:
            st.append(("BACKGROUND", (0, i), (-1, i), ZEBRA))
    if extra:
        st.extend(extra)
    t.setStyle(TableStyle(st))
    return t


tcaption_split = ParagraphStyle("tcaption_split", parent=tcaption, keepWithNext=0)


def titled(title, tbl, split=False):
    """Caption + table. split=False keeps them on one page (the caption's keepWithNext also pulls a
    heading just before it along); split=True lets a long table run on, with at least a few rows first."""
    if split:
        return [CondPageBreak(130), Paragraph(title, tcaption_split), tbl]
    return [Paragraph(title, tcaption), tbl]


def pri(p, size=7.4):
    return f'<font size="{size}" color="{PRI_COL[p]}"><b>{p.upper()}</b></font>'


def figure(drawing, cap):
    return KeepTogether([Spacer(1, 4), drawing, Paragraph(cap, caption)])


def panel(flowables, fill=APP_F, stroke=APP_S, width=495):
    t = Table([[flowables]], colWidths=[width])
    t.setStyle(TableStyle([("BACKGROUND", (0, 0), (-1, -1), fill), ("BOX", (0, 0), (-1, -1), 0.6, stroke),
                           ("LEFTPADDING", (0, 0), (-1, -1), 10), ("RIGHTPADDING", (0, 0), (-1, -1), 10),
                           ("TOPPADDING", (0, 0), (-1, -1), 7), ("BOTTOMPADDING", (0, 0), (-1, -1), 3)]))
    return t


# ------------------------------------------------------------ screenshots --
def jpeg(name, width_px):
    """Convert templates/screenshots/f-<name>-ubuntu-light.webp to docs/img/<name>.jpg."""
    src = os.path.join(SHOTS, f"f-{name}-ubuntu-light.webp")
    dst = os.path.join(IMG, f"{name}.jpg")
    os.makedirs(IMG, exist_ok=True)
    im = PILImage.open(src).convert("RGB")
    if im.width > width_px:
        im = im.resize((width_px, round(im.height * width_px / im.width)), PILImage.LANCZOS)
    im.save(dst, "JPEG", quality=86, optimize=True)
    return dst, im.width, im.height


def framed(path, w_px, h_px, width):
    img = Image(path, width=width, height=width * h_px / w_px)
    t = Table([[img]], colWidths=[width])
    t.setStyle(TableStyle([("BOX", (0, 0), (-1, -1), 0.6, LIGHT), ("LEFTPADDING", (0, 0), (-1, -1), 0),
                           ("RIGHTPADDING", (0, 0), (-1, -1), 0), ("TOPPADDING", (0, 0), (-1, -1), 0),
                           ("BOTTOMPADDING", (0, 0), (-1, -1), 0)]))
    return t


def shot(name, cap):
    path, w, h = jpeg(name, 1440)
    return KeepTogether([Spacer(1, 4), framed(path, w, h, 495), Paragraph(cap, caption)])


def shot_pair(left, right, cap):
    cells = []
    for name in (left, right):
        path, w, h = jpeg(name, 960)
        cells.append(framed(path, w, h, 241))
    t = Table([cells], colWidths=[247.5, 247.5])
    t.setStyle(TableStyle([("LEFTPADDING", (0, 0), (-1, -1), 0), ("RIGHTPADDING", (0, 0), (-1, -1), 0),
                           ("TOPPADDING", (0, 0), (-1, -1), 0), ("BOTTOMPADDING", (0, 0), (-1, -1), 0),
                           ("ALIGN", (1, 0), (1, 0), "RIGHT")]))
    return KeepTogether([Spacer(1, 4), t, Paragraph(cap, caption)])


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


def diamond(d, cx, cy, w, h, text, size=7.6):
    d.add(Polygon([cx, cy + h / 2, cx + w / 2, cy, cx, cy - h / 2, cx - w / 2, cy],
                  fillColor=DEC_F, strokeColor=DEC_S, strokeWidth=0.8))
    d.add(String(cx, cy - size * 0.35, text, fontName="Sans-Bold", fontSize=size, textAnchor="middle",
                 fillColor=INK))


# ---------------------------------------------------------------- figures --
def fig_architecture():
    W, H = 495, 380
    d = Drawing(W, H)
    X0 = 68
    CW = W - X0
    BW = 95
    cols = [78, 182, 286, 390]
    cx = [x + BW / 2 for x in cols]

    def layer(y, h, fill, stroke, title, sub):
        if fill is not None:
            d.add(Rect(X0, y, CW, h, rx=6, ry=6, fillColor=fill, strokeColor=stroke, strokeWidth=0.9))
        cy = y + h / 2 + 2 + 4.5 * len(sub)
        d.add(String(0, cy, title, fontName="Sans-Bold", fontSize=8.8, fillColor=stroke))
        for i, t in enumerate(sub):
            d.add(String(0, cy - 11 - i * 9, t, fontName="Sans", fontSize=7, fillColor=stroke))

    # Layer 1: the window
    layer(302, 74, APP_F, APP_S, "Window", ["Wails and the", "system web view", "(the v2 screens)"])
    win = [["Lock screens", "sign-up · sign-in", "PIN · reset"],
           ["Sessions", "tabs · xterm.js", "dock panel"],
           ["Files", "two panes", "Queue & history"],
           ["Servers · VPN & logs", "Keys · Settings", "Quick connect"]]
    for x, lines in zip(cols, win):
        box(d, x, 310, BW, 58, lines, WHITE, APP_S, size=7.8)
    # Layer 2: core
    layer(170, 104, CORE_F, CORE_S, "Core", ["Go", "new code"])
    row1 = [["Account & lock", "Argon2id · PIN rules"], ["Profiles", "servers · routes"],
            ["Transfers", "SFTP · tar · queue"], ["Usage · notes · logs", "records · versions"]]
    row2 = [["VPN control", "one driver per type"], ["Connections", "one SSH per server"],
            ["Vault", "AES-256-GCM · sealed"], ["Store", "SQLite · settings"]]
    for x, lines in zip(cols, row1):
        box(d, x, 226, BW, 40, lines, WHITE, CORE_S, size=7.8)
    for x, lines in zip(cols, row2):
        box(d, x, 178, BW, 40, lines, WHITE, CORE_S, size=7.8)
    # Layer 3: system
    layer(86, 60, SYS_F, SYS_S, "System", ["on this", "computer"])
    box(d, cols[0], 94, BW, 44, ["VPN clients", "NetworkManager + plugins", "openfortivpn · openconnect"],
        WHITE, SYS_S, size=7.8)
    box(d, cols[2], 94, BW, 44, ["OS keyring", "device secret", "sign-in token"], WHITE, SYS_S, size=7.8)
    box(d, cols[3], 94, BW, 44, ["Data files", "rc.db (SQLite)", "settings.toml"], WHITE, SYS_S, size=7.8)
    # Layer 4: servers
    layer(8, 48, None, NET_S, "Servers", ["and network"])
    box(d, 78, 8, 110, 48, ["External servers", "only through the VPN"], NET_F, NET_S, size=8)
    box(d, 200, 19, 74, 26, ["VPN tunnel"], colors.HexColor("#FDF0E1"), NET_S, size=7.8, r=13, dash=[3, 2])
    box(d, 330, 8, 155, 48, ["Lab servers", "direct: IP or hostname, port optional"], NET_F, NET_S, size=8)

    # window <-> core
    for x in cx:
        arrow(d, [(x, 310), (x, 266)], col=APP_S, both=True)
    label(d, 0, 290, "calls down,", col=APP_S)
    label(d, 0, 281, "live events up", col=APP_S)
    # core -> system
    arrow(d, [(cx[0], 178), (cx[0], 138)], col=CORE_S)
    arrow(d, [(cx[2], 178), (cx[2], 138)], col=CORE_S, both=True)
    arrow(d, [(cx[3], 178), (cx[3], 138)], col=CORE_S, both=True)
    # to the servers
    arrow(d, [(150, 94), (210, 45)], col=NET_S, dash=[3, 2])
    label(d, 183, 76, "opens", col=NET_S)
    arrow(d, [(237, 178), (237, 45)], col=NET_S)
    label(d, 241, 112, "SSH", col=NET_S)
    arrow(d, [(200, 32), (188, 32)], col=NET_S)
    arrow(d, [(264, 178), (264, 70), (400, 70), (400, 56)], col=NET_S)
    label(d, 270, 74, "SSH, direct", col=NET_S)
    return d


def fig_startup():
    W, H = 495, 168
    d = Drawing(W, H)
    y0, hh = 118, 48
    ey, eh = 10, 66
    xs = [0, 58, 147, 236, 325, 414]
    ws = [44, 76, 76, 76, 76, 81]
    box(d, 0, y0 + 10, 44, 28, ["Start"], NAVY, NAVY, tcol=WHITE, r=14)
    gates = [["1  Account", "made once,", "at first start"],
             ["2  Password", "every 3 or 4 days"],
             ["3  PIN", "every start", "and after a lock"],
             ["4  New PIN", "every 30 days"]]
    for i, g in enumerate(gates):
        box(d, xs[i + 1], y0, ws[i + 1], hh, g, APP_F, APP_S, size=8)
    box(d, xs[5], y0, ws[5], hh, ["Vault opens", "the app is ready"], SYS_F, SYS_S, size=8)
    for i in range(5):
        arrow(d, [(xs[i] + ws[i], y0 + hh / 2), (xs[i + 1], y0 + hh / 2)], col=GREY)
    exc = [["First start", "sign up: email,", "password, 2 of 8", "questions, a code", "to print, a PIN"],
           ["Forgot it?", "2 answers or the", "printed code, then", "a link by email", "(once, 15 min)"],
           ["5 wrong PINs", "the sign-in ends:", "back to step 2"],
           ["Refused", "your last 3 PINs", "and 123456-style"],
           ["Locks", "idle, sleep or", "Ctrl+Shift+L:", "back to step 3"]]
    tones = [(DEC_F, DEC_S), (DEC_F, DEC_S), (BAD_F, BAD_S), (BAD_F, BAD_S), (CORE_F, CORE_S)]
    for i, (lines, (f, s_)) in enumerate(zip(exc, tones)):
        x, w = xs[i + 1], ws[i + 1]
        box(d, x, ey, w, eh, lines, f, s_, size=7.6)
        arrow(d, [(x + w / 2, y0), (x + w / 2, ey + eh)], col=s_, dash=[2, 2])
    return d


def fig_connect():
    W, H = 495, 384
    d = Drawing(W, H)
    cx, bx, bw, dw = 172, 57, 230, 196
    sizes = [("start", 24), ("d1", 40), ("d2", 40), ("p1", 42), ("p2", 32), ("d3", 40), ("p3", 34), ("p4", 34)]
    top, c, bot = {}, {}, {}
    cur = H - 1
    for name, h in sizes:
        top[name], c[name], bot[name] = cur, cur - h / 2, cur - h
        cur -= h + 14

    box(d, bx, bot["start"], bw, 24, ["You open a server: click, Enter or Ctrl+P"], NAVY, NAVY, tcol=WHITE, r=12)
    diamond(d, cx, c["d1"], dw, 40, "Does it have a VPN route?")
    diamond(d, cx, c["d2"], dw, 40, "VPN up with this server's login?")
    box(d, bx, bot["p1"], bw, 42, ["Start the VPN with this server's own login",
                                   "asks first if another login is using it",
                                   "code asked each time: FortiToken, Duo, app"], APP_F, APP_S)
    box(d, bx, bot["p2"], bw, 32, ["Check that host:port answers", "TCP probe · 2 s timeout"], APP_F, APP_S)
    diamond(d, cx, c["d3"], dw, 40, "Already connected to this server?")
    box(d, bx, bot["p3"], bw, 34, ["Log in over SSH", "password or key from the vault · host key checked"],
        APP_F, APP_S)
    box(d, bx, bot["p4"], bw, 34, ["Open the terminal tab", "Files, ports and telemetry use the same connection"],
        SYS_F, SYS_S)
    rx, rw = 332, 163
    box(d, rx, c["p1"] - 16, rw, 32, ["Stop: “VPN failed”", "the VPN's log lines and a fix"], BAD_F, BAD_S)
    box(d, rx, bot["p2"], rw, 32, ["Stop: “Host not answering”", "check the route or the address"], BAD_F, BAD_S)
    box(d, rx, c["p3"] - 16, rw, 32, ["Stop: “Login refused”", "or host key changed · fix in Keys"],
        BAD_F, BAD_S)

    g = GREY
    flow = [("start", "d1", None), ("d1", "d2", "Yes"), ("d2", "p1", "No"), ("p1", "p2", "VPN up"),
            ("p2", "d3", "answers"), ("d3", "p3", "No"), ("p3", "p4", "logged in")]
    for a, b, t in flow:
        arrow(d, [(cx, bot[a]), (cx, top[b])], g)
        if t:
            label(d, cx + 6, (bot[a] + top[b]) / 2 - 2.5, t)
    # skip routes on the left
    arrow(d, [(cx - dw / 2, c["d1"]), (20, c["d1"]), (20, c["p2"]), (bx, c["p2"])], g)
    label(d, 24, c["d1"] + 4, "No (lab server)")
    arrow(d, [(cx - dw / 2, c["d2"]), (34, c["d2"]), (34, c["p2"])], g, head=False)
    d.add(Circle(34, c["p2"], 1.8, fillColor=g, strokeColor=g))
    label(d, 38, c["d2"] + 4, "Yes")
    arrow(d, [(cx - dw / 2, c["d3"]), (34, c["d3"]), (34, c["p4"]), (bx, c["p4"])], g)
    label(d, 38, c["d3"] + 4, "Yes: reuse it")
    # failures on the right
    arrow(d, [(bx + bw, c["p1"]), (rx, c["p1"])], BAD_S)
    label(d, bx + bw + 5, c["p1"] + 4, "fails", col=BAD_S)
    arrow(d, [(bx + bw, c["p2"]), (rx, c["p2"])], BAD_S)
    label(d, bx + bw + 3, c["p2"] + 4, "no answer", col=BAD_S)
    arrow(d, [(bx + bw, c["p3"]), (rx, c["p3"])], BAD_S)
    label(d, bx + bw + 5, c["p3"] + 4, "refused", col=BAD_S)
    return d


def fig_keys():
    W, H = 495, 300
    d = Drawing(W, H)
    # what you type (blue) and what this computer holds (green)
    box(d, 0, 256, 110, 36, ["App password", "every 3 or 4 days"], APP_F, APP_S)
    box(d, 118, 256, 66, 36, ["PIN", "every start"], APP_F, APP_S)
    box(d, 192, 256, 66, 36, ["Sign-in token", "OS keyring"], SYS_F, SYS_S)
    box(d, 266, 256, 110, 36, ["2 security answers", "typed only to reset"], APP_F, APP_S)
    box(d, 385, 256, 110, 36, ["Recovery code", "printed; typed only to reset"], APP_F, APP_S)
    d.add(Rect(0, 214, 495, 24, rx=5, ry=5, fillColor=SYS_F, strokeColor=SYS_S, strokeWidth=0.8))
    d.add(String(247.5, 223, "+ device secret: random, made at sign-up, kept in the OS keyring, mixed into every wrap",
                 fontName="Sans-Bold", fontSize=7.6, textAnchor="middle", fillColor=SYS_S))
    for x in (55, 151, 225, 321, 440):
        arrow(d, [(x, 256), (x, 238)], col=GREY)
    box(d, 0, 146, 110, 50, ["Wrap A", "password + device secret", "opens it at sign-in"], WHITE, CORE_S)
    box(d, 118, 146, 140, 50, ["Wrap B", "PIN + sign-in token + device secret", "opens it at each start; deleted",
                               "after 5 wrong PINs or sign-out"], WHITE, CORE_S)
    box(d, 266, 146, 110, 50, ["Wrap C", "answers + device secret", "opens it only in a reset"], WHITE, CORE_S)
    box(d, 385, 146, 110, 50, ["Wrap D", "code + device secret", "opens it only in a reset"], WHITE, CORE_S)
    for x in (55, 188, 321, 440):
        arrow(d, [(x, 214), (x, 196)], col=GREY)
    box(d, 118, 92, 140, 34, ["Vault key", "random 256-bit · never stored as is"], NAVY, NAVY, tcol=WHITE)
    arrow(d, [(55, 146), (55, 109), (118, 109)], col=CORE_S)
    arrow(d, [(188, 146), (188, 126)], col=CORE_S)
    arrow(d, [(321, 146), (321, 117), (258, 117)], col=CORE_S)
    arrow(d, [(440, 146), (440, 101), (258, 101)], col=CORE_S)
    label(d, 194, 139, "each wrap holds", col=CORE_S)
    label(d, 194, 130, "its own locked copy", col=CORE_S)
    label(d, 330, 132, "C and D: only after", col=CORE_S)
    label(d, 330, 123, "the email link", col=CORE_S)
    box(d, 0, 8, 300, 62, ["The vault · AES-256-GCM", "server and VPN passwords · key passphrases · notes",
                           "sealed: a MAC on every entry and a version", "counter kept in the OS keyring"],
        APP_F, APP_S)
    arrow(d, [(188, 92), (188, 70)], col=NAVY)
    box(d, 315, 8, 180, 62, ["One-way hashes · Argon2id", "app password · PIN and the last 3",
                             "the 2 security answers", "they check what you type; open nothing"], DEC_F, DEC_S)
    return d


def fig_shared():
    W, H = 495, 158
    d = Drawing(W, H)
    box(d, 0, 18, 92, 124, ["This computer", "Remote Connect", "Go SSH client"], APP_F, APP_S, size=8.5)
    box(d, 403, 18, 92, 124, ["Server", "sshd"], NET_F, NET_S, size=8.5)
    d.add(Rect(92, 24, 311, 112, rx=10, ry=10, fillColor=SYS_F, strokeColor=SYS_S, strokeWidth=0.9))
    t = "One SSH connection  ·  one login  ·  encrypted  ·  through the VPN if needed"
    fs = 7.4
    while pdfmetrics.stringWidth(t, "Sans-Bold", fs) > 290:
        fs -= 0.1
    d.add(String(247.5, 123, t, fontName="Sans-Bold", fontSize=fs, textAnchor="middle", fillColor=SYS_S))
    lanes = ["Terminal tabs (shell)", "Files and transfers (SFTP)", "Folder copy (tar stream)",
             "Telemetry (small reads every 2 s)", "Port forwards (Jupyter :8888)"]
    for i, t in enumerate(lanes):
        y = 105 - i * 17
        arrow(d, [(104, y), (391, y)], col=SYS_S, w=1, both=True)
        tw = pdfmetrics.stringWidth(t, "Sans", 7) + 12
        d.add(Rect(247.5 - tw / 2, y - 5.5, tw, 11, rx=5.5, ry=5.5, fillColor=WHITE, strokeColor=SYS_S,
                   strokeWidth=0.5))
        d.add(String(247.5, y - 2.5, t, fontName="Sans", fontSize=7, textAnchor="middle", fillColor=INK))
    d.add(String(247.5, 6, "Without sharing, each of these would open its own connection, with its own login.",
                 fontName="Sans-Oblique", fontSize=7.3, textAnchor="middle", fillColor=GREY))
    return d


# ----------------------------------------------------------- requirements --
# (id, priority, full text, short text, how it is met, milestone)
REQS = [
    # A: access and account
    ("A1", "Must", "On first start, sign up before anything else opens: name, email (the sign-in ID), a password "
                   "of at least 12 characters, 2 security questions chosen from a list of 8, a recovery code to "
                   "print, then a 6-digit PIN.",
     "Sign-up on first start", "Sign-up screens; only hashes are kept (5.1, Figure 2)", "M1"),
    ("A2", "Must", "Nothing in the app opens without signing in and entering the PIN. There is no other way in, "
                   "and no setting that turns this off.",
     "No access without account and PIN", "Lock screens come first; the vault stays locked until then (5.1, 5.2)",
     "M1"),
    ("A3", "Must", "Ask for the email and password every 3 or 4 days (your choice), and again after signing out "
                   "or changing the password.",
     "Password every 3–4 days", "Sign-in token with an end date in the OS keyring (5.1, Figure 4)", "M1"),
    ("A4", "Must", "Ask for the PIN at every start and after every lock. After 5 wrong PINs, the password is "
                   "needed.",
     "PIN at every start; 5 tries", "PIN check; Wrap B is deleted after 5 wrong PINs (5.1, 5.2)", "M1"),
    ("A5", "Must", "Ask for a new PIN every 30 days, before the app opens. The last 3 PINs, and simple patterns "
                   "such as 123456, are refused.",
     "New PIN every 30 days; not the last 3", "PIN date and the last 3 PIN hashes in the sealed account record (5.1)",
     "M1"),
    ("A6", "Must", "Forgotten password: answer the 2 security questions or type the printed recovery code, then "
                   "get a link by email that works once, for 15 minutes, and opens a private reset page in the "
                   "app, where you choose a new password and a new PIN. Saved logins and notes stay. Then sign in "
                   "again.",
     "Reset by email link: new password and PIN; logins kept", "Your own mail account over SMTP; app link plus a 6-digit code; Wrap C or "
                                         "D opens the vault key for the new password (5.1, 5.2)", "M2"),
    ("A7", "Should", "Lock after a chosen idle time (5 to 30 minutes), when the computer sleeps or the screen "
                     "locks, and with Ctrl+Shift+L.",
     "Auto-lock", "Idle timer; the system's lock and sleep signals (5.1)", "M2"),
    ("A8", "Should", "Show recent sign-ins, PIN unlocks and wrong attempts in Settings.",
     "Sign-in history", "Account events in the log (5.1, 5.9)", "M2"),
    ("A9", "Must", "Show a recovery code once at sign-up, to print. In a reset it can stand in for the 2 answers. "
                   "A new code can be printed in Settings; the old one then stops working.",
     "Printed recovery code", "24 random characters, not stored; they open only Wrap D, on this computer "
                              "(5.1, 5.2)", "M1"),
    # C: servers and connecting
    ("C1", "Must", "Add a server with an IP address or a hostname; either one is enough. The port is optional "
                   "(22 when empty). Name, group and colour are optional.",
     "IP or hostname; port optional", "Add server, step 1 (5.3)", "M1"),
    ("C2", "Must", "The VPN route is optional: lab servers on the same network connect directly; other servers "
                   "name the VPN profile that must be up first.",
     "Optional VPN route", "Add server, step 2; the connect flow skips the VPN (5.3, Figure 3)", "M1"),
    ("C3", "Must", "SSH login with a user and a password, or an SSH key with or without a passphrase. One-time "
                   "codes and other prompts are asked at login and never saved.",
     "SSH login: password, key, prompts", "Go SSH library: password, key and keyboard-interactive (5.5)", "M1"),
    ("C4", "Must", "Test a new server before it is saved. A failed step shows its error at the field to fix; "
                   "Save unlocks only when every check passes.",
     "Test before saving", "Add server, step 4 runs the real steps once (5.3)", "M3"),
    ("C5", "Must", "Open a server with one click or Enter, and keep several sessions open at once, in tabs.",
     "One-click connect, tabs", "Server list and session tabs (5.6, 6)", "M2"),
    ("C6", "Must", "Errors say which step failed (VPN, network, login or host key) and show the log lines.",
     "Step-specific errors", "Connect flow with one error per step (Figure 3, 5.9)", "M1"),
    ("C7", "Should", "Notice a dropped link within seconds, reconnect by itself, and bring the VPN back first if "
                     "it dropped.",
     "Keep-alive and auto-reconnect", "Keep-alive every 15–60 s; reconnect loop (5.5)", "M4"),
    ("C8", "Could", "Jump hosts, one-click port forwards (for example Jupyter or TensorBoard), a start folder and "
                    "a command after login.",
     "Jump host, port forwards", "One hop through a saved server; forwards on 127.0.0.1 inside the shared connection (5.5)", "M6"),
    ("C9", "Should", "Open the desktop of chosen servers (RDP or VNC) in this computer's own viewer, through the "
                     "server's SSH connection: the desktop's port stays closed to the network, its password is "
                     "never saved, and it closes when the app locks.",
     "Remote display", "A tunnel on 127.0.0.1 inside the shared connection; Remmina, Remote Desktop Connection "
                       "or TigerVNC (5.11)", "M8"),
    ("C10", "Must", "A server reached straight from the office but only through a VPN from elsewhere asks, each "
                    "time it opens, office or away. Its name's IP, which a hosts-file line would give, is kept "
                    "with the server, with another IP through the VPN when it differs.",
     "Office or away", "A route per server: direct, VPN, or ask; the IP is dialled while the host key stays "
                       "under the name (5.12)", "M9"),
    # V: VPN
    ("V1", "Must", "Start OpenVPN (.ovpn) profiles without sudo, and see whether they are up.",
     "OpenVPN, no sudo", "NetworkManager over D-Bus (5.4)", "M1"),
    ("V2", "Must", "Also support Cisco AnyConnect and Fortinet SSL VPN.",
     "Cisco and Fortinet", "One driver per VPN type (5.4, Table 5)", "M3"),
    ("V3", "Must", "Each server keeps its own VPN user ID and password, even when several servers share one VPN "
                   "profile.",
     "VPN login per server", "One vault entry per server and profile (5.4, 5.10)", "M1"),
    ("V4", "Must", "A shared profile carries one login at a time. Opening a server that needs another login asks "
                   "before switching; transfers on the old login pause and resume later.",
     "Ask before switching VPN login", "Switch prompt in the connect flow (Figure 3, 5.7)", "M3"),
    ("V5", "Must", "Second factors (FortiToken, Duo push, authenticator codes) are asked each time and never "
                   "stored.",
     "Codes asked, never stored", "Code prompt in Connect via VPN (5.4)", "M3"),
    ("V6", "Must", "Only the VPN's own networks go through it (split tunnel); lab traffic stays direct.",
     "Split tunnel", f"{tcode('never-default')} plus the profile's routes (5.4, 12)", "M0"),
    ("V7", "Should", "Show each VPN's state in the window; optionally stop a VPN when the last session that needs "
                     "it closes.",
     "VPN status; optional auto-stop", "Status bar; a count of sessions per VPN (5.4)", "M2"),
    # T: terminal and sessions
    ("T1", "Must", "A full interactive terminal: colours, vim, htop, tmux, resizing, Unicode, copy and paste, "
                   "scrollback and search.",
     "Full terminal", "xterm.js on an SSH pseudo-terminal (5.6)", "M2"),
    ("T2", "Must", "The terminal gets most of the window. Telemetry, Info, Ports, History and Notes share one "
                   "panel that docks at the bottom, right, left or top, or hides.",
     "Big terminal, dockable panel", "Dock panel; side and size remembered (5.6)", "M2"),
    ("T3", "Must", "Each function appears once on a page: no second port list, no file transfer inside Sessions.",
     "No repeated functions", "Page rules (5.6, 6)", "M2"),
    ("T4", "Should", "Live telemetry for the open server: CPU, memory, disk, network and load.",
     "Live telemetry", "Small reads over the session's connection every 2 s (5.6)", "M2"),
    # F: files and transfers
    ("F1", "Must", "This computer and the server side by side, with name, size, date and permissions.",
     "Two-pane file browser", "SFTP listing (5.7)", "M3"),
    ("F2", "Must", "Upload and download files and folders with buttons and with drag and drop.",
     "Upload, download, drag and drop", "Transfer engine (5.7)", "M3"),
    ("F3", "Must", "Select many; make, rename and delete folders and files (delete asks first).",
     "Select many; folder actions", "SFTP mkdir, rename, remove; here, delete goes to the Trash (5.7)", "M3"),
    ("F4", "Must", "Files never ask for a second login.",
     "No second login", "One shared SSH connection per server for tabs, Files and transfers (Figure 5)", "M3"),
    ("F5", "Must", f"A short queue on the Files page, with disk, memory and network beside it. {QH} shows every "
                   "running, paused and waiting transfer, and a searchable history with retry.",
     f"{QH} in Files", "Queue view of Files; history in the database (5.7)", "M3"),
    ("F6", "Must", "Transfers go on while you use the terminal, wait out a VPN drop and resume where they "
                   "stopped. Nothing is sent twice.",
     "Background; resume after a drop", "Resume from the size of the .part file (5.7)", "M4"),
    ("F7", "Should", "Fast for big files and for folders of many small files; a SHA-256 check after each file.",
     "Fast and checked", "Pipelined SFTP, tar stream, SHA-256 (5.7, 7)", "M3"),
    ("F8", "Should", f"Transfer rules in Settings › {FT}: how many at a time, keep running, resume, checksum, "
                     "speed limit, and how long to keep the history.",
     "Transfer rules in Settings", "Settings page read by the transfer engine (5.7)", "M3"),
    ("F9", "Could", "Edit a remote file in a local editor (saving uploads it), and let Files follow the "
                    "terminal's folder.",
     "Edit remotely; follow the folder", "Copy in the data folder, sent on each save; the shell's folder over SFTP, OSC 7 as fallback (5.7)", "M6"),
    # U: usage and notes
    ("U1", "Must", "Record for each server when you logged in, how long you used it, when you disconnected, "
                   "and why.",
     "Login, use and disconnect times", "Usage records written by the connection core (5.8)", "M1"),
    ("U2", "Must", "Chart that usage by day, week, month and year, with arrows to go back to earlier periods.",
     "Usage chart, day to year", "Servers page chart (5.8)", "M5"),
    ("U3", "Must", "One note per server, kept on this computer, with font size, bold, italic, underline, font "
                   "colour and highlight.",
     "Formatted note per server", "Rich-text editor; notes in the vault (5.8)", "M5"),
    ("U4", "Must", "Notes are never deleted by themselves. Every change keeps a version you can bring back; "
                   "only you can delete a note.",
     "Notes never deleted by themselves", "Versions table; no clean-up touches notes (5.8)", "M5"),
    ("U5", "Should", "Write the same note from the session's dock panel while you work.",
     "Notes in the dock", "One note, two views (5.6, 5.8)", "M5"),
    ("U6", "Could", "Export usage as CSV, notes as files, and an encrypted back-up for moving to a new computer.",
     "Export and back-up", "Settings › Notes &amp; data (5.8)", "M6"),
    # L: logs
    ("L1", "Must", "Logs of every VPN, SSH and file session: time, level, source, server and message, with the "
                   "raw tool output.",
     "Connection logs", f"Log store and the {VL} page (5.9)", "M4"),
    ("L2", "Must", "Passwords and one-time codes never appear in logs. Logs are kept 30 days.",
     "Masked; kept 30 days", "Masking before writing; daily clean-up of old logs (5.9)", "M1"),
    ("L3", "Should", "Each error comes with a plain explanation and a fix that opens the field or page to change.",
     "Errors with fixes", "Error catalogue per step (5.9)", "M4"),
    # S: security
    ("S1", "Must", "The app password, the PIN (and the last 3 PINs) and the security answers are stored only as "
                   "salted Argon2id hashes, which can't be read back.",
     "Hashes for your own secrets", "Argon2id with a salt per item (5.2)", "M1"),
    ("S2", "Must", "Server and VPN passwords, key passphrases and notes are encrypted with AES-256-GCM; only "
                   "your password or PIN, on this computer, can open them.",
     "Encrypted vault", "Vault key held in wraps (Figure 4, 5.2)", "M1"),
    ("S3", "Must", "The account record and the vault are sealed: a change made outside the app is noticed, and "
                   "the app refuses to open them.",
     "Sealed against edits", "MAC on every entry; version counter in the OS keyring (5.2)", "M1"),
    ("S4", "Must", "Server host keys are checked; a new or changed key is shown and never accepted silently.",
     "Host keys verified", f"{tcode('known_hosts')} check (5.5, 5.10)", "M1"),
    ("S5", "Must", "Showing a saved password needs the PIN and lasts 30 seconds; a copied password is cleared "
                   "from the clipboard after 30 seconds.",
     "Show with PIN, 30 s", f"{KP} page (5.10)", "M4"),
    ("S6", "Must", "Daily use needs no root or administrator rights. No secret is put on a command line or left "
                   "in a temporary file.",
     "No root; no leaks", "D-Bus, pipes and one polkit rule (5.4, 12)", "M1"),
    ("S7", "Should", "List every login with its last test: works, fails or not tested.",
     "Login health", f"{KP} tests (5.10)", "M4"),
    # N: quality and platforms
    ("N1", "Must", "Light: under 250 MB of the app's own memory with 5 sessions open, even with every "
                   "scrollback full, and starts in under 2 seconds (measured in M2: met).",
     "Light (targets)", "Go and the system web view; no bundled browser (7)", "M2"),
    ("N2", "Must", "The window never freezes while waiting on the network.",
     "Never freezes", "Network work off the UI thread; events to the window (7)", "M2"),
    ("N3", "Must", "Soft pastel colours, light and dark; compact where possible, large where it matters (the "
                   "terminal).",
     "Pastel, light and dark", "Design tokens from the v2 mock-ups (6)", "M2"),
    ("N4", "Must", "Works on displays from 1280×720 to 2560×1440, and with system text scaling.",
     "Many display sizes", "Layouts that adapt to the width; 9 tested sizes (6)", "M2"),
    ("N5", "Must", "Ubuntu 26.04 first; Windows 10 and 11 next, from the same code.",
     "Ubuntu, then Windows", "Wails builds for both (8, 10)", "M7"),
    ("N6", "Must", "Nothing you made is deleted by itself: servers, logins and notes stay until you remove them. "
                   "Only logs (30 days) and transfer history (your choice) age out.",
     "Nothing deleted by itself", "Written retention rules (5.8, 5.9)", "M1"),
    ("N7", "Should", f"Saved servers also open from any terminal with {code('rconnect <name>')}.",
     "Command line", f"{tcode('rconnect')} on the same core (5.5)", "M1"),
]
GROUPS = {"A": "2.1  Access and account", "C": "2.2  Servers and connecting", "V": "2.3  VPN",
          "T": "2.4  Terminal and sessions", "F": "2.5  Files and transfers", "U": "2.6  Usage and notes",
          "L": "2.7  Logs", "S": "2.8  Security", "N": "2.9  Quality and platforms"}


def covers(m):
    """IDs delivered in milestone m, with runs shortened: A1–A5."""
    ids = [r[0] for r in REQS if r[5] == m]
    out, i = [], 0
    while i < len(ids):
        j = i
        while (j + 1 < len(ids) and ids[j + 1][0] == ids[i][0]
               and int(ids[j + 1][1:]) == int(ids[j][1:]) + 1):
            j += 1
        if j == i:
            out.append(ids[i])
        elif j == i + 1:
            out += [ids[i], ids[j]]
        else:
            out.append(f"{ids[i]}–{ids[j]}")
        i = j + 1
    return ", ".join(out)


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
    s.append(Paragraph("A small personal tool for SSH terminals and GUI file transfer, to lab servers and to "
                       "external servers behind OpenVPN, Cisco AnyConnect or Fortinet VPNs. A few servers' desktops open in "
                       "your own RDP or VNC viewer, through SSH.",
                       ParagraphStyle("sd", parent=body, textColor=GREY, spaceAfter=10)))
    meta = [["<b>Version</b>", VERSION, "<b>Date</b>", DATE],
            ["<b>Platform</b>", "Ubuntu 26.04 first; Windows 10/11 next", "<b>Status</b>",
             "M1 to M6 built and tested; M7 (Windows) built and tested under Wine, waiting for a test on Windows 11; M8 (remote display) built and tested on Ubuntu; M9 (office or away) built, the whole app reviewed and its findings fixed; Cisco and Fortinet wait for their tools"],
            ["<b>Project folder</b>", tcode("~/remote-connect"), "<b>Command name</b>", tcode("rconnect")],
            ["<b>Replaces</b>", f"v0.11 of 26 Dec 2026 (kept in {tcode('docs/old')})", "<b>Mock-ups</b>",
             f"{tcode('templates/fusion')} · 15 pages, 48 states"]]
    mt = Table([[Paragraph(c, cell) for c in r] for r in meta], colWidths=[82, 165, 82, 166], hAlign="LEFT")
    mt.setStyle(TableStyle([("GRID", (0, 0), (-1, -1), 0.4, LIGHT), ("VALIGN", (0, 0), (-1, -1), "TOP"),
                            ("BACKGROUND", (0, 0), (0, -1), ZEBRA), ("BACKGROUND", (2, 0), (2, -1), ZEBRA),
                            ("TOPPADDING", (0, 0), (-1, -1), 3.5), ("BOTTOMPADDING", (0, 0), (-1, -1), 4)]))
    s += [mt, Spacer(1, 10)]

    s.append(panel([P("<b>At a glance</b>", ParagraphStyle("g", parent=body, textColor=NAVY, spaceAfter=2)),
                    bullets([
                        "One window that nobody else can open: your email and password every 3 or 4 days, and "
                        "a PIN at every start.",
                        "Pick a saved server: its VPN starts with that server's own VPN login, then SSH opens. "
                        "The terminal, Files and telemetry share one connection and one login.",
                        "Lab servers need only an IP or a hostname; the port and the VPN route are optional.",
                        "Your password, PIN and security answers are one-way hashes. Server and VPN passwords "
                        "and work notes sit in an encrypted vault that is sealed against edits, and that a "
                        "forgotten password doesn't lose.",
                        "For each server: when you logged in, for how long, when you disconnected, as charts; "
                        "and a formatted work note that is never deleted by itself.",
                        "Built with Go and the system web view (Wails), so the same app runs on Ubuntu now and "
                        "on Windows next. Plan: 10 milestones (M0–M9).",
                        "For servers that have a desktop: open it in this computer's own RDP or VNC viewer, "
                        "through the server's SSH connection. The desktop's port stays closed to the network, "
                        "and the desktop closes when the app locks.",
                        "Servers that are reached straight from the office but through a VPN from home ask "
                        "Office or Away when they open; the IP a hosts-file line would give is kept with the "
                        "server, so no system file is changed.",
                    ])]))
    s.append(Spacer(1, 8))
    changed = [
        ["Platforms", "Ubuntu only; Windows out of scope", "Ubuntu 26.04 first; Windows 10/11 next (M7)"],
        ["VPNs", "OpenVPN only", "OpenVPN, Cisco AnyConnect and Fortinet; each server keeps its own VPN login"],
        ["Access to the app", "None of its own", "Account: email and password every 3–4 days, PIN at every "
                                                 "start, reset by an email link"],
        ["Secrets", "Passwords in GNOME Keyring", "Hashes for your password, PIN and answers; an encrypted, "
                                                  "sealed vault for server and VPN logins and notes"],
        ["Window and terminal", "GTK 4 and VTE, in Python", "Go with Wails (system web view) and xterm.js: the "
                                                            "v2 mock-ups become the real screens"],
        ["SSH", "System OpenSSH with a shared connection (ControlMaster)",
         "Go's SSH library: one connection per server, shared inside the app (Windows has no ControlMaster)"],
        ["New in the design", "—", f"Dock panel; usage charts; formatted notes with versions; {VL}; Add server "
                                   f"with a test; {KP} with test results"],
        ["Transfers", "A page of its own", f"Folded into Files as {QH}; the rules moved to Settings › {FT} "
                                           "(decided 17 Dec)"],
        ["Forgotten password", "—", "2 answers or a printed code, plus an email link; a new password and a new "
                                    "PIN; logins and notes stay (17 and 18 Dec)"],
        ["Building", "—", "Go, Wails and xterm.js confirmed (17 Dec). M1 (the core and rconnect) and M2 (the "
                          "window, its lock screens and the reset email) are built and tested; M3: Files "
                          "with Queue & history, and Add server with its test (21 Dec); M4: reconnect, resume "
                          f"after a drop, {VL} and {KP} (23 Dec); M5: usage charts and notes with versions (23 Dec); M6: jump hosts, port forwards, editing server "
                          "files, exports and back-up (23 Dec). M7: the Windows build "
                          "and its installer (24 Dec), tested under Wine; a Windows 11 test is next. M8: remote display (26 Dec). M9: office or away (27 Dec), then a review of the whole app and its fixes (7, 10)"],
        ["Remote desktop", "Out of scope", "For a few servers: RDP or VNC in your own viewer (Remmina, "
                                            "Remote Desktop Connection), through the SSH connection (M8, 26 Dec)"],
        ["Office or away", "—", "A server can be direct, always through its VPN, or ask Office or Away each "
                                "time; its name's IP (and another IP through the VPN) is kept in the app, not in "
                                "the hosts file (M9, 27 Dec)"],
        ["Deleting files", "—", "On this computer, to the Trash (things can be put back); on a server, for good, "
                                "after a question that lists what goes (21 Dec)"],
    ]
    s += (titled("Table 1 — What changed since v0.1",
                    table(["Topic", "v0.1 · 16 Dec", "Now · v0.12, 27 Dec"], changed, [92, 150, 253])))

    # ---- 1 purpose
    s += H1("1. Purpose and scope")
    s += H2("<b>Purpose</b>")
    s.append(bullets([
        "Replace the routine of starting the right VPN client, then ssh, then a separate tool to move files.",
        "One MobaXterm-style window (saved servers, terminal tabs, a file browser) that stays small, and that "
        "nobody else can open.",
        "Personal tool: one user and one account on each computer it is installed on.",
    ]))
    s += H2("<b>In scope</b>")
    s.append(bullets([
        "SSH terminals in tabs, with one dockable panel for telemetry, info, ports, history and notes.",
        f"GUI file transfer (SFTP) with a queue and a history ({QH}).",
        "Starting the right VPN (OpenVPN, Cisco AnyConnect, Fortinet) for the servers that need it.",
        "The app's own account, PIN and lock.",
        "Saved servers, logins and notes, encrypted on this computer.",
        "A server's desktop (RDP or VNC) in this computer's own viewer, through that server's SSH connection "
        "(M8).",
        "Usage tracking, connection logs and login tests.",
    ]))
    s += H2("<b>Out of scope</b>")
    s.append(bullets([
        "A desktop viewer of the app's own, and single remote GUI apps (X11 forwarding): desktops open in the "
        "system's viewer (M8).",
        "Sync, sharing or team accounts; cloud services; OAuth sign-in. The only traffic besides your servers "
        "is the reset email, sent through your own mail account.",
        "Our own SSH, VPN or encryption code: only well-known libraries and system tools.",
        "macOS.",
    ]))

    # ---- 2 requirements
    s.append(CondPageBreak(160))
    s += H1("2. Requirements")
    s.append(bullets([
        f"Priority: {pri('Must')} = needed for version 1;  {pri('Should')} = wanted for version 1 if time "
        f"allows;  {pri('Could')} = later.",
        "Each requirement has an ID; section 9 maps every ID to how it is met and in which milestone.",
        "The IDs are new since v0.2 (the groups changed with the v2 design, so v0.1 IDs don't carry over); "
        "v0.3 adds A9.",
    ]))
    for g, title in GROUPS.items():
        items = [f"<b>{r[0]}</b>  {pri(r[1])}  {r[2]}" for r in REQS if r[0][0] == g]
        s.append(KeepTogether([P(title, h2), bullets(items)]))
    counts = {p: sum(1 for r in REQS if r[1] == p) for p in ("Must", "Should", "Could")}
    s.append(P(f"In total: {len(REQS)} requirements: {counts['Must']} Must, {counts['Should']} Should, "
               f"{counts['Could']} Could.", note))

    # ---- 3 environment
    s.append(CondPageBreak(260))
    s += H1("3. Starting point: what is on this computer")
    s.append(bullets([
        "Checked on 17 December 2026 with the installed tools and the Ubuntu archive.",
        "Ready now: the OpenVPN path, the keyring and the web-view library.",
        "Still to install in M0: the Cisco and Fortinet tools, and the web view's -dev package (until then, the "
        "window builds in a container; section 12). Go and Wails are installed.",
    ]))
    env = [
        ["System", "Ubuntu 26.04.1 LTS, GNOME on Wayland", "Ready"],
        ["SSH", f"OpenSSH 10.2p1; {tcode('~/.ssh/known_hosts')}", "Ready; the app shares known_hosts with it"],
        ["OpenVPN", f"NetworkManager 1.54.3; {tcode('network-manager-openvpn')} 1.12.5; OpenVPN 2.7.0", "Ready"],
        ["Cisco AnyConnect", f"{tcode('network-manager-openconnect-gnome')} 1.2.10; openconnect 9.12",
         "In the archive, not installed: M0"],
        ["Fortinet", f"{tcode('openfortivpn')} 1.24", "In the archive, not installed: M0"],
        ["Fortinet for NetworkManager", tcode("network-manager-fortisslvpn-gnome"),
         "<b>Not packaged for 26.04</b>: openfortivpn is used directly (5.4)"],
        ["Web view", f"{tcode('libwebkit2gtk-4.1-0')} 2.52.6 (WebKitGTK 6.0 is also present)",
         "Ready; the -dev package isn't installed, so the window builds in a container (12)"],
        ["Go and Wails", f"Go 1.27.5 from go.dev in {tcode('~/.local/go')}; Wails 2.17.3",
         "Installed 17 Dec, without sudo"],
        ["Keyring", "gnome-keyring 50.0 (Secret Service)", "Ready"],
        ["Node.js", "22.23.1", "Ready: builds the window's front end"],
        ["Windows (M7)", "WebView2 (part of Windows 10/11), Credential Manager; built here with Go, "
                         "installer with NSIS 3.10 in a container; Wine 10 for tests",
         "OpenVPN 2.7.10 ships in the installer; openconnect waits with Cisco and Fortinet"],
    ]
    s += (titled("Table 2 — Current environment", table(["Part", "Found", "Status"], env, [100, 230, 165])))

    # ---- 4 overview
    s.append(CondPageBreak(560))
    s += H1("4. Solution overview")
    s += H2("4.1  Architecture")
    s.append(bullets([
        "One program, written in Go, with one window drawn by the system's web view. The screens are the v2 "
        "mock-ups made real.",
        "The core does all the work; the window only shows it and sends your clicks. The command "
        f"{code('rconnect')} uses the same core.",
        "SSH, encryption and VPN come from well-known libraries and the system's VPN tools.",
    ]))
    s.append(figure(fig_architecture(), "Figure 1 — Architecture: four layers. Lab servers are reached "
                                        "directly; external servers only through their VPN."))
    s += H2("4.2  Start-up: four gates before the vault opens", need=250)
    s.append(bullets([
        "Nothing opens until the gates are passed. Steps 1, 2 and 4 appear only when due; the PIN appears "
        "every time.",
        "The vault (saved logins and notes) stays encrypted until the last gate.",
    ]))
    s.append(figure(fig_startup(), "Figure 2 — Start-up. The boxes below show what happens when a step "
                                   "fails or is due."))
    s += H2("4.3  What happens when you open a server", need=440)
    s.append(bullets([
        "The same steps run for every server, so an error always names its step.",
        "Lab servers skip the VPN. A server whose VPN is already up with its own login skips it too.",
    ]))
    s.append(figure(fig_connect(), "Figure 3 — Opening a server. Add server's test (5.3) runs these same "
                                   "steps once, before the server is saved."))

    # ---- 5 how each part works
    s.append(CondPageBreak(200))
    s += H1("5. How each part works")
    s += H2("5.1  Account, sign-in and PIN")
    s.append(bullets([
        "One account per computer, made at first start. Nothing else opens until it exists.",
        "Every start passes the gates of Figure 2. No setting turns the PIN off, and there is no hidden way in.",
        "Your password, PIN and answers are never stored as typed: only salted Argon2id hashes (5.2). The "
        "printed recovery code isn't stored at all.",
    ]))
    rules = [
        ["Sign-in ID", "Your email address. It can be changed in Settings while you are signed in."],
        ["Password", "At least 12 characters. Asked every 3 or 4 days (your choice), after signing out, after a "
                     "password change and after 5 wrong PINs. After 5 wrong passwords, a wait that doubles "
                     "each time (1, 2, 4 minutes…)."],
        ["Security questions", "2 chosen from the 8 below. Answers are trimmed and lower-cased, then hashed. "
                               "They are asked before a reset link is sent, unless you type the recovery code. "
                               "3 wrong tries, for the answers and the code together, pause both for 30 minutes."],
        ["Recovery code", "Shown once at sign-up, to print: 24 characters in 6 groups of 4, from Crockford's "
                          "Base32 (no I, L, O or U, so it reads clearly), 120 random bits. Typing is forgiving: "
                          "capitals and dashes don't matter, O counts as 0, I or L as 1. In a reset it stands in "
                          "for the 2 answers. A new code can be printed in Settings; the old one stops working "
                          "at once."],
        ["PIN", "6 digits; simple patterns such as 123456 or 111111 are refused. Asked at every start and after "
                "every lock."],
        ["New PIN", "Every 30 days, before the app opens, and in every password reset by email (so a "
                    "forgotten PIN can be replaced). Your last 3 PINs are refused; only their hashes are "
                    "kept for that check."],
        ["Wrong PINs", "5 in a row end the sign-in: the password is needed again. The count starts again after "
                       "the right PIN."],
        ["Lock", "After 5, 10, 15 or 30 minutes idle; when the computer sleeps or the screen locks; Ctrl+Shift+L. "
                 "Sessions and transfers go on behind the lock; nothing can be seen or typed until the PIN."],
        ["Reset link", f"Sent after the 2 answers or the recovery code. Works once, for 15 minutes, and opens a private page in the "
                       f"app ({tcode('remoteconnect://reset/…')}). If the link doesn't open the app, the same "
                       "email has a 6-digit code (5 tries). A new link at most once a minute, 5 per reset; only "
                       "a keyed hash of the link is stored."],
        ["Reset email", "Sent from your own mail account (SMTP: STARTTLS on port 587 or TLS on 465; never a "
                        "password without TLS). Set up in Settings, with a test email. Its password is kept in "
                        "the OS keyring, outside the vault, so a link can be sent while you are signed out. "
                        "Until it is set up, there is no reset."],
        ["History", "Recent sign-ins, PIN unlocks and wrong attempts are listed in Settings."],
    ]
    s += (titled("Table 3 — Account rules", table(["Rule", "Value"], rules, [92, 403])))
    qs = ["What was the name of your first pet?", "What was the first concert you went to?",
          "What is the name of the street you grew up on?", "What was the make and model of your first car?",
          "What was your childhood nickname?", "What is the middle name of your oldest sibling?",
          "What was the name of your first teacher?", "In what city did your parents meet?"]
    qrows = [[f"{i + 1}.  {qs[i]}", f"{i + 5}.  {qs[i + 4]}"] for i in range(4)]
    s += (titled("The 8 security questions (you choose 2)", table(None, qrows, [247.5, 247.5])))

    s += H2("5.2  The vault: how secrets are kept", need=200)
    s.append(bullets([
        ("Two kinds of secret, two treatments:", [
            "Your own secrets (app password, PIN, answers) only need to be checked, so they are kept as "
            "one-way Argon2id hashes. Nobody can read them back, not even the app.",
            "Server and VPN passwords, key passphrases and notes must be used again, so they are encrypted "
            "with AES-256-GCM in the vault.",
        ]),
        ("The vault key is random and never written down as is. Each way in, a <i>wrap</i>, holds its own "
         "locked copy of it (Figure 4):", [
            "<b>A</b>: your password, at sign-in.",
            "<b>B</b>: your PIN with the sign-in token, at each start.",
            "<b>C</b>: your 2 answers, only during a password reset.",
            "<b>D</b>: your printed recovery code, only during a password reset. The code itself isn't stored.",
        ]),
        "A reset opens C or D, then locks the vault key again with the new password (a new Wrap A), so saved "
        "logins and notes stay. The reset also sets a new PIN; its Wrap B is made at the next sign-in. "
        "New answers replace Wrap C; a new code replaces Wrap D.",
        "The device secret, made at sign-up and kept in the OS keyring, is mixed into every wrap: a copy of "
        "the data file is useless on another computer.",
        "The data file shows nothing readable: your name and email, and every log line, are encrypted too, "
        "with a key from the device secret. Only times, levels and counts stay plain.",
        "Sealed: the account record and every vault entry carry a MAC, and a version number kept in the "
        "keyring catches an older copy put back. If anything was changed outside the app, it refuses to open "
        "and says so.",
        "Storing secrets “in binary” would not protect them: binary is only another way of writing the same "
        "bytes. What protects them is hashing, encryption and the seal.",
        "Decrypted secrets are kept in memory only while needed. The vault key is wiped at sign-out and quit.",
    ]))
    s.append(figure(fig_keys(), "Figure 4 — Keys: four locked copies of one vault key. Each needs this "
                                "computer's device secret."))
    threats = [
        ["copies the data file to another computer", "nothing useful",
         "open the vault or test guesses: the device secret stays in this computer's keyring"],
        ["edits the file, for example to put in their own PIN or password hash",
         "make the app refuse to open (it sees the broken seal)",
         "get in: a changed hash opens no wrap, so the vault stays locked"],
        ["puts back an older copy of the file (to bring back an old PIN)",
         "the same: the version in the keyring doesn't match", "go back to an old PIN or password"],
        ["guesses at the PIN screen", "5 tries", "try a 6th: the password is needed"],
        ["reads your email", "see a reset link", "use it without your 2 answers (or your printed code) and this "
                                                 "computer"],
        ["finds your printed recovery code", "nothing with it alone",
         "use it without your email and this computer. Lost or seen? Print a new one: the old one stops working"],
        ["uses this computer while you are logged in to it",
         "delete files; try every PIN offline during the 3–4-day sign-in; watch your keys",
         "open the vault after the sign-in ends without your password. Lock your computer: a 6-digit PIN is "
         "short."],
        ["reaches a server's desktop (RDP, VNC) port from the network",
         "nothing, once the port is blocked on the server: the tunnel reaches it from the server itself",
         "open the desktop without your PIN, the SSH login and the desktop's own password"],
        ["has root or administrator rights", "all of the above, and install a key logger",
         "read or change your secrets without being noticed. No app can fully stop root."],
    ]
    s += (titled("Table 4 — What someone else could and could not do",
                    table(["Someone who…", "could", "could not"], threats, [165, 140, 190])))

    s += H2("5.3  Add server: four short steps")
    s.append(bullets([
        "<b>1 Address</b>: an IP or a hostname; either is enough. The port only if you were given one (22 "
        "otherwise). Name, group and colour are optional.",
        "<b>2 Route</b> (optional): <i>No VPN · same network</i> for lab servers, or <i>Through a VPN</i>: "
        "pick or import a profile (.ovpn, AnyConnect .xml, FortiClient .conf), then this server's own VPN user "
        "ID, password and second factor (none, FortiToken, Duo push, authenticator code). A jump host if needed.",
        "<b>3 SSH login</b>: the user, then a password, an SSH key, a key with passphrase, or one-time codes "
        "asked at each login. <i>More</i> holds what is rarely needed: start folder, command after login, "
        "keep-alive, extra prompts, old algorithms.",
        "<b>4 Test</b>: runs the steps of Figure 3 once (VPN, port, login, host key, SFTP). Each step shows OK "
        "or its error, and errors point to the field to fix. Save unlocks only when every check passes.",
    ]))

    s += H2("5.4  VPN controller", need=200)
    s.append(bullets([
        "One driver per VPN type behind the same steps: is it up, and with which login; start; watch; stop.",
        "Each server has its own VPN login in the vault, even when several servers share one profile.",
        "A profile carries one login at a time. Opening a server that needs another login asks first; "
        "transfers on the old login pause and resume when it is back.",
        "Codes (FortiToken, Duo, authenticator apps) are asked each time and never stored.",
        "Split tunnel: only the VPN's networks go through it, so lab and internet traffic stay direct.",
        "Passwords reach the VPN tools through D-Bus or a pipe, never on a command line.",
        "Optional: stop a VPN when the last session that needs it closes.",
    ]))
    vpn = [
        ["<b>OpenVPN</b> (.ovpn)",
         f"NetworkManager with {tcode('network-manager-openvpn')} 1.12.5 (OpenVPN 2.7.0); no sudo",
         "OpenVPN 2.7.10 with its Interactive Service, installed with the app; no admin rights after the install",
         "Ubuntu: the app sets this server's VPN user for this start only, and answers NetworkManager's "
         "password request as a secret agent. Windows: the app gives the login over openvpn's management "
         "interface (127.0.0.1, behind a one-time password on openvpn's stdin)."],
        ["<b>Cisco AnyConnect</b>",
         f"NetworkManager with {tcode('network-manager-openconnect')} 1.2.10 (openconnect 9.12)",
         "openconnect 9.12, shipped with the app",
         f"The app signs in with {tcode('openconnect --authenticate')} (password on a pipe; Duo or code as "
         "asked; SAML opens your browser), then hands the session cookie to NetworkManager."],
        ["<b>Fortinet SSL VPN</b>",
         f"{tcode('openfortivpn')} 1.24, started through a small root-owned helper that one polkit rule allows "
         "(no NetworkManager plugin in 26.04)",
         f"{tcode('openconnect --protocol=fortinet')}, shipped with the app; FortiToken to be confirmed in M0",
         "User ID and password on a pipe; the FortiToken code is asked each time."],
    ]
    s += (titled("Table 5 — VPN types on each system",
                    table(["VPN", "Ubuntu 26.04", "Windows 10/11", "How the login is given"], vpn,
                          [78, 140, 112, 165])))

    s += H2("5.5  Connections", need=300)
    s.append(bullets([
        "One SSH connection per server, made with Go's SSH library. Terminal tabs, Files, transfers, telemetry "
        "and port forwards are channels inside it (Figure 5): one login, one route.",
        "Login: password, key (with passphrase), or keyboard-interactive prompts such as one-time codes, "
        "answered live and never saved.",
        f"Host keys are checked against {code('~/.ssh/known_hosts')}, shared with plain ssh. A new key is shown "
        "with its fingerprint; a changed key blocks the login with a clear warning.",
        "Keep-alive every 15, 30 or 60 s, so a drop is noticed in seconds. Reconnect by itself, bringing the VPN "
        "back first if needed. Give up after 10, 20 or 40 s and name the step that failed.",
        "After the last tab closes, the connection stays open for 10 minutes, 1 hour, 24 hours or until you "
        "quit, so the next tab opens at once.",
        "Jump hosts: the connection runs inside another server's connection.",
        f"{code('rconnect <name>')} runs the same steps from any terminal, after your PIN.",
    ]))
    s.append(figure(fig_shared(), "Figure 5 — One connection per server carries everything."))

    s += H2("5.6  Sessions and the dock panel")
    s.append(bullets([
        "Session tabs across the top; the terminal (xterm.js) takes the rest of the window.",
        "One dock panel with five tabs: Telemetry, Info, Ports, History, Notes. Dock it at the bottom (the "
        "default), right, left or top; resize it or hide it. Each function appears once.",
        "Telemetry: CPU, memory, disk, network and load, read every 2 s over the session's connection while "
        "the panel shows it. Nothing is installed on the server.",
        "Info: address, route, system and uptime. Ports: this server's port forwards. History: this server's "
        "sessions. Notes: the server's work note (5.8).",
        "Terminal settings: font, cursor, scrollback (1,000 to 100,000 lines), copy on select, paste with a "
        "right click, search, zoom.",
    ]))

    s += H2(f"5.7  Files and {QH}")
    s.append(bullets([
        "Two panes: this computer on the left, the server on the right. Click, Ctrl-click, Shift-click or tick "
        "boxes to select many.",
        "New folder, rename (F2) and delete (Del). Delete asks first and lists each item with its files and "
        "size. On this computer it moves things to the Trash, so they can be put back; on a server it is for "
        "good (servers have no Trash), and links are removed, never followed.",
        "Upload and download with the arrow buttons, Ctrl+Enter, or drag and drop: between the panes, or from "
        "the desktop onto the server. When a name is already there, Files asks: replace (folders merge), keep "
        "both (\"name (2)\") or skip; or Settings gives a fixed answer. A file never replaces a folder.",
        "Files use the server's one SSH connection, shared with its terminal tabs: no second login. An unused "
        "connection stays open 10 minutes, 1 hour, 1 day or until you quit (Settings › Connections).",
        "Below the panes: a short queue (3 rows) with disk, memory and network beside it.",
        f"<b>{QH}</b> is a view of Files, not a separate page: every running, paused and waiting transfer, "
        "and a history you can search, filter (done, failed) and retry from. The history keeps names, sizes "
        "and times, never contents, for 30 days, 90 days, 1 year or until you clear it.",
        "Engine: SFTP with many requests in flight for big files. A new folder of 50 or more small files goes "
        "as one tar stream into a hidden staging folder, is checked, then moved into place. Each file is "
        "written as .part and renamed once its SHA-256 matches on both sides (the server side with sha256sum; "
        "without it, read back). Free space is checked before a transfer starts.",
        "A drop pauses the transfer (<i>Link dropped</i>, with the next try counted down) and it goes on by "
        "itself when the route is back, from the size of the .part file: nothing is sent twice (M4). An upload "
        "first checks the server's .part against this computer's copy with sha256sum; without sha256sum it "
        "goes back 8 MB to be safe. A tar stream goes on with the files that hadn't arrived whole. With "
        "<i>Resume after a VPN drop</i> off, a drop stops it as in M3: what arrived complete stays, and Retry "
        "sends the rest.",
        f"Rules in Settings › {FT}: 1, 2 or 3 at a time; keep running after you leave Files; resume after a "
        "VPN drop; SHA-256 check; speed limit; how long to keep the history.",
    ]))

    s += H2("5.8  Usage and notes")
    s.append(bullets([
        "Each session records when you logged in, how long it was used, when it ended, and why: you closed it, "
        "the link dropped, the app locked or quit.",
        "The Servers page charts this by day (hours), week and month (days) or year (months), with arrows to "
        "earlier periods and totals. The bars show connected time; weeks start on Monday, in local time; a "
        "table view lists the same numbers.",
        "One note per server, on this computer only: font size, bold, italic, underline, font colour and "
        "highlight. Pasted or dropped text comes in as plain text; the app cleans every saved note, so "
        "nothing in it can run.",
        "Notes live in the vault, encrypted. Each change keeps a version (at most one a minute), and "
        "<i>Versions</i> brings any of them back.",
        "Nothing deletes notes or versions by itself; no clean-up job touches them. Only you can delete a "
        "note, and that asks first, then for the PIN. Removing a server keeps its note.",
        "The dock's Notes tab shows the same note, so you can write while you work.",
        "Export: usage as CSV; notes as files; and an encrypted back-up for moving to a new computer.",
    ]))

    s += H2(f"5.9  {VL}")
    s.append(bullets([
        "VPN profiles, and for each one the servers that use it, each with its own VPN login and last result.",
        "Logs of every VPN, SSH and file session: time, level, source, server and message, with the raw tool "
        "output one click away. Filters by time, level, source and server, and <i>Errors only</i>.",
        "Each error has a plain explanation and a fix that opens the right field or page.",
        "Passwords and one-time codes are masked before anything is written. Logs are kept 30 days.",
        "Log lines are stored encrypted (5.2); a line changed outside the app shows as unreadable.",
        "Account events (sign-ins, wrong PINs, resets) go to the same log.",
    ]))

    s += H2(f"5.10  {KP}")
    s.append(bullets([
        "Every connection's VPN login and SSH login, each with its last test: works, fails (with the reason) or "
        "not tested. Test one, or all.",
        "Showing a password needs your PIN and hides again after 30 s. Copying clears the clipboard after 30 s.",
        "SSH keys: make an ED25519 key, import one, or install yours on a server so its password can be retired.",
        "Known host keys, with changed ones flagged.",
    ]))

    s += H2("5.11  Remote display (M8)", need=260)
    s.append(bullets([
        "For servers that have a desktop: a Remote display card on the server's page sets it up (RDP or VNC, "
        "the port and the host as the server sees it, and the desktop's user). Display, on the page and on "
        "the session bar, opens it.",
        "The app opens a tunnel from 127.0.0.1 on this computer to the desktop, inside the server's SSH "
        "connection (5.5), checks that something answers there, and starts this computer's viewer: Remmina on "
        "Ubuntu; Remote Desktop Connection on Windows; TigerVNC or TightVNC for VNC there.",
        "The viewer gets a connection file in the app's private folder, with no password: it asks for the "
        "desktop's password each time, and Remmina is told not to keep it.",
        "Its local port is kept for each server, so the viewer knows the desktop's certificate next time.",
        "The viewer's window is not the app's, so the lock can't cover it: locking, signing out or quitting "
        "closes the tunnel, and the desktop with it. A viewer started for one display alone (mstsc, TigerVNC) "
        "is closed too. The tunnel also closes 30 s after the viewer disconnects, or 3 minutes after "
        "opening if it never connects.",
        "On the server: RDP covers all three kinds. Ubuntu with GNOME: Settings › System › Remote Desktop "
        "(Remote Login for a desktop of its own, 3389; Desktop Sharing for the screen of whoever is signed in, "
        "3390 when both are on). Ubuntu without GNOME: xrdp with a light desktop such as XFCE. Windows (Pro, "
        "Enterprise or Server): Remote Desktop, with OpenSSH Server for the tunnel; or a Windows PC behind a "
        "Linux server, as the host the server sees.",
        f"Then block the desktop's port to the network ({code('sudo ufw deny 3389/tcp')}): the tunnel comes "
        "from the server itself, so it still gets through.",
    ]))

    s += H2("5.12  Office or away (M9)", need=240)
    s.append(bullets([
        "Each server has one of three routes, set in Add server and Edit: No VPN; Always VPN (servers in "
        "other states and countries); Office or VPN, which asks each time it opens: Office goes straight "
        "there, Away starts the server's VPN first.",
        "IP for this name: a server known only through a line in the office's hosts file gets that IP here. "
        "The app dials the IP, and the host key is still checked and saved under the name, so nothing in "
        "/etc/hosts or C:\\Windows\\System32\\drivers\\etc\\hosts is changed and no admin right is needed.",
        "IP through the VPN: optional, for a server that has another address from the VPN; empty, the same "
        "IP is used both ways.",
        "A tab keeps its answer while it reconnects after a drop, and asks again after a failed try (the "
        "computer may have moved). A jump host that asks too is asked on its own. Files, forwards and "
        "displays that open in the background reuse the last answer, or say that the server needs you.",
        f"On the command line, {tcode('rconnect -office NAME')} or {tcode('rconnect -away NAME')} answers "
        "it; without them the question is asked in the terminal.",
        "When Office fails to reach the server, the fix says to open it again and choose Away.",
    ]))

    # ---- 6 user interface
    s.append(CondPageBreak(300))
    s += H1("6. User interface")
    s.append(bullets([
        f"The v2 mock-ups in {code('templates/fusion')} are the design: 15 pages and 48 states, in light and "
        f"dark, Ubuntu and Windows styles. Open {code('templates/index.html')} for the gallery.",
        "Design rules: soft pastel colours; compact bars and lists; the terminal and the file panes get the "
        "space; each function once per page; everything reachable from the keyboard (Ctrl+P, Ctrl+Shift+L, F2, "
        "Del, Esc).",
        "Layouts adapt to the window's width; the mock-ups were checked at 9 sizes from 1280×720 to 2560×1440.",
        "The screenshots below are the Ubuntu light look at 1440×880.",
    ]))
    pages = [
        ["<b>Start-up</b>", "", ""],
        ["Sign up", "First start only: name, email (your sign-in ID), password, then 2 of 8 security questions, "
                    "a recovery code to print and the first PIN.", "Account · Security questions · Recovery code"],
        ["Sign in", "Email and password, every 3 or 4 days.", "Sign in · 4 days passed"],
        ["Forgot password", "Email, the 2 answers or the printed code, then a one-time link (and a 6-digit code) "
                            "by email.", "Email · Questions · Recovery code · Link sent"],
        ["Reset password", "The private page the link opens in the app: new password and new PIN, then sign "
                           "in again.", "New password and PIN · Done · Link expired"],
        ["PIN", "Every start and every lock; 5 wrong PINs and the password is needed.",
         "Enter PIN · Wrong PIN · Locked"],
        ["New PIN", "Every 30 days; the last 3 can't be used again.", "30 days passed · PIN used before · First PIN"],
        ["<b>The app</b>", "", ""],
        ["Sessions", "Session tabs, a big terminal and one dock panel (Telemetry, Info, Ports, History, Notes) "
                     "at the bottom, right, left or top.", "One state per dock side and tab (5)"],
        ["Files", f"This computer and the server side by side; select many; new folder, rename, delete; a short "
                  f"queue with disk, memory and network; {QH}.",
         f"Select · Rename · New folder · Delete · {QH}"],
        ["Servers", "Route and live load; when you logged in, for how long, when you disconnected, by day, week, "
                    "month or year; the server's notes.", "Week · Day · Month · Year"],
        ["Add server", "Address, optional VPN route with its own VPN login, SSH login, then a test.",
         "1 Address · 2 Route · 3 Login · 4 Test failed · 4 Test passed"],
        [VL, "VPN profiles, the servers using each with their own VPN login, and the logs of every VPN, SSH and "
             "file session.", "All logs · Errors only"],
        ["Connect via VPN", "What you see while a server behind a VPN opens: VPN login, code, then SSH.",
         "Code needed · Failed"],
        ["Quick connect", "Ctrl+P: find a server, a file or an action and open it.", "—"],
        [KP, "Every login with its last test; show a password with your PIN.", "Logins · Show password"],
        ["Settings", "Account and sign-in, PIN and lock, look and size, terminal, files and transfer rules, "
                     "connections, VPN tools, notes and data.", f"Account · PIN &amp; lock · Appearance · {FT}"],
    ]
    pt = table(["Page", "What it is for", "States in the mock-up"], pages, [88, 262, 145],
               extra=[("SPAN", (0, 1), (-1, 1)), ("SPAN", (0, 8), (-1, 8)),
                      ("BACKGROUND", (0, 1), (-1, 1), APP_F), ("BACKGROUND", (0, 8), (-1, 8), APP_F)])
    s += titled("Table 6 — The pages", pt, split=True)
    s.append(shot("sessions", "Figure 6 — Sessions: session tabs, a big terminal, and the dock panel at the "
                              "bottom showing Telemetry."))
    s.append(shot("files", "Figure 7 — Files: this computer and the server side by side; below them, the short "
                           "queue with disk, memory and network."))
    s.append(shot("files--queue", f"Figure 8 — Files › {QH}: running, paused and waiting transfers, and the "
                                  "searchable history with retry."))
    s.append(shot("servers", "Figure 9 — Servers: route, live load, usage by week (also day, month and year) "
                             "and the server's notes."))
    s.append(shot_pair("server-new--test-error", "keys",
                       f"Figure 10 — Left: Add server, test failed; the error points to the field to fix. "
                       f"Right: {KP}, every login with its last test."))
    s.append(shot_pair("signin", "pin", "Figure 11 — Left: sign in, every 3 or 4 days. Right: the PIN, at "
                                        "every start."))

    # ---- 7 efficiency
    s.append(CondPageBreak(250))
    s += H1("7. Efficiency and lightness")
    s += H2("<b>Efficiency</b>")
    s.append(bullets([
        "One connection per server for everything (Figure 5): one login, one VPN path, no new handshakes for "
        "each tab or transfer.",
        "Big files: many SFTP requests in flight. Many small files: one tar stream instead of thousands of "
        "round trips.",
        "A dropped transfer resumes from its .part file; nothing is sent twice.",
        "Telemetry reads a few small files every 2 s, and only while it is shown.",
        "The server list checks which servers answer in parallel, with 2 s timeouts.",
    ]))
    s += H2("<b>Lightness</b>")
    s.append(bullets([
        "No bundled browser: Wails uses the web view the system already has (WebKitGTK on Ubuntu, WebView2 on "
        "Windows).",
        "One program of roughly 15–20 MB; no background service; nothing runs when the app is closed.",
        "One SQLite file for data and settings; the settings sit in the vault, so a file edit can't switch "
        "the lock off.",
        "Targets: under 250 MB of the app's own memory with 5 sessions, even with every scrollback full, and "
        "under 2 s to start (decided 18 Dec). Measured in M2 and in every milestone after it.",
    ]))
    s += H2("<b>Measured in M2 (18 Dec): met</b>")
    s.append(bullets([
        "In the test container nothing else shares the libraries, so these are upper bounds. PSS counts each "
        "page shared with other programs only in part; “private” is what the app alone holds, close to the "
        "Memory column of GNOME's System Monitor.",
        "After the PIN, no sessions: <b>128 MB</b> private (215 MB PSS). Nearly all of it is the web engine: "
        "WebKitGTK and the graphics stack it always loads, even when nothing is drawn with the GPU.",
        "5 sessions, telemetry on: <b>163 MB</b> private (252 MB PSS).",
        "5 sessions with every scrollback full (5,000 lines of 140 characters each): <b>226 MB</b> "
        "private (315 MB PSS). The target is the private figure; PSS is still reported in every run.",
        "Start: the window is ready 0.2–0.32 s after it starts (target 2 s).",
        "Fixed on the way: the 64 MiB that Argon2id uses for each PIN stayed in memory for minutes (now "
        "handed back at once, 68 MB less); the scrollback default went from 10,000 to 5,000 lines (45 MB "
        "less when all five are full). Tried, no gain: JavaScript heap and JIT settings, fewer malloc arenas. "
        "Without the graphics stack the web engine doesn't start.",
        "Measured again in M3 (21 Dec), with Files, the transfer engine and the shared connections in the "
        "build: 127, 164 and 228 MB private (213, 252 and 317 MB PSS). Files added nothing measurable.",
    ]))

    # ---- 8 technology
    s.append(CondPageBreak(380))
    s += H1("8. Technology choices")
    tech = [
        ["Language", "Go 1.27", "One program for Ubuntu and Windows; mature SSH, SFTP and crypto libraries; "
                                "simple concurrency", "Python (hard to ship on Windows); Rust (slower to build alone)"],
        ["Window", "Wails v2 with the system web view (WebKitGTK 4.1, WebView2)",
         "The v2 mock-ups (HTML, CSS) become the screens; no bundled browser",
         "Electron (bundles a browser); GTK 4 (no Windows look, screens redrawn); Tauri (Rust)"],
        ["Terminal", "xterm.js", "The terminal inside VS Code; fast; full terminal support", "VTE (Linux only)"],
        ["SSH", tcode("golang.org/x/crypto/ssh"), "Same code on both systems; one connection with many channels; "
                                                  "host-key checks", "System OpenSSH with ControlMaster (not on "
                                                                     "Windows)"],
        ["File transfer", f"{tcode('github.com/pkg/sftp')}; tar for folders",
         "Many requests in flight; resume; every file action", "scp (no listing, no resume); sshfs (freezes "
                                                              "when the link drops)"],
        ["VPN", "NetworkManager over D-Bus (OpenVPN, Cisco); openfortivpn; on Windows OpenVPN 2.7 and openconnect",
         "The tools made for each VPN; no sudo in daily use", "Our own VPN code (never)"],
        ["Data", f"SQLite ({tcode('modernc.org/sqlite')}); the settings in its vault", "One file, transactions, "
                                                                                  "no server",
         "Loose JSON files (no transactions)"],
        ["Crypto", "Argon2id, AES-256-GCM, HKDF, HMAC-SHA-256 (Go standard library and x/crypto)",
         "Standard and reviewed", "Home-made schemes; “binary” encoding (hides nothing)"],
        ["Keyring", "Secret Service (GNOME Keyring) and Windows Credential Manager, through go-keyring",
         "Protected by your computer login", "A key file next to the vault"],
        ["Mail", "SMTP with STARTTLS or TLS through your own mail account", "No service of ours; works while "
                                                                            "you are signed out",
         "A cloud email service"],
    ]
    s += (titled("Table 7 — Technology choices",
                    table(["Part", "Choice", "Why", "Not chosen (and why)"], tech, [62, 140, 150, 143])))
    s += H2("<b>Why the technology changed from v0.1</b>")
    s.append(bullets([
        "Windows is now a goal. GTK 4, VTE and OpenSSH's ControlMaster don't carry over to Windows.",
        "The design was agreed as HTML and CSS mock-ups; Wails runs them as the real screens instead of "
        "redrawing them.",
        "The vault, PIN and lock are safer in one program that owns the SSH connections than when passwords "
        "are handed to separate ssh processes.",
    ]))

    # ---- 9 traceability
    s.append(CondPageBreak(200))
    s += H1("9. Traceability: how each requirement is met")
    s.append(bullets([
        "Every requirement from section 2, the part of the design that meets it, and the milestone that "
        "delivers it.",
        "Numbers in brackets point to sections, figures and tables in this document.",
    ]))
    rows = [[f"<b>{r[0]}</b>", f"{r[3]}<br/>{pri(r[1], 6.6)}", r[4], f"<b>{r[5]}</b>"] for r in REQS]
    s.append(CondPageBreak(150))
    s.append(Paragraph("Table 8 — Traceability matrix", tcaption_split))
    s.append(table(["ID", "Requirement", "How it is met", "Milestone"], rows, [30, 168, 239, 58],
                   extra=[("ALIGN", (3, 1), (3, -1), "CENTER")]))

    # ---- 10 milestones
    s.append(CondPageBreak(250))
    s += H1("10. Milestones")
    s.append(bullets([
        "Each milestone ends with something usable. The command line (M1) is already safe to use: it asks for "
        "the PIN and keeps everything in the vault.",
        "“Covers” is generated from the requirement list; “Done when” is the test that closes the milestone.",
        ("<b>Where it stands, 21 Dec:</b>", [
            f"M1 is built: {tcode('rconnect')} with the vault, account, PIN, sign-in, server profiles, OpenVPN "
            "through NetworkManager, usage records and masked, encrypted logs. Unit tests pass, and 26 end-to-end "
            "checks pass in a real terminal against a private SSH server: the PIN and sign-in rules, a hand edit "
            "caught, a silent drop noticed within a minute.",
            "Not yet tested: a real VPN login. That needs your .ovpn files and logins, and closes M1.",
            "M2 is built: the window with sign-up, sign-in, the PIN and lock screens, the reset by email, "
            "session tabs with the dock panel (Telemetry, Info, History), the Servers page, Settings, the "
            "status bar, auto-lock, and light and dark themes. An end-to-end test drives the real window in a "
            "container with its own keyring, SSH server and mail server: all 93 checks pass, "
            "among them 3 resets by email end to end, each with a new PIN, and memory (section 7).",
            "Not yet tested in M2: a reset email through your own mail account. Set it up in Settings › "
            "Account; then try a reset.",
            f"M3 so far: Files (two panes, select many, new folder, rename, delete, drag and drop, {QH}, the "
            "disk, memory and network cards) and Add server (address, route, login, a real test; Save only after "
            "it passes; edit and remove). Tabs, Files and transfers share one SSH connection per server. The "
            "window test adds a wrong port, a wrong user, a 96 MB file and a 2,000-file folder both ways with "
            "SHA-256, pause, cancel, retry and the Trash: all 146 checks pass.",
            f"M4 is built: keep-alive (15, 30 or 60 s) and reconnecting by itself, the VPN first; a tab keeps "
            "its scrollback and starts a new shell under a line; transfers wait out a drop and go on from the "
            f".part file; the {VL} page (each VPN with the servers that use it; the log with filters, search, "
            f"raw output and a fix that opens the field); the {KP} page (every login with its last test; a saved "
            "password shown for 30 s after the PIN, the clipboard cleared after 30 s; ED25519 keys made, "
            "imported and installed on a server; changed host keys flagged and trusted only with the PIN). The "
            "window test cuts the link with a proxy mid-transfer and mid-session: the 96 MB upload goes on and "
            "finishes with no byte sent twice, and the tab comes back by itself.",
            "M5 is built: the usage chart on the Servers page (day, week, month and year, arrows to earlier "
            "periods, a table view, totals against the period before); one formatted note per server in the "
            "vault, the same note in the dock's Notes tab, versions you can preview and restore, and Delete note "
            "with the PIN. The window test seeds a week of sessions and checks the bars and totals, writes the "
            "note in both views, restores an old version, and finds it again after the restarts and the "
            "password resets. All 220 checks pass.",
            "M6 is built: a jump host (one hop through another saved server); port forwards on the Servers page "
            "and in the dock's Ports tab, with Find (the programs listening on the server) and Open, which opens "
            "Jupyter in the browser with its token; a start folder and a command after login; Files following "
            "the terminal's folder; a server file edited in your own editor, each save sent back; usage as CSV, "
            "notes as Markdown, and an encrypted back-up that restores on a new computer. The window test opens "
            "a Jupyter-like server through a forward with one click, logs in through a jump host, edits a file "
            "on both sides at once, and makes and restores a back-up. All 260 checks pass.",
            "M7 is built, and tested under Wine: Remote Connect.exe (WebView2) and rconnect.exe, with their "
            "icon and manifest, and an installer that adds OpenVPN 2.7.10 (its service and drivers, not OpenVPN "
            "GUI) and puts rconnect on PATH; Credential Manager for the keyring; a private data folder; the "
            "Recycle Bin; the lock when Windows locks or sleeps; one window per data folder; reset links; "
            "OpenVPN through its Interactive Service. Under Wine all unit tests pass and rconnect.exe passes its "
            "end-to-end test (23 checks), and the installer installs and uninstalls. Still to do: the window and a "
            "real VPN on Windows 11.",
            "M8 is built: the Remote display card on a server's page, and Display there and on the session bar; "
            "a tunnel inside the SSH connection, a check that the desktop answers, and Remmina or Remote Desktop "
            "Connection (TigerVNC or TightVNC for VNC). The window test sets up a display, opens it in a "
            "stand-in Remmina that reaches a stand-in desktop on the server through the tunnel, checks that its "
            "file has no password and is private, names a desktop that isn't on, and closes the tunnel when the "
            "viewer goes and when the app locks. All 286 checks pass. Still to do: a real GNOME desktop, and "
            "Remote Desktop Connection on Windows 11.",
            "M9 is built: the three routes, the IPs kept with a server, the Office or Away question in the "
            "window and in rconnect. Then the whole app was reviewed (connections, VPNs, files and transfers, "
            "security, the window and the installer) and every confirmed finding fixed, among them: one start "
            "of a VPN profile at a time, and a VPN stopped after its last session only when nothing is "
            "starting it; hidden, unique part files for transfers; a slower PIN hash (Argon2id, 256 MiB); a "
            "24-hour pause after 10 wrong email codes; a PIN change at most once a day; sign-up that keeps "
            "this computer's key; and on Windows, an OpenVPN service that belongs to another program "
            "(Sophos Connect, OpenVPN Connect, WatchGuard) is named instead of waited on.",
            "Still to come in M3: Cisco and Fortinet (their tools need installing with sudo), the switch prompt "
            "and code prompts with a real VPN, and the 2 GB and 20,000-file copy through each VPN type.",
            "Still open in M0: the Cisco and Fortinet tools, the Fortinet helper and its polkit rule, and one real "
            "login per VPN type.",
        ]),
    ]))
    ms = [
        ["M0", "Setup and spikes (no app code)",
         "Install Go, Wails, the web view's -dev package and the Cisco and Fortinet tools; import the VPN profiles "
         "with split tunnels; the Fortinet helper and its polkit rule. Spikes: a Wails window running xterm.js; "
         "each VPN type with a real login and code.",
         "Each VPN connects from the command line with its own login, lab traffic stays direct, and a Wails test "
         "window shows a live shell."],
        ["M1", "Core and command line",
         f"Vault, account, PIN and sign-in; profiles; OpenVPN control; connections; usage records; masked logs; "
         f"{tcode('rconnect')}.",
         f"{tcode('rconnect aws-prod')} asks for the PIN, starts the VPN with that server's login and opens "
         "SSH; editing the data file by hand is caught."],
        ["M2", "Window and sessions",
         "Lock screens and the reset email; session tabs with the dock panel; server list; status bar; auto-lock; "
         "light and dark.",
         "A day's work is done in the window; 5 sessions stay under 250 MB; a reset by email works end to end."],
        ["M3", "Files and every VPN",
         f"Files with {QH} and the transfer rules; Add server with its test; Cisco and Fortinet; the switch "
         "prompt; code prompts.",
         "A 2 GB file and a 20,000-file folder copy through each VPN type, with the SHA-256 check passing."],
        ["M4", "Reliability, logs and keys",
         f"Keep-alive and reconnect; resume after drops; the {VL} page; the {KP} page.",
         "Pulling the VPN mid-transfer pauses it, and it resumes by itself; every failure names its step and a "
         "fix."],
        ["M5", "Usage and notes", "Usage charts; notes with formatting and versions; notes in the dock.",
         "A week of use shows in the charts; a note survives updates and comes back from an old version."],
        ["M6", "Extras", "Jump hosts, port forwards, editing remote files, Files following the terminal, exports "
                         "and back-up.",
         "Jupyter on a lab server opens in the browser with one click."],
        ["M7", "Windows", "Windows build; OpenVPN shipped with it (openconnect comes with Cisco and Fortinet); Credential Manager; installer.",
         "The same servers work on Windows 11 with the same sign-in, PIN and vault rules."],
        ["M8", "Remote display", "A server's desktop, RDP or VNC, in this computer's viewer through its SSH "
                                 "connection; closes when the app locks.",
         "A lab server's GNOME desktop opens from its page, asks for its password, and closes when the app "
         "locks."],
        ["M9", "Office or away", "Per-server route (No VPN, Always VPN, Office or VPN); the IP for a name "
                                 "and through the VPN kept with the server; the question in the window and "
                                 "rconnect.",
         "A hosts-file-only server opens from the office without the VPN and from home through it, with the "
         "same saved host key."],
    ]
    msrows = [[f"<b>{m}</b><br/>{name}", what, covers(m), done] for m, name, what, done in ms]
    s += (titled("Table 9 — Milestones",
                 table(["Milestone", "Delivers", "Covers", "Done when"], msrows, [80, 175, 80, 160]), split=True))

    # ---- 11 risks
    s.append(CondPageBreak(250))
    s += H1("11. Risks and how they are handled")
    risks = [
        ["No Fortinet plugin for NetworkManager in Ubuntu 26.04", "Fortinet can't use the NetworkManager path",
         "openfortivpn 1.24 started by a small root-owned helper; one polkit rule allows only that helper; the "
         "password goes over a pipe. Tried in M0."],
        ["Fortinet on Windows through openconnect", "Some FortiGate set-ups (FortiToken push, SAML) may fail",
         "Tried with the real server in M0. Fallback: FortiClient starts the VPN and the app waits for the route."],
        ["Cisco sign-in uses SAML or Duo", "A password form is not enough",
         "openconnect's browser sign-in and Duo prompts; tried in M0."],
        ["Several servers share one VPN profile with different logins", "Only one login can be up at a time",
         "Ask before switching; transfers on the old login pause and resume (V4)."],
        ["Forgotten password and answers", "The answers can't start a reset",
         "The printed recovery code stands in for them (A9). Keep it on paper, away from the computer."],
        ["Answers guessed, or the printed code lost or seen", "With your email and this computer, someone could reset",
         "3 tries, then a 30-minute pause. Give long answers that can't be found online. Lost or seen code: "
         "print a new one, and the old one stops working."],
        ["Device secret lost (keyring reset, new computer)", "The vault can't be opened",
         "Encrypted back-up file opened with its own password (U6); make one after big changes."],
        ["WebKitGTK memory or rendering on Wayland", "Heavier or slower than the targets",
         "Measured in M2 (section 7): 163 MB of its own with 5 sessions, 226 MB with every "
         "scrollback full; it starts in about 0.2 s."],
        ["Windows needs admin rights for VPN drivers and routes", "The first install asks for admin",
         "The installer adds OpenVPN's drivers and Interactive Service once, and adds you to its "
         "\u201cOpenVPN Administrators\u201d group; daily use needs no admin (decided 24 Dec)."],
        ["Wine is not Windows", "Something passes under Wine and fails on Windows",
         "Wine runs the unit tests and rconnect.exe's end-to-end test here; the window (WebView2), access "
         "lists and real VPNs are tried on Windows 11 before M7 is closed."],
        ["Your mail account refuses SMTP sign-in", "The reset email can't be sent",
         "Test email in Settings; use an app password from your mail provider."],
        ["You lose access to your email", "Reset links can't reach you",
         "Change the email in Settings while signed in; keep it current."],
    ]
    risks += [
        ["The viewer's window is not the app's", "The lock can't cover the desktop",
         "Locking, signing out or quitting closes the tunnel, and the desktop with it (decided 26 Dec)."],
        ["Work in the viewer doesn't count as activity", "The idle lock can close a desktop in use",
         "Choose up to 30 minutes in Settings › Security; the desktop opens again with Display."],
        ["The desktop's port is open to the network", "Someone could reach it without SSH",
         "Block it on the server (ufw, or Windows Firewall); the tunnel still reaches it from inside."],
        ["Office chosen while away (or the reverse)", "The server isn't reached, or a VPN starts for nothing",
         "The failure says to open it again and choose Away; a failed try forgets the answer (M9)."],
        ["Another program owns the OpenVPN service on Windows", "The VPN step would wait for ever",
         "The step names the program (Sophos Connect and others) and stops in time; the installer adds OpenVPN "
         "only when the service is its own or missing."],
    ]
    s += (titled("Table 10 — Risks", table(["Risk", "Effect", "How it is handled"], risks, [150, 125, 220])))

    # ---- 12 setup
    s.append(CondPageBreak(300))
    s += H1("12. One-time setup before coding (M0)")
    s.append(bullets([
        "Build tools first, then the VPN tools that are not installed yet.",
        "The OpenVPN profile is imported once into NetworkManager, with a split tunnel.",
        "Fortinet needs one polkit rule, which allows only the app's helper.",
    ]))
    s.append(XPreformatted(escape(
        "# Build tools (done 17 Dec, without sudo)\n"
        "#   Go 1.27.5 from go.dev in ~/.local/go, linked from ~/.local/bin; Wails CLI 2.17.3 in ~/go/bin\n"
        "# The window needs the GTK and WebKit -dev packages, either here:\n"
        "sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev\n"
        "# or in a container instead (no sudo; a 1.3 GB image):\n"
        "docker build -t remote-connect-builder:26.04 ~/remote-connect/app/tools/builder\n"
        "\n"
        "# VPN tools that are not installed yet\n"
        "sudo apt install network-manager-openconnect-gnome openfortivpn\n"
        "\n"
        "# OpenVPN: import once; keep lab and internet traffic off the VPN\n"
        "nmcli connection import type openvpn file ~/vpn/corp.ovpn    # makes \"corp\"\n"
        "nmcli connection modify corp ipv4.never-default yes ipv6.never-default yes\n"
        "nmcli connection up corp --ask                               # test once: no sudo"), codestyle))
    s.append(KeepTogether(XPreformatted(escape(
        "// /etc/polkit-1/rules.d/50-remote-connect.rules   (the Fortinet helper only)\n"
        "polkit.addRule(function (action, subject) {\n"
        "  if (action.id == \"org.freedesktop.policykit.exec\" &&\n"
        "      action.lookup(\"program\") == \"/usr/local/libexec/rc-fortivpn\" &&\n"
        "      subject.user == \"you\" && subject.local && subject.active) {   // your login name\n"
        "    return polkit.Result.YES;\n"
        "  }\n"
        "});"), codestyle)))
    s.append(KeepTogether(XPreformatted(escape(
        "# Build and test\n"
        "cd ~/remote-connect/app\n"
        "go build -o build/bin/rconnect ./cmd/rconnect   # the command line\n"
        "tools/build-gui.sh                              # the window, in the container\n"
        "go test ./internal/...                          # unit tests\n"
        "tools/gui-smoke.sh                              # the window, driven in the container\n"
        "# With the -dev packages here (Ubuntu 26.04 has WebKitGTK 4.1, not 4.0):\n"
        "go build -tags desktop,production,webkit2_41 -o build/bin/remote-connect ./gui"), codestyle)))

    # ---- 13 decisions
    s.append(CondPageBreak(300))
    s += H1("13. Decisions and open questions")
    s += H2("<b>Decided by you</b>")
    s.append(bullets([
        "<b>17 Dec:</b> Go, Wails and xterm.js instead of GTK, VTE and Python (section 8), because of Windows. "
        "Building has started (section 10).",
        "<b>17 Dec:</b> a forgotten password keeps saved logins and notes. A recovery key (Wrap C) opens with "
        "your 2 answers and this computer's keyring, and a recovery code printed at sign-up can be used instead "
        "of the answers (Wrap D). Details below.",
        f"<b>17 Dec:</b> the Transfers page is folded into Files as <b>{QH}</b>. Its rules moved to Settings › "
        f"{FT}. Reason: it did the same job as Files; now transfers live in one place and nothing is repeated.",
        "Ubuntu first, then Windows (M7).",
        "Three VPN types, and each server keeps its own VPN login.",
        "Sign-in every 3 or 4 days; the PIN at every start; a new PIN every 30 days, not one of the last 3; "
        "reset by an email link.",
        "<b>18 Dec:</b> the 250 MB memory target counts the app's own memory (what GNOME's System Monitor "
        "shows), with 5 sessions and every scrollback full. PSS is still reported. Met: 226 MB (section 7).",
        "<b>18 Dec:</b> the email reset also sets a new PIN, chosen on the reset page (not one of the last 3). "
        "So a forgotten PIN can be replaced: the link, with your answers or printed code, is a stronger proof "
        "than the PIN itself.",
    ]))
    s += H2("<b>Proposed, not yet confirmed: say if you disagree</b>")
    s.append(bullets([
        "A 6-digit PIN with 5 tries; reset links valid for 15 minutes; logs kept 30 days.",
        "Until the -dev package is installed, the window is built in a container (section 12).",
        "<b>M2, 17 Dec:</b> no reset without a mail account. The reset always ends with the emailed link (or "
        "its 6-digit code); the mail account is set up in Settings while you are signed in, with your password.",
        "<b>M2:</b> one window per data folder. A reset link opened while the app runs goes to the open "
        "window, which comes to the front.",
        "<b>M2:</b> the settings (lock time, theme, terminal, panel) are kept in the vault, sealed like the "
        "rest; the window remembers only its last theme outside it, so the lock screen has the right colours.",
        "<b>M2:</b> 5,000 lines of scrollback per session by default (1,000 to 100,000 in Settings). The "
        "terminal keeps every line at full width: a full 5,000 lines take about 9 MB per session at 140 "
        "columns, and Settings shows the cost.",
        "<b>M4, 23 Dec:</b> a dropped tab tries again after 0, 2, 5, 10, 20 and 30 s, then every 30 s, for "
        "5 minutes; then it stops and names the step that failed. <i>Give up after</i> (10, 20 or 40 s) is how "
        "long one try may take to answer and log in. A reconnect that would need you (a code, a new host key) "
        "never answers by itself: it waits and says so.",
        "<b>M4:</b> after a reconnect the tab starts a new shell under a dim line; the old shell's programs "
        "ended with the drop (keeping them running needs tmux or screen on the server).",
        "<b>M4:</b> each login's last test (works, fails, not tested) is recorded from every connect, in the "
        "vault. SSH keys made or imported in the app are kept in the vault, sealed like passwords; a key file "
        "stays where it is and only its path is saved.",
        "<b>M4:</b> trusting a changed host key needs the PIN, and replaces only that server's line in "
        "known_hosts. Until then the app doesn't log in to it.",
        "<b>M5, 23 Dec:</b> typing keeps a version at most once a minute. A change made in the other view "
        "(page or dock) keeps the text it replaces as a version too, and so does a restore. Versions are never "
        "pruned.",
        "<b>M5:</b> deleting a note asks first and then for the PIN, and takes its versions with it. Removing "
        "a server keeps its note.",
        "<b>M5:</b> the chart shows connected time. A session still open counts up to now; one the app never "
        "closed (a crash) counts as its time in use, at least a minute. <i>Added</i> is the earlier of the "
        "day the server was saved and its first session.",
        "<b>M6, 23 Dec:</b> a jump host is one hop: the jump host can't have one itself. A server others go "
        "through can't be removed until they change it. The target's VPN starts first; the jump host opens "
        "over its own shared connection, and the target's host key and login are checked as usual.",
        "<b>M6:</b> port forwards listen on 127.0.0.1 only, on a local port from 1024 up. A running forward "
        "keeps its server's connection open, and comes back after a drop. Open reads Jupyter's runtime files "
        "on the server for its token; the token is never logged.",
        "<b>M6:</b> Files follows the terminal by finding the tab's shell on the server (a marker in its "
        "environment) and reading its folder; a terminal's own folder message (OSC 7) is the fallback. The "
        "start folder and the command after login are typed into the new shell, with a leading space so they "
        "stay out of its history.",
        "<b>M6:</b> a file edited in your editor is a copy in the data folder, sent on each save. If the "
        "server's copy changed too, you choose; a copy with unsent changes is never deleted by itself, also "
        "across restarts.",
        "<b>M6:</b> exporting notes and making or restoring a back-up need the PIN. The back-up has its own "
        "password (the account password rules, typed twice): Argon2id, AES-256-GCM, and its header checked "
        "too. It holds servers, VPN profiles, keys, notes with their versions, usage and known host keys, "
        "but not the account. Restoring replaces nothing: a note already here keeps its text and gets the "
        "back-up's as a version; a name already used gets \u201c(2)\u201d; VPN connections are imported again.",
        "<b>M7, 24 Dec:</b> on Windows, OpenVPN runs through its Interactive Service: the app writes the "
        "profile to a private file, the service starts openvpn.exe with it, the file is deleted once read, "
        "and the login and any code go over the management interface, never on a command line or in a file. "
        "The VPN stops when the app lets go of it. The installer adds you to \u201cOpenVPN Administrators\u201d, "
        "which the service asks for when the profile isn't in its own folder.",
        "<b>M7:</b> an imported .ovpn file is kept whole in the vault, the files it names inside it and scripts "
        "left out, on Ubuntu too. So a back-up takes VPN profiles to the other system: Windows starts them from "
        "that copy, and Ubuntu adds them to NetworkManager the first time a server uses one. Cisco and "
        "Fortinet on Windows (openconnect) come with them on Ubuntu.",
        "<b>M7:</b> the data folder is private on Windows too: an access list with only you and SYSTEM. "
        "WebView2 keeps its files there. Windows locking (Win+L, the lock screen) or going to sleep locks the "
        "app. Reset links are registered for your Windows user only; a second start hands its link only to a "
        "window that is yours.",
        "<b>M7:</b> deleting on this computer goes to the Recycle Bin, and never deletes: a drive without one "
        "leaves the file where it is. A server file whose name Windows can't keep (\u201c:\u201d, \u201c?\u201d, "
        "\u201c\\\u201d …) arrives with look-alike characters. Uninstalling keeps your data and OpenVPN.",
        "<b>M8, 26 Dec:</b> remote display is in scope for a few servers, through the SSH tunnel and this "
        "computer's own viewer, not a viewer built into the app: the system's viewer is trusted, complete "
        "(sound, clipboard, monitors), and keeps the desktop's code out of the app. RDP is the default (GNOME, "
        "xrdp and Windows all have it); VNC is there for older servers.",
        "<b>M8:</b> the desktop's password is never saved by the app; the viewer asks for it. Remote Desktop "
        "Connection may offer to remember it in Windows: that is your choice there. The tunnel listens only "
        "on 127.0.0.1; another person signed in to this computer could reach it while it is open, but still "
        "needs the desktop's password.",
        "<b>M8:</b> the idle lock counts only what you do in the app's own window: working in the viewer for "
        "longer than Settings › Security › Lock after closes the desktop. Choose up to 30 minutes for long "
        "desktop work.",
        "<b>M9, 27 Dec:</b> for the 2 office servers the route is asked each time (Office or Away), not "
        "guessed from the network: a wrong guess would either skip a VPN that is needed or start one that "
        "isn't. The 3 servers in other states and countries are Always VPN. The hosts-file entry lives inside "
        "the app, so the system file stays as it is.",
        "<b>M9:</b> a program already running as you can read the keyring, and with the data file could try "
        "PINs without the 5-try limit. Each try now costs about half a second and 256 MiB (Argon2id), so this "
        "takes days or weeks; keep the computer locked and run only programs you trust. The account that "
        "sends reset links should be able only to send.",
    ]))
    s += H2("<b>How saved logins survive a forgotten password (decided 17 Dec)</b>", need=260)
    s.append(P("Without your password, Wrap A can't open the vault key any more. These were the two designs; "
               "you chose (a), with a printed code as well:"))
    opts = [
        ["<b>(a) Recovery key</b><br/>chosen, with a printed code",
         "A third locked copy of the vault key (Wrap C, Figure 4), opened by your 2 security answers with this "
         "computer's keyring; a fourth (Wrap D) opens with the printed code instead. After the email link, the "
         "vault opens and is locked again with the new password. If the app was closed in between, the reset "
         "page asks for the answers or the code again.",
         "Saved logins and notes survive; the reset stays on this computer; the code helps when the answers "
         "are forgotten too.",
         "Answers are weaker than a password: someone with your computer account, your email and your answers "
         "could reset. Give long answers; keep the code on paper."],
        ["<b>(b) Wipe on reset</b><br/>not chosen",
         "The vault key is locked only by your password and PIN. A reset makes a new, empty vault.",
         "Strongest for saved logins.",
         "Every server and VPN password must be typed again. Notes would be lost, or kept outside the vault "
         "with weaker protection; this conflicts with “no note is deleted by itself”."],
    ]
    s += (titled("Table 11 — Vault recovery: the options considered",
                    table(["Option", "What happens on reset", "Good", "Bad"], opts, [80, 185, 95, 135])))
    s.append(panel([P("<b>Decision: option (a), plus a printed recovery code</b>",
                      ParagraphStyle("r", parent=body, textColor=DEC_S, spaceAfter=2)),
                    bullets([
                        "Notes live in the same vault and must never be lost; (b) can't promise that.",
                        "A reset needs the email link and this computer, plus your 2 answers or the printed code.",
                        "The code is random (120 bits), so it is far stronger than answers. It is shown once at "
                        "sign-up and never stored; Settings prints a new one, and the old one stops working at once.",
                        "In the mock-ups: Sign up › Recovery code, Forgot password › Recovery code, and "
                        "Settings › Account › Print a new code.",
                    ])], fill=DEC_F, stroke=DEC_S))
    s.append(Spacer(1, 6))
    s += H2("<b>To confirm with the real servers</b>")
    s.append(bullets([
        "Fortinet: FortiToken codes or push? Cisco: SAML or Duo? (M0 spikes)",
        "Do the lab servers allow key login, so that their passwords can be retired?",
        "Roughly how many servers? This decides how much search and groups matter.",
        "Which mail account sends the reset links? It needs SMTP sign-in, often with an app password.",
    ]))
    return s


def main():
    doc = BaseDocTemplate(OUT, pagesize=A4, leftMargin=50, rightMargin=50, topMargin=56, bottomMargin=50,
                          title=f"{TITLE} — Requirements and how they will be met",
                          author="Remote Connect project", subject="Requirements and solution plan, v0.12")
    frame = Frame(50, 50, A4[0] - 100, A4[1] - 106, leftPadding=0, rightPadding=0, topPadding=0,
                  bottomPadding=0, id="main")
    doc.addPageTemplates([PageTemplate(id="page", frames=[frame])])
    doc.build(build(), canvasmaker=NumberedCanvas)
    print(OUT)


if __name__ == "__main__":
    main()
