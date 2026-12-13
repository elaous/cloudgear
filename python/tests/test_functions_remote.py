import base64
import json
import threading
import time
from http.server import BaseHTTPRequestHandler, HTTPServer

import jwt as pyjwt
import pytest
from cryptography.hazmat.primitives.asymmetric import ec, rsa
from jwt.algorithms import ECAlgorithm

from cloudgear.auth import jwt_auth
from cloudgear.endpoints import DEFAULT_ENDPOINTS_FILE, load_endpoints
from cloudgear.functions import Context, Error, Request, Response, Router


class Server:
    def __init__(self, handler):
        self.httpd = HTTPServer(("127.0.0.1", 0), handler)
        self.thread = threading.Thread(target=self.httpd.serve_forever, daemon=True)
        self.thread.start()
        self.url = f"http://127.0.0.1:{self.httpd.server_port}"

    def close(self):
        self.httpd.shutdown()
        self.httpd.server_close()


@pytest.fixture
def servers():
    opened = []

    def start(handler):
        server = Server(handler)
        opened.append(server)
        return server

    yield start
    for server in opened:
        server.close()


def make_key(kid):
    private = ec.generate_private_key(ec.SECP256R1())
    jwk = json.loads(ECAlgorithm(ECAlgorithm.SHA256).to_jwk(private.public_key()))
    jwk.update(kid=kid, alg="ES256", use="sig")
    return private, jwk


def jwks_handler(state):
    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            body = json.dumps({"keys": state["keys"]}).encode()
            self.send_response(200)
            self.send_header("content-type", "application/json")
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args):
            pass

    return Handler


def token(private, kid, issuer, **claims):
    payload = {"iss": issuer, "sub": "u1", "aud": "api", "exp": int(time.time()) + 3600, "role": "admin", **claims}
    payload = {k: v for k, v in payload.items() if v is not None}
    return pyjwt.encode(payload, private, algorithm="ES256", headers={"kid": kid})


def request(header, value):
    return Request("GET", "/", {header: value} if value else {})


def test_jwt_auth_accepts_and_rejects(servers):
    private, jwk = make_key("k1")
    server = servers(jwks_handler({"keys": [jwk]}))
    auth = jwt_auth(server.url, audience=["api"])
    principal = auth(request("authorization", "Bearer " + token(private, "k1", server.url)))
    assert principal.subject == "u1" and principal.claims["role"] == "admin"
    rejected = {
        "missing": "",
        "not bearer": token(private, "k1", server.url),
        "expired": "Bearer " + token(private, "k1", server.url, exp=int(time.time()) - 3600),
        "wrong issuer": "Bearer " + token(private, "k1", "https://other"),
        "wrong aud": "Bearer " + token(private, "k1", server.url, aud="x"),
        "no subject": "Bearer " + token(private, "k1", server.url, sub=None),
        "garbage": "Bearer a.b.c",
        "unsigned": "Bearer eyJhbGciOiJub25lIn0.e30.",
    }
    for name, value in rejected.items():
        assert auth(request("authorization", value)) is None, name


def test_jwt_auth_rejects_shared_secret_algorithm(servers):
    _, jwk = make_key("k1")
    server = servers(jwks_handler({"keys": [jwk]}))
    auth = jwt_auth(server.url)
    forged = pyjwt.encode({"iss": server.url, "sub": "u1"}, "x" * 32, algorithm="HS256")
    assert auth(request("authorization", f"Bearer {forged}")) is None


def test_jwt_auth_custom_header_ignores_iat_and_refreshes_keys(servers):
    private, jwk = make_key("k1")
    state = {"keys": [jwk]}
    server = servers(jwks_handler(state))
    auth = jwt_auth(server.url, header="X-Token", refresh_cooldown=0)
    assert auth.header == "x-token"
    future = token(private, "k1", server.url, iat=int(time.time()) + 3600)
    assert auth(request("x-token", future)) is not None
    assert auth(request("x-token", "Bearer " + future)) is not None
    rotated, new_jwk = make_key("k2")
    state["keys"] = [new_jwk]
    assert auth(request("x-token", token(rotated, "k2", server.url))) is not None


