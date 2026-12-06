import io

import pytest

from cloudgear import BlobStore
from cloudgear.drivers.gcs import GcsBlobDriver
from cloudgear.drivers.memory_blob import reset_memory_blobs
from cloudgear.drivers.s3 import S3BlobDriver


@pytest.fixture(autouse=True)
def memory(monkeypatch):
    reset_memory_blobs()
    monkeypatch.setenv("CLOUDGEAR_BLOB_DRIVER", "memory")
    monkeypatch.delenv("CLOUDGEAR_BLOB_MY_BUCKET", raising=False)


def test_put_get_list_delete_under_a_path():
    s = BlobStore("aws", "s3://my-bucket", path="/uploads//")
    assert s.path == "uploads/"
    s.put("a/b.txt", "hi")
    s.put("c.json", {"q": "a<b", "n": [1, 2]})
    assert s.get_text("c.json") == '{"q":"a<b","n":[1,2]}'
    assert s.get_json("c.json") == {"q": "a<b", "n": [1, 2]}
    assert s.get("missing") is None and s.get_json("missing") is None
    assert s.list() == ["a/b.txt", "c.json"]
    assert s.exists("a/b.txt")
    s.delete("a/b.txt")
    s.delete("a/b.txt")
    assert not s.exists("a/b.txt")
    assert BlobStore("aws", "s3://my-bucket").list() == ["uploads/c.json"]
    with pytest.raises(RuntimeError, match="no client"):
        s.client()


@pytest.mark.parametrize(
    "uri,match",
    [
        ("s3://AB", "Invalid S3 bucket name"),
        ("gs://my-bucket", "uses scheme"),
        ("my-bucket", "Invalid blob URI"),
        ("s3://a/b", "Invalid blob URI"),
        ("s3://my-bucket\n", "Invalid S3 bucket name"),
    ],
)
def test_uris_are_checked(uri, match):
    with pytest.raises(ValueError, match=match):
        BlobStore("aws", uri)


@pytest.mark.parametrize("path", ["a/../b", "a//b/./c", "a*", "a$b", "a?"])
def test_paths_are_checked(path):
    with pytest.raises(ValueError, match="Invalid blob path"):
        BlobStore("aws", "s3://my-bucket", path=path)


def test_location_and_url(monkeypatch):
    s = BlobStore("aws", "://my-bucket", path="p")
    assert s.url("a b/é.txt") == "https://my-bucket/p/a%20b/%C3%A9.txt"
    monkeypatch.setenv("CLOUDGEAR_BLOB_MY_BUCKET", "app-my-bucket-123")
    assert s.location == "app-my-bucket-123" and s.url("x") == "https://app-my-bucket-123/p/x"


class NoSuchKey(Exception):
    response = {"Error": {"Code": "NoSuchKey"}}


class NotFound(Exception):
    response = {"Error": {"Code": "404"}}


class Denied(Exception):
    response = {"Error": {"Code": "AccessDenied"}}


class FakeS3:
    def __init__(self):
        self.objects = {"p/x": b"data"}
        self.puts, self.pages = [], 0

    def get_object(self, Bucket, Key):
        if Key.endswith("denied"):
            raise Denied("denied")
        if Key not in self.objects:
            raise NoSuchKey()
        return {"Body": io.BytesIO(self.objects[Key])}

    def put_object(self, **args):
        self.puts.append(args)

    def delete_object(self, **args):
        pass

    def list_objects_v2(self, Bucket, Prefix, ContinuationToken=None):
        self.pages += 1
        if ContinuationToken is None:
            return {"Contents": [{"Key": "p/a"}], "NextContinuationToken": "t"}
        return {"Contents": [{"Key": "p/b"}]}

    def head_object(self, Bucket, Key):
        if Key not in self.objects:
            raise NotFound()


def test_s3_driver():
    fake = FakeS3()
    s = BlobStore("aws", "s3://my-bucket", path="p", driver=S3BlobDriver("my-bucket", client=fake))
    assert s.get("x") == b"data" and s.get("nope") is None and not s.exists("nope") and s.exists("x")
    s.put("y", b"z", content_type="text/plain")
    s.put("y", b"z")
    assert fake.puts[0] == {"Bucket": "my-bucket", "Key": "p/y", "Body": b"z", "ContentType": "text/plain"}
    assert "ContentType" not in fake.puts[1]
    assert s.list() == ["a", "b"] and fake.pages == 2
    assert s.client() is fake
    with pytest.raises(RuntimeError, match="AccessDenied; S3 also returns this"):
        s.get("denied")


class NotFoundError(Exception):
    code = 404


class FakeBlob:
    def __init__(self, store, name):
        self.store, self.name = store, name

    def exists(self):
        return self.name in self.store

    def download_as_bytes(self):
        if self.name not in self.store:
            raise NotFoundError()
        return self.store[self.name]

    def upload_from_string(self, data, content_type):
        self.store[self.name] = data

    def delete(self):
        if self.name not in self.store:
            raise NotFoundError()
        del self.store[self.name]


class FakeBucket:
    def __init__(self):
        self.store = {}

    def blob(self, name):
        return FakeBlob(self.store, name)


class FakeGcs:
    def __init__(self):
        self.bucket_ = FakeBucket()

    def bucket(self, name):
        return self.bucket_

    def list_blobs(self, bucket, prefix):
        return [FakeBlob(bucket.store, n) for n in sorted(bucket.store) if n.startswith(prefix)]


def test_gcs_driver():
    s = BlobStore("gcp", "gs://my-bucket", driver=GcsBlobDriver("my-bucket", client=FakeGcs()))
    s.put("a", "x")
    assert s.get_text("a") == "x" and s.get("b") is None and s.list() == ["a"]
    s.delete("a")
    s.delete("a")
    assert not s.exists("a")


def test_reset_keeps_open_stores_shared():
    first = BlobStore("aws", "s3://my-bucket")
    first.put("a", "1")
    reset_memory_blobs()
    assert first.get("a") is None
    first.put("b", "2")
    assert BlobStore("aws", "s3://my-bucket").get_text("b") == "2"


def test_text_drops_a_byte_order_mark():
    s = BlobStore("aws", "s3://my-bucket")
    s.put("j.json", b"\xef\xbb\xbf{\"a\":1}")
    assert s.get_json("j.json") == {"a": 1}
