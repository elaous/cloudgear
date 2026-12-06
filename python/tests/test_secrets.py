import pytest

from cloudgear import SecretStore
from cloudgear.drivers.memory_secrets import MemorySecretDriver, reset_memory_secrets
from cloudgear.drivers.secretsmanager import SecretsManagerDriver
from cloudgear.drivers.ssm import SsmSecretDriver
from cloudgear.secrets import check_env_name, check_secret_name, parse_secret_path


@pytest.fixture(autouse=True)
def memory(monkeypatch):
    reset_memory_secrets()
    monkeypatch.setenv("CLOUDGEAR_SECRETS_DRIVER", "memory")
    monkeypatch.delenv("API_KEY", raising=False)


def test_get_reads_the_environment_then_the_store(monkeypatch):
    path = SecretStore("aws").path("/app/prod")
    MemorySecretDriver().put("/app/prod/API_KEY", "stored")
    assert path.get("API_KEY") == "stored"
    monkeypatch.setenv("API_KEY", "local")
    assert path.get("API_KEY") == "local"
    with pytest.raises(LookupError, match="/app/prod/MISSING was not found"):
        path.get("MISSING")


@pytest.mark.parametrize("path", ["app", "/", "/a b", "/..", "/a//b", "/" + "a/" * 15 + "a", "/a\n"])
def test_invalid_paths(path):
    with pytest.raises(ValueError, match="Invalid secret path"):
        SecretStore("aws").path(path)


def test_path_parsing_and_names():
    assert parse_secret_path("/app/prod/*") == ("/app/prod", True)
    assert parse_secret_path("/app/") == ("/app", False)
    with pytest.raises(ValueError):
        check_secret_name("a/b")
    with pytest.raises(ValueError):
        check_secret_name("..")
    assert check_secret_name("A.b-c_1") == "A.b-c_1"
    with pytest.raises(ValueError):
        check_env_name("1A")
    with pytest.raises(ValueError, match="not supported yet"):
        SecretStore("gcp")
    with pytest.raises(ValueError, match="No secret driver"):
        SecretStore("aws", service="vault")


def test_memory_lists_direct_children():
    d = MemorySecretDriver()
    for name in ("/a/b/X", "/a/b/Y", "/a/b/c/Z", "/a/other"):
        d.put(name, "v")
    assert d.names("/a/b") == ["/a/b/X", "/a/b/Y"]
    assert d.get_many(["/a/b/X", "/nope"]) == {"/a/b/X": "v"}


class Missing(Exception):
    def __init__(self, code):
        self.response = {"Error": {"Code": code}}


class FakeSsm:
    def __init__(self):
        self.batches, self.pages, self.put_args = [], 0, None

    def get_parameter(self, Name, WithDecryption):
        if Name == "/missing":
            raise Missing("ParameterNotFound")
        return {"Parameter": {"Value": "v:" + Name}}

    def get_parameters(self, Names, WithDecryption):
        self.batches.append(len(Names))
        return {"Parameters": [{"Name": n, "Value": "v"} for n in Names]}

    def get_parameters_by_path(self, Path, WithDecryption, NextToken=None):
        self.pages += 1
        if NextToken is None:
            return {"Parameters": [{"Name": "/a/X", "Value": "1"}], "NextToken": "t"}
        return {"Parameters": [{"Name": "/a/Y", "Value": "2"}]}

    def put_parameter(self, **args):
        self.put_args = args


def test_ssm_driver():
    fake = FakeSsm()
    d = SsmSecretDriver(client=fake, kms_key="key")
    assert d.get("/a/X") == "v:/a/X" and d.get("/missing") is None
    assert len(d.get_many(["/a/n"] * 25)) == 1 and fake.batches == [10, 10, 5]
    assert d.list("/a") == {"/a/X": "1", "/a/Y": "2"} and fake.pages == 2
    d.put("/a/X", "v")
    assert fake.put_args == {"Name": "/a/X", "Value": "v", "Type": "SecureString", "Overwrite": True, "KeyId": "key"}


class FakeManager:
    def __init__(self):
        self.created = None

    def get_secret_value(self, SecretId):
        if SecretId == "/missing":
            raise Missing("ResourceNotFoundException")
        return {"SecretString": "v"}

    def list_secrets(self, **args):
        return {"SecretList": [{"Name": "/a/B"}, {"Name": "/a/A"}, {"Name": "/a/c/D"}]}

    def put_secret_value(self, SecretId, SecretString):
        if SecretId == "/new":
            raise Missing("ResourceNotFoundException")

    def create_secret(self, **args):
        self.created = args


def test_secrets_manager_driver():
    fake = FakeManager()
    d = SecretsManagerDriver(client=fake, kms_key="key")
    assert d.get("/missing") is None
    assert d.names("/a") == ["/a/A", "/a/B"] and set(d.list("/a")) == {"/a/A", "/a/B"}
    d.put("/new", "v")
    assert fake.created == {"Name": "/new", "SecretString": "v", "KmsKeyId": "key"}
