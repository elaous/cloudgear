import json
import threading
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest

from cloudgear import cdn, dns
from cloudgear.blob import BlobStore
from cloudgear.cdn import CDN, AcmCertDriver, Cert, CdnInfo, CertInfo, CloudFrontCdnDriver, GcpCdnDriver, GcpCertDriver
from cloudgear.dns import DNS
from cloudgear.functions import Router


@pytest.fixture(autouse=True)
def isolate(monkeypatch, tmp_path):
    monkeypatch.setenv("CLOUDGEAR_DNS_DRIVER", "memory")
    monkeypatch.setenv("CLOUDGEAR_CERT_DRIVER", "memory")
    monkeypatch.setenv("CLOUDGEAR_CDN_DRIVER", "memory")
    monkeypatch.setenv("CLOUDGEAR_ENDPOINTS_FILE", str(tmp_path / "none.json"))
    cdn.reset_memory()


def cert(provider="aws", domain="www.example.com"):
    return Cert(provider, DNS(provider, domain))


def test_validation():
    bucket = BlobStore("aws", "s3://my-bucket", driver=object())
    gcs = BlobStore("gcp", "gs://my-bucket", driver=object())
    router = Router("aws")
    wild = cert(domain="*.example.com")
    cases = [
        (dict(cert=cert()), "exactly one of `bucket` and `router`"),
        (dict(cert=cert(), bucket=bucket, router=router), "exactly one of"),
        (dict(cert=cert(), bucket=gcs), 'its bucket uses "gcp"'),
        (dict(cert=wild, bucket=bucket), "needs the hostname it serves"),
        (dict(cert=wild, bucket=bucket, domain="a.b.example.com"), "exactly one label"),
        (dict(cert=cert(), bucket=bucket, domain="other.example.com"), "use a wildcard Cert"),
        (dict(cert=cert(), bucket=bucket, resolver="pnm"), "only applies to a CDN that serves a router"),
        (dict(cert=cert(), router=router, resolver="x"), 'must be "path" or "pnm"'),
    ]
    for kwargs, message in cases:
        with pytest.raises(ValueError, match=message):
            CDN("aws", kwargs.pop("cert"), **kwargs)
    with pytest.raises(ValueError, match='its certificate uses "aws"'):
        CDN("gcp", cert(), bucket=gcs)
    with pytest.raises(ValueError, match="bucket only"):
        CDN("gcp", cert("gcp"), router=Router("gcp"))
    with pytest.raises(ValueError, match="price_class, web_acl only apply to a CloudFront CDN"):
        CDN("gcp", cert("gcp"), bucket=gcs, price_class="PriceClass_100", web_acl=True)
    with pytest.raises(ValueError, match="not supported yet"):
        CDN("azure", cert(), bucket=bucket)
    assert CDN("aws", wild, bucket=bucket, domain="Files.Example.com").domain == "files.example.com"


def test_status_url_through_memory():
    bucket = BlobStore("aws", "s3://my-bucket", driver=object())
    site = CDN("aws", cert(), bucket=bucket)
    with pytest.raises(ValueError, match="is not deployed"):
        site.url()
    cdn.MemoryCdnDriver().set("www.example.com", CdnInfo("deployed", None, "https://d1.cloudfront.net"))
    assert site.url() == "https://d1.cloudfront.net"
    cdn.MemoryCertDriver().set("www.example.com", CertInfo("issued", "arn"))
    assert site.cert.status() == CertInfo("issued", "arn")


def test_deployed_endpoints_file(monkeypatch, tmp_path):
    file = tmp_path / "endpoints.json"
    monkeypatch.setenv("CLOUDGEAR_ENDPOINTS_FILE", str(file))

    def write(body):
        file.write_text(body)

    write(json.dumps({"cdns": {"a.example.com": {"url": "https://own"}}, "cdn": {"domain": "b.example.com", "url": "https://legacy"},
                      "api": {"domain": "c.example.com", "via": "cloudfront"}}))
    assert cdn._read_deployed("a.example.com") == "https://own"
    assert cdn._read_deployed("b.example.com") == "https://legacy"
    assert cdn._read_deployed("c.example.com") == "https://c.example.com"
    assert cdn._read_deployed("d.example.com") is None
    write('{"api":{"domain":"c.example.com","url":"https://d1.CloudFront.net"}}')
    assert cdn._read_deployed("c.example.com") == "https://c.example.com"
    write('{"api":{"domain":"c.example.com","url":"https://x.execute-api.amazonaws.com"}}')
    assert cdn._read_deployed("c.example.com") is None
    write("not json")
    assert cdn._read_deployed("c.example.com") is None


