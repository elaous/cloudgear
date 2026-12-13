import base64
import json
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest

from cloudgear.functions import Response, Router, respond_bytes

from test_functions_remote import Credentials, function_handler, servers  # noqa: F401


@pytest.fixture
def listening(monkeypatch, tmp_path):
    monkeypatch.delenv("CLOUDGEAR_ENDPOINTS", raising=False)
    monkeypatch.delenv("CLOUDGEAR_ENDPOINTS_FILE", raising=False)
    monkeypatch.delenv("AWS_LAMBDA_FUNCTION_NAME", raising=False)
    monkeypatch.chdir(tmp_path)
    (tmp_path / "pyproject.toml").write_text("")
    router = Router("aws")
    router.url("GET", "/items/{id}", lambda d, c: d, name="item")
    router.url("POST", "/items", lambda d, c: d, name="create")
    urls = router.listen(0)
    yield router, urls
    router.close()


def test_listen_fetch_and_urls(listening):
    router, urls = listening
    assert urls["item"].startswith("http://localhost:") and urls["item"].endswith("/items/{id}")
    assert router.fetch("item", params={"id": "a b"}, query={"q": 1}).json() == {"id": "a b", "q": "1"}
    assert router.fetch("create", body={"n": 2}).json() == {"n": 2}
    assert router.fetch("create", form={"a": 1}).json() == {"a": "1"}
    assert router.fetch_path("/items/9?x=1").json() == {"id": "9", "x": "1"}


def test_fetch_errors(listening):
    router, _ = listening
    cases = [
        (lambda: router.fetch("nope"), 'No route named "nope"; known routes: item, create'),
        (lambda: router.fetch("item"), 'needs the path parameter "id"'),
        (lambda: router.fetch("item", params={"id": 1, "z": 2}), 'has no path parameter "z"'),
        (lambda: router.fetch("item", params={"id": ".."}), 'cannot be ".."'),
        (lambda: router.fetch("item", params={"id": 1}, body="x"), "A GET request cannot have a body"),
        (lambda: router.fetch_path("https://evil.com/items"), "the router owns the host"),
        (lambda: router.fetch_path("//evil.com/items"), "the router owns the host"),
        (lambda: router.fetch_path("/zzz"), 'No route matches "/zzz"'),
        (lambda: router.fetch_path("/items/1", method="DELETE"), "Method DELETE is not allowed"),
    ]
    for call, message in cases:
        with pytest.raises(ValueError, match=message):
            call()


def test_ambiguous_path_needs_a_method(listening):
    router, _ = listening
    router.url("DELETE", "/items", lambda d, c: d, name="remove")
    with pytest.raises(ValueError, match="pass method="):
        router.fetch_path("/items")


def test_url_from_encodes(listening):
    router, _ = listening
    assert router.url_from("item", {"id": "a/b c"}).endswith("/items/a%2Fb%20c")


def test_encoded_dot_segments_and_empty_paths(listening):
    router, _ = listening
    assert router.fetch_path("/items/%2e%2e/items/5").json() == {"id": "5"}
    router.url("GET", "/", lambda d, c: d, name="root")
    assert router.fetch_path("?a=1").json() == {"a": "1"}


def test_listen_twice_fails(listening):
    router, _ = listening
    with pytest.raises(RuntimeError, match="already listening"):
        router.listen(0)


def test_urls_when_not_listening_or_remote(monkeypatch, tmp_path):
    monkeypatch.delenv("CLOUDGEAR_ENDPOINTS", raising=False)
    monkeypatch.delenv("CLOUDGEAR_ENDPOINTS_FILE", raising=False)
    monkeypatch.chdir(tmp_path)
    (tmp_path / "pyproject.toml").write_text("")
    local = Router("aws")
    local.url("GET", "/a", lambda d, c: d, name="a")
    with pytest.raises(RuntimeError, match="call listen\\(\\) first"):
        local.urls()
    remote = Router("aws", endpoints={"GET /a": "https://f.example/"})
    remote.url("GET", "/a", lambda d, c: d, name="a")
    assert remote.urls() == {"a": "https://f.example/a"}
    with pytest.raises(RuntimeError, match="Remote mode needs deployed endpoints"):
        Router("aws", mode="remote").urls()


def test_api_domain_and_cdn_kinds():
    from cloudgear.endpoints import Api, Endpoints
    from cloudgear import fetch

    def build(cert=None):
        router = Router("aws", mode="remote", cert_domain=cert)
        router._remote.endpoints = None
        router._remote._done, router._remote._loaded = True, Endpoints({"GET /a": "https://f/"}, api=Api("api.example.com", "https://d1.cloudfront.net"))
        router.url("GET", "/a", lambda d, c: d, name="a")
        return router

    router = build()
    target = fetch.resolver(router)(router._routes[0])
    assert (target.kind, target.base) == ("cdn", "https://api.example.com")
    router = build("cert.example.com")
    target = fetch.resolver(router)(router._routes[0])
    assert (target.kind, target.base) == ("api", "https://cert.example.com")


