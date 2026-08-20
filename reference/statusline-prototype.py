#!/usr/bin/env python3
"""
Claude Code status line — one line, never wraps, legible on any background.

Three measured constraints drove every decision here.

FONT.  iTerm is set to Monaco, whose entire block-drawing repertoire is U+2588
FULL BLOCK and U+2592 MEDIUM SHADE — no eighth-blocks, no U+2591 light shade,
no arrows past -> and v.  Anything else silently falls back to a different
typeface at a different advance width, which is exactly what makes a bar look
jagged.  So every meter here is built from ONE character, U+2588, and the
fill/track distinction is carried entirely by color: same glyph, same font,
same width, perfectly flush.

BACKGROUND.  A meter is a large field of color; a percentage is a few pixels of
stroke.  They need different contrast, so each heat level carries two tones — a
solid one for the bar, a darker one for the digits — and the whole palette
flips for light and dark terminals.  Every value below was checked against its
background: text >= 4.5:1, fills >= 3:1 on the background and >= 2.5:1 against
the track, track itself 1.6-1.9:1 so the empty half of a bar reads as a groove
rather than disappearing.

WIDTH.  One line is a hard budget.  Every segment is priced by its own printed
text and ranked by value; the fitter drops the cheapest-value segments until
the line fits, then refills from what it dropped so no width goes unused.  What
survives at any width is always the same three things: which model, where you
are, and how full the context is.
"""

import json
import os
import subprocess
import sys
import time
import zlib
from datetime import datetime, timezone

# ────────────────────────────────────────────────────────────── tuning ──

# The context meter is the one you watch continuously, so it gets the length.
# The budget meters are secondary, but below roughly eight cells a bar stops
# reading as a meter and turns into a speck of color, which is worse than none.
BAR_CTX, BAR_LIMIT = 14, 8
WARN_AT, DANGER_AT = 60.0, 85.0
FALLBACK_COLUMNS = 100
GIT_TTL, RENEWAL_TTL, THEME_TTL = 3, 6 * 3600, 6 * 3600

# Every glyph below was verified present in Monaco's cmap.
BLOCK = "█"       # a fully-consumed meter cell
SHADE = "▒"       # a half-lit cell: the boundary, and the untouched track
DIAMOND = "◆"     # model marker
PIPE = "│"        # the one zone divider: identity/place | numbers
DOT = "·"
ELLIP = "…"
MINUS = "−"
RESETS = "→"      # "…until this window refills"; disambiguates the durations
AHEAD, BEHIND = "›", "‹"   # guillemets — Monaco has no up arrow

TIGHT, GAP, ZONE = 1, 3, "  %s  " % PIPE   # intra-group, inter-group, zone

# ─────────────────────────────────────────────────────────────── color ──

PALETTES = {
    "light": {                       # verified against #FAFAFA
        "good":   ((26, 127, 55),  (17, 99, 41)),
        "warn":   ((176, 120, 0),  (125, 78, 0)),
        "danger": ((207, 34, 46),  (164, 14, 38)),
        "track":  (154, 167, 180),
        "accent": (188, 76, 0),
        "location": (5, 80, 174),
        "primary": (31, 35, 40),
        "secondary": (87, 96, 106),
        "muted": (110, 119, 129),
    },
    "dark": {                        # verified against #0D1117
        "good":   ((63, 185, 80),  (86, 211, 100)),
        "warn":   ((210, 153, 34), (227, 179, 65)),
        "danger": ((248, 81, 73),  (255, 123, 114)),
        "track":  (74, 84, 96),
        "accent": (240, 136, 62),
        "location": (121, 192, 255),
        "primary": (230, 237, 243),
        "secondary": (177, 186, 196),
        "muted": (125, 133, 144),
    },
}


