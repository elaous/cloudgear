import json
import threading
import urllib.error

import pytest

from cloudgear import dns
from cloudgear.dns import DNS, GandiDnsDriver, Record, Route53DnsDriver, VercelDnsDriver


@pytest.fixture(autouse=True)
def memory(monkeypatch):
    monkeypatch.setenv("CLOUDGEAR_DNS_DRIVER", "memory")
    dns.reset_memory()


def test_normalisation():
    assert dns.normalize_hostname("  WWW.Example.COM. ") == "www.example.com"
    for bad in ["", "localhost", "a..b.com", "-a.com", "a.c", "x.1com"]:
        with pytest.raises(ValueError, match="Invalid domain name"):
            dns.normalize_hostname(bad)
    assert dns.normalize_cert_domain("*.Example.com") == "*.example.com"
    assert dns.normalize_record_name("_acme-challenge.Example.com.") == "_acme-challenge.example.com"
    with pytest.raises(ValueError, match="Invalid record name"):
        dns.normalize_record_name("bad name.example.com")
    assert dns.wildcard_covers("*.a.com", "x.a.com")
    assert not dns.wildcard_covers("*.a.com", "x.y.a.com")
    assert not dns.wildcard_covers("*.a.com", "a.com")
    assert dns.relative_name("a.b.example.com", "example.com") == "a.b"
    assert dns.relative_name("example.com", "example.com") == "@"
    with pytest.raises(ValueError):
        dns.relative_name("other.org", "example.com")


def test_zone_rules():
    assert DNS("aws", "www.example.com").zone == "example.com"
    assert DNS("aws", "www.example.co.uk").zone == "example.co.uk"
    assert DNS("aws", "*.example.com").zone == "example.com"
    assert DNS("aws", "a.b.example.com", zone="b.example.com").zone == "b.example.com"
    with pytest.raises(ValueError, match='is not inside zone "other.com"'):
        DNS("aws", "a.example.com", zone="other.com")
    with pytest.raises(ValueError, match="manageZone is only supported for the aws"):
        DNS("gandi", "a.example.com", manage_zone=True)


def test_memory_shared_and_zone_checks():
    a = DNS("aws", "www.example.com")
    a.upsert(Record("WWW.example.com.", "CNAME", ["x.net"], 60))
    got = DNS("gandi", "api.example.com").get("www.example.com", "CNAME")
    assert got and got.values == ["x.net"] and got.ttl == 60
    a.remove("www.example.com", "CNAME")
    assert a.get("www.example.com", "CNAME") is None
    a.remove("missing.example.com", "A")
    for call in (lambda: a.get("x.other.org", "A"), lambda: a.remove("x.other.org", "A"),
                 lambda: a.upsert(Record("x.other.org", "A", ["1.1.1.1"]))):
        with pytest.raises(ValueError, match='is not inside zone "example.com"'):
            call()


def test_token_source_once_and_retry(monkeypatch):
    monkeypatch.setenv("CLOUDGEAR_DNS_DRIVER", "")
    seen = []
    dns.register_dns_driver("gandi", lambda zone, token: seen.append(token) or dns.MemoryDnsDriver())
    calls = []

    def source():
        calls.append(1)
        if len(calls) == 1:
            raise RuntimeError("boom")
        return "tok"

    d = DNS("gandi", "x.example.com", token=source)
    with pytest.raises(RuntimeError):
        d.get("x.example.com", "A")
    threads = [threading.Thread(target=lambda: d.get("x.example.com", "A")) for _ in range(20)]
    [t.start() for t in threads]
    [t.join() for t in threads]
    assert len(calls) == 2 and seen == ["tok"]
    dns.register_dns_driver("gandi", lambda zone, token: GandiDnsDriver(zone, token))


def test_unknown_provider(monkeypatch):
    monkeypatch.setenv("CLOUDGEAR_DNS_DRIVER", "")
    with pytest.raises(ValueError, match='No DNS driver for provider "azure"'):
        DNS("azure", "x.example.com").get("x.example.com", "A")


class FakeGandi:
    def __init__(self):
        self.status = 200
        self.last = None

    def __call__(self, request, timeout):
        self.last = request
        if self.status >= 400:
            raise urllib.error.HTTPError(request.full_url, self.status, "x", {}, __import__("io").BytesIO(b"nope"))

        class Response:
            status = 200

            def __enter__(self_):
                return self_

            def __exit__(self_, *a):
                return False

            def read(self_):
                return json.dumps({"rrset_values": ["x.net."], "rrset_ttl": 600}).encode()

        return Response()


