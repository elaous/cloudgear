from conformance_support import load, run

from cloudgear.cache import Cache

CASES = load("cache")


def test_declaration():
    for c in CASES["declaration"]:
        run(c, Cache, c["provider"], c["name"], **{k: c[k] for k in ("engine", "size") if k in c})


def test_env_var():
    for c in CASES["envVar"]:
        assert Cache.env_var_for(c["in"]) == c["out"]


def _address(cache):
    return cache.host, cache.port


def test_address(monkeypatch):
    for c in CASES["address"]:
        cache = Cache("aws", c["name"])
        if c["env"] is None:
            monkeypatch.delenv(Cache.env_var_for(c["name"]), raising=False)
        else:
            monkeypatch.setenv(Cache.env_var_for(c["name"]), c["env"])
        got = run(c, _address, cache)
        if "error" not in c:
            assert got == (c["host"], c["port"]), c["env"]