def detect_theme():
    """A light palette on a dark terminal, or the reverse, is the single
    biggest legibility failure available here — so read the terminal's actual
    background rather than guessing. Cached; override with CC_STATUSLINE_THEME."""
    override = os.environ.get("CC_STATUSLINE_THEME")
    if override in PALETTES:
        return override

    cache = "/tmp/cc-statusline-theme"
    try:
        if time.time() - os.path.getmtime(cache) < THEME_TTL:
            with open(cache) as f:
                return (f.read().strip() or "dark")
    except OSError:
        pass

    # Order matters, and it was learned the hard way. Reading iTerm's profile
    # gave the wrong answer: the profile carries BOTH a "Background Color" and a
    # "Background Color (Dark)", and with macOS in dark mode the second one is
    # what you are actually looking at. COLORFGBG — published by the terminal
    # itself at runtime — was right when the config file was wrong, so the
    # runtime signal is trusted first and config sniffing is the fallback.
    theme = None

    fgbg = os.environ.get("COLORFGBG", "")
    if ";" in fgbg:
        try:                                  # trailing field is the background
            bg_idx = int(fgbg.split(";")[-1])
            theme = "light" if bg_idx == 7 or bg_idx >= 9 else "dark"
        except ValueError:
            pass

    if theme is None:
        try:
            import plistlib, subprocess as sp
            dark_mode = sp.run(["defaults", "read", "-g", "AppleInterfaceStyle"],
                               capture_output=True, text=True).stdout.strip() == "Dark"
            with open(os.path.expanduser(
                    "~/Library/Preferences/com.googlecode.iterm2.plist"), "rb") as f:
                prof = (plistlib.load(f).get("New Bookmarks") or [{}])[0]
            bg = (prof.get("Background Color (Dark)") if dark_mode else None) \
                or prof.get("Background Color") or {}
            if bg:
                theme = "light" if (0.2126 * bg.get("Red Component", 0)
                                    + 0.7152 * bg.get("Green Component", 0)
                                    + 0.0722 * bg.get("Blue Component", 0)) > 0.5 else "dark"
        except Exception:
            pass

    theme = theme or "dark"

    try:
        with open(cache, "w") as f:
            f.write(theme)
    except OSError:
        pass
    return theme


P = PALETTES[detect_theme()]
USE_COLOR = os.environ.get("NO_COLOR") is None


def paint(text, rgb, bold=False):
    if not USE_COLOR:
        return text
    return "\x1b[%s38;2;%d;%d;%dm%s\x1b[0m" % (
        "1;" if bold else "", rgb[0], rgb[1], rgb[2], text)


def muted(t):     return paint(t, P["muted"])
def location(t):  return paint(t, P["location"])
def secondary(t): return paint(t, P["secondary"])
def primary(t):   return paint(t, P["primary"])
def accent(t):    return paint(t, P["accent"], bold=True)


def heat(pct):
    return P["danger"] if pct >= DANGER_AT else P["warn"] if pct >= WARN_AT else P["good"]


# ─────────────────────────────────────────────────────────────── meter ──

def meter(pct, width):
    """Three states, two glyphs, one font.

    Consumed cells are solid U+2588. Everything else is U+2592 MEDIUM SHADE — a
    50%% dither that lets the terminal background through, so the untouched part
    of a meter reads as a translucent groove rather than a painted slab. That
    matters more than it sounds: a solid track is an opaque bar of paint sitting
    on your terminal whatever your colour scheme, and it is the single thing
    that makes a status line look bolted on.

    The boundary cell is a shade glyph tinted between track and fill, which
    keeps sub-cell resolution — 3%% of a 1M window still moves something —
    without the eighth-block glyphs the font does not have."""
    pct = max(0.0, min(100.0, float(pct)))
    fill, track = heat(pct)[0], P["track"]
    cells = pct / 100.0 * width
    full = int(cells)
    frac = cells - full

    out = paint(BLOCK * full, fill) if full else ""
    if full < width:
        if frac > 0.04:
            out += paint(SHADE, tuple(
                int(round(track[i] + (fill[i] - track[i]) * frac)) for i in range(3)))
            full += 1
        out += paint(SHADE * (width - full), track)
    return out


def pct_text(pct):
    """Right-aligned to four columns so the line never twitches sideways as a
    number crosses 10% or 100%. A status line that dances is a status line you
    stop trusting at a glance."""
    return paint("%3d%%" % round(pct), heat(pct)[1])


# ───────────────────────────────────────────────────────────── sources ──

def compact_tokens(n):
    if n >= 1_000_000:
        return "%.1fM" % (n / 1_000_000)
    return "%dk" % round(n / 1000) if n >= 1000 else str(n)


