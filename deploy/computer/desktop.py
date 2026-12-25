#!/usr/bin/python3 -I
"""A workload-local X display with a framed connection over SDK Exec stdio.

The entire computer is a single trust boundary. Chromium's control socket is
on loopback inside it. The desktop has no listener outside that boundary.
"""
import base64
from contextlib import contextmanager, suppress
import fcntl
import io
import itertools
import json
import os
from pathlib import Path
import re
import select
import signal
import struct
import subprocess
import sys
import time
import tomllib
from urllib.error import HTTPError
from urllib.request import ProxyHandler, build_opener
from urllib.parse import urljoin, urlsplit

from PIL import Image, ImageDraw, ImageFont, ImageGrab
from Xlib import X, XK, display
from Xlib.ext import xtest
import websocket

HOME = Path("/tmp/home")
PROFILE = HOME / "chromium"
WINDOWS = HOME / ".windows"
os.environ.update(HOME=str(HOME), DISPLAY=":99", XDG_RUNTIME_DIR="/tmp/runtime")
os.umask(0o077)


def spawn(*argv):
    # Detach the display, window manager and browser from individual viewers.
    return subprocess.Popen(argv, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL, start_new_session=True)


def wait_ready(process, connect):
    for _ in range(100):
        try:
            return connect()
        except (OSError, ValueError, IndexError, websocket.WebSocketException):
            if process.poll() is not None:
                break
            time.sleep(0.05)
    raise RuntimeError("Display or browser startup failed")


def xserver():
    def ready():
        if not Path("/tmp/.X11-unix/X99").is_socket():
            raise OSError
        return display.Display(":99")

    try:
        return ready()
    except OSError:
        server = spawn("Xvfb", ":99", "-screen", "0", "1280x800x24",
                       "-nolisten", "tcp", "-noreset")
        dpy = wait_ready(server, ready)
        spawn("openbox", "--sm-disable")
        spawn("xterm", "-fa", "DejaVu Sans Mono", "-fs", "12",
              "-bg", "#142233", "-fg", "#e4edf8", "-geometry", "90x30+40+40")
        return dpy


def endpoint():
    lines = (PROFILE / "DevToolsActivePort").read_text().splitlines()
    return "127.0.0.1:" + str(int(lines[0]))


def pages():
    with build_opener(ProxyHandler({})).open("http://" + endpoint() + "/json/list", timeout=2) as res:
        return [p for p in json.load(res) if p["type"] == "page"]


@contextmanager
def devtools(target=None, timeout=5):
    """One connection to a page, or to the browser. What it overrides on the
    page lasts as long as the connection."""
    if target:
        path = "/devtools/page/" + target
    else:
        path = (PROFILE / "DevToolsActivePort").read_text().splitlines()[1]
    sock = websocket.create_connection("ws://" + endpoint() + path, timeout=timeout,
                                       suppress_origin=True, http_no_proxy=["127.0.0.1"])
    ids = itertools.count(1)

    def call(method, params=None):
        sent = next(ids)
        sock.send(json.dumps(dict(id=sent, method=method, params=params or {})))
        while True:
            result = json.loads(sock.recv())
            if result.get("id") == sent:
                if "error" in result:
                    raise RuntimeError("Chromium refused " + method)
                return result["result"]

    try:
        yield call
    finally:
        sock.close()


def cdp(method, params=None, target=None):
    with devtools(target) as call:
        return call(method, params)


def chromium(tab):
    try:
        opened = pages()
    except (OSError, ValueError, IndexError):
        # Chromium drops a transient CDP download setting when that client
        # disconnects. Set the private profile's default before its first run.
        prefs = PROFILE / "Default" / "Preferences"
        if not prefs.exists():
            prefs.parent.mkdir(parents=True, exist_ok=True)
            prefs.write_text(json.dumps({"download": {"default_directory": "/work",
                                                      "prompt_for_download": False}}))
        browser = spawn("chromium", "--no-sandbox", "--disable-dev-shm-usage",
                        "--disable-gpu", "--disable-background-networking",
                        "--no-first-run", "--no-default-browser-check",
                        "--disable-sync", "--disable-extensions", "--disable-breakpad",
                        "--user-data-dir=" + str(PROFILE), "--remote-debugging-port=0",
                        "--remote-debugging-address=127.0.0.1", "--start-maximized", "about:blank")
        opened = wait_ready(browser, pages)
    if tab is None and opened:
        return opened[0]["id"]

    # A workbench tab reselects its own window on reconnect. The first user
    # opening Browser can also pick up the window a CLI command opened.
    ids = [p["id"] for p in opened]
    slots = json.loads(WINDOWS.read_text()) if WINDOWS.exists() else {}
    slots = {k: v for k, v in slots.items() if v in ids}
    if tab not in slots:
        if len(slots) >= 8:
            raise RuntimeError("Close a browser window before opening another")
        if not slots and ids:
            target = ids[0]
        else:
            target = cdp("Target.createTarget", dict(url="about:blank", newWindow=True))["targetId"]
        if tab is not None:
            slots[tab] = target
            WINDOWS.write_text(json.dumps(slots))
    else:
        target = slots[tab]
    cdp("Target.activateTarget", dict(targetId=target))
    return target


