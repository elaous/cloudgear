import base64
import json
import re
from pathlib import Path

import pytest

from cloudgear import blob

CASES = json.loads((Path(__file__).resolve().parents[2] / "tests" / "conformance" / "blob.json").read_text(encoding="utf-8"))


def run(table, fn):
    assert table
    for case in table:
        if "error" in case:
            with pytest.raises(ValueError, match=re.escape(case["error"])):
                fn(case)
        else:
            assert fn(case) == case["out"], case["in"]


def test_parse_blob_uri():
    run(CASES["parseBlobUri"], lambda c: blob.parse_blob_uri(c["provider"], c["in"]))


def test_check_s3_bucket_name():
    run(CASES["assertS3BucketName"], lambda c: blob.check_s3_bucket_name(c["in"]) or True)


def test_normalize_blob_path():
    run(CASES["normalizeBlobPath"], lambda c: blob.normalize_blob_path(c["in"]))


def test_get_text(monkeypatch):
    from cloudgear.blob import BlobStore
    from cloudgear.drivers.memory_blob import reset_memory_blobs

    monkeypatch.setenv("CLOUDGEAR_BLOB_DRIVER", "memory")
    assert CASES["getText"]
    for case in CASES["getText"]:
        reset_memory_blobs()
        store = BlobStore("aws", "s3://my-bucket")
        store.put("k", base64.b64decode(case["inBase64"]))
        assert store.get_text("k") == case["out"], case["inBase64"]