def test_object_path():
    good = {
        "a/b.txt": "/a/b.txt", "/a b": "/a%20b", "/é": "/%C3%A9", "/a/../b": "/b", "/x?q=1 2": "/x?q=1%202",
        "/a/.%2e/b": "/b", "/a/%2e./b": "/b", "/100%": "/100%25", "/%zz": "/%25zz", "/x?y=\\z": "/x?y=\\z", "/x?a='": "/x?a=%27", "/a|b": "/a%7Cb",
        "/a#frag": "/a", "/a/%2e/b": "/a/b", "/a\t/b": "/a/b", "/a%2eb": "/a%2eb",
    }
    for given, want in good.items():
        assert cdn._object_path(given) == want, given
    for bad in ["https://evil.com/x", "//evil.com", "\\\\evil.com", "/../x", "/a/%2e%2e/%2E%2e/x", "ftp://x", "\\dir\\file"]:
        with pytest.raises(ValueError):
            cdn._object_path(bad)


def test_fetch_bucket_object():
    seen = {}

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            seen["method"], seen["path"] = "GET", self.path
            if self.path == "/moved":
                self.send_response(302)
                self.send_header("location", "/elsewhere")
                self.end_headers()
                return
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"ok")

        do_HEAD = do_GET

        def log_message(self, *args):
            pass

    server = HTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        site = CDN("aws", cert(), bucket=BlobStore("aws", "s3://my-bucket", driver=object()))
        cdn.MemoryCdnDriver().set("www.example.com", CdnInfo("deployed", None, f"http://127.0.0.1:{server.server_port}/"))
        res = site.fetch("index.html?v=1")
        assert res.status == 200 and res.body == b"ok" and seen["path"] == "/index.html?v=1"
        assert site.fetch("/moved").status == 302
        with pytest.raises(ValueError, match="read-only"):
            site.fetch("x", method="POST")
        with pytest.raises(ValueError, match="cannot have a body"):
            site.fetch("x", body="b")
        with pytest.raises(ValueError, match="CDN owns the host"):
            site.fetch("https://evil.com")
    finally:
        server.shutdown()


def test_fetch_through_router():
    calls = []

    class Fake(Router):
        def fetch_via(self, base, target, **options):
            calls.append((base, target))
            return "routed"

    site = CDN("aws", cert(), router=Fake("aws"))
    cdn.MemoryCdnDriver().set("www.example.com", CdnInfo("deployed", None, "https://x.net"))
    assert site.fetch("item") == "routed" and calls == [("https://x.net", "item")]


def test_edge_id():
    a = cdn.edge_id("*.Example.com", "-https-rule")
    assert len(a) <= 63 and a.startswith("cg-wildcard-example-com-") and a.endswith("-https-rule")
    assert cdn.edge_id("a-b.com") != cdn.edge_id("a.b.com")
    assert len(cdn.edge_id("a" * 80 + ".com", "-https-rule")) <= 63
    cdn.edge_id("a.com", "-https-rule", 5)


class FakeAcm:
    def __init__(self):
        old, new = datetime.fromtimestamp(100, timezone.utc), datetime.fromtimestamp(200, timezone.utc)

        def s(arn, status, created, domain):
            return {"CertificateArn": arn, "DomainName": domain, "Status": status, "CreatedAt": created}

        self.pages = [
            {"NextToken": "n", "CertificateSummaryList": [s("failed-new", "FAILED", new, "a.com"), s("issued-old", "ISSUED", old, "a.com"), s("other", "ISSUED", new, "b.com")]},
            {"CertificateSummaryList": [s("issued-new", "ISSUED", new, "a.com"), s("pending", "PENDING_VALIDATION", new, "c.com"), s("exp", "EXPIRED", new, "d.com")]},
        ]

    def list_certificates(self, **kw):
        return self.pages[1 if kw.get("NextToken") else 0]


def test_acm():
    d = AcmCertDriver(client=FakeAcm())
    assert d.describe("a.com") == CertInfo("issued", "issued-new")
    assert d.describe("c.com").state == "pending"
    assert d.describe("d.com").state == "failed"
    assert d.describe("none.com") == CertInfo("none")


def test_cloudfront():
    class Fake:
        def list_distributions(self, **kw):
            item = lambda i, st, *al: {"Id": i, "Status": st, "DomainName": f"{i}.cloudfront.net", "Aliases": {"Items": list(al)}}
            if not kw.get("Marker"):
                return {"DistributionList": {"IsTruncated": True, "NextMarker": "m", "Items": [item("d0", "Deployed", "x.com")]}}
            return {"DistributionList": {"Items": [item("d1", "InProgress", "a.com")]}}

    d = CloudFrontCdnDriver(Fake())
    assert d.describe("a.com") == CdnInfo("deploying", "d1", "https://d1.cloudfront.net")
    assert d.describe("x.com").state == "deployed"
    assert d.describe("none.com") == CdnInfo("none")