def test_gandi(monkeypatch):
    monkeypatch.delenv("GANDI_TOKEN", raising=False)
    monkeypatch.delenv("GANDI_API_KEY", raising=False)
    fake = FakeGandi()
    g = GandiDnsDriver("example.com", token="tok", opener=fake)
    g.upsert(Record("www.example.com", "CNAME", ["x.net"], 10))
    assert fake.last.method == "PUT" and fake.last.full_url.endswith("/domains/example.com/records/www/CNAME")
    assert json.loads(fake.last.data) == {"rrset_values": ["x.net."], "rrset_ttl": 300}
    assert fake.last.get_header("Authorization") == "Bearer tok"
    g.upsert(Record("example.com", "TXT", ["v=spf1"], 99_999_999))
    assert fake.last.full_url.endswith("/records/@/TXT")
    assert json.loads(fake.last.data) == {"rrset_values": ['"v=spf1"'], "rrset_ttl": 2_592_000}
    assert g.get("www.example.com", "CNAME") == Record("www.example.com", "CNAME", ["x.net."], 600)
    fake.status = 404
    assert g.get("www.example.com", "A") is None
    g.remove("www.example.com", "A")
    fake.status = 500
    with pytest.raises(RuntimeError, match="Gandi PUT /domains/example.com/records/www/A failed: 500 nope"):
        g.upsert(Record("www.example.com", "A", ["1.1.1.1"]))
    with pytest.raises(RuntimeError, match="Gandi credentials missing"):
        GandiDnsDriver("example.com", opener=fake).remove("www.example.com", "A")
    monkeypatch.setenv("GANDI_API_KEY", "k")
    fake.status = 200
    GandiDnsDriver("example.com", opener=fake).remove("www.example.com", "A")
    assert fake.last.get_header("Authorization") == "Apikey k"


class FakeRoute53:
    def __init__(self):
        self.listed = 0
        self.changes = []
        self.zones = [
            {"Name": "example.com.", "Id": "/hostedzone/PRIVATE", "Config": {"PrivateZone": True}},
            {"Name": "example.com.", "Id": "/hostedzone/PUBLIC"},
        ]
        self.sets = [{"Name": "\\052.example.com.", "Type": "TXT", "TTL": 120, "ResourceRecords": [{"Value": '"v"'}]}]

    def list_hosted_zones_by_name(self, **kw):
        self.listed += 1
        return {"HostedZones": self.zones}

    def list_resource_record_sets(self, **kw):
        return {"ResourceRecordSets": self.sets}

    def change_resource_record_sets(self, **kw):
        assert kw["HostedZoneId"] == "PUBLIC"
        self.changes.extend(kw["ChangeBatch"]["Changes"])


def test_route53():
    fake = FakeRoute53()
    d = Route53DnsDriver("example.com", fake)
    d.upsert(Record("www.example.com", "TXT", ["hello"]))
    change = fake.changes[0]["ResourceRecordSet"]
    assert fake.changes[0]["Action"] == "UPSERT" and change["Name"] == "www.example.com." and change["TTL"] == 300
    assert change["ResourceRecords"] == [{"Value": '"hello"'}]
    got = d.get("*.example.com", "TXT")
    assert got and got.ttl == 120 and got.values == ['"v"']
    assert d.get("other.example.com", "TXT") is None
    d.remove("*.example.com", "TXT")
    assert fake.changes[1]["Action"] == "DELETE"
    d.remove("none.example.com", "TXT")
    assert len(fake.changes) == 2 and fake.listed == 1
    empty = FakeRoute53()
    empty.zones = []
    with pytest.raises(RuntimeError, match='No public Route 53 hosted zone named "example.com"'):
        Route53DnsDriver("example.com", empty).upsert(Record("a.example.com", "A", ["1.1.1.1"]))


def test_gandi_api_key_argument_and_token_precedence(monkeypatch):
    monkeypatch.delenv("GANDI_TOKEN", raising=False)
    monkeypatch.setenv("GANDI_API_KEY", "env")
    fake = FakeGandi()
    GandiDnsDriver("example.com", api_key="arg", opener=fake).remove("a.example.com", "A")
    assert fake.last.get_header("Authorization") == "Apikey arg"
    monkeypatch.setenv("GANDI_TOKEN", "t")
    GandiDnsDriver("example.com", opener=fake).remove("a.example.com", "A")
    assert fake.last.get_header("Authorization") == "Bearer t"


