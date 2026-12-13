import io
import base64
import json

import pytest

from cloudgear import functions as fn
from cloudgear.functions import Context, Error, Principal, RateLimit, Response, Router


def echo(data, _context):
    return data


def router(**kwargs):
    return Router("aws", **kwargs)


def call(r, method, target, body="", content_type="", headers=None):
    h = dict(headers or {})
    if content_type:
        h["content-type"] = content_type
    return r.handle(method, target, h, body.encode())


def test_unknown_provider():
    with pytest.raises(ValueError, match='Provider must be "aws", "gcp" or "azure"'):
        Router("ibm")


def test_artifact_options_are_checked():
    r = Router("aws", artifact="build/app.zip", architecture="arm64", function_name="api", runtime="python3.12", handler="app.handler")
    assert (r.artifact, r.architecture, r.function_name, r.runtime, r.handler) == ("build/app.zip", "arm64", "api", "python3.12", "app.handler")
    assert Router("aws").artifact is None
    for options, message in (
        ({"artifact": ""}, "must not be empty"),
        ({"artifact": "a.zip", "architecture": "riscv"}, 'must be "x86_64" or "arm64"'),
        ({"artifact": "a.zip", "function_name": "1api"}, "must start with a letter"),
        ({"artifact": "a.zip", "runtime": "nodejs22.x"}, 'must look like "python3.13"'),
        ({"artifact": "a.zip", "handler": "handler"}, 'must be "module.function"'),
        ({"artifact": "a.zip", "function_name": "api\n"}, "must start with a letter"),
        ({"artifact": "a.zip", "runtime": "python3.13\n"}, 'must look like "python3.13"'),
        ({"artifact": "a.zip", "handler": "app.handler\n"}, 'must be "module.function"'),
        ({"architecture": "arm64"}, "needs artifact"),
        ({"function_name": "api"}, "needs artifact"),
    ):
        with pytest.raises(ValueError, match=message):
            Router("aws", **options)


def test_gcp_artifact_options_are_checked():
    r = Router("gcp", artifact="build/src.zip", runtime="python3.13", handler="api_handler")
    assert (r.artifact, r.runtime, r.handler) == ("build/src.zip", "python3.13", "api_handler")
    for options, message in (
        ({"artifact": "a.zip", "architecture": "arm64"}, "does not apply to provider gcp"),
        ({"artifact": "a.zip", "handler": "app.handler"}, "name of the function in main.py"),
        ({"artifact": "a.zip", "handler": "bad-name"}, "name of the function in main.py"),
    ):
        with pytest.raises(ValueError, match=message):
            Router("gcp", **options)


def test_input_precedence_and_content_type():
    r = router()
    r.url("post", "/items/{id}", echo)
    res = call(r, "POST", "/items/7?id=q&n=1&n=2&only=x", '{"id":"b","only":"b","body":1}', "application/json")
    assert res.status == 200
    assert json.loads(res.body) == {"body": 1, "id": "7", "n": ["1", "2"], "only": "x"}
    assert res.headers["content-type"] == "application/json"


def test_body_kinds():
    r = router()
    r.url("POST", "/x", echo)
    assert json.loads(call(r, "POST", "/x", "a=1&a=2&b=%zz", "application/x-www-form-urlencoded").body) == {"a": "2", "b": "%zz"}
    assert json.loads(call(r, "POST", "/x", "hello", "text/plain").body) == {"body": "hello"}
    assert json.loads(call(r, "POST", "/x", "null", "application/json").body) == {"body": None}
    res = call(r, "POST", "/x", "{", "application/json")
    assert (res.status, json.loads(res.body)) == (400, {"error": "Malformed request body"})
    assert json.loads(call(r, "POST", "/x?a=1;b=2").body) == {"a": "1;b=2"}


def test_path_matching_and_decoding():
    r = router()
    r.url("GET", "/a/{name}", lambda d, c: d["name"], name="a")
    assert call(r, "GET", "/a/x%20y/").body == '"x y"'
    assert call(r, "GET", "/a/x/y").status == 404
    assert call(r, "GET", "/a/%FF").status == 400


def test_not_found_405_and_any_method():
    r = router()
    r.url("GET", "/only", echo)
    r.url("*", "/p", lambda d, c: "any")
    r.url("GET", "/p", lambda d, c: "get", name="get-p")
    assert call(r, "GET", "/nope").status == 404
    assert call(r, "DELETE", "/only").status == 405
    assert call(r, "GET", "/p").body == '"get"'
    assert call(r, "PUT", "/p").body == '"any"'


