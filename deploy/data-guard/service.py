"""Mutual TLS and request timeouts are enforced by the serving process."""
import json
import os
from pathlib import Path
from tempfile import gettempdir

from chat import MAX_CHAT_TEXTS, chat_texts, unique
from policy import PolicyFile, console_policy
from detector import Detector, MAX_BYTES, MAX_CHAT_TOKENS
from redaction import review_chat
from secrets_only import inspect_secrets


def create_app():
    detector = Detector(os.environ["GUARD_MODEL_DIR"])
    detector.check_recall(Path(__file__).with_name("recall.json"))
    configured = json.loads(os.environ["GUARD_DESTINATIONS"])
    if not isinstance(configured, list) or not configured or not all(isinstance(d, str) and d for d in configured):
        raise ValueError("configure allowed destinations")
    destinations = frozenset(configured)
    console = {"": False, "false": False, "true": True}[os.environ.get("GUARD_CONSOLE_POLICY", "")]
    policies = PolicyFile(os.environ["GUARD_POLICY_FILE"], destinations)

    def app(env, respond):
        def finish(status, decision=None, body=b""):
            headers = [("Content-Length", str(len(body))), ("Cache-Control", "no-store")]
            if decision:
                headers.append(("Humagen-Guard-Decision", decision))
            if body:
                headers.append(("Content-Type", "application/json"))
            respond(status, headers)
            return [body] if body else []

        path = env["PATH_INFO"]
        if env["REQUEST_METHOD"] != "POST" or path not in ("/v2/chat", "/v2/check", "/v3/chat") or env["QUERY_STRING"]:
            return finish("404 Not Found")
        if env.get("CONTENT_TYPE") != "application/json" or env.get("HTTP_TRANSFER_ENCODING"):
            return finish("400 Bad Request")
        try:
            length = int(env.get("CONTENT_LENGTH", ""))
            if not 0 < length <= 6 * MAX_BYTES + 4096:
                return finish("413 Payload Too Large")
            raw = env["wsgi.input"].read(length)
            if len(raw) != length:
                return finish("400 Bad Request")
            chat = path != "/v2/check"
            req = json.loads(raw, object_pairs_hook=unique)
            if not isinstance(req, dict) or set(req) - ({"console"} if chat else set()) != {"destination", "scope", "document" if chat else "texts"}:
                return finish("400 Bad Request")
            dest = req["destination"]
            if not isinstance(dest, str) or len(dest) > 4096:
                return finish("403 Forbidden")
            asked = console_policy(req.get("console"))
            policy = policies.get()
            rules, from_console = policy.console_rules(req["scope"], dest, asked if console else None)
            if rules is None or dest not in rules.public:
                return finish("403 Forbidden")
            if chat and rules.inspect == "secrets":
                # The project's policy skips the model: only the secret
                # patterns, its tenant names and its terms decide, on the raw
                # request and every string decoded from it.
                counts, texts = inspect_secrets(req["document"])
                allowed = policy.decide(rules, dest, texts, counts)
                replacement = None
                audit = {"inspect": "secrets"}
            elif path == "/v3/chat":
                review = review_chat(detector, policy, rules, dest, req["document"])
                allowed, replacement, counts = review.allowed, review.replacement, review.counts
                audit = {"review": {"outcome": review.outcome, "passes": review.passes, "omitted_tools": review.omitted_tools}}
            else:
                replacement = None
                texts = chat_texts(dest, req["document"]) if chat else req["texts"]
                counts = detector.check(texts, max_texts=MAX_CHAT_TEXTS, token_limit=MAX_CHAT_TOKENS) if chat else detector.check(texts)
                allowed = policy.decide(rules, dest, texts, counts)
                audit = {}
            print(json.dumps({"destination": dest, "counts": dict(counts), **({"console": from_console} if from_console else {}), **audit}), flush=True)
            # A projected policy may change or disappear during detector inference.
            if not allowed or policies.get() is not policy:
                return finish("403 Forbidden")
            if replacement is not None:
                return finish("200 OK", "chat-redacted-v3", replacement.encode("utf-8"))
            decision = {"/v3/chat": "chat-allow-v3", "/v2/chat": "chat-allow-v2", "/v2/check": "allow-v2"}
            return finish("204 No Content", decision[path])
        except (ValueError, TypeError, UnicodeError, RecursionError):
            return finish("400 Bad Request")
        except Exception:
            # Dependencies can include request text in their exception messages.
            return finish("503 Service Unavailable")
    (Path(gettempdir()) / "guard-ready.pid").write_text(str(os.getpid()))
    return app
