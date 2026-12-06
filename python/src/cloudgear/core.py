"""Authorization checks, combinators and a guard for route handlers."""

from __future__ import annotations

import functools
import math
from typing import Any, Callable

from .functions import Context, Response

Check = Callable[[Any, Context], bool]

_PRESENT = object()


def authenticated() -> Check:
    return lambda _data, context: context.auth is not None


def _same(value: Any, expected: Any) -> bool:
    """Strict like ===: booleans are not numbers and nothing else converts."""
    if isinstance(value, bool) or isinstance(expected, bool):
        return isinstance(value, bool) and isinstance(expected, bool) and value == expected
    numbers = (int, float)
    if isinstance(value, numbers) or isinstance(expected, numbers):
        return isinstance(value, numbers) and isinstance(expected, numbers) and value == expected and not (isinstance(value, float) and math.isnan(value))
    if isinstance(value, str) or isinstance(expected, str):
        return isinstance(value, str) and isinstance(expected, str) and value == expected
    return value is None and expected is None


def claim(name: str, expected: Any = _PRESENT) -> Check:
    """Equality, predicate, or presence when `expected` is omitted."""

    def check(_data: Any, context: Context) -> bool:
        claims = context.auth.claims if context.auth is not None else None
        if not claims or name not in claims:
            return False
        value = claims[name]
        if expected is _PRESENT:
            return True
        if callable(expected):
            return bool(expected(value))
        return _same(value, expected)

    return check


def all_of(*checks: Check) -> Check:
    def check(data: Any, context: Context) -> bool:
        return all(c(data, context) for c in checks)

    return check


def any_of(*checks: Check) -> Check:
    def check(data: Any, context: Context) -> bool:
        return any(c(data, context) for c in checks)

    return check


def not_(check: Check) -> Check:
    return lambda data, context: not check(data, context)


def guard(*checks: Check) -> Callable[[Callable[..., Any]], Callable[..., Any]]:
    """Wraps a handler `(data, context)`: 403 for an authenticated caller, 401 with a Bearer challenge otherwise."""
    allowed = all_of(*checks)

    def decorate(handler: Callable[..., Any]) -> Callable[..., Any]:
        @functools.wraps(handler)
        def wrapper(data: Any, context: Context | None = None, *args: Any, **kwargs: Any) -> Any:
            current = context if context is not None else Context()
            if allowed(data, current):
                return handler(data, context, *args, **kwargs)
            if current.auth is not None:
                return Response({"error": "Forbidden"}, status=403)
            return Response({"error": "Unauthorized"}, status=401, headers={"www-authenticate": "Bearer"})

        return wrapper

    return decorate