def cli(args, current):
    if args[:1] == ["--tab"]:
        current = args[1]
        if current not in [p["id"] for p in pages()]:
            raise ValueError("No such page")
        args = args[2:]
    match args:
        case ["tabs"]:
            print(json.dumps([{"id": p["id"], "title": p["title"]} for p in pages()]))
        case ["open", url] if urlsplit(url).scheme in ("http", "https"):
            result = cdp("Page.navigate", dict(url=url), current)
            if result.get("errorText"):
                raise RuntimeError("Navigation failed")
            print(current)
        case ["controls"]:
            value = cdp("Runtime.evaluate", {"expression": CONTROLS, "returnByValue": True}, current)
            print("\n".join(value["result"].get("value", [])))
        case ["screenshot", path]:
            result = cdp("Page.captureScreenshot", {"format": "png"}, current)
            Path(path).write_bytes(base64.b64decode(result["data"]))
        case ["snapshot"]:
            value = cdp("Runtime.evaluate", {
                "expression": "document.body.innerText.slice(0,16000)",
            }, current)
            print(value["result"].get("value", ""))
        case ["click", selector] | ["type", selector, _]:
            action = "click" if args[0] == "click" else "focus"
            expression = "document.querySelector(" + json.dumps(selector) + ")." + action + "()"
            result = cdp("Runtime.evaluate", {"expression": expression}, current)
            if "exceptionDetails" in result:
                raise ValueError("Element not available")
            if action == "focus":
                cdp("Input.insertText", {"text": args[2]}, current)
        case _:
            raise ValueError("browser [--tab ID] tabs|open URL|snapshot|controls|screenshot FILE|"
                             "click CSS|type CSS TEXT, or browser record DEMO.toml DIRECTORY")


# What a page offers to press or fill in: a CSS selector and its label a line.
# A field's label is never what is typed in it.
CONTROLS = r"""(() => {
  const only = (css) => document.querySelectorAll(css).length === 1;
  const place = (e) => {
    for (const a of ["id", "data-testid", "name", "aria-label"]) {
      const v = e.getAttribute(a);
      const css = v && e.localName + `[${a}=${JSON.stringify(v)}]`;
      if (css && only(css)) return css;
    }
    const up = e.parentElement;
    if (!up) return e.localName;
    const same = [...up.children].filter((c) => c.localName === e.localName);
    const self = e.localName + (same.length > 1 ? `:nth-of-type(${same.indexOf(e) + 1})` : "");
    return only(self) ? self : place(up) + " > " + self;
  };
  return [...document.querySelectorAll("a[href],button,input,select,textarea,summary,[role=button],[role=tab],[role=menuitem]")]
    .filter((e) => e.type !== "hidden" && e.getClientRects().length)
    .slice(0, 200)
    .map((e) => {
      const said = e.ariaLabel || e.labels?.[0]?.innerText || e.placeholder || (e.matches("input,select,textarea") ? "" : e.innerText) || e.title || "";
      return place(e) + "\t" + said.trim().replace(/\s+/g, " ").slice(0, 80);
    });
})()"""

PRESS = {"enter": ("Enter", 13), "tab": ("Tab", 9), "escape": ("Escape", 27), "backspace": ("Backspace", 8),
         "arrowup": ("ArrowUp", 38), "arrowdown": ("ArrowDown", 40),
         "arrowleft": ("ArrowLeft", 37), "arrowright": ("ArrowRight", 39)}
CAPTION = 48                # the strip under the page, in pixels
MAX_GIF = 2 << 20           # the largest file an agent can publish
MAX_SHOTS = 240


