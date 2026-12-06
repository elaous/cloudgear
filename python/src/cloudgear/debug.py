"""Redacted diagnostic lines on stderr while CG_DEBUG is on."""

from __future__ import annotations

import dataclasses
import datetime
import json
import os
import re
import sys
from typing import Any, Callable, Mapping

from ._js import dumps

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
    """Read on every call."""
    return _ON.fullmatch(os.environ.get("CG_DEBUG", "")) is not None


def set_debug_sink(sink: DebugSink | None = None) -> None:
    global _sink
    _sink = sink or _write_to_stderr


def _utf16(text: str) -> bytes:
    return text.encode("utf-16-le", "surrogatepass")


def redact(value: Any, key: str = "", depth: int = 0) -> Any:
    """Lengths count UTF-16 units like JavaScript."""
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
    fields = _fields(value)
    if depth >= _MAX_DEPTH and (fields is not None or isinstance(value, (list, tuple, Mapping))):
        return f"[{len(value)} items]" if isinstance(value, (list, tuple)) else "[object]"
    if isinstance(value, (list, tuple)):
        items = [redact(item, key, depth + 1) for item in value[:_MAX_ITEMS]]
        return [*items, f"…{len(value) - _MAX_ITEMS} more"] if len(value) > _MAX_ITEMS else items
    if isinstance(value, Mapping):
        return {str(k): redact(v, str(k), depth + 1) for k, v in value.items()}
    if fields is not None:
        return {k: redact(v, k, depth + 1) for k, v in fields.items()}
    return str(value)


def _fields(value: Any) -> dict[str, Any] | None:
    if dataclasses.is_dataclass(value) and not isinstance(value, type):
        return {f.name: getattr(value, f.name) for f in dataclasses.fields(value)}
    if isinstance(value, (list, tuple, Mapping, type)) or not hasattr(value, "__dict__"):
        return None
    return {k: v for k, v in vars(value).items() if not k.startswith("_")}


def debug(scope: str, message: str, data: Mapping[str, Any] | Callable[[], Mapping[str, Any]] | None = None) -> None:
    if not is_debug():
        return
    now = datetime.datetime.now(datetime.timezone.utc)
    time = now.strftime("%H:%M:%S.") + f"{now.microsecond // 1000:03d}"
    resolved = data() if callable(data) else data
    detail = f" {dumps(redact(dict(resolved)))}" if resolved else ""
    _sink(f"[cg:debug {time}] {scope}: {message}{detail}")


def error_summary(err: BaseException | Any) -> str:
    """Parse errors can quote request bodies."""
    if isinstance(err, json.JSONDecodeError):
        return "SyntaxError: invalid input"
    name = type(err).__name__ if isinstance(err, BaseException) else "Error"
    return f"{name}: {'null' if err is None else str(err)[:300]}"