def test_registration_errors():
    r = router()
    r.url("GET", "/a", echo)
    cases = [
        (("GET", "/a"), {}, 'Route "GET /a" is already registered'),
        (("TRACE", "/b"), {}, 'Unsupported HTTP method "TRACE"'),
        (("GET", "b"), {}, 'Route path "b" must start with "/"'),
        (("GET", "/c"), {"name": "/c"}, 'must not start with "/"'),
        (("GET", "/d"), {"name": "https://x"}, "look like a URL"),
        (("POST", "/a"), {"name": "echo"}, 'Route name "echo" is already used'),
        (("GET", "/e"), {"schedule": "nope"}, "Invalid cron"),
        (("GET", "/f"), {"on": [""]}, "event type must not be empty"),
    ]
    for args, kwargs, message in cases:
        with pytest.raises(ValueError, match=message):
            r.url(*args, echo, **{"name": f"n{args[1]}", **kwargs})


def test_decorator_registration_and_names():
    r = router()

    @r.url("GET", "/hello")
    def hello(data, context):
        return {"hi": True}

    assert r.routes == ["hello"]
    assert call(r, "GET", "/hello").body == '{"hi":true}'


def test_responses_and_errors():
    r = router()
    r.url("GET", "/created", lambda d, c: Response({"n": 1}, 201, {"X-Id": "9"}, ["a=1", "b=2"]), name="created")
    r.url("GET", "/empty", lambda d, c: Response("ignored", 204), name="empty")
    r.url("GET", "/none", lambda d, c: None, name="none")

    def teapot(d, c):
        raise Error(418, "short and stout")

    def boom(d, c):
        raise RuntimeError("secret detail")

    r.url("GET", "/teapot", teapot)
    r.url("GET", "/boom", boom)
    r.url("GET", "/bad", lambda d, c: Response("x", 42), name="bad")
    r.url("GET", "/fail0", lambda d, c: (_ for _ in ()).throw(Error(0, "x")), name="fail0")

    created = call(r, "GET", "/created")
    assert (created.status, created.headers["x-id"], created.body, created.cookies) == (201, "9", '{"n":1}', ["a=1", "b=2"])
    empty = call(r, "GET", "/empty")
    assert (empty.status, empty.body, "content-type" in empty.headers) == (204, "", False)
    assert call(r, "GET", "/none").body == ""
    assert call(r, "GET", "/teapot").body == '{"error":"short and stout"}'
    for path in ("/boom", "/bad", "/fail0"):
        res = call(r, "GET", path)
        assert (res.status, res.body) == (500, '{"error":"Internal Server Error"}')


def test_authenticator():
    def authenticate(request):
        token = request.headers.get("authorization")
        if token == "down":
            raise RuntimeError("jwks unreachable")
        return Principal("u1", {"r": "x"}) if token == "ok" else None

    r = router(authenticate=authenticate)
    r.url("GET", "/me", lambda d, c: {"sub": c.auth.subject}, name="me")
    r.url("GET", "/open", lambda d, c: "hi", public=True, name="open")
    res = call(r, "GET", "/me")
    assert (res.status, res.headers["www-authenticate"]) == (401, "Bearer")
    assert call(r, "GET", "/me", headers={"Authorization": "down"}).status == 503
    assert call(r, "GET", "/me", headers={"Authorization": "ok"}).body == '{"sub":"u1"}'
    assert call(r, "GET", "/open").status == 200


def test_request_option_exposes_original():
    r = router()
    r.url("POST", "/raw", lambda d, c: {"body": c.request.body.decode(), "m": c.request.method}, request=True, name="raw")
    assert json.loads(call(r, "POST", "/raw", "a=1", "application/x-www-form-urlencoded").body) == {"body": "a=1", "m": "POST"}