class Film:
    """The frames of one scene: a picture of the page, its caption, where the
    pointer is, and how long it shows, in milliseconds."""

    def __init__(self, call, regions):
        self.call, self.regions = call, regions
        self.shots, self.caption, self.rolling = [], "", True

    def shoot(self, pointer=None, ms=120):
        if not self.rolling:
            return False
        data = base64.b64decode(self.call("Page.captureScreenshot", {"format": "png"})["data"])
        shot = (data, self.caption, pointer)
        if self.shots and self.shots[-1][0] == shot:
            self.shots[-1][1] += ms
            return False
        if len(self.shots) == MAX_SHOTS:
            raise RuntimeError("Too long for one demo. Split it into scenes")
        self.shots.append([shot, ms])
        return True

    def hold(self, ms):
        if self.rolling and self.shots:
            self.shots[-1][1] += ms

    def until_still(self, seconds):
        """Films until the page stops changing, or for seconds."""
        end = time.monotonic() + seconds
        still = 0
        while still < 2 and time.monotonic() < end:
            still = 0 if self.shoot() else still + 1
            time.sleep(0.06)

    def frames(self, width, captioned, font):
        for (data, caption, pointer), _ in self.shots:
            page = Image.open(io.BytesIO(data)).convert("RGB")
            draw = ImageDraw.Draw(page)
            for r in self.regions:
                draw.rectangle((r["x"], r["y"], r["x"] + r["width"], r["y"] + r["height"]), fill="#142233")
            if pointer:
                x, y = pointer
                for size, colour in ((25, "#ffffff"), (22, "#2563eb"), (18, "#ffffff")):
                    draw.ellipse((x - size, y - size, x + size, y + size), outline=colour, width=3)
            height = round(page.height * width / page.width)
            page = page.resize((width, height), Image.Resampling.LANCZOS)
            out = Image.new("RGB", (width, height + (CAPTION if captioned else 0)), "#142233")
            out.paste(page)
            if caption:
                ImageDraw.Draw(out).text((width / 2, height + CAPTION / 2), caption, "#e4edf8", font, "mm")
            yield out

    def palette(self, width, captioned, font, colours):
        """One palette for every frame, so what did not change is not stored
        again: the flat colours a page is mostly made of, as they are, then
        the nearest to the rest."""
        some = max(1, len(self.shots) // 20)
        sheet = [f.resize((width // 3, f.height // 3), Image.Resampling.NEAREST)
                 for f in itertools.islice(self.frames(width, captioned, font), 0, None, some)]
        swatch = Image.new("RGB", (sheet[0].width, sheet[0].height * len(sheet)))
        for i, f in enumerate(sheet):
            swatch.paste(f, (0, i * f.height))
        flat = sorted(swatch.getcolors(swatch.width * swatch.height), reverse=True)[:colours // 2]
        rest = swatch.quantize(colours - len(flat), Image.Quantize.MAXCOVERAGE).getpalette()
        out = Image.new("P", (1, 1))
        out.putpalette([c for _, rgb in flat for c in rgb] + rest[:3 * (colours - len(flat))])
        return out

    def save(self, path):
        captioned = any(shot[1] for shot, _ in self.shots)
        full = Image.open(io.BytesIO(self.shots[0][0][0])).width
        for width, colours in ((960, 256), (800, 128), (640, 64)):
            width = min(width, full)
            font = ImageFont.truetype("DejaVuSans.ttf", 18 if width > 700 else 15)
            palette = self.palette(width, captioned, font, colours)
            frames = (f.quantize(palette=palette, dither=Image.Dither.NONE)
                      for f in self.frames(width, captioned, font))
            next(frames).save(path, "GIF", save_all=True, append_images=frames, loop=0,
                              duration=[ms for _, ms in self.shots], optimize=False)
            if path.stat().st_size <= MAX_GIF:
                return
        path.unlink()
        raise RuntimeError("The demo is over 2 MiB. Film fewer steps, or a smaller viewport")


def locate(call, selector):
    """Where to point at an element, once it shows."""
    find = """((css) => {
      const e = document.querySelector(css);
      e?.scrollIntoView({block: "center", behavior: "instant"});
      const r = e?.getBoundingClientRect();
      return r?.width && r.height ? [r.x + r.width / 2, r.y + r.height / 2] : null;
    })(""" + json.dumps(selector) + ")"
    end = time.monotonic() + 5
    while time.monotonic() < end:
        found = call("Runtime.evaluate", {"expression": find, "returnByValue": True})["result"].get("value")
        if found:
            return found
        time.sleep(0.1)
    raise ValueError("No element shows for " + selector)


def act(call, film, step):
    kind = step.get("type")
    if kind in ("click", "hover", "scroll-to"):
        x, y = locate(call, step["selector"])
        film.until_still(1)
        if kind == "scroll-to":
            return
        mouse = dict(x=x, y=y, button="left", clickCount=1)
        call("Input.dispatchMouseEvent", dict(type="mouseMoved", x=x, y=y))
        film.shoot((x, y), 600)
        if kind == "click":
            call("Input.dispatchMouseEvent", dict(mouse, type="mousePressed"))
            call("Input.dispatchMouseEvent", dict(mouse, type="mouseReleased"))
    elif kind == "type":
        text = step["text"]
        size = -(-len(text) // 12) or 1
        for i in range(0, len(text), size):
            call("Input.insertText", {"text": text[i:i + size]})
            film.shoot()
    elif kind == "key":
        key, code = PRESS[step["key"].lower()]
        down = dict(type="keyDown", key=key, code=key, windowsVirtualKeyCode=code)
        call("Input.dispatchKeyEvent", down | ({"text": "\r"} if key == "Enter" else {}))
        call("Input.dispatchKeyEvent", down | {"type": "keyUp"})
    elif kind == "wait":
        end = time.monotonic() + min(step.get("duration", 1000), 30000) / 1000
        while time.monotonic() < end:
            film.shoot()
            time.sleep(0.06)
    elif kind != "snapshot":
        raise ValueError("No such step: " + str(kind))


def record(config, folder):
    """Films the web scenes of an anyshot config in this browser, a GIF each.
    A step may also have a caption, which shows until the next one."""
    spec = tomllib.loads(Path(config).read_text())
    folder = Path(folder)
    folder.mkdir(parents=True, exist_ok=True)
    with serving(spec.get("server", {})) as base:
        for scene in spec["scenes"]:
            path = folder / (scene.get("name", "demo") + ".gif")
            film = shoot_scene(spec, scene, base)
            film.save(path)
            print(f"{path} {sum(ms for _, ms in film.shots) / 1000:.1f} seconds, {path.stat().st_size} bytes")


@contextmanager
def serving(server):
    """The address of the app a demo is of, started for as long as it takes."""
    if "command" not in server:
        yield server.get("url", "")
        return
    app = subprocess.Popen(["sh", "-c", server["command"]], stdin=subprocess.DEVNULL,
                           stdout=sys.stderr, start_new_session=True)
    try:
        end = time.monotonic() + server.get("timeout", 10000) / 1000
        while True:
            try:
                build_opener(ProxyHandler({})).open(server["url"], timeout=2).close()
                break
            except HTTPError:
                break
            except OSError:
                if app.poll() is not None or time.monotonic() > end:
                    raise RuntimeError("The app did not start at " + server["url"]) from None
                time.sleep(0.2)
        yield server["url"]
    finally:
        with suppress(ProcessLookupError):
            os.killpg(app.pid, signal.SIGKILL)
        app.wait()


def shoot_scene(spec, scene, base):
    name, url = scene.get("name", "demo"), urljoin(base, scene.get("uri", ""))
    if scene["type"] != "web" or urlsplit(url).scheme not in ("http", "https"):
        raise ValueError("Only a web scene with an http address can be filmed here")
    if not re.fullmatch(r"[A-Za-z0-9_-]{1,64}", name):
        raise ValueError("Name a scene with letters, digits, dashes and underscores")
    size = {"width": 1280, "height": 720} | scene.get("viewport", {})
    hide = [spec.get("redact", {}), scene.get("redact", {})]
    hidden = [css for r in hide for css in r.get("selectors", [])]
    # A window of its own leaves the person's as it is, with the same sign-ins.
    target = cdp("Target.createTarget", dict(url="about:blank", newWindow=True))["targetId"]
    try:
        with devtools(target, 20) as call:
            film = Film(call, [r for h in hide for r in h.get("regions", [])])
            call("Page.enable")
            call("Emulation.setDeviceMetricsOverride", size | {"deviceScaleFactor": 1, "mobile": False})
            scheme = scene.get("color_scheme", spec.get("color_scheme"))
            if scheme:
                call("Emulation.setEmulatedMedia",
                     {"features": [{"name": "prefers-color-scheme", "value": scheme}]})
            for css in hidden:
                # One the page cannot read would hide nothing, the others' too.
                test = "document.querySelector(" + json.dumps(css) + ")"
                if "exceptionDetails" in call("Runtime.evaluate", {"expression": test}):
                    raise ValueError("Not a selector to hide by: " + css)
            if hidden:
                style = ",".join(hidden) + "{opacity:0!important;transition:none!important}"
                call("Page.addScriptToEvaluateOnNewDocument", {"source": """(() => {
                  const s = new CSSStyleSheet(); s.replaceSync(""" + json.dumps(style) + """);
                  document.adoptedStyleSheets.push(s);
                })()"""})
            if call("Page.navigate", dict(url=url)).get("errorText"):
                raise RuntimeError("Navigation failed")
            end = time.monotonic() + 15
            while call("Runtime.evaluate", {"expression": "document.readyState"}
                       )["result"].get("value") != "complete" and time.monotonic() < end:
                time.sleep(0.1)
            for step in scene.get("interactions", []):
                film.rolling = not step.get("hidden")
                if "caption" in step:
                    film.caption = step["caption"]
                    film.until_still(2)
                    film.hold(max(1000, 45 * len(film.caption)))
                act(call, film, step)
                film.until_still(2)
                film.hold(500)
            if not film.shots:
                raise ValueError("No step of " + name + " shows")
            film.hold(1500)
    finally:
        cdp("Target.closeTarget", dict(targetId=target))
    return film


KEYS = {"Enter": "Return", "Backspace": "BackSpace", "Shift": "Shift_L",
        "Control": "Control_L", "Alt": "Alt_L", "Meta": "Super_L", "Escape": "Escape",
        "PageUp": "Prior", "PageDown": "Next", "CapsLock": "Caps_Lock"}


def event(dpy, msg, pressed):
    kind = msg["type"]
    if kind == "wheel":
        button = 4 if msg["deltaY"] < 0 else 5
        xtest.fake_input(dpy, X.ButtonPress, button)
        xtest.fake_input(dpy, X.ButtonRelease, button)
    elif kind in ("down", "up", "move"):
        xtest.fake_input(dpy, X.MotionNotify, x=msg.get("x", 0), y=msg.get("y", 0))
        if kind != "move":
            press(dpy, pressed, X.ButtonRelease, msg.get("button", 0) + 1, kind == "down")
    elif kind in ("keydown", "keyup"):
        key = msg["key"]
        symbol = ord(key) if len(key) == 1 else XK.string_to_keysym(KEYS.get(key, key.removeprefix("Arrow")))
        code = dpy.keysym_to_keycode(symbol)
        if code:
            press(dpy, pressed, X.KeyRelease, code, kind == "keydown")
    dpy.flush()


def press(dpy, pressed, release, code, down):
    if down:
        pressed.add((release, code))
    else:
        pressed.discard((release, code))
    xtest.fake_input(dpy, release - 1 if down else release, code)


def stream(dpy, target):
    pending, pressed = b"", set()
    due = 0
    try:
        while True:
            if time.monotonic() >= due:
                due = time.monotonic() + 0.125
                data = io.BytesIO()
                ImageGrab.grab(xdisplay=":99").save(data, format="JPEG", quality=78)
                frame = data.getbuffer()
                sys.stdout.buffer.write(struct.pack(">I", len(frame)))
                sys.stdout.buffer.write(frame)
                sys.stdout.buffer.flush()
            if select.select([0], [], [], max(0, due - time.monotonic()))[0]:
                block = os.read(0, 8192)
                if not block:
                    return
                pending += block
                while b"\n" in pending:
                    line, pending = pending.split(b"\n", 1)
                    msg = json.loads(line)
                    if msg["type"] == "close":
                        if target:
                            cdp("Target.closeTarget", dict(targetId=target))
                        return
                    event(dpy, msg, pressed)
                if len(pending) > 1024:
                    return
    finally:
        for release, code in pressed:
            xtest.fake_input(dpy, release, code)
        dpy.flush()


def main():
    HOME.mkdir(exist_ok=True)
    Path("/tmp/runtime").mkdir(exist_ok=True)
    command = Path(sys.argv[0]).name == "browser"
    recording = command and sys.argv[1:2] == ["record"]
    with (HOME / ".display-lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        dpy = xserver()
        if recording:
            chromium(None)
        elif command:
            cli(sys.argv[1:], chromium(None))
            return
        else:
            kind, tab = sys.argv[1:]
            if not re.fullmatch(r"[A-Za-z0-9_-]{1,64}", tab):
                raise ValueError("Invalid tab")
            target = chromium(tab) if kind == "browser" else None
    if recording:
        # Without the lock, so a person can open their computer meanwhile.
        record(*sys.argv[2:])
        return
    stream(dpy, target)


if __name__ == "__main__":
    main()
