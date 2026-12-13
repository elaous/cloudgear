import io

from conformance_support import load, run

from cloudgear.functions import RateLimit, Router, normalize_cron


def handler(request):
    return {}


def test_normalize_cron():
    for c in load("cron")["normalizeCron"]:
        got = run(c, normalize_cron, c["in"])
        if "error" not in c:
            assert got == c["out"], c["in"]


def declare(routes):
    router = Router("aws")
    for route in routes:
        router.url(route["method"], route["path"], lambda request: {}, **({"name": route["name"]} if "name" in route else {}))
    return [r.name for r in router._routes]


def test_routes():
    for c in load("router")["routes"]:
        got = run(c, declare, c["routes"])
        if "error" not in c:
            assert got == c["out"], c["routes"]


def rate_limited(case):
    key = (lambda request: "client") if case.get("key") else None
    return Router("aws", rate_limit=RateLimit(case["limit"], case["windowMs"] / 1000, key, bool(case.get("trustProxy")), case.get("trustedHops")))


def test_rate_limit():
    for c in load("router")["rateLimit"]:
        run(c, rate_limited, c)


def test_rate_limit_client():
    for c in load("router")["rateLimitClient"]:
        router = Router("aws", rate_limit=RateLimit(1, 60, None, bool(c.get("trustProxy")), c.get("trustedHops")))
        statuses = []
        for entry in c["requests"]:
            forwarded, peer = (entry["xff"], entry["peer"]) if isinstance(entry, dict) else (entry, None)
            statuses.append(
                router.handle("GET", "/none", {} if forwarded is None else {"x-forwarded-for": forwarded}, b"", peer).status
            )
        assert statuses == c["out"], c


def test_dispatch():
    for c in load("router")["dispatch"]:
        router = Router("aws")
        for route in c["routes"]:
            router.url(route["method"], route["path"], lambda data, context: {"ok": True})
        result = router.handle(c["method"], c["path"])
        assert result.status == c["status"], c
        assert result.headers.get("allow") == c.get("allow"), c
        if "body" in c:
            assert result.body == c["body"], c


class GcpRequest:
    def __init__(self, method, path):
        self.method = method
        self.environ = {"RAW_URI": path}
        self.headers = type("Headers", (), {"keys": lambda self: [], "getlist": lambda self, name: []})()

    def get_data(self):
        return b""


def test_dispatch_entry_points():
    for c in load("router")["dispatch"]:
        router = Router("aws")
        for route in c["routes"]:
            router.url(route["method"], route["path"], lambda data, context: {"ok": True})
        event = {"rawPath": c["path"], "requestContext": {"http": {"method": c["method"]}}}
        lambda_result = router.lambda_handler()(event)
        assert lambda_result["statusCode"] == c["status"], c
        assert lambda_result["headers"].get("allow") == c.get("allow"), c
        if "body" in c:
            assert lambda_result["body"] == c["body"], c
        body, status, headers = router.gcp_handler()(GcpRequest(c["method"], c["path"]))
        assert status == c["status"], c
        assert dict(headers).get("allow") == c.get("allow"), c
        if "body" in c:
            assert body.decode() == c["body"], c


def test_malformed_path():
    for c in load("router")["malformedPath"]:
        router = Router("aws")
        for route in c["routes"]:
            router.url(route["method"], route["path"], lambda data, context: {"ok": True})
        assert router.handle(c["method"], c["path"]).status == 400, c
        event = {"rawPath": c["path"], "requestContext": {"http": {"method": c["method"]}}}
        assert router.lambda_handler()(event)["statusCode"] == 400, c
        assert router.gcp_handler()(GcpRequest(c["method"], c["path"]))[1] == 400, c


def wsgi_status(router, c, size):
    environ = {
        "REQUEST_METHOD": "POST",
        "PATH_INFO": c.get("path", "/n"),
        "CONTENT_TYPE": "text/plain",
        "wsgi.input": io.BytesIO(b"x" * size),
    }
    if c["framing"] == "chunked":
        environ["HTTP_TRANSFER_ENCODING"] = "chunked"
    else:
        environ["CONTENT_LENGTH"] = str(c.get("declared", size))
    seen = []
    router(environ, lambda status, headers: seen.append(status))
    return int(seen[0].split()[0])


def test_body_limit():
    for c in load("router")["bodyLimit"]:
        router = Router("aws", authenticate=(lambda request: None) if c.get("auth") == "deny" else None)
        router.url("POST", "/n", lambda data, context: {"ok": True})
        assert wsgi_status(router, c, c["size"]) == c["status"], c


def test_body_limit_does_not_count_against_the_rate_limit():
    for c in load("router")["bodyLimitRateLimited"]:
        router = Router("aws", rate_limit=RateLimit(1, 60, lambda request: "client"))
        router.url("POST", "/n", lambda data, context: {"ok": True})
        statuses = [wsgi_status(router, c, step["size"]) for step in c["sequence"]]
        assert statuses == [step["status"] for step in c["sequence"]], c
