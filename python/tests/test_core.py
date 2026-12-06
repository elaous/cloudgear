from cloudgear.core import all_of, any_of, authenticated, claim, guard, not_
from cloudgear.functions import Context, Principal


def signed_in(**claims):
    return Context(auth=Principal("u1", claims))


def test_authenticated():
    assert authenticated()({}, signed_in()) is True
    assert authenticated()({}, Context()) is False


def test_claim():
    context = signed_in(role="admin", age=30, ok=True, none=None)
    cases = [
        (claim("role"), True),
        (claim("x"), False),
        (claim("none"), True),
        (claim("role", "admin"), True),
        (claim("role", "user"), False),
        (claim("age", 30.0), True),
        (claim("age", "30"), False),
        (claim("ok", 1), False),
        (claim("age", True), False),
        (claim("none", None), True),
        (claim("x", None), False),
        (claim("age", lambda value: value > 18), True),
        (claim("x", lambda _value: True), False),
    ]
    for check, expected in cases:
        assert check({}, context) is expected
    assert claim("role")({}, Context()) is False


def test_combinators():
    yes, no = authenticated(), not_(authenticated())
    context = signed_in()
    assert all_of()({}, context) is True and any_of()({}, context) is False
    assert all_of(yes, yes)({}, context) is True and all_of(yes, no)({}, context) is False
    assert any_of(no, yes)({}, context) is True and any_of(no, no)({}, context) is False


def test_all_of_stops_at_the_first_failure():
    called = []
    probe = lambda _data, _context: called.append(1) or True
    assert all_of(not_(authenticated()), probe)({}, signed_in()) is False
    assert called == []


def test_guard():
    @guard(claim("role"))
    def handler(data, context):
        return {"ok": data}

    assert handler(1, signed_in(role="x")) == {"ok": 1}

    forbidden = handler(1, signed_in())
    assert (forbidden.status, forbidden.body) == (403, {"error": "Forbidden"})

    unauthorized = handler(1, Context())
    assert (unauthorized.status, unauthorized.body, unauthorized.headers) == (401, {"error": "Unauthorized"}, {"www-authenticate": "Bearer"})
    assert handler(1).status == 401
    assert handler.__name__ == "handler"
