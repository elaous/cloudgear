"""Diagnostic lines on stderr while CG_DEBUG is on, with secrets and large payloads left out."""

from __future__ import annotations

import datetime
import json
import os
import re
import sys
from typing import Any, Callable, Mapping

DebugSink = Callable[[str], None]

_ON = re.compile(r"(1|true|yes|on)", re.IGNORECASE)
_SENSITIVE = re.compile(
    r"authorization|cookie|token|secret|passw|^pwd\Z|credential|accesskeyid|api[-_]?key|private[-_]?key|customerkey"
    r"|signature|session|jwt|bearer|policy|environment|variables|zipfile|^body\Z|^headers\Z|^payload\Z|^input\Z"
    r"|^value\Z|claims|^context\Z",
    re.IGNORECASE,
)
_MAX_STRING = 160
_MAX_ITEMS = 10
_MAX_DEPTH = 3


def _write_to_stderr(line: str) -> None:
    sys.stderr.write(f"{line}\n")


_sink: DebugSink = _write_to_stderr


def is_debug() -> bool:
    """Read on every call, so setting CG_DEBUG after startup takes effect."""
    return _ON.fullmatch(os.environ.get("CG_DEBUG", "")) is not None


def set_debug_sink(sink: DebugSink | None = None) -> None:
    global _sink
    _sink = sink or _write_to_stderr


def _utf16(text: str) -> bytes:
    return text.encode("utf-16-le", "surrogatepass")


def redact(value: Any, key: str = "", depth: int = 0) -> Any:
    """Drops values that could hold secrets or large payloads. Lengths count UTF-16 units like the TypeScript package."""
    if _SENSITIVE.search(key):
        return "[redacted]"
    if value is None or isinstance(value, (bool, int, float)):
        return value
    if isinstance(value, str):
        units = _utf16(value)
        if len(units) // 2 > _MAX_STRING:
            return f"{units[: _MAX_STRING * 2].decode('utf-16-le', 'replace')}…({len(units) // 2} chars)"
        return value
    if isinstance(value, (bytes, bytearray, memoryview)):
        return f"[{len(value)} bytes]"
    if isinstance(value, datetime.datetime):
        moment = value if value.tzinfo else value.replace(tzinfo=datetime.timezone.utc)
        return moment.astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.") + f"{moment.microsecond // 1000:03d}Z"
    if depth >= _MAX_DEPTH and isinstance(value, (list, tuple, Mapping)):
        return f"[{len(value)} items]" if isinstance(value, (list, tuple)) else "[object]"
    if isinstance(value, (list, tuple)):
        items = [redact(item, key, depth + 1) for item in value[:_MAX_ITEMS]]
        return [*items, f"…{len(value) - _MAX_ITEMS} more"] if len(value) > _MAX_ITEMS else items
    if isinstance(value, Mapping):
        return {str(k): redact(v, str(k), depth + 1) for k, v in value.items()}
    return str(value)


def debug(scope: str, message: str, data: Mapping[str, Any] | Callable[[], Mapping[str, Any]] | None = None) -> None:
    if not is_debug():
        return
    now = datetime.datetime.now(datetime.timezone.utc)
    time = now.strftime("%H:%M:%S.") + f"{now.microsecond // 1000:03d}"
    resolved = data() if callable(data) else data
    detail = f" {json.dumps(redact(dict(resolved)), separators=(',', ':'), ensure_ascii=False)}" if resolved else ""
    _sink(f"[cg:debug {time}] {scope}: {message}{detail}")


def error_summary(err: BaseException | Any) -> str:
    """Parse errors can quote request bodies."""
    if isinstance(err, json.JSONDecodeError):
        return "SyntaxError: invalid input"
    name = type(err).__name__ if isinstance(err, BaseException) else "Error"
    return f"{name}: {str(err)[:300]}"
