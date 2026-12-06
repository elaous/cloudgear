"""JavaScript value semantics that the declaration checks mirror."""

from __future__ import annotations

import math
from typing import Any


def number(value: Any) -> str:
    """A number the way JavaScript prints it in a message."""
    if isinstance(value, float):
        if math.isnan(value):
            return "NaN"
        if math.isinf(value):
            return "Infinity" if value > 0 else "-Infinity"
        if value.is_integer():
            return str(int(value))
    return str(value)


def is_whole(value: Any) -> bool:
    """Number.isInteger: booleans are not numbers."""
    return isinstance(value, (int, float)) and not isinstance(value, bool) and float(value).is_integer()


def truthy(value: Any) -> bool:
    """Objects and arrays are truthy even when empty."""
    if isinstance(value, (dict, list)):
        return True
    if isinstance(value, float) and math.isnan(value):
        return False
    return bool(value)


def utf16_length(text: str) -> int:
    return len(text.encode("utf-16-le", "surrogatepass")) // 2
