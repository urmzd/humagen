"""Decide a chat request for a project whose policy inspects secrets only.

Such a project's requests skip the privacy model and redaction: a GitHub
review of public code is mostly public identifiers that the model mislabels,
and inspecting it can take longer than the request may wait. Only the secret
patterns run (credential formats and private key headers). A match refuses the
whole request, because nothing is rewritten in this mode.

The patterns run over the raw request and over every string in it, decoded,
including JSON documents held in a string (tool arguments and results). A
JSON escape such as \\n can put a letter right before a key in the raw text,
where the pattern's word boundary would not match.
"""
import json
from collections import Counter

from detector import MAX_BYTES, PATTERNS

# Deeper JSON than this is left to the raw scan.
MAX_DEPTH = 32


def strings(value, depth=0):
    """Every string in a JSON value: object keys, values, and the strings of
    a JSON document held in a string."""
    if depth > MAX_DEPTH:
        return
    if isinstance(value, dict):
        for key, item in value.items():
            yield key
            yield from strings(item, depth + 1)
    elif isinstance(value, list):
        for item in value:
            yield from strings(item, depth + 1)
    elif isinstance(value, str):
        yield value
        if value.lstrip().startswith(("{", "[")):
            try:
                inner = json.loads(value)
            except ValueError:
                return
            yield from strings(inner, depth + 1)


def secret_counts(document):
    """The secret pattern matches in a chat request, counted once per text."""
    if not isinstance(document, str) or len(document.encode("utf-8")) > MAX_BYTES:
        raise ValueError("chat document limit")
    texts = [document]
    try:
        texts.extend(strings(json.loads(document)))
    except (ValueError, RecursionError):
        pass
    counts = Counter()
    for text in texts:
        found = sum(1 for _ in PATTERNS["secret"].finditer(text))
        if found:
            counts["secret"] += found
    return counts