def test_rate_limit():
    now = [1000.0]
    r = router(rate_limit=RateLimit(2, 10, trust_proxy=True))
    r._limiter.clock = lambda: now[0]
    r.url("GET", "/", echo)
    hit = lambda ip="": call(r, "GET", "/", headers={"X-Forwarded-For": f"{ip}, 10.0.0.1"} if ip else None)
    hit("1.1.1.1"), hit("1.1.1.1")
    limited = hit("1.1.1.1")
    assert (limited.status, limited.headers["retry-after"], limited.body) == (429, "10", '{"error":"Too many requests"}')
    assert hit("2.2.2.2").status == 200
    now[0] += 9.5
    assert hit("1.1.1.1").headers["retry-after"] == "1"
    now[0] += 1
    assert hit("1.1.1.1").status == 200
    with pytest.raises(ValueError, match="needs a key function"):
        router(rate_limit=RateLimit(1, 1))


def test_rate_limit_bounds_clients(monkeypatch):
    monkeypatch.setattr(fn, "MAX_TRACKED_CLIENTS", 5)
    limiter = fn._Limiter(RateLimit(1, 3600, key=lambda req: req.url))
    for i in range(20):
        limiter.check(fn.Request("GET", f"/{i}", {}))
    assert len(limiter.windows) == 5


def test_cron_validation():
    assert fn.normalize_cron("  */5  *  * jan MON-FRI ") == "*/5 * * jan MON-FRI"
    assert fn.normalize_cron("﻿0 5 * * *") == "0 5 * * *"
    bad = {
        "* * * *": "expected 5 fields",
        "": "got 1",
        "60 * * * *": "outside 0-59",
        "* * * * x": "outside 0-7",
        "5-1 * * * *": "range",
        "*/0 * * * *": "step",
        "0 0 30 feb *": "February never has day 30",
        "0 0 1 13 *": "outside 1-12",
    }
    for expression, message in bad.items():
        with pytest.raises(ValueError, match=message):
            fn.normalize_cron(expression)


# --- WSGI ---


def test_wsgi_entry_point():
    import io

    r = router()
    r.url("POST", "/items/{id}", lambda d, c: Response(d, 201, cookies=["a=1"]), name="item")
    seen = {}
    environ = {
        "REQUEST_METHOD": "POST",
        "PATH_INFO": "/items/7",
        "QUERY_STRING": "q=1",
        "CONTENT_TYPE": "application/json",
        "CONTENT_LENGTH": "7",
        "wsgi.input": io.BytesIO(b'{"n":2}'),
    }

    def start(status, headers):
        seen["status"], seen["headers"] = status, headers

    body = b"".join(r(environ, start))
    assert seen["status"] == "201 Created"
    assert ("set-cookie", "a=1") in seen["headers"]
    assert json.loads(body) == {"id": "7", "n": 2, "q": "1"}


# --- Lambda ---


def http_event(method, path, query="", body=None, headers=None, base64_encoded=False):
    event = {"rawPath": path, "rawQueryString": query, "requestContext": {"http": {"method": method}}}
    if body is not None:
        event["body"] = body
    if headers:
        event["headers"] = headers
    if base64_encoded:
        event["isBase64Encoded"] = True
    return event


def test_lambda_http_event():
    r = router()
    r.url("POST", "/items/{id}", echo)
    handler = r.lambda_handler()
    res = handler(http_event("post", "/items/7", "a=1", '{"id":"b","n":2}', {"Content-Type": "application/json"}))
    assert (res["statusCode"], json.loads(res["body"])) == (200, {"a": "1", "id": "7", "n": 2})
    encoded = base64.b64encode(b"x=1").decode()
    res = handler(http_event("POST", "/items/7", "", encoded, {"content-type": "application/x-www-form-urlencoded"}, True))
    assert json.loads(res["body"]) == {"id": "7", "x": "1"}
    assert handler(http_event("GET", "/nope"))["statusCode"] == 404
    assert handler(http_event("POST", "/items/1", "", "{", {"content-type": "application/json"}))["statusCode"] == 400


def test_lambda_head_falls_back_to_get_and_any_has_no_body():
    r = router()
    r.url("GET", "/g", echo, name="g")
    r.url("*", "/any", echo, name="any")
    handler = r.lambda_handler()
    for path in ("/g", "/any"):
        res = handler(http_event("HEAD", path))
        assert (res["statusCode"], res["body"]) == (200, "")