def test_fetch_path_to_function_url_uses_invoke_protocol(servers):
    captured = {}
    server = servers(function_handler(captured, 202, b'{"done":true}'))
    router = Router("aws", endpoints={"POST /items/{id}": server.url}, credentials=Credentials, region="eu-west-1")
    router.url("POST", "/items/{id}", lambda d, c: None, name="item")
    res = router.fetch_path("/items/7?q=1", method="POST", body='{"n":2}', headers={"Content-Type": "application/json"})
    assert (res.status, res.json()) == (202, {"done": True})
    assert captured["body"]["input"] == {"id": "7", "q": "1", "n": 2}


def test_fetch_via_cdn_sets_payload_digest():
    seen = {}

    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            seen["path"] = self.path
            seen["digest"] = self.headers.get("x-amz-content-sha256")
            self.rfile.read(int(self.headers.get("content-length", 0)))
            self.send_response(200)
            self.send_header("content-length", "2")
            self.end_headers()
            self.wfile.write(b"ok")

        def log_message(self, *args):
            pass

    httpd = HTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    try:
        base = f"http://127.0.0.1:{httpd.server_port}/"
        router = Router("aws", endpoints=None, mode="local")
        router.url("POST", "/items/{id}", lambda d, c: d, name="item")
        res = router.fetch_via(base, "item", params={"id": 3}, body="abc")
        assert res.text() == "ok"
        assert seen == {"path": "/items/3", "digest": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}
        router.fetch_via(base, "/items/4?z=1", method="POST")
        assert seen["path"] == "/items/4?z=1" and seen["digest"]
    finally:
        httpd.shutdown()


def test_binary_responses_and_prepare():
    import io

    router = Router("aws")
    router.url("GET", "/img", lambda d, c: respond_bytes(b"\x00\x01\x02\xff", "image/png"), name="img")
    event = {"rawPath": "/img", "requestContext": {"http": {"method": "GET"}}}
    res = router.lambda_handler()(event)
    assert res["isBase64Encoded"] and base64.b64decode(res["body"]) == b"\x00\x01\x02\xff"
    assert res["headers"]["content-type"] == "image/png"
    seen = {}
    body = b"".join(router({"REQUEST_METHOD": "GET", "PATH_INFO": "/img", "wsgi.input": io.BytesIO()}, lambda s, h: seen.update(h=dict(h))))
    assert body == b"\x00\x01\x02\xff" and seen["h"]["content-type"] == "image/png"

    calls, state = [], {"fail": True}

    def prepare():
        calls.append(1)
        if state["fail"]:
            raise RuntimeError("cold")

    handler = router.lambda_handler(prepare=prepare)
    res = handler(event)
    assert res["statusCode"] == 500 and "Function initialization failed" in res["body"]
    state["fail"] = False
    assert handler(event)["statusCode"] == 200
    handler(event)
    assert len(calls) == 2
    with pytest.raises(RuntimeError):
        failing = router.lambda_handler(prepare=lambda: (_ for _ in ()).throw(RuntimeError("x")))
        failing({"source": "aws.events"})


def test_client_path_normalisation():
    from cloudgear.fetch import _parse_client_path, _query_text

    assert _parse_client_path("/a?x=%2e&y=%2E%2e") == ("/a", "x=%2e&y=%2E%2e")
    assert _parse_client_path("/a%2eb")[0] == "/a%2eb"
    assert _parse_client_path("/x/%2e%2e/y")[0] == "/y"
    assert _parse_client_path("/items/a b")[0] == "/items/a%20b"
    assert _parse_client_path("/items/é")[0] == "/items/%C3%A9"
    assert _parse_client_path("\\evil.com/x")[0] == "/evil.com/x"
    assert _parse_client_path("/a#frag")[1] == ""
    assert _query_text({"a": None, "b": True, "c": [1, 2]}) == "b=true&c=1&c=2"
    assert _query_text("?a=b c") == "a=b+c"


def test_non_cdn_write_overrides_digest_header():
    from cloudgear.fetch import _add_cdn_digest, _set_digest

    headers = {"X-Amz-Content-Sha256": "zz"}
    _set_digest(headers, b"")
    assert list(headers) == ["x-amz-content-sha256"] and headers["x-amz-content-sha256"] != "zz"
    kept = {"x-amz-content-sha256": "zz"}
    _add_cdn_digest(kept, "POST", b"x")
    assert kept["x-amz-content-sha256"] == "zz"


def test_router_timeout_must_be_positive():
    for bad in (0, -1):
        with pytest.raises(ValueError, match="timeout must be positive"):
            Router("aws", timeout=bad)
