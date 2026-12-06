import pytest

from cloudgear._js import number
from cloudgear import database, iam, instance, network, registry, stream
from cloudgear.instance import MAX_USER_DATA_BYTES, Instance
from cloudgear.network import Network
from cloudgear.registry import Registry


def test_constants():
    assert instance.INSTANCE_SIZES == ("micro", "small", "medium")
    assert instance.MAX_USER_DATA_BYTES == 16384
    assert (network.MAX_SUBNETS, network.MAX_SECURITY_GROUPS) == (16, 5)
    assert registry.DEFAULT_KEEP_UNTAGGED_DAYS == 14
    assert (stream.DEFAULT_SHARDS, stream.DEFAULT_RETENTION_HOURS) == (1, 24)
    assert database.DATABASE_PROVIDERS == ("neon", "aws")
    assert database.POSTGRES_VERSIONS == (14, 15, 16, 17)
    assert iam.MAX_POLICY_CHARS == 10240


def test_user_data_limit_counts_bytes():
    Instance("aws", "web", user_data="a" * MAX_USER_DATA_BYTES)
    with pytest.raises(ValueError, match="^userData is over 16384 bytes$"):
        Instance("aws", "web", user_data="a" * (MAX_USER_DATA_BYTES + 1))
    with pytest.raises(ValueError, match="userData is over"):
        Instance("aws", "web", user_data="é" * 8193)


def test_policy_document_limit_counts_compact_json():
    def document(padding):
        return {"Version": "2012-10-17", "Statement": {"Effect": "Allow", "Action": "s3:GetObject", "Resource": "a" * padding}}

    base = len('{"Version":"2012-10-17","Statement":{"Effect":"Allow","Action":"s3:GetObject","Resource":""}}')
    iam.assert_policy_document(document(iam.MAX_POLICY_CHARS - base), "p")
    with pytest.raises(ValueError, match="^The document of p is over IAM's 10240 characters$"):
        iam.assert_policy_document(document(iam.MAX_POLICY_CHARS - base + 1), "p")


def test_whole_numbers_follow_javascript():
    Instance("aws", "web", disk_gb=2.0)
    with pytest.raises(ValueError, match="got 1.5$"):
        Instance("aws", "web", disk_gb=1.5)
    with pytest.raises(ValueError, match="got NaN$"):
        Instance("aws", "web", disk_gb=float("nan"))
    with pytest.raises(ValueError, match="got true$"):
        Instance("aws", "web", disk_gb=True)
    with pytest.raises(ValueError, match="got 7.5$"):
        Registry("aws", "app", keep_untagged_days=7.5)
    Registry("aws", "app", keep_untagged_days=False)
    with pytest.raises(ValueError, match="Unsupported Postgres version true"):
        database.Database("neon", "app", postgres=True)


def test_declarations_record_their_options():
    vpc = Network("aws", vpc="vpc-01234567", subnets=("subnet-01234567",))
    assert vpc.subnets == ["subnet-01234567"] and vpc.security_groups is None
    box = Instance("aws", "web", size="small", network=vpc, allow_destroy=True)
    assert (box.provider, box.name, box.size, box.network, box.allow_destroy, box.disk_gb) == ("aws", "web", "small", vpc, True, None)
    policy = iam.Policy("aws", name="reader", document={"Version": "2012-10-17", "Statement": {"Effect": "Allow", "Action": "s3:*", "Resource": "x"}})
    assert policy.kind == "policy" and policy.name == "reader"


def test_names_use_ascii_classes():
    with pytest.raises(ValueError, match="Invalid profile"):
        Instance("aws", "web", profile="é")
    with pytest.raises(ValueError, match="Invalid policy name"):
        iam.assert_policy_name("é")


def test_numbers_print_like_javascript():
    values = (1e21, 1e-7, 1e-6, 1.5, 2.0, -0.0, True, False)
    assert [number(x) for x in values] == ["1e+21", "1e-7", "0.000001", "1.5", "2", "0", "true", "false"]


def test_policy_size_counts_whole_floats_without_a_point():
    def document(padding):
        return {"Version": "2012-10-17", "Statement": {"Effect": "Allow", "Action": "s3:GetObject", "Resource": "a" * padding, "N": 1.0}}

    base = len('{"Version":"2012-10-17","Statement":{"Effect":"Allow","Action":"s3:GetObject","Resource":"","N":1}}')
    iam.assert_policy_document(document(iam.MAX_POLICY_CHARS - base), "p")
    with pytest.raises(ValueError, match="is over IAM"):
        iam.assert_policy_document(document(iam.MAX_POLICY_CHARS - base + 1), "p")