def test_gandi_status_from_injected_opener_fails():
    class Bad:
        status = 500

        def __enter__(self):
            return self

        def __exit__(self, *a):
            return False

        def read(self):
            return b"x" * 400

    g = GandiDnsDriver("example.com", token="secret", opener=lambda r, timeout: Bad())
    with pytest.raises(RuntimeError) as info:
        g.upsert(Record("a.example.com", "A", ["1.1.1.1"]))
    assert "500" in str(info.value) and "secret" not in str(info.value) and len(str(info.value)) < 400


class PagingRoute53(FakeRoute53):
    def __init__(self):
        super().__init__()
        record = lambda name, kind: {"Name": name, "Type": kind, "TTL": 60, "ResourceRecords": [{"Value": "v"}]}
        self.sets = [
            record("\\052.example.com.", "A"),
            record("\\052.example.com.", "CNAME"),
            record("\\052.example.com.", "TXT"),
            record("www.example.com.", "A"),
        ]

    def list_resource_record_sets(self, **kw):
        start = kw["StartRecordName"]
        if "*" in start:
            return {"ResourceRecordSets": []}
        rest = [s for s in self.sets if s["Name"] > start or (s["Name"] == start and s["Type"] >= kw["StartRecordType"])]
        if len(rest) > 1:
            return {"ResourceRecordSets": rest[:1], "IsTruncated": True, "NextRecordName": rest[1]["Name"], "NextRecordType": rest[1]["Type"]}
        return {"ResourceRecordSets": rest}


def test_route53_find_escapes_wildcards_and_paginates():
    fake = PagingRoute53()
    d = Route53DnsDriver("example.com", fake)
    d.remove("*.example.com", "TXT")
    assert fake.changes == [{"Action": "DELETE", "ResourceRecordSet": fake.sets[2]}]
    assert d.get("*.example.com", "AAAA") is None
    assert d.get("www.example.com", "A") is not None


def test_gandi_does_not_follow_redirects():
    import urllib.request

    assert dns._opener.handlers and any(isinstance(h, dns._NoRedirect) for h in dns._opener.handlers)
    assert dns._NoRedirect().redirect_request(urllib.request.Request("http://a"), None, 302, "Found", {}, "http://b") is None

    class Redirect:
        status = 302

        def __enter__(self):
            return self

        def __exit__(self, *a):
            return False

        def read(self):
            return b""

    g = GandiDnsDriver("example.com", token="t", opener=lambda r, timeout: Redirect())
    with pytest.raises(RuntimeError, match="302"):
        g.upsert(Record("a.example.com", "A", ["1.1.1.1"]))


def test_js_trim_and_limits():
    assert dns.normalize_hostname("\u3000\ufeffa.example.com\u00a0") == "a.example.com"
    with pytest.raises(ValueError):
        dns.normalize_hostname("\x85a.example.com")
    for bad in ["a.example.com..", "_abc.example.com", ("a" * 63 + ".") * 4 + "com"]:
        with pytest.raises(ValueError):
            dns.normalize_hostname(bad)
    assert DNS("aws", "www.example.com.au").zone == "example.com.au"
    assert DNS("aws", "*.app.example.co.uk").zone == "example.co.uk"
    assert dns.wildcard_covers("a.com", "a.com") and not dns.wildcard_covers("a.com", "b.com")
    with pytest.raises(ValueError, match="is not inside zone"):
        DNS("aws", "*.example.com", zone="other.com")


class FakeVercel:
    def __init__(self, handler):
        self.handler = handler
        self.requests = []

    def __call__(self, request, timeout):
        self.requests.append(request)
        status, payload = self.handler(request)
        if status >= 400:
            raise urllib.error.HTTPError(request.full_url, status, "x", {}, __import__("io").BytesIO(payload))

        class Response:
            def __init__(self_):
                self_.status = status

            def __enter__(self_):
                return self_

            def __exit__(self_, *a):
                return False

            def read(self_, limit=None):
                return payload

        return Response()


def _empty(_request):
    return 200, b'{"records":[]}'


@pytest.fixture
def vercel_env(monkeypatch):
    for name in ("VERCEL_TOKEN", "VERCEL_TEAM_ID", "VERCEL_TEAM_SLUG"):
        monkeypatch.delenv(name, raising=False)


def test_vercel_lists_with_page_size_and_bearer_token(vercel_env):
    fake = FakeVercel(_empty)
    VercelDnsDriver("example.com", token="tok", opener=fake).get("a.example.com", "A")
    assert fake.requests[0].full_url == "https://api.vercel.com/v5/domains/example.com/records?limit=100"
    assert fake.requests[0].get_header("Authorization") == "Bearer tok"


