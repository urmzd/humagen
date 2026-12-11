"""Redact decoded text fields and rescan the exact replacement document."""
from collections import Counter, defaultdict
import json
from typing import NamedTuple
from urllib.parse import urlsplit

from chat import CallReference, JSONNumber, MAX_CHAT_TEXTS, TextField, ToolField, chat_document
from detector import MAX_BYTES, MAX_CHAT_TOKENS, pattern_matches


class Review(NamedTuple):
    allowed: bool
    replacement: str | None
    counts: Counter
    outcome: str
    passes: int
    omitted_tools: int


def joined(views, separator):
    parts = []
    for view in views:
        if parts and separator:
            parts.append(separator)
        parts.extend(view)
    return tuple(parts)


def inspect(detector, texts, fragments, cache):
    detector.validate(texts, MAX_CHAT_TEXTS)
    views = [(text,) for text in texts]
    if len(texts) > 1:
        # The model inspects every field and a complete view with field boundaries.
        # Only concatenate text blocks without a boundary inside one message.
        views.append(joined(views, "\n"))
    for group in fragments.groups:
        views.extend((group, joined([(text,) for text in group], " ")))
    values = ["".join(parts) for parts in views]
    matches = detector.inspect(values, max_texts=2 * MAX_CHAT_TEXTS + 1, token_limit=MAX_CHAT_TOKENS, cache=cache)

    # Detect exact credential and identifier patterns split across arbitrary fields.
    # Tenant terms also keep the two complete concatenated forms below.
    if len(texts) > 1:
        for separator in ("", " "):
            parts = joined([(text,) for text in texts], separator)
            text = "".join(parts)
            views.append(parts)
            values.append(text)
            matches.setdefault(text, pattern_matches(text))
    counts = Counter()
    edits = defaultdict(list)
    unsafe_tools = set()
    private_key = False
    for value, parts in zip(values, views, strict=True):
        findings = matches[value]
        if not findings:
            continue
        counts.update(match.category for match in findings)
        private_key = private_key or any(match.category == "secret" and value.startswith("-----BEGIN ", match.start)
                                         for match in findings)
        offset = 0
        for part in parts:
            end = offset + len(part)
            # Never rename a tool or change its parameter contract.
            if isinstance(part, ToolField) and any(offset <= match.start < match.end <= end for match in findings):
                unsafe_tools.add(part.tool)
            if isinstance(part, TextField) and part.decoded is None:
                overlaps = [(max(match.start, offset) - offset, min(match.end, end) - offset)
                            for match in findings if match.start < end and match.end > offset]
                if overlaps:
                    edits[id(part)].extend(overlaps)
            offset = end
    # Preserve tenant and project checks across message fragments too.
    policy_values = texts + (["".join(fragments), " ".join(fragments)] if len(fragments) > 1 else [])
    return policy_values, counts, edits, private_key, unsafe_tools


def redact(text, edits, coarse):
    spans = []
    for start, end in sorted(edits):
        while start < end and text[start].isspace():
            start += 1
        while start < end and text[end - 1].isspace():
            end -= 1
        if start == end:
            continue
        if coarse and "\n" in text:
            start = text.rfind("\n", 0, start) + 1
            line_end = text.find("\n", end)
            end = line_end if line_end >= 0 else len(text)
        # A token can be only part of an address, identifier, or credential.
        # Include the rest of the adjacent word before releasing any text.
        while start > 0 and not text[start - 1].isspace() and not text[start].isspace():
            start -= 1
        while end < len(text) and not text[end - 1].isspace() and not text[end].isspace():
            end += 1
        if spans and start <= spans[-1][1]:
            spans[-1] = (spans[-1][0], max(end, spans[-1][1]))
        else:
            spans.append((start, end))
    parts = []
    offset = 0
    for start, end in spans:
        parts.extend((text[offset:start], "…"))
        offset = end
    parts.append(text[offset:])
    return "".join(parts)


def rewrite(value, edits, aliases, coarse=False):
    # JSONNumber preserves the original numeric tokens, including tool args.
    if isinstance(value, JSONNumber):
        return str(value)
    if isinstance(value, dict):
        return "{" + ",".join(
            json.dumps(key) + ":" + rewrite(item, edits, aliases, coarse) for key, item in value.items()
        ) + "}"
    if isinstance(value, list):
        return "[" + ",".join(rewrite(item, edits, aliases, coarse) for item in value) + "]"
    if isinstance(value, CallReference):
        value = aliases.get(value, value)
    if isinstance(value, TextField):
        if value.decoded is not None:
            value = rewrite(value.decoded, edits, aliases, coarse)
        elif edits.get(id(value)):
            value = redact(value, edits[id(value)], coarse)
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def reference_aliases(texts, destination):
    # Rename all protocol references together to avoid alias collisions.
    prefix = "toolu" if urlsplit(destination).path.endswith("/messages") else "call"
    refs = dict.fromkeys(text for text in texts if isinstance(text, CallReference))
    aliases = {}
    for i, ref in enumerate(refs, start=1):
        alias = f"{prefix}_{i}"
        if ref != alias:
            aliases[ref] = alias
    return aliases


# The detector reads each token in context. A rewrite changes the context of
# the text next to it, so the next inspection can flag text that an earlier
# inspection passed, often on the line next to a marker. The first rewrite
# removes the flagged spans. Each later rewrite removes the flagged lines.
# The inspection after the last rewrite only verifies: the guard releases a
# candidate only when a complete inspection of it finds nothing.
MAX_REWRITES = 3


def review_chat(detector, policy, rules, destination, document):
    if not isinstance(document, str) or len(document.encode("utf-8")) > MAX_BYTES:
        raise ValueError("chat document limit")
    cache = {}
    candidate = document
    audit = Counter()
    omitted = 0
    # Bound the work even if a new match appears next to a redaction marker.
    for attempt in range(MAX_REWRITES + 1):
        root, texts, fragments = chat_document(destination, candidate, track_tools=True)
        values, counts, edits, private_key, unsafe_tools = inspect(detector, texts, fragments, cache)
        audit.update(counts)
        policy_counts = Counter()
        allowed = policy.decide(rules, destination, values, policy_counts)
        audit.update(policy_counts)
        # A key header alone cannot tell us where all of its material ends.
        if not allowed or private_key:
            return Review(False, None, audit, "project_policy" if not allowed else "private_key", attempt + 1, omitted)
        aliases = reference_aliases(texts, destination) if attempt == 0 else {}
        if not counts and not aliases:
            return Review(True, candidate if attempt else None, audit, "redacted" if attempt else "allowed", attempt + 1, omitted)
        if (not edits and not unsafe_tools and not aliases) or attempt == MAX_REWRITES:
            break
        if unsafe_tools:
            root["tools"] = [tool for i, tool in enumerate(root["tools"]) if i not in unsafe_tools]
            omitted += len(unsafe_tools)
        replacement = rewrite(root, edits, aliases, coarse=attempt > 0)
        if replacement == candidate or len(replacement.encode("utf-8")) > MAX_BYTES:
            break
        candidate = replacement
    return Review(False, None, audit, "remaining_text" if edits else "remaining_structure", attempt + 1, omitted)
