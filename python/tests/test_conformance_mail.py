from conformance_support import load, run

from cloudgear.mail import Mailer, address_domain

CASES = load("mail")

OPTION_NAMES = {"from": "sender", "mailFromSubdomain": "mail_from_subdomain", "dmarcPolicy": "dmarc_policy", "configurationSet": "configuration_set"}
MESSAGE_NAMES = {"replyTo": "reply_to", "from": "sender"}


class Recording:
    def __init__(self):
        self.sent = []

    def send(self, message):
        self.sent.append(message)
        return "id-1"


def options_of(case):
    return {OPTION_NAMES[k]: v for k, v in case.get("options", {}).items()}


def shape(message):
    out = {
        "from": message.sender,
        "to": message.to,
        "cc": message.cc,
        "bcc": message.bcc,
        "replyTo": message.reply_to,
        "subject": message.subject,
        "tags": message.tags,
    }
    for key, value in (("text", message.text), ("html", message.html), ("configurationSet", message.configuration_set)):
        if value is not None:
            out[key] = value
    return out


def test_address_domain():
    for c in CASES["addressDomain"]:
        got = run(c, address_domain, c["in"])
        if "error" not in c:
            assert got == c["out"], c["in"]


def test_mailer():
    for c in CASES["mailer"]:
        run(c, Mailer, c.get("provider", "aws"), c["domain"], **options_of(c))


def test_env_var():
    for c in CASES["envVar"]:
        assert Mailer.env_var_for(c["in"]) == c["out"]


def test_sender(monkeypatch):
    for c in CASES["sender"]:
        mailer = Mailer("aws", c["domain"], **options_of(c))
        if "env" in c:
            monkeypatch.setenv(Mailer.env_var_for(c["domain"]), c["env"])
        else:
            monkeypatch.delenv(Mailer.env_var_for(c["domain"]), raising=False)
        assert mailer.sender == c["out"]


def test_send(monkeypatch):
    for c in CASES["send"]:
        driver = Recording()
        mailer = Mailer("aws", c["domain"], driver=driver, **options_of(c))
        if "env" in c:
            monkeypatch.setenv(Mailer.env_var_for(c["domain"]), c["env"])
        else:
            monkeypatch.delenv(Mailer.env_var_for(c["domain"]), raising=False)
        message = {"to": [], **{MESSAGE_NAMES.get(k, k): v for k, v in c["message"].items()}}
        got = run(c, mailer.send, **message)
        if "error" in c:
            assert not driver.sent
            continue
        assert got == "id-1" and len(driver.sent) == 1
        if c["out"] is not True:
            assert shape(driver.sent[0]) == c["out"]