def test_vercel_follows_the_cursor_with_until(vercel_env):
    def handler(request):
        if "until=1700" in request.full_url:
            return 200, b'{"records":[{"id":"r2","name":"www","type":"A","value":"192.0.2.1","ttl":300}],"pagination":{"count":1,"next":null,"prev":1}}'
        return 200, b'{"records":[],"pagination":{"count":0,"next":1700,"prev":null}}'

    fake = FakeVercel(handler)
    assert VercelDnsDriver("example.com", token="t", opener=fake).get("www.example.com", "A") == Record("www.example.com", "A", ["192.0.2.1"], 300)
    assert [r.full_url.split("records?")[1] for r in fake.requests] == ["limit=100", "limit=100&until=1700"]


def test_vercel_cursor_that_does_not_advance_fails(vercel_env):
    fake = FakeVercel(lambda r: (200, b'{"records":[],"pagination":{"count":0,"next":5,"prev":null}}'))
    with pytest.raises(RuntimeError, match="pagination did not advance"):
        VercelDnsDriver("example.com", token="t", opener=fake).get("a.example.com", "A")


def test_vercel_team_scopes_by_id_then_slug(vercel_env, monkeypatch):
    fake = FakeVercel(_empty)
    VercelDnsDriver("example.com", token="t", team_id="team_1", team_slug="acme", opener=fake).get("a.example.com", "A")
    assert fake.requests[0].full_url.endswith("?limit=100&teamId=team_1")
    monkeypatch.setenv("VERCEL_TEAM_SLUG", "acme")
    VercelDnsDriver("example.com", token="t", opener=fake).get("a.example.com", "A")
    assert fake.requests[1].full_url.endswith("?limit=100&slug=acme")


def test_vercel_remove_tolerates_a_vanished_record(vercel_env):
    fake = FakeVercel(lambda r: (200, b'{"records":[{"id":"r1","name":"www","type":"A","value":"192.0.2.1"}]}') if r.get_method() == "GET" else (404, b"gone"))
    VercelDnsDriver("example.com", token="t", opener=fake).remove("www.example.com", "A")
    assert fake.requests[-1].get_method() == "DELETE" and fake.requests[-1].full_url.endswith("/v2/domains/example.com/records/r1")


def test_vercel_errors_name_the_call_but_not_the_token_or_query(vercel_env):
    fake = FakeVercel(lambda r: (403, b"forbidden"))
    driver = VercelDnsDriver("example.com", token="super-secret", team_id="team_1", opener=fake)
    with pytest.raises(RuntimeError) as error:
        driver.upsert(Record("a.example.com", "A", ["192.0.2.1"]))
    assert str(error.value) == "Vercel GET /v5/domains/example.com/records failed: 403 forbidden"


def test_vercel_oversized_and_unexpected_bodies_fail(vercel_env):
    with pytest.raises(RuntimeError, match="too large"):
        VercelDnsDriver("example.com", token="t", opener=FakeVercel(lambda r: (200, b"a" * ((4 << 20) + 1)))).get("a.example.com", "A")
    with pytest.raises(RuntimeError, match="unexpected response"):
        VercelDnsDriver("example.com", token="t", opener=FakeVercel(lambda r: (200, b'"nope"'))).get("a.example.com", "A")


def test_vercel_token_comes_from_the_environment_and_is_required(vercel_env, monkeypatch):
    fake = FakeVercel(_empty)
    with pytest.raises(RuntimeError, match="Vercel credentials missing: set VERCEL_TOKEN"):
        VercelDnsDriver("example.com", opener=fake).get("a.example.com", "A")
    monkeypatch.setenv("VERCEL_TOKEN", "env-token")
    VercelDnsDriver("example.com", opener=fake).get("a.example.com", "A")
    assert fake.requests[-1].get_header("Authorization") == "Bearer env-token"


def test_vercel_does_not_follow_redirects(vercel_env):
    assert dns._opener.handlers and any(isinstance(h, dns._NoRedirect) for h in dns._opener.handlers)


def test_vercel_provider_is_built(vercel_env, monkeypatch):
    monkeypatch.delenv("CLOUDGEAR_DNS_DRIVER", raising=False)
    assert isinstance(dns.create_dns_driver("vercel", "example.com", "t"), VercelDnsDriver)
    assert "vercel" in dns.PROVIDERS


def test_kelvin_sign_is_not_a_hostname_letter():
    with pytest.raises(ValueError, match="Invalid domain name"):
        dns.normalize_hostname("\u212a.example.com")