def test_jwt_auth_unreachable_jwks_raises(servers):
    private, jwk = make_key("k1")
    server = servers(jwks_handler({"keys": [jwk]}))
    signed = token(private, "k1", server.url)
    server.close()
    auth = jwt_auth(server.url, timeout=1)
    with pytest.raises(Exception):
        auth(request("authorization", "Bearer " + signed))


def test_jwt_auth_needs_issuer():
    with pytest.raises(ValueError):
        jwt_auth("")


def test_router_returns_503_when_jwks_unreachable(servers):
    private, jwk = make_key("k1")
    server = servers(jwks_handler({"keys": [jwk]}))
    signed = token(private, "k1", server.url)
    server.close()
    router = Router("aws", authenticate=jwt_auth(server.url, timeout=1))
    router.url("GET", "/me", lambda d, c: "x", name="me")
    res = router.handle("GET", "/me", {"authorization": "Bearer " + signed})
    assert res.status == 503


# --- endpoints ---


def test_load_endpoints_env_file_and_find_up(tmp_path, monkeypatch):
    monkeypatch.delenv("CLOUDGEAR_ENDPOINTS_FILE", raising=False)
    monkeypatch.setenv("CLOUDGEAR_ENDPOINTS", '{"GET /a":"https://f/a"}')
    assert load_endpoints("aws").routes == {"GET /a": "https://f/a"}
    monkeypatch.setenv("CLOUDGEAR_ENDPOINTS", "{}")
    assert load_endpoints("aws") is None
    monkeypatch.delenv("CLOUDGEAR_ENDPOINTS")

    file = tmp_path / "e.json"
    file.write_text('{"provider":"aws","routes":{"GET /a":"u"},"auth":"iam","api":{"domain":"api.x.com","url":"https://d.cloudfront.net","via":"cloudfront"}}')
    found = load_endpoints("aws", str(file))
    assert (found.auth, found.api.domain, found.api.via) == ("iam", "api.x.com", "cloudfront")
    with pytest.raises(ValueError, match='deployed for provider "aws", router uses "gcp"'):
        load_endpoints("gcp", str(file))
    file.write_text('{"provider":"aws","routes":{}}')
    assert load_endpoints("aws", str(file)) is None
    assert load_endpoints("aws", str(tmp_path / "missing.json")) is None

    root = tmp_path / "proj"
    (root / ".cloudgear").mkdir(parents=True)
    (root / DEFAULT_ENDPOINTS_FILE).write_text('{"provider":"aws","routes":{"GET /a":"u"}}')
    nested = root / "app" / "cmd"
    nested.mkdir(parents=True)
    monkeypatch.chdir(nested)
    assert load_endpoints("aws") is not None
    (root / "app" / "pyproject.toml").write_text("")
    assert load_endpoints("aws") is None


# --- remote mode ---


class Credentials:
    access_key, secret_key, token = "AKIAEXAMPLE", "secret", None


def function_handler(captured, status=200, reply=b'{"ok":true}', cookies=()):
    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            length = int(self.headers.get("content-length", 0))
            captured["headers"] = {k.lower(): v for k, v in self.headers.items()}
            captured["body"] = json.loads(self.rfile.read(length))
            self.send_response(status)
            self.send_header("content-type", "application/json")
            for cookie in cookies:
                self.send_header("set-cookie", cookie)
            self.send_header("content-length", str(len(reply)))
            self.end_headers()
            self.wfile.write(reply)

        def log_message(self, *args):
            pass

    return Handler


def remote_router(endpoints, **kwargs):
    kwargs.setdefault("credentials", Credentials)
    kwargs.setdefault("region", "eu-west-1")
    router = Router("aws", endpoints=endpoints, **kwargs)

    def local(d, c):
        raise AssertionError("ran locally")

    router.url("POST", "/items/{id}", local, name="item")
    return router


