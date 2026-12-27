import pytest

from cloudgear import Mailer
from cloudgear.drivers.memory_mail import memory_mail, reset_memory_mail
from cloudgear.drivers.ses import SesMailDriver


@pytest.fixture(autouse=True)
def memory(monkeypatch):
    reset_memory_mail()
    monkeypatch.setenv("CLOUDGEAR_MAIL_DRIVER", "memory")
    monkeypatch.delenv("CLOUDGEAR_MAILER_EXAMPLE_COM", raising=False)


def mailer(**kwargs):
    return Mailer("aws", "example.com", **kwargs)


def test_send_uses_the_default_sender():
    assert mailer().send(to="a@x.org", subject="hi", text="body", tags={"k": "v"}) == "memory-1"
    (_, message), = memory_mail()
    assert message.sender == "noreply@example.com" and message.tags == {"k": "v"}


def test_sender_precedence(monkeypatch):
    m = mailer(sender="team@example.com")
    assert m.sender == "team@example.com"
    monkeypatch.setenv("CLOUDGEAR_MAILER_EXAMPLE_COM", "env@sub.example.com")
    assert m.sender == "env@sub.example.com"
    monkeypatch.setenv("CLOUDGEAR_MAILER_EXAMPLE_COM", "env@other.org")
    with pytest.raises(ValueError, match=r"\(from CLOUDGEAR_MAILER_EXAMPLE_COM\)"):
        m.send(to="a@x.org", subject="s", text="t")


@pytest.mark.parametrize(
    "kwargs,match",
    [
        ({"to": []}, "at least one recipient"),
        ({"to": ["a@x.org"] * 51}, "at most 50"),
        ({"to": "nope"}, "Invalid email address"),
        ({"to": "a@x.org\n"}, "Invalid email address"),
        ({"to": "a\ud800@x.org"}, "Invalid email address"),
        ({"to": "Bob! <b@x.org>"}, "display name is plain words"),
        ({"to": "a@x.org", "sender": "me@other.org"}, "not on the domain"),
        ({"to": "a@x.org", "subject": "a\nb"}, "one line"),
        ({"to": "a@x.org", "text": None}, "`text` or an `html`"),
        ({"to": "a@x.org", "tags": {"a b": "v"}}, "Invalid tag"),
        ({"to": "a@x.org", "text": "x" * 10_000_000}, "over"),
    ],
)
def test_messages_are_checked(kwargs, match):
    args = {"subject": "s", "text": "t", **kwargs}
    with pytest.raises(ValueError, match=match):
        mailer().send(**args)


def test_named_addresses_and_subdomain_senders():
    mailer().send(to="Bob <b@x.org>", sender="Team <t@news.example.com>", subject="s", html="<p>x</p>")
    assert len(memory_mail()) == 1


@pytest.mark.parametrize(
    "kwargs,match",
    [
        ({"mail_from_subdomain": "Bad.Label"}, "mail-from subdomain"),
        ({"dmarc_policy": "allow"}, "DMARC policy"),
        ({"configuration_set": "a b"}, "configuration set"),
        ({"sender": "a@other.org"}, "not on the domain"),
    ],
)
def test_declaration_is_checked(kwargs, match):
    with pytest.raises(ValueError, match=match):
        mailer(**kwargs)
    with pytest.raises(ValueError, match="not supported yet"):
        Mailer("gcp", "example.com")
    with pytest.raises(ValueError, match="wildcard domain"):
        Mailer("aws", "*.example.com")


class FakeSes:
    def __init__(self, result):
        self.result, self.args = result, None

    def send_email(self, **args):
        self.args = args
        return self.result


def test_ses_request():
    fake = FakeSes({"MessageId": "id-1"})
    m = mailer(driver=SesMailDriver(client=fake), configuration_set="cs")
    assert m.send(to="a@x.org", cc="c@x.org", reply_to="r@x.org", subject="s", text="t", tags={"a": "1"}) == "id-1"
    a = fake.args
    assert a["FromEmailAddress"] == "noreply@example.com" and a["Destination"] == {"ToAddresses": ["a@x.org"], "CcAddresses": ["c@x.org"]}
    assert a["ReplyToAddresses"] == ["r@x.org"] and a["ConfigurationSetName"] == "cs" and a["EmailTags"] == [{"Name": "a", "Value": "1"}]
    assert "Html" not in a["Content"]["Simple"]["Body"]
    fake.result = {}
    with pytest.raises(RuntimeError, match="no message id"):
        m.send(to="a@x.org", subject="s", text="t")


def test_subject_length_counts_utf16_units():
    mailer().send(to="a@x.org", subject="é" * 998, text="t")
    with pytest.raises(ValueError, match="one line"):
        mailer().send(to="a@x.org", subject="😀" * 500, text="t")