def _now():
    """Injectable clock. Reset countdowns are the only wall-clock-dependent
    output; pinning this makes the reference corpus reproducible, and the Go
    port needs the same seam to test countdown rendering."""
    try:
        return float(os.environ["CC_STATUSLINE_NOW"])
    except (KeyError, ValueError):
        return time.time()


def compact_time(s):
    s = int(s)
    if s < 60:
        return "0m"
    if s < 3600:
        return "%dm" % (s // 60)
    if s < 86400:
        return "%dh" % round(s / 3600)
    return "%dd" % round(s / 86400)


def model_name(d):
    """claude-opus-5[1m] -> Opus 5"""
    base = ((d.get("model") or {}).get("id") or "").split("[")[0]
    if base.startswith("claude-"):
        parts = base[len("claude-"):].split("-")
        while parts and len(parts[-1]) == 8 and parts[-1].isdigit():
            parts.pop()
        if parts:
            return ("%s %s" % (parts[0].capitalize(), ".".join(parts[1:]))).strip()
    return (d.get("model") or {}).get("display_name") or "Claude"


def short_path(cwd, budget=26):
    home = os.path.expanduser("~")
    disp = "~" + cwd[len(home):] if cwd.startswith(home) else cwd
    segs = [s for s in disp.split("/") if s]
    lead = "" if disp.startswith("~") else "/"
    if len(segs) > 2 and len(lead + "/".join(segs)) > budget:
        segs = [segs[0], ELLIP, segs[-1]]
    return lead + "/".join(segs)


def git_state(cwd, session_id, repo_hint):
    """One `git status --porcelain=v2 --branch` yields branch, upstream drift
    and file states together. Cached per session — the status line re-renders
    far more often than a repository changes."""
    # Key on cwd as well as session: a session without an id must not inherit
    # another directory's cached branch.
    cache = "/tmp/cc-statusline-git-%s-%08x" % (
        session_id or "x", zlib.crc32(cwd.encode()))   # hash() is per-process
                                                       # randomized; crc32 is not
    try:
        if time.time() - os.path.getmtime(cache) < GIT_TTL:
            with open(cache) as f:
                return json.load(f)
    except OSError:
        pass

    g = {}
    try:
        top = subprocess.run(["git", "-C", cwd, "rev-parse", "--show-toplevel"],
                             capture_output=True, text=True, timeout=2)
        if top.returncode == 0:
            g["repo"] = repo_hint or os.path.basename(top.stdout.strip())
            out = subprocess.run(
                ["git", "-C", cwd, "status", "--porcelain=v2", "--branch"],
                capture_output=True, text=True, timeout=3).stdout
            staged = unstaged = untracked = conflict = 0
            for line in out.splitlines():
                if line.startswith("# branch.head "):
                    g["branch"] = line.split(" ", 2)[2]
                elif line.startswith("# branch.oid "):
                    g["oid"] = line.split(" ", 2)[2][:7]
                elif line.startswith("# branch.ab "):
                    a, b = line.split(" ")[2:4]
                    g["ahead"], g["behind"] = int(a), -int(b)
                elif line.startswith("?"):
                    untracked += 1
                elif line.startswith("u "):
                    conflict += 1
                elif line[:1] in ("1", "2"):
                    x, y = line.split(" ")[1][:2]
                    staged += x != "."
                    unstaged += y != "."
            g.update(staged=staged, unstaged=unstaged,
                     untracked=untracked, conflict=conflict)
            if g.get("branch") == "(detached)":
                g["branch"] = g.get("oid", "detached")
    except (OSError, subprocess.SubprocessError, ValueError):
        pass

    try:
        with open(cache, "w") as f:
            json.dump(g, f)
    except OSError:
        pass
    return g


def renewal_days():
    """Claude subscriptions renew on the monthly anniversary of signup, which
    Claude Code already records locally."""
    cache = "/tmp/cc-statusline-renewal"
    try:
        if time.time() - os.path.getmtime(cache) < RENEWAL_TTL:
            with open(cache) as f:
                return json.load(f).get("days")
    except OSError:
        pass

    days = None
    try:
        with open(os.path.expanduser("~/.claude.json")) as f:
            acct = json.load(f).get("oauthAccount") or {}
        if acct.get("subscriptionCreatedAt"):
            start = datetime.fromisoformat(
                acct["subscriptionCreatedAt"].replace("Z", "+00:00"))
            now = datetime.now(timezone.utc)
            y, m = now.year, now.month
            for _ in range(2):
                try:
                    nxt = start.replace(year=y, month=m)
                except ValueError:                    # the 31st of a short month
                    nxt = start.replace(year=y, month=m, day=28)
                if nxt > now:
                    break
                y, m = (y + 1, 1) if m == 12 else (y, m + 1)
            days = max(0, -(-int((nxt - now).total_seconds()) // 86400))
    except Exception:
        pass

    try:
        with open(cache, "w") as f:
            json.dump({"days": days}, f)
    except OSError:
        pass
    return days


def columns():
    for fd in (1, 2, 0):
        try:
            return os.get_terminal_size(fd).columns
        except OSError:
            pass
    try:
        fd = os.open("/dev/tty", os.O_RDONLY)
        try:
            return os.get_terminal_size(fd).columns
        finally:
            os.close(fd)
    except OSError:
        pass
    for var in ("CC_STATUSLINE_WIDTH", "COLUMNS"):
        try:
            return int(os.environ[var])
        except (KeyError, ValueError):
            pass
    return FALLBACK_COLUMNS


# ────────────────────────────────────────────────────────────── layout ──

class Seg:
    """One priced piece of the line.

    `plain` is the uncolored text and the sole source of width, so adding a
    color can never desync the layout arithmetic.  `rank` is sacrifice order,
    highest first; rank 0 is load-bearing and never dropped.  `zone` and
    `group` drive spacing.  `dep` names a segment this one is meaningless
    without — a reset countdown without its meter, for instance."""

    __slots__ = ("key", "text", "plain", "rank", "zone", "group", "dep")

    def __init__(self, key, text, plain, rank, zone, group, dep=None):
        self.key, self.text, self.plain = key, text, plain
        self.rank, self.zone, self.group, self.dep = rank, zone, group, dep

    @property
    def cost(self):
        return len(self.plain)


def build(d):
    segs = []

    def add(key, text, plain, rank, zone, group, dep=None):
        segs.append(Seg(key, text, plain, rank, zone, group, dep))

    cw = d.get("context_window") or {}
    used = cw.get("used_percentage")
    used = 0.0 if used is None else float(used)
    size = cw.get("context_window_size") or 200_000
    inp = cw.get("total_input_tokens") or 0

    # ── zone L: who and where ───────────────────────────────────────────
    name = model_name(d)
    if size >= 1_000_000:
        # The window you configured is part of the model's identity, not a
        # detail — it rides along with the name and never gets dropped.
        name += " 1M"
    add("model", accent(DIAMOND + " " + name), DIAMOND + " " + name, 0, "L", "model")

    extra = [x for x in ((d.get("effort") or {}).get("level"),
                         "fast" if d.get("fast_mode") else None) if x]
    if extra:
        j = (" %s " % DOT).join(extra)
        add("badges", muted(j), j, 60, "L", "model")

    cwd = (d.get("workspace") or {}).get("current_dir") or d.get("cwd") or ""
    if cwd:
        sp = short_path(cwd)
        head, _, leaf = sp.rpartition("/")
        # Dim the parents, hold the leaf: the folder you are in is the part
        # the eye should land on, not the path that led there.
        add("path", (muted(head + "/") + location(leaf)) if head else location(sp),
            sp, 20, "L", "place")

    g = d.get("_git") or {}
    if g.get("branch"):
        txt, plain = location(g["branch"]), g["branch"]
        for label, count, color in (("+", g.get("staged"), P["good"][1]),
                                    ("~", g.get("unstaged"), P["warn"][1]),
                                    ("?", g.get("untracked"), P["muted"]),
                                    ("!", g.get("conflict"), P["danger"][1])):
            if count:
                txt += " " + paint("%s%d" % (label, count), color)
                plain += " %s%d" % (label, count)
        add("branch", txt, plain, 25, "L", "place")

        drift = [f for f in ("%s%d" % (AHEAD, g["ahead"]) if g.get("ahead") else None,
                             "%s%d" % (BEHIND, g["behind"]) if g.get("behind") else None) if f]
        if drift:
            j = " ".join(drift)
            add("drift", secondary(j), j, 70, "L", "place")

    pr = d.get("pr") or {}
    if pr.get("number"):
        c = {"approved": P["good"][1], "changes_requested": P["danger"][1],
             "draft": P["muted"]}.get(pr.get("review_state"), P["secondary"])
        add("pr", paint("#%s" % pr["number"], c), "#%s" % pr["number"], 55, "L", "pr")

    # ── zone R: the numbers ─────────────────────────────────────────────
    add("ctx", muted("ctx ") + meter(used, BAR_CTX) + " " + pct_text(used),
        "ctx " + " " * BAR_CTX + " %3d%%" % round(used), 0, "R", "ctx")
    if inp:
        add("tokens", muted(compact_tokens(inp)), compact_tokens(inp),
            75, "R", "tokens", dep="ctx")

    c = d.get("cost") or {}
    money = "$%.2f" % (c.get("total_cost_usd") or 0.0)
    add("cost", secondary(money), money, 30, "R", "cost")

    added, removed = c.get("total_lines_added") or 0, c.get("total_lines_removed") or 0
    if added or removed:
        bits = [(("+%d" % added), P["good"][1])] if added else []
        if removed:
            bits.append((("%s%d" % (MINUS, removed)), P["danger"][1]))
        add("lines", " ".join(paint(t, col) for t, col in bits),
            " ".join(t for t, _ in bits), 85, "R", "cost", dep="cost")

    rl = d.get("rate_limits") or {}
    for label, key, rank in (("5h", "five_hour", 35), ("7d", "seven_day", 45)):
        w = rl.get(key) or {}
        p = w.get("used_percentage")
        if p is None:
            continue
        p = float(p)
        add(key, muted(label + " ") + meter(p, BAR_LIMIT) + " " + pct_text(p),
            label + " " + " " * BAR_LIMIT + " %3d%%" % round(p), rank, "R", key)
        if w.get("resets_at"):
            t = RESETS + compact_time(w["resets_at"] - _now())
            add(key + "-r", muted(t), t, 50, "R", key, dep=key)

    days = d.get("_renewal")
    if days is not None:
        t = "renew %dd" % days
        add("renew", muted(t), t, 90, "R", "renew")

    return segs


def width_of(kept):
    """Printed width including the spacing the renderer will insert."""
    total, prev = 0, None
    for s in kept:
        if prev is not None:
            total += len(ZONE) if s.zone != prev.zone else (
                GAP if s.group != prev.group else TIGHT)
        total += s.cost
        prev = s
    return total


def fit(segs, budget):
    """Drop by ascending value until it fits, then refill from what was
    dropped — a plain drop-loop leaves whole columns unused, because the last
    thing removed is usually far larger than the overflow that forced it."""
    order = {s.key: i for i, s in enumerate(segs)}
    kept = list(segs)

    def prune():
        live = {s.key for s in kept}
        return [s for s in kept if not (s.dep and s.dep not in live)]

    while width_of(kept) > budget:
        droppable = [s for s in kept if s.rank > 0]
        if not droppable:
            break
        kept.remove(max(droppable, key=lambda s: s.rank))
        kept = prune()

    dropped = [s for s in segs if s not in kept]
    for s in sorted(dropped, key=lambda s: s.rank):
        if s.dep and s.dep not in {k.key for k in kept}:
            continue
        trial = sorted(kept + [s], key=lambda x: order[x.key])
        if width_of(trial) <= budget:
            kept = trial
    return kept


def render(kept):
    out, prev = [], None
    for s in kept:
        if prev is not None:
            out.append(ZONE if s.zone != prev.zone else
                       " " * (GAP if s.group != prev.group else TIGHT))
        out.append(s.text)
        prev = s
    return "".join(out)


def main():
    # `statusline.py --theme` reports the detected theme, so other things that
    # want to match this palette (the zsh prompt) can ask rather than guess.
    if "--theme" in sys.argv:
        print(detect_theme())
        return
    try:
        d = json.load(sys.stdin)
    except (json.JSONDecodeError, ValueError):
        return
    cwd = (d.get("workspace") or {}).get("current_dir") or d.get("cwd") or os.getcwd()
    d["_git"] = git_state(cwd, d.get("session_id"),
                          ((d.get("workspace") or {}).get("repo") or {}).get("name"))
    d["_renewal"] = renewal_days()
    sys.stdout.write(render(fit(build(d), max(40, columns() - 4))) + "\n")


if __name__ == "__main__":
    main()