def test_remote_call_signs_and_forwards(servers):
    captured = {}
    server = servers(function_handler(captured, 201))
    router = remote_router({"POST /items/{id}": server.url})
    assert router.mode() == "remote"
    res = router.handle("POST", "/items/7?q=1", {"content-type": "application/json"}, b'{"n":2}')
    assert (res.status, res.body) == (201, '{"ok":true}')
    headers = captured["headers"]
    assert headers["content-type"] == "application/vnd.cloudgear.invoke+json"
    assert headers["x-cloudgear-route"] == "POST /items/{id}"
    assert headers["authorization"].startswith("AWS4-HMAC-SHA256 Credential=AKIAEXAMPLE/")
    assert "/eu-west-1/lambda/aws4_request" in headers["authorization"]
    assert captured["body"]["input"] == {"id": "7", "q": "1", "n": 2}
    assert "request" not in captured["body"]


def test_remote_without_signing_relays_cookies_and_omits_get_body(servers):
    captured = {}
    server = servers(function_handler(captured, cookies=["a=1; Path=/", "b=2; Path=/"]))
    router = Router("aws", endpoints={"GET /c": server.url}, authentication="none")
    router.url("GET", "/c", lambda d, c: None, request=True, name="c")
    res = router.handle("GET", "/c", {"host": "app.example.com"}, b"ignored")
    assert "authorization" not in captured["headers"]
    assert res.cookies == ["a=1; Path=/", "b=2; Path=/"]
    sent = captured["body"]["request"]
    assert sent["url"] == "http://app.example.com/c" and "body" not in sent


def test_remote_forwards_principal_token_and_original_request(servers):
    captured = {}
    server = servers(function_handler(captured))
    private, jwk = make_key("k1")

    class Auth:
        header = "x-token"

        def __call__(self, request):
            from cloudgear.functions import Principal

            return Principal("u1", {"r": "x"})

    router = Router("aws", endpoints={"POST /hook": server.url}, credentials=Credentials, region="eu-west-1", authenticate=Auth())
    router.url("POST", "/hook", lambda d, c: None, request=True, name="hook")
    router.handle("POST", "/hook?x=1", {"x-token": "tok", "x-sig": "abc"}, b"raw")
    assert captured["headers"]["x-token"] == "tok"
    assert captured["body"]["context"]["auth"] == {"subject": "u1", "claims": {"r": "x"}}
    original = captured["body"]["request"]
    assert original["method"] == "POST" and original["url"].endswith("/hook?x=1") and original["headers"]["x-sig"] == "abc"
    assert base64.b64decode(original["body"]) == b"raw"


def test_remote_failures(servers):
    dead = servers(function_handler({}))
    dead.close()
    router = remote_router({"POST /items/{id}": dead.url})
    res = router.handle("POST", "/items/1")
    assert (res.status, res.body) == (502, '{"error":"Function unreachable"}')
    router = remote_router({"GET /other": "http://x"})
    res = router.handle("POST", "/items/1")
    assert res.status == 502 and 'No deployed endpoint for \\"POST /items/{id}\\"' in res.body


def test_remote_signing_needs_region(servers, monkeypatch):
    monkeypatch.delenv("AWS_REGION", raising=False)
    monkeypatch.delenv("AWS_DEFAULT_REGION", raising=False)
    server = servers(function_handler({}))
    router = Router("aws", endpoints={"POST /x": server.url}, credentials=Credentials)
    router.url("POST", "/x", lambda d, c: None, name="x")
    assert router.handle("POST", "/x").status == 502


