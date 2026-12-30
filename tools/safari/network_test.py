"""Verify WKWebView network effects on loopback. Never modify the installed bundle."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import threading

from package import convert


class Fixture(BaseHTTPRequestHandler):
    seen = set()

    def handle(self):
        try:
            super().handle()
        except ConnectionResetError:
            # WebKit can close a preconnected socket without sending a
            # request. Page titles and the request matrix are checked below.
            if getattr(self, "requestline", ""):
                raise

    def log_message(self, *args):
        pass

    def do_GET(self):
        parts = self.path.strip("/").split("/")
        if len(parts) != 2 or parts[0] not in ("page", "control", "ad"):
            self.send_error(404)
            return
        kind, phase = parts
        if phase not in ("before", "on", "same", "after"):
            self.send_error(404)
            return
        self.seen.add((kind, phase))
        if kind == "page":
            body = (f'<script src="/control/{phase}"></script>'
                    f'<script src="http://127.0.0.1:{self.server.server_port}/ad/{phase}"></script>'
                    f'<script>if (window.ok) document.title = "{phase}";</script>').encode()
        else:
            body = b"window.ok=true;" if kind == "control" else b"window.ad=true;"
        self.send_response(200)
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Type", "text/html" if kind == "page" else "application/javascript")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def main(executable, path):
    rules = json.loads(Path(path).read_text(encoding="utf-8"))
    # Compile a synthetic server with the real converter. Do not fetch any
    # domain in the lists or touch DNS, hosts, Safari or its preferences.
    rules[:0] = convert([{"action": {"type": "block"}, "condition": {
        "requestDomains": ["127.0.0.1"], "domainType": "thirdParty",
        "resourceTypes": ["script", "image", "xmlhttprequest", "ping", "sub_frame"]}}])
    with tempfile.TemporaryDirectory() as tmp, ThreadingHTTPServer(("127.0.0.1", 0), Fixture) as server:
        fixture = Path(tmp) / "network.json"
        fixture.write_text(json.dumps(rules, separators=(",", ":")), encoding="utf-8")
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            subprocess.run([executable, str(fixture), str(server.server_port)], check=True, timeout=200)
        finally:
            server.shutdown()
    expected = {(kind, phase) for kind in ("page", "control", "ad")
                for phase in ("before", "on", "same", "after") if (kind, phase) != ("ad", "on")}
    if expected != Fixture.seen:
        raise RuntimeError(f"WebKit unexpected request differences: {expected ^ Fixture.seen}")
    print("WebKit network passed: 4/4 control, third party allowed/blocked/allowed, same site allowed")


if __name__ == "__main__":
    main(*sys.argv[1:])