def test_gcp_drivers():
    rule = "https://compute.googleapis.com/compute/v1/projects/proj/global/forwardingRules/" + cdn.edge_id("a.com", "-https-rule")
    cert_url = "https://certificatemanager.googleapis.com/v1/projects/proj/locations/global/certificates/" + cdn.edge_id("a.com")

    class Auth:
        def project(self):
            return "proj"

        def get(self, url):
            return {rule: {"name": "r1"}, cert_url: {"name": "c1", "managed": {"state": "PROVISIONING"}}}.get(url)

    assert GcpCdnDriver(Auth()).describe("a.com") == CdnInfo("deployed", "r1", "https://a.com")
    assert GcpCdnDriver(Auth()).describe("b.com") == CdnInfo("none")
    assert GcpCertDriver(Auth()).describe("a.com") == CertInfo("pending", "c1")
    assert GcpCertDriver(Auth()).describe("b.com") == CertInfo("none")


def test_unknown_and_registered_drivers(monkeypatch):
    monkeypatch.setenv("CLOUDGEAR_CERT_DRIVER", "")
    monkeypatch.setenv("CLOUDGEAR_CDN_DRIVER", "")
    with pytest.raises(ValueError, match="No certificate driver"):
        cdn.create_cert_driver("azure")
    with pytest.raises(ValueError, match="No CDN driver"):
        cdn.create_cdn_driver("azure")
    cdn.register_cdn_driver("aws", lambda: cdn.MemoryCdnDriver())
    try:
        assert CDN("aws", cert(), bucket=BlobStore("aws", "s3://my-bucket", driver=object())).status().state == "none"
    finally:
        cdn.register_cdn_driver("aws", lambda: CloudFrontCdnDriver())


def test_deployed_file_shape_errors_fall_through(monkeypatch, tmp_path):
    file = tmp_path / "e.json"
    monkeypatch.setenv("CLOUDGEAR_ENDPOINTS_FILE", str(file))
    file.write_text(json.dumps({"cdns": [], "cdn": "x", "api": {"domain": "x.com", "via": "cloudfront"}}))
    assert cdn._read_deployed("x.com") == "https://x.com"


def test_fetch_option_and_router_checks():
    bucket = BlobStore("aws", "s3://my-bucket", driver=object())
    site = CDN("aws", cert(), bucket=bucket)
    with pytest.raises(ValueError, match="takes no query"):
        site.fetch("x", query={"v": 1})

    class NoVia:
        provider = "aws"

    with pytest.raises(ValueError, match="no fetch_via"):
        CDN("aws", cert(), router=NoVia()).fetch("x")
    with pytest.raises(ValueError, match="only apply to a CloudFront CDN"):
        CDN("gcp", cert("gcp"), bucket=BlobStore("gcp", "gs://my-bucket", driver=object()), web_acl=False)
    with pytest.raises(ValueError, match="Certificate provider"):
        Cert("azure", DNS("aws", "www.example.com"))


def test_google_requester_paths(monkeypatch):
    requester = cdn._GoogleRequester()
    monkeypatch.setenv("GOOGLE_CLOUD_PROJECT", "p1")
    assert requester.project() == "p1"

    class Response:
        def __init__(self, status, body=None):
            self.status_code, self.text, self._body = status, "boom", body

        def json(self):
            if self._body is None:
                raise ValueError("no json")
            return self._body

    class Session:
        def __init__(self):
            self.codes = iter([Response(404), Response(500), Response(200), Response(200, {"a": 1})])

        def get(self, url, timeout):
            return next(self.codes)

    requester._session = Session()
    assert requester.get("u") is None
    with pytest.raises(RuntimeError, match="failed: 500"):
        requester.get("u")
    with pytest.raises(RuntimeError, match="not JSON"):
        requester.get("u")
    assert requester.get("u") == {"a": 1}


def test_object_path_replaces_lone_surrogates():
    assert cdn._object_path("/\ud800") == "/%EF%BF%BD"


def test_fetch_timeout_override_and_validation(monkeypatch):
    seen = []
    site = CDN("aws", cert(), bucket=BlobStore("aws", "s3://my-bucket", driver=object()))
    cdn.MemoryCdnDriver().set("www.example.com", CdnInfo("deployed", None, "http://127.0.0.1:1/"))
    monkeypatch.setattr(cdn, "_send", lambda *args: seen.append(args[-1]) or object())
    site.fetch("a")
    site.fetch("a", timeout=5)
    assert seen == [60, 5]
    for bad in (0, -1):
        with pytest.raises(ValueError, match="timeout must be positive"):
            site.fetch("a", timeout=bad)


def test_resolver_builds_the_path_and_query():
    cdn = CDN("aws", cert(), router=Router("aws"))
    assert cdn.resolver.name == "pnm"
    assert cdn.resolver.url_for("/api/items?z=1", {"a": 2}) == "/api/items?z=1&a=2"
    assert CDN("aws", cert(), router=Router("aws"), resolver="path").resolver.name == "path"
    with pytest.raises(ValueError, match="the CDN owns the host"):
        cdn.resolver.url_for("https://evil.example/x")


def test_missing_provider_is_a_value_error():
    with pytest.raises(ValueError, match='provider "None" is not supported'):
        Cert(None, dns.DNS("aws", "example.com"))
