"""Redact decoded text fields and rescan the exact replacement document."""
from collections import Counter, defaultdict
import json
from json.decoder import scanstring
import time
from typing import NamedTuple
from urllib.parse import urlsplit

from chat import CallReference, FixedText, JSONNumber, MAX_CHAT_TEXTS, TextField, ToolField, chat_document
from detector import MAX_BYTES, MAX_CHAT_TOKENS, pattern_matches
from identifiers import protected, spans


class Review(NamedTuple):
    allowed: bool
    replacement: str | None
    counts: Counter
    outcome: str
    passes: int
    omitted_tools: int
    # Detector labels inside structural identifiers, which are not findings.
    structural: int = 0


class Separator(str):
    """A boundary the guard adds between fields to inspect them together."""


def joined(views, separator):
    parts = []
    for view in views:
        if parts and separator:
            parts.append(Separator(separator))
        parts.extend(view)
    return tuple(parts)


def structural_label(value, match, allowed):
    start, end = match.start, match.end
    while start < end and value[start].isspace():
        start += 1
    while start < end and value[end - 1].isspace():
        end -= 1
    return start < end and any(a <= start and end <= b for a, b in allowed)


def fence_lines(texts):
    return Counter(text[a:b] for text in texts for a, b in protected(text))


def decoded_strings(value):
    if isinstance(value, TextField):
        yield value
    elif isinstance(value, dict):
        for item in value.values():
            yield from decoded_strings(item)
    elif isinstance(value, list):
        for item in value:
            yield from decoded_strings(item)


def raw_strings(text):
    """Where each string value of a JSON text sits in it, with its decoded field.

    A finding in the JSON text then edits the decoded value it touches. A value
    written with escapes is edited whole.
    """
    tokens, i = [], 0
    while i < len(text):
        if text[i] != '"':
            i += 1
            continue
        _, end = scanstring(text, i + 1)
        after = end
        while after < len(text) and text[after] in " \t\r\n":
            after += 1
        if after == len(text) or text[after] != ":":
            tokens.append((i + 1, end - 1, "\\" not in text[i + 1:end - 1]))
        i = end
    fields = list(decoded_strings(text.decoded))
    if len(fields) != len(tokens):
        return []
    return [(a, b, plain, field) for (a, b, plain), field in zip(tokens, fields)]


def inspect(detector, texts, fragments, cache, renamed=(), expired=None):
    detector.validate(texts, MAX_CHAT_TEXTS)
    views = [(text,) for text in texts]
    if len(texts) > 1:
        # The model inspects every field and a complete view with field boundaries.
        # Only concatenate text blocks without a boundary inside one message.
        views.append(joined(views, "\n"))
    for group in fragments.groups:
        views.extend((group, joined([(text,) for text in group], " ")))
    values = ["".join(parts) for parts in views]
    matches = detector.inspect(values, max_texts=2 * MAX_CHAT_TEXTS + 1, token_limit=MAX_CHAT_TOKENS, cache=cache, expired=expired)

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
    blocked = set()
    structural = 0
    private_key = False
    known, raws = {}, {}
    for value, parts in zip(values, views, strict=True):
        findings = matches[value]
        if not findings:
            continue
        private_key = private_key or any(match.category == "secret" and value.startswith("-----BEGIN ", match.start)
                                         for match in findings)
        layout, allowed, offset = [], [], 0
        for part in parts:
            end = offset + len(part)
            layout.append((part, offset, end))
            if id(part) not in known:
                known[id(part)] = (spans(part), protected(part) if isinstance(part, TextField) else [])
            allowed.extend((offset + a, offset + b) for a, b in known[id(part)][0])
            offset = end
        whole = {id(part) for part, start, end in layout if (0, end - start) in known[id(part)][0]}
        # A detector label inside a structural identifier is not a finding.
        # A pattern match is a finding wherever it is, unless it exists only
        # because the guard joined field names and GitHub IDs end to end.
        patterns = pattern_matches(value)
        kept = []
        for match in findings:
            if match in patterns:
                touched = [part for part, start, end in layout
                           if start < match.end and end > match.start and not isinstance(part, Separator)]
                if len(touched) > 1 and all(id(part) in whole for part in touched):
                    structural += 1
                    continue
            elif structural_label(value, match, allowed):
                structural += 1
                continue
            kept.append(match)
        counts.update(match.category for match in kept)
        for part, offset, end in layout:
            inside = [match for match in kept if offset <= match.start and match.end <= end]
            if isinstance(part, ToolField):
                # Never rename a tool or change its parameter contract.
                if inside:
                    unsafe_tools.add(part.tool)
            elif isinstance(part, FixedText):
                # The provider's signature covers its reasoning, so no rewrite
                # may remove a finding from it.
                if inside:
                    blocked.add("thinking")
            elif isinstance(part, TextField):
                overlaps = [(max(match.start, offset) - offset, min(match.end, end) - offset)
                            for match in kept if match.start < end and match.end > offset]
                if part.decoded is None:
                    if overlaps:
                        edits[id(part)].extend(overlaps)
                elif overlaps:
                    if id(part) not in raws:
                        raws[id(part)] = raw_strings(part)
                    for s, e in overlaps:
                        for a, b, plain, field in raws[id(part)]:
                            if s < b and e > a and field.decoded is None:
                                edits[id(field)].append((max(s, a) - a, min(e, b) - a) if plain else (0, len(field)))
                # The fence and its preamble are never rewritten.
                if any(a <= match.start - offset and match.end - offset <= b
                       for match in inside for a, b in known[id(part)][1]):
                    blocked.add("fence")
            elif inside and len(parts) == 1 and not (isinstance(part, CallReference) and part in renamed):
                # No rewrite changes a key, a number or a fixed protocol value,
                # so a finding in the value on its own comes back on every pass.
                # A finding only in a joined view can go once its context changes.
                blocked.add("structure")
    # A provider token is ciphertext the detector cannot read, but a card,
    # ID or secret pattern in it is still a finding, and no rewrite may
    # change it. The bank number pattern matches about one random token in
    # ten, so it is not applied to tokens.
    for token in fragments.tokens:
        found = [match for match in pattern_matches(token) if match.category != "bank_number"]
        if found:
            counts.update(match.category for match in found)
            blocked.add("thinking")
    # Preserve tenant and project checks across message fragments too.
    policy_values = texts + (["".join(fragments), " ".join(fragments)] if len(fragments) > 1 else [])
    return policy_values, counts, edits, private_key, unsafe_tools, blocked, structural