def test_lambda_authenticates_before_routing_and_parsing():
    r = router(authenticate=lambda request: None)
    r.url("POST", "/me", echo, name="me")
    r.url("GET", "/open", echo, public=True, name="open")
    handler = r.lambda_handler()
    bad_invoke = http_event("POST", "/me", "", json.dumps("not an object"), {"content-type": fn.INVOKE_CONTENT_TYPE})
    for event in (http_event("GET", "/nope"), http_event("POST", "/me", "", "{", {"content-type": "application/json"}), bad_invoke):
        assert handler(event)["statusCode"] == 401
    assert handler(http_event("GET", "/open"))["statusCode"] == 200


def test_method_mismatch_needs_token_on_lambda_and_gcp():
    def authenticate(request):
        return Principal("u") if request.headers.get("x-auth-token") == "good" else None

    r = router(authenticate=authenticate)
    r.url("GET", "/me", echo, name="me")
    handler = r.lambda_handler()
    assert handler(http_event("POST", "/me"))["statusCode"] == 401
    res = handler(http_event("POST", "/me", "", "", {"x-auth-token": "good"}))
    assert (res["statusCode"], res["headers"]["allow"]) == (405, "GET, HEAD")
    handle = r.gcp_handler()
    assert handle(FakeRequest("POST", "/me"))[1] == 401
    _, status, headers = handle(FakeRequest("POST", "/me", headers=[("x-auth-token", "good")]))
    assert status == 405 and ("allow", "GET, HEAD") in headers


def invoke_event(path, payload):
    return http_event("POST", path, "", json.dumps(payload), {"content-type": fn.INVOKE_CONTENT_TYPE})


def test_lambda_invoke_protocol_and_trust():
    r = router()
    r.url("POST", "/items/{id}", lambda d, c: {"input": d, "auth": c.auth.subject if c.auth else None}, name="item")
    payload = {"input": {"a": 1}, "context": {"auth": {"subject": "u9", "claims": {"r": "x"}}}}
    untrusted = r.lambda_handler()(invoke_event("/items/5", payload))
    assert json.loads(untrusted["body"])["auth"] is None
    trusted = r.lambda_handler(trust_context=True)(invoke_event("/items/5", payload))
    assert json.loads(trusted["body"]) == {"input": {"a": 1}, "auth": "u9"}
    bad = r.lambda_handler()(invoke_event("/items/5", {"context": {}}))
    assert bad["statusCode"] == 400 and "Malformed invoke payload" in bad["body"]
    odd = r.lambda_handler()(invoke_event("/items/5", {"input": {}, "context": "x", "request": 5}))
    assert odd["statusCode"] == 200


def test_lambda_invoke_original_request():
    r = router()
    r.url(
        "POST",
        "/hook/{name}",
        lambda d, c: {"body": c.request.body.decode(), "url": c.request.url, "sig": c.request.headers["x-sig"]},
        request=True,
        name="hook",
    )
    payload = {
        "input": {},
        "request": {"method": "POST", "url": "https://app.example.com/hook/stripe?x=1", "headers": {"X-Sig": "abc"},
                    "body": base64.b64encode(b"raw").decode()},
    }
    res = r.lambda_handler(trust_context=True)(invoke_event("/anything", payload))
    assert json.loads(res["body"]) == {"body": "raw", "url": "https://app.example.com/hook/stripe?x=1", "sig": "abc"}


def test_lambda_cookies_in_response():
    r = router()
    r.url("GET", "/c", lambda d, c: Response("x", cookies=["a=1", "b=2"]), name="c")
    assert r.lambda_handler()(http_event("GET", "/c"))["cookies"] == ["a=1", "b=2"]


def test_lambda_scheduled_event(monkeypatch):
    monkeypatch.setenv("CRON_SECRET", "s3")
    r = router()
    seen = {}
    r.url("POST", "/job", lambda d, c: seen.update(data=d, request=c.request) or "done", schedule="0 * * * *", request=True, name="job")
    res = r.lambda_handler()(
        {"source": "aws.events", "detail-type": "Scheduled Event", "time": "t1", "resources": ["arn:rule"], "cloudgear": {"query": {"a": "1"}}}
    )
    assert (res["statusCode"], res["body"]) == (200, '"done"')
    assert seen["data"] == {"scheduledTime": "t1", "rule": "arn:rule", "query": {"a": "1"}}
    assert seen["request"].url.endswith("?a=1")
    assert seen["request"].headers["authorization"] == "Bearer s3"
    assert seen["request"].headers["user-agent"] == "vercel-cron/1.0"


