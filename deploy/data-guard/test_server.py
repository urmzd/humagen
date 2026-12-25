"""Launch a local mTLS guard with disposable credentials for the Go integration test."""
import contextlib
import json
import os
from pathlib import Path
import ssl
import subprocess
import sys
from wsgiref.simple_server import make_server, WSGIRequestHandler



def openssl(root, *args):
    subprocess.run(["openssl", *args], cwd=root, stdout=subprocess.DEVNULL,
                   stderr=subprocess.DEVNULL, check=True)


def make_certs(root):
    openssl(root, "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
            "-keyout", "ca.key", "-out", "ca.crt", "-subj", "/CN=Test CA")
    for stem, purpose in [("server", "serverAuth"), ("tls", "clientAuth")]:
        openssl(root, "req", "-new", "-newkey", "rsa:2048", "-nodes", "-keyout", stem+".key",
                "-out", stem+".csr", "-subj", "/CN="+stem)
        (root / "extensions").write_text("basicConstraints=CA:FALSE\nextendedKeyUsage="+purpose+"\nsubjectAltName=IP:127.0.0.1\n")
        openssl(root, "x509", "-req", "-in", stem+".csr", "-CA", "ca.crt", "-CAkey", "ca.key",
                "-CAcreateserial", "-out", stem+".crt", "-days", "1", "-extfile", "extensions")


def main():
    from service import create_app

    root, model, *destinations = sys.argv[1:]
    root = Path(root)
    os.environ.update(GUARD_MODEL_DIR=model, GUARD_DESTINATIONS=json.dumps(destinations), TMPDIR=str(root))
    path = root / "policy.json"
    os.environ["GUARD_POLICY_FILE"] = str(path)
    if not path.exists():
        path.write_text(json.dumps({"version": 2, "tenants": {"test": {
            "names": {"moonbeam": ["moonbeam bridge"]}, "workspace": [],
            "projects": {"weather": {"public": destinations, "categories": {
                "atmosphere": {"terms": ["cirrus layer"], "destinations": [d for d in destinations if "/restricted/" in d]},
                "ocean": {"terms": ["high tide"], "destinations": [d for d in destinations if "/restricted/" not in d]},
            }}}
        }}}))
    serve(root, create_app(), root / "audit")


def serve(root, app, audit_path):
    make_certs(root)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(root / "server.crt", root / "server.key")
    tls.load_verify_locations(str(root / "ca.crt"))
    tls.verify_mode = ssl.CERT_REQUIRED
    class SilentHandler(WSGIRequestHandler):
        def log_message(self, *args):
            pass
    with make_server("127.0.0.1", 0, app, handler_class=SilentHandler) as server:
        server.socket = tls.wrap_socket(server.socket, server_side=True)
        server.timeout = 0.2
        print("https://127.0.0.1:" + str(server.server_port), flush=True)
        with audit_path.open("w") as audit, contextlib.redirect_stdout(audit):
            while not (root / "stop").exists():
                server.handle_request()


if __name__ == "__main__":
    main()
