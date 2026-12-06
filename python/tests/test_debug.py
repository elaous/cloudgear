import dataclasses
import datetime
import json

import pytest

from cloudgear import debug as cg_debug


@pytest.fixture
def lines():
    captured: list[str] = []
    cg_debug.set_debug_sink(captured.append)
    yield captured
    cg_debug.set_debug_sink()


@pytest.mark.parametrize(
    ("value", "expected"),
    [("1", True), ("true", True), ("TRUE", True), ("Yes", True), ("on", True), ("", False), ("0", False), ("false", False), ("true\n", False), ("2", False)],
)
def test_is_debug(monkeypatch, value, expected):
    monkeypatch.setenv("CG_DEBUG", value)
    assert cg_debug.is_debug() is expected


def test_is_debug_is_off_when_unset(monkeypatch):
    monkeypatch.delenv("CG_DEBUG", raising=False)
    assert cg_debug.is_debug() is False


def test_debug_writes_redacted_lines(monkeypatch, lines):
    monkeypatch.setenv("CG_DEBUG", "off")
    cg_debug.debug("blob", "get", {"key": "a"})
    assert lines == []

    monkeypatch.setenv("CG_DEBUG", "1")
    cg_debug.debug("blob", "get", {"key": "a<b>", "token": "secret"})
    cg_debug.debug("blob", "bare")
    cg_debug.debug("blob", "empty", {})
    assert len(lines) == 3
    assert lines[0].startswith("[cg:debug ") and lines[0].endswith('] blob: get {"key":"a<b>","token":"[redacted]"}')
    datetime.datetime.strptime(lines[0][len("[cg:debug "):][:12], "%H:%M:%S.%f")
    assert lines[1].endswith("] blob: bare") and lines[2].endswith("] blob: empty")


def test_debug_builds_lazy_data_only_when_on(monkeypatch, lines):
    built = []

    def data():
        built.append(1)
        return {"a": 1}

    monkeypatch.setenv("CG_DEBUG", "")
    cg_debug.debug("s", "m", data)
    monkeypatch.setenv("CG_DEBUG", "true")
    cg_debug.debug("s", "m", data)
    assert len(built) == 1 and len(lines) == 1


def test_redact_shapes():
    assert cg_debug.redact(b"abc") == "[3 bytes]"
    when = datetime.datetime(2026, 1, 2, 3, 4, 5, 6000, tzinfo=datetime.timezone(datetime.timedelta(hours=1)))
    assert cg_debug.redact(when) == "2026-01-02T02:04:05.006Z"
    assert cg_debug.redact({"list": ("a", "b"), "n": 3}) == {"list": ["a", "b"], "n": 3}
    assert cg_debug.redact({"a": {"b": {"c": object()}}})["a"]["b"]["c"].startswith("<object object")


def test_error_summary():
    with pytest.raises(json.JSONDecodeError) as parse:
        json.loads('{"password": "hunter2"')
    assert cg_debug.error_summary(parse.value) == "SyntaxError: invalid input"
    assert cg_debug.error_summary(ValueError("x" * 400)) == "ValueError: " + "x" * 300
    assert cg_debug.error_summary("plain") == "Error: plain"


@dataclasses.dataclass
class Account:
    name: str
    token: str


class Plain:
    def __init__(self):
        self.password = "p"
        self.name = "ann"
        self._private = "x"


def test_redact_walks_dataclasses_and_objects():
    assert cg_debug.redact({"user": Account("ann", "t")}) == {"user": {"name": "ann", "token": "[redacted]"}}
    assert cg_debug.redact({"user": Plain()}) == {"user": {"password": "[redacted]", "name": "ann"}}


def test_debug_prints_numbers_like_javascript(monkeypatch, lines):
    monkeypatch.setenv("CG_DEBUG", "1")
    cg_debug.debug("s", "m", {"a": float("nan"), "b": float("inf"), "c": 1.0, "d": 1e-07, "e": -0.0, "f": True, "g": [2, 0.5]})
    assert lines[0].endswith('{"a":null,"b":null,"c":1,"d":1e-7,"e":0,"f":true,"g":[2,0.5]}')


def test_error_summary_of_none():
    assert cg_debug.error_summary(None) == "Error: null"