def test_async_failures_raise_for_retry():
    r = router()

    def bad(d, c):
        raise Error(400, "bad")

    r.url("POST", "/job", bad, schedule="0 * * * *", name="job")
    with pytest.raises(RuntimeError, match="Scheduled run failed with status 400"):
        r.lambda_handler()({"source": "aws.events"})
    r2 = router()
    r2.url("POST", "/e", bad, on="x.y", name="e")
    assert r2.lambda_handler()({"source": "app", "detail-type": "x.y", "detail": {}})["statusCode"] == 400


def test_bus_event_and_route_selection():
    r = router()
    seen = {}
    r.url("POST", "/a", echo, on="other", name="a")
    r.url("POST", "/b", lambda d, c: seen.update(data=d, event=c.event), on=["order.created"], name="b")
    handler = r.lambda_handler()
    handler({"id": "e1", "source": "shop", "detail-type": "order.created", "time": "t", "detail": {"n": 1}})
    assert seen["data"] == {"n": 1}
    assert (seen["event"].id, seen["event"].type, seen["event"].source, seen["event"].time) == ("e1", "order.created", "shop", "t")
    handler({"source": "shop", "detail-type": "order.created", "detail": [1]})
    assert seen["data"] == {"detail": [1]}
    with pytest.raises(ValueError, match="No route handles the event event"):
        handler({"source": "shop", "detail-type": "unknown", "detail": {}})

    s = router()
    s.url("POST", "/a", lambda d, c: "a", schedule="0 * * * *", name="a")
    s.url("POST", "/b", lambda d, c: "b", schedule="5 * * * *", name="b")
    with pytest.raises(ValueError, match="route="):
        s.lambda_handler()({"source": "aws.events"})
    assert s.lambda_handler(route="b")({"source": "aws.events"})["body"] == '"b"'
    with pytest.raises(ValueError, match="does not declare"):
        r.lambda_handler(route="a")({"source": "aws.events"})


def test_unknown_events_rejected():
    r = router()
    for event in ({}, {"source": "other"}, {"source": "aws.events", "detail-type": None}, []):
        with pytest.raises(ValueError, match="unsupported event"):
            r.lambda_handler()(event)


def test_invalid_base64_is_rejected_and_odd_events_do_not_crash():
    r = router()
    r.url("POST", "/x", echo)
    handler = r.lambda_handler()
    assert handler(http_event("POST", "/x", "", "!!!", {}, True))["statusCode"] == 400
    odd = {"rawPath": 5, "rawQueryString": None, "headers": ["x"], "body": 7, "cookies": "a", "requestContext": {"http": {"method": "POST"}}}
    assert handler(odd)["statusCode"] == 404


def test_bad_forwarded_url_and_base64_are_400_after_auth():
    r = router()
    r.url("POST", "/x", echo)
    handler = r.lambda_handler(trust_context=True)
    request = {"method": "POST", "url": "http://[bad", "headers": {}}
    assert handler(invoke_event("/x", {"input": {}, "request": request}))["statusCode"] == 400
    request = {"method": "POST", "url": "https://h/x", "headers": {}, "body": "!!!"}
    r.url("POST", "/y", echo, request=True, name="y")
    assert handler(invoke_event("/y", {"input": {}, "request": {**request, "url": "https://h/y"}}))["statusCode"] == 400


def test_nan_is_rejected_both_ways():
    r = router()
    r.url("POST", "/x", lambda d, c: {"v": float("nan")}, name="x")
    r.url("POST", "/y", echo, name="y")
    assert call(r, "POST", "/x").status == 500
    assert call(r, "POST", "/y", '{"a":NaN}', "application/json").status == 400


def test_wsgi_rejects_bad_content_length_and_ignores_double_slash_host():
    import io

    r = router()
    r.url("GET", "/n", echo)
    seen = {}
    environ = {"REQUEST_METHOD": "GET", "PATH_INFO": "/n", "CONTENT_LENGTH": "abc", "wsgi.input": io.BytesIO()}
    r(environ, lambda status, headers: seen.update(status=status))
    assert seen["status"].startswith("400")
    assert call(r, "GET", "//evil.com/n").status == 404


