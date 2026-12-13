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


def test_body_limit():
    for c in load("router")["bodyLimit"]:
        router = Router("aws")
        router.url("POST", "/n", lambda data, context: {"ok": True})
        assert router.handle("POST", "/n", {"content-type": "text/plain"}, b"x" * c["size"]).status == c["status"], c