def test_mode_follows_endpoints(monkeypatch, tmp_path):
    monkeypatch.delenv("CLOUDGEAR_ENDPOINTS", raising=False)
    monkeypatch.delenv("CLOUDGEAR_ENDPOINTS_FILE", raising=False)
    monkeypatch.chdir(tmp_path)
    (tmp_path / "pyproject.toml").write_text("")
    assert Router("aws").mode() == "local"
    monkeypatch.setenv("CLOUDGEAR_ENDPOINTS", '{"GET /a":"http://x"}')
    assert Router("aws").mode() == "remote"
    assert Router("aws", mode="local").mode() == "local"


def test_remote_call_times_out(servers):
    class Slow(BaseHTTPRequestHandler):
        def do_POST(self):
            time.sleep(1.5)

        def log_message(self, *args):
            pass

    server = servers(Slow)
    router = Router("aws", endpoints={"POST /x": server.url}, authentication="none", timeout=0.2)
    router.url("POST", "/x", lambda d, c: None, name="x")
    start = time.monotonic()
    assert router.handle("POST", "/x").status == 502
    assert time.monotonic() - start < 1.2


def test_default_credentials_are_resolved_once(monkeypatch):
    import boto3

    calls = []

    class Session:
        def get_credentials(self):
            calls.append(1)
            return type("C", (), {"get_frozen_credentials": lambda self: Credentials})()

    monkeypatch.setattr(boto3, "Session", Session)
    router = Router("aws", endpoints={"POST /x": "http://127.0.0.1:1"}, region="eu-west-1", timeout=0.2)
    router.url("POST", "/x", lambda d, c: None, name="x")
    router.handle("POST", "/x")
    router.handle("POST", "/x")
    assert len(calls) == 1


def test_jwt_kidless_token_uses_the_only_key(servers):
    private, jwk = make_key("k1")
    server = servers(jwks_handler({"keys": [jwk]}))
    auth = jwt_auth(server.url)
    kidless = pyjwt.encode({"iss": server.url, "sub": "u1"}, private, algorithm="ES256")
    assert auth(request("authorization", f"Bearer {kidless}")) is not None
    _, other = make_key("k2")
    many = jwt_auth(servers(jwks_handler({"keys": [jwk, other]})).url)
    assert many(request("authorization", f"Bearer {kidless}")) is None


def test_jwt_malformed_jwks_is_an_error_not_a_401(servers):
    private, jwk = make_key("k1")

    class Broken(BaseHTTPRequestHandler):
        def do_GET(self):
            body = b"[]"
            self.send_response(200)
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args):
            pass

    server = servers(Broken)
    auth = jwt_auth(server.url)
    with pytest.raises(Exception):
        auth(request("authorization", "Bearer " + token(private, "k1", server.url)))


def test_endpoints_routes_must_be_an_object(tmp_path):
    file = tmp_path / "e.json"
    file.write_text('{"provider":"aws","routes":["x"]}')
    with pytest.raises(ValueError, match="routes must be an object"):
        load_endpoints("aws", str(file))


def binary_handler(content_type):
    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            self.rfile.read(int(self.headers.get("content-length", 0)))
            body = b"\x89PNG\r\n\x1a\n\xff\xfe\x00"
            self.send_response(200)
            self.send_header("content-type", content_type)
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args):
            pass

    return Handler


def test_remote_keeps_binary_bodies(servers):
    server = servers(binary_handler("image/png"))
    router = Router("aws", endpoints={"GET /img": server.url}, authentication="none")
    router.url("GET", "/img", lambda d, c: None, name="img")
    res = router.handle("GET", "/img", {}, b"")
    assert res.raw == b"\x89PNG\r\n\x1a\n\xff\xfe\x00" and res.body == ""
    assert router.fetch_path("/img").body == res.raw


def test_remote_keeps_invalid_utf8_text_bodies(servers):
    server = servers(binary_handler("text/plain"))
    router = Router("aws", endpoints={"GET /t": server.url}, authentication="none")
    router.url("GET", "/t", lambda d, c: None, name="t")
    assert router.handle("GET", "/t", {}, b"").raw == b"\x89PNG\r\n\x1a\n\xff\xfe\x00"
