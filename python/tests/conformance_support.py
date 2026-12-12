import json
import math
import re
from pathlib import Path
from typing import Any

import pytest

ROOT = Path(__file__).resolve().parents[2] / "tests" / "conformance"


def expand(value: Any) -> Any:
    """Replaces the $repeat, $list, $hex, $number and $tags placeholders of a fixture."""
    if isinstance(value, list):
        return [expand(v) for v in value]
    if not isinstance(value, dict):
        return value
    if len(value) == 1:
        (key, arg), = value.items()
        if key == "$repeat":
            return arg["unit"] * arg["count"] + arg.get("suffix", "")
        if key == "$list":
            return [arg["unit"]] * arg["count"]
        if key == "$hex":
            return bytes.fromhex(arg)
        if key == "$number":
            return {"NaN": math.nan, "Infinity": math.inf, "-Infinity": -math.inf}[arg]
        if key == "$tags":
            return {f"t{i}": "v" for i in range(arg)}
    return {k: expand(v) for k, v in value.items()}


def load(name: str) -> dict[str, list[dict[str, Any]]]:
    tables = json.loads((ROOT / f"{name}.json").read_text(encoding="utf-8"))
    for key, cases in tables.items():
        assert cases, key
    return {key: [expand(c) for c in cases] for key, cases in tables.items()}


def run(case: dict[str, Any], fn: Any, *args: Any, **kwargs: Any) -> Any:
    """Calls fn, which must raise with the case's error substring, or returns its result."""
    if "error" in case:
        with pytest.raises((ValueError, RuntimeError), match=re.escape(case["error"])):
            fn(*args, **kwargs)
        return None
    return fn(*args, **kwargs)