def test_wsgi_reads_chunked_bodies_and_caps_size():
    import io

    from cloudgear.functions import MAX_BODY_BYTES

    r = router()
    r.url("POST", "/n", echo)

    def run(**extra):
        seen = {}
        environ = {"REQUEST_METHOD": "POST", "PATH_INFO": "/n", "CONTENT_TYPE": "application/json", **extra}
        out = b"".join(r(environ, lambda status, headers: seen.update(status=status)))
        return seen["status"], out

    chunked = {"HTTP_TRANSFER_ENCODING": "chunked", "wsgi.input": io.BytesIO(b'{"n":"' + b"1" * 200000 + b'"}')}
    status, out = run(**chunked)
    assert status.startswith("200") and len(json.loads(out)["n"]) == 200000
    big = io.BytesIO(b"x" * (MAX_BODY_BYTES + 1))
    assert run(**{"HTTP_TRANSFER_ENCODING": "chunked", "wsgi.input": big})[0].startswith("413")
    assert run(CONTENT_LENGTH=str(MAX_BODY_BYTES + 1), **{"wsgi.input": io.BytesIO()})[0].startswith("413")
    assert run(**{"wsgi.input": io.BytesIO(b"{}")})[0].startswith("200")


def test_request_view_on_every_entry_point():
    r = router()
    seen = {}
    r.url("POST", "/items/{id}", lambda d, c: seen.update(request=c.request), request=True, name="items", schedule="0 * * * *")
    r.handle("POST", "/items/7?id=1&a=2&a=3", {"Cookie": "s=%C3%A9"}, b'{"n":1}')
    assert seen["request"].query == {"id": "7", "a": ["2", "3"]}
    assert seen["request"].cookies == {"s": "é"}

    event = http_event("POST", "/items/7", "id=1&a=2", base64.b64encode(b'{"n":1}').decode(), {"content-type": "application/json"}, True)
    event["cookies"] = ["s=%C3%A9", "t=2"]
    r.lambda_handler()(event)
    assert seen["request"].query == {"id": "7", "a": "2"}
    assert seen["request"].cookies == {"s": "é", "t": "2"}
    assert seen["request"].parsed_body == {"n": 1}

    payload = {
        "input": {},
        "request": {"method": "POST", "url": "https://app.example.com/items/9?id=x&k=v", "headers": {"cookie": "s=1"},
                    "body": base64.b64encode(b"raw").decode()},
    }
    r.lambda_handler(trust_context=True)(invoke_event("/anything", payload))
    assert seen["request"].query == {"id": "9", "k": "v"}
    assert seen["request"].cookies == {"s": "1"}


class FakeHeaders:
    def __init__(self, pairs):
        self.pairs = pairs

    def keys(self):
        return [k for k, _ in self.pairs]

    def getlist(self, name):
        return [v for k, v in self.pairs if k == name]


class FakeRequest:
    def __init__(self, method, target, body=b"", headers=()):
        self.method = method
        self.environ = {"RAW_URI": target}
        self.headers = FakeHeaders(list(headers))
        self._body = body

    def get_data(self):
        return self._body


def gcp_router():
    return Router("gcp")


def test_gcp_handler_serves_routes():
    r = gcp_router()
    r.url("post", "/items/{id}", echo)
    handle = r.gcp_handler()
    body, status, headers = handle(FakeRequest("POST", "/items/7?a=1", b'{"n":2}', [("content-type", "application/json")]))
    assert status == 200 and json.loads(body) == {"a": "1", "id": "7", "n": 2}
    assert ("content-type", "application/json") in headers
    assert handle(FakeRequest("GET", "/nope"))[1] == 404
    assert handle(FakeRequest("POST", "/items/1", b"{", [("content-type", "application/json")]))[1] == 400


def test_gcp_handler_writes_cookies_and_bytes():
    r = gcp_router()
    r.url("get", "/c", lambda d, c: Response(None, 200, {}, ["a=1", "b=2"]), name="c")
    r.url("get", "/b", lambda d, c: fn.respond_bytes(b"\xff\x00", "image/png"), name="b")
    handle = r.gcp_handler()
    _, _, headers = handle(FakeRequest("GET", "/c"))
    assert [v for k, v in headers if k == "set-cookie"] == ["a=1", "b=2"]
    body, _, headers = handle(FakeRequest("GET", "/b"))
    assert body == b"\xff\x00" and ("content-type", "image/png") in headers


