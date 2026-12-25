"""Exercise a private desktop without crossing the workload's network boundary."""
import http.server
import io
import json
import pathlib
import struct
import subprocess
import threading
import time

from PIL import Image


saved = []


class Fixture(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path.startswith("/saved?"):
            saved.append(self.path.removeprefix("/saved?"))
        if self.path == "/":
            self.send_response(302)
            self.send_header("Set-Cookie", "local=authenticated; HttpOnly; SameSite=Strict")
            self.send_header("Location", "/records")
            self.end_headers()
            return
        if "local=authenticated" not in self.headers.get("Cookie", ""):
            self.send_error(403)
            return
        self.send_response(200)
        self.send_header('Content-Type', 'text/html')
        self.end_headers()
        self.wfile.write(b"""<title>Computer test</title>
            <p>Fixture ready</p><input style="height:140px" autofocus>
            <button onclick="this.textContent=document.querySelector('input').value;
                             fetch('/saved?'+this.textContent)">Save</button>
            <a download="test.txt" href="data:text/plain,success">Download</a>""")


def browser(*args):
    return subprocess.check_output(["browser", *args], text=True, timeout=60)


def frame(p):
    size, = struct.unpack(">I", p.stdout.read(4))
    assert 4 < size <= 2 << 20
    jpg = p.stdout.read(size)
    image = Image.open(io.BytesIO(jpg))
    assert image.size == (1280, 800)
    image.load()


def viewer(kind, tab, events):
    with subprocess.Popen(["computer-desktop", kind, tab], stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE) as p:
        frame(p)
        for event in events:
            p.stdin.write(json.dumps(event).encode() + b"\n")
            p.stdin.flush()
            if event["type"] != "close":
                frame(p)
        p.communicate(timeout=10)
        assert p.returncode == 0


server = http.server.HTTPServer(("127.0.0.1", 0), Fixture)
threading.Thread(target=server.serve_forever, daemon=True).start()
target = browser("open", f"http://127.0.0.1:{server.server_port}").strip()
for _ in range(10):
    if "Fixture ready" in browser("snapshot"):
        break
    time.sleep(.2)
else:
    raise AssertionError("did not load page")
viewer("browser", "first", [])
browser("type", "input", "ab")
viewer("browser", "first", [{"type": "down", "x": 66, "y": 245},
                            {"type": "up", "x": 66, "y": 245},
                            {"type": "keydown", "key": "End"},
                            {"type": "keyup", "key": "End"},
                            {"type": "keydown", "key": "c"},
                            {"type": "keyup", "key": "c"}])
browser("click", "button")
snapshot = browser("snapshot")
assert "abc" in snapshot, snapshot
browser("click", "a")
browser("screenshot", "/work/fixture.png")
Image.open("/work/fixture.png").verify()
viewer("browser", "second", [])
assert len(json.loads(browser("tabs"))) == 2
viewer("browser", "first", [])
assert "abc" in browser("--tab", target, "snapshot")
viewer("browser", "second", [{"type": "close"}])
viewer("desktop", "main", [{"type": "move", "x": 101, "y": 112}])
assert len(json.loads(browser("tabs"))) == 1
assert pathlib.Path("/work/test.txt").read_text() == "success"

controls = browser("controls").splitlines()
assert controls[-2:] == ["button\tabc", "a\tDownload"], controls
demo = pathlib.Path("/work/demo.toml")
demo.write_text(f"""
[server]
url = "http://127.0.0.1:{server.server_port}"
[redact]
selectors = ["p"]
[[scenes]]
type = "web"
name = "save"
uri = "/"
viewport = {{ width = 800, height = 400 }}
[[scenes.interactions]]
type = "click"
selector = "input"
caption = "Say what to save"
[[scenes.interactions]]
type = "type"
text = "filmed"
[[scenes.interactions]]
type = "click"
selector = "button"
""")
print(browser("record", str(demo), "/work/out"))
film = Image.open("/work/out/save.gif")
# The page, with a strip under it for the caption.
assert film.size == (800, 448) and film.n_frames > 6, (film.size, film.n_frames)
assert saved[-1] == "filmed", saved
# The paragraph is hidden, so nothing dark is where it was.
assert min(film.convert("L").crop((0, 12, 200, 34)).tobytes()) > 200
demo.write_text(demo.read_text().replace('["p"]', '["p", "a["]'))
refused = subprocess.run(["browser", "record", str(demo), "/work/out"], capture_output=True, text=True, timeout=30)
assert refused.returncode and "Not a selector to hide by" in refused.stderr, refused.stderr
assert len(json.loads(browser("tabs"))) == 1
print("Verified authenticated fixture, live frames, keyboard, browser CLI, download, independent windows and a filmed demo")