def outside(start, end, guarded, text):
    # Split a span around the protected spans, without their line breaks.
    pieces = [(start, end)]
    for a, b in guarded:
        pieces = [piece for s, e in pieces for piece in ((s, min(e, a)), (max(s, b), e)) if piece[0] < piece[1]]
    trimmed = []
    for s, e in pieces:
        while s < e and text[s].isspace():
            s += 1
        while s < e and text[e - 1].isspace():
            e -= 1
        if s < e:
            trimmed.append((s, e))
    return trimmed


def redact(text, edits, coarse):
    guarded = protected(text)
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
        for start, end in outside(start, end, guarded, text):
            if spans and start <= spans[-1][1]:
                spans[-1] = (spans[-1][0], max(end, spans[-1][1]))
            else:
                spans.append((start, end))
    spans.sort()
    merged = []
    for start, end in spans:
        if merged and start <= merged[-1][1]:
            merged[-1] = (merged[-1][0], max(end, merged[-1][1]))
        else:
            merged.append((start, end))
    spans = merged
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


# The first rewrite removes flagged spans and the second removes flagged lines.
# The inspection after the last rewrite only verifies the copy.
MAX_REWRITES = 2
# The workload stops waiting for a decision after 90 seconds. Refuse before a
# pass that would end after this budget, so the single worker is free again.
TIME_BUDGET = 80.0


def review_chat(detector, policy, rules, destination, document, clock=time.monotonic):
    if not isinstance(document, str) or len(document.encode("utf-8")) > MAX_BYTES:
        raise ValueError("chat document limit")
    deadline = clock() + TIME_BUDGET
    candidate = document
    audit = Counter()
    omitted = structural = 0
    fences = None
    for attempt in range(MAX_REWRITES + 1):
        started = clock()
        root, texts, fragments = chat_document(destination, candidate, track_tools=True)
        # A rewrite never changes the fence or its preamble. Check the copy anyway.
        lines = fence_lines(texts)
        if fences is None:
            fences = lines
        elif lines != fences:
            return Review(False, None, audit, "fence", attempt + 1, omitted, structural)
        aliases = reference_aliases(texts, destination) if attempt == 0 else {}
        # Every pass inspects the exact candidate afresh, with no earlier result.
        try:
            values, counts, edits, private_key, unsafe_tools, blocked, ignored = inspect(
                detector, texts, fragments, {}, aliases, expired=lambda: clock() >= deadline)
        except TimeoutError:
            return Review(False, None, audit, "time_limit", attempt + 1, omitted, structural)
        structural += ignored
        audit.update(counts)
        policy_counts = Counter()
        allowed = policy.decide(rules, destination, values, policy_counts)
        audit.update(policy_counts)
        # A key header alone cannot tell us where all of its material ends.
        if not allowed or private_key:
            outcome = "project_policy" if not allowed else "private_key"
            return Review(False, None, audit, outcome, attempt + 1, omitted, structural)
        # A finding that no rewrite can remove stops delivery now.
        if blocked:
            outcome = next((kind for kind in ("fence", "thinking") if kind in blocked), "remaining_structure")
            return Review(False, None, audit, outcome, attempt + 1, omitted, structural)
        if clock() >= deadline:
            return Review(False, None, audit, "time_limit", attempt + 1, omitted, structural)
        if not counts and not aliases:
            return Review(True, candidate if attempt else None, audit, "redacted" if attempt else "allowed",
                          attempt + 1, omitted, structural)
        if (not edits and not unsafe_tools and not aliases) or attempt == MAX_REWRITES:
            break
        now = clock()
        pass_duration = now - started
        if now + pass_duration > deadline:
            return Review(False, None, audit, "time_limit", attempt + 1, omitted, structural)
        if unsafe_tools:
            root["tools"] = [tool for i, tool in enumerate(root["tools"]) if i not in unsafe_tools]
            omitted += len(unsafe_tools)
        # When only one more inspection fits, remove flagged lines now.
        # The next pass still verifies the full candidate before release.
        coarse = attempt > 0 or now + 2 * pass_duration > deadline
        replacement = rewrite(root, edits, aliases, coarse=coarse)
        if replacement == candidate or len(replacement.encode("utf-8")) > MAX_BYTES:
            break
        candidate = replacement
    return Review(False, None, audit, "remaining_text" if edits else "remaining_structure", attempt + 1, omitted,
                  structural)