def test_gcp_handler_head_and_authentication():
    r = Router("gcp", authenticate=lambda req: Principal("u") if req.headers.get("authorization") == "Bearer ok" else None)
    r.url("get", "/g", echo)
    handle = r.gcp_handler()
    assert handle(FakeRequest("GET", "/g"))[1] == 401
    body, status, _ = handle(FakeRequest("HEAD", "/g", headers=[("authorization", "Bearer ok")]))
    assert status == 200 and body == b""


def test_gcp_handler_never_trusts_context():
    r = gcp_router()
    seen = []
    r.url("post", "/p", lambda d, c: seen.append((d, c.auth)))
    payload = json.dumps({"input": {"a": 1}, "context": {"auth": {"subject": "admin"}}}).encode()
    _, status, _ = r.gcp_handler()(FakeRequest("POST", "/p", payload, [("content-type", fn.INVOKE_CONTENT_TYPE)]))
    assert status == 200 and seen == [({"a": 1}, None)]


def test_gcp_handler_prepare_retries():
    r = gcp_router()
    r.url("get", "/g", echo)
    calls = []

    def prepare():
        calls.append(1)
        if len(calls) == 1:
            raise RuntimeError("boom")

    handle = r.gcp_handler(prepare=prepare)
    assert handle(FakeRequest("GET", "/g"))[1] == 500
    assert handle(FakeRequest("GET", "/g"))[1] == 200 and len(calls) == 2


def test_foreign_answers_500_in_process():
    r = router()
    r.foreign("post", "/hook", zip="./hook.zip", name="hook")
    assert r.routes == ["hook"]
    assert call(r, "POST", "/hook").status == 500
    with pytest.raises(ValueError, match="needs a zip"):
        r.foreign("post", "/x", zip="")


def test_gcp_handler_keeps_binary_bodies():
    r = gcp_router()
    seen = []
    r.url("post", "/b", lambda d, c: seen.append(c.request.body), request=True)
    _, status, _ = r.gcp_handler()(FakeRequest("POST", "/b", b"a\xff\xfeb", [("content-type", "application/octet-stream")]))
    assert status == 200 and seen == [b"a\xff\xfeb"]


def test_gcp_handler_rejects_control_characters_in_headers():
    r = gcp_router()
    r.url("get", "/h", lambda d, c: Response(None, 200, {"x-a": "b\r\nset-cookie: c=d"}), name="h")
    r.url("get", "/c", lambda d, c: Response(None, 200, {}, ["a=1\r\nx: y"]), name="c")
    handle = r.gcp_handler()
    for path in ("/h", "/c"):
        body, status, _ = handle(FakeRequest("GET", path))
        assert status == 500 and json.loads(body) == {"error": "Internal Server Error"}


def test_foreign_rejects_unknown_architecture():
    r = router()
    with pytest.raises(ValueError, match="architecture"):
        r.foreign("post", "/x", zip="x.zip", architecture="mips")
    r.foreign("post", "/y", zip="y.zip", architecture="arm64")


def test_oversized_body_answers_413_before_authentication():
    from cloudgear.functions import MAX_BODY_BYTES

    r = router(authenticate=lambda request: None)
    r.url("POST", "/n", echo)
    res = call(r, "POST", "/n", body="x" * (MAX_BODY_BYTES + 1))
    assert res.status == 413


def test_wsgi_rate_limit_falls_back_to_remote_addr():
    router = Router("aws", rate_limit=RateLimit(1, 60, None, False, 2))

    def call(addr):
        seen = []
        environ = {"REQUEST_METHOD": "GET", "PATH_INFO": "/none", "HTTP_X_FORWARDED_FOR": "1.1.1.1", "REMOTE_ADDR": addr, "wsgi.input": io.BytesIO()}
        router(environ, lambda status, headers: seen.append(status))
        return seen[0]

    assert [call("10.0.0.1"), call("10.0.0.2"), call("10.0.0.1")] == ["404 Not Found", "404 Not Found", "429 Too Many Requests"]


def test_wsgi_failed_body_read_answers_400():
    class Broken:
        def read(self, count):
            raise OSError("reset")

    router = Router("aws")
    router.url("POST", "/n", lambda data, context: {"ok": True})
    for extra in ({"CONTENT_LENGTH": "5"}, {"HTTP_TRANSFER_ENCODING": "chunked"}):
        seen = []
        router({"REQUEST_METHOD": "POST", "PATH_INFO": "/n", "wsgi.input": Broken(), **extra}, lambda status, headers: seen.append(status))
        assert seen[0].startswith("400"), extra
