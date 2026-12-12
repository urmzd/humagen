"""Decide a chat request for a project whose policy inspects secrets only.

Such a project's requests skip the privacy model and redaction: a GitHub
review of public code is mostly public identifiers that the model mislabels,
and inspecting it can take longer than the request may wait. Only the secret
patterns run (credential formats and private key headers), and the project's
tenant names and terms still apply. A match refuses the whole request,
because nothing is rewritten in this mode.

The patterns run over the raw request, over every string in it, decoded,
including JSON documents held in a string (tool arguments and results), and
over what each long base64 run decodes to, so a base64 private key in a
Kubernetes Secret is found. A JSON escape such as \\n can put a letter right
before a key in the raw text, where the pattern's word boundary would not
match. Anything this cannot read completely is refused: invalid JSON, nesting
deeper than MAX_DEPTH, duplicate object keys, and media.
"""
import base64
import binascii
import json
import re
from collections import Counter

from chat import DATA_URL, PROVIDER_TOKEN, ciphertext, scrambled, unique
from detector import MAX_BYTES, PATTERNS

# Deeper JSON than this is refused.
MAX_DEPTH = 32
# A provider's own reasoning token, which goes back unread (chat.ProviderToken).
TOKEN_FIELDS = {("thinking", "signature"), ("redacted_thinking", "data"), ("reasoning", "encrypted_content")}
# A run long enough to hide a key once base64 decoded.
BASE64_RUN = re.compile(r"[A-Za-z0-9+/]{40,}={0,2}|[A-Za-z0-9_-]{40,}={0,2}")
# How many times base64 is decoded inside base64: a Kubernetes Secret's
# .dockerconfigjson holds base64 JSON whose "auth" is base64 again.
BASE64_DEPTH = 3


def reject():
    raise ValueError("unsupported chat payload")


class Token(str):
    """A provider token: checked for secret patterns, never decoded as text."""


def load(text):
    try:
        return json.loads(text, object_pairs_hook=unique)
    except RecursionError:
        reject()


def strings(value, depth=0):
    """Every string in a JSON value: object keys, values, and the strings of
    a JSON document held in a string. Fails closed on depth and duplicates."""
    if depth > MAX_DEPTH:
        reject()
    if isinstance(value, dict):
        kind = value.get("type") if isinstance(value.get("type"), str) else None
        for key, item in value.items():
            yield key
            if (kind, key) in TOKEN_FIELDS:
                if type(item) is not str or not PROVIDER_TOKEN.fullmatch(item) or not ciphertext(item) or not scrambled(item):
                    reject()
                yield Token(item)
                continue
            yield from strings(item, depth + 1)
    elif isinstance(value, list):
        for item in value:
            yield from strings(item, depth + 1)
    elif isinstance(value, str):
        yield value
        if value.lstrip().startswith(("{", "[")):
            try:
                inner = json.loads(value, object_pairs_hook=unique)
            except json.JSONDecodeError:
                return  # Text that only starts like JSON stays text.
            except RecursionError:
                reject()
            yield from strings(inner, depth + 1)


def decoded_runs(text, depth=0):
    """What each long base64 or base64url run in text decodes to, as text,
    and what base64 inside that decodes to, up to BASE64_DEPTH levels."""
    if depth >= BASE64_DEPTH:
        return
    for match in BASE64_RUN.finditer(text):
        run = match.group().rstrip("=")
        try:
            raw = base64.b64decode(run.replace("-", "+").replace("_", "/") + "=" * (-len(run) % 4))
        except (binascii.Error, ValueError):
            continue
        decoded = raw.decode("latin-1")
        yield decoded
        yield from decoded_runs(decoded, depth + 1)


def inspect_secrets(document):
    """The secret pattern matches in a chat request, and the decoded texts the
    project's tenant names and terms are checked against."""
    if not isinstance(document, str) or len(document.encode("utf-8")) > MAX_BYTES:
        raise ValueError("chat document limit")
    try:
        root = load(document)
    except json.JSONDecodeError:
        reject()
    # Names and terms are checked on the decoded strings, which hold all of
    # the request's text; the raw request would also expose provider tokens.
    texts, scanned = [], [document]
    for text in strings(root):
        scanned.append(text)
        if isinstance(text, Token):
            continue
        if DATA_URL.search(text):
            reject()  # Media cannot be read for secrets.
        texts.append(text)
        scanned.extend(decoded_runs(text))
    counts = Counter()
    for text in scanned:
        found = sum(1 for _ in PATTERNS["secret"].finditer(text))
        if found:
            counts["secret"] += found
    return counts, texts
