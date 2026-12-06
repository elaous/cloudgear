from __future__ import annotations

import os
import re
import threading
from dataclasses import dataclass, field
from typing import Any, Callable, Protocol, Sequence, Union

PROVIDERS = ("aws",)
DMARC_POLICIES = ("none", "quarantine", "reject")
MAX_RECIPIENTS = 50
MAX_BODY_BYTES = 10_000_000
_MAX_TAGS = 50

_ATOM = r"[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+"
_ADDRESS = re.compile(rf"({_ATOM}(?:\.{_ATOM})*)@((?:[A-Za-z0-9](?:[A-Za-z0-9-]{{0,61}}[A-Za-z0-9])?\.)+(?:[A-Za-z]{{2,63}}|xn--[A-Za-z0-9-]{{1,59}}))")
_NAMED = re.compile(r"[A-Za-z0-9][A-Za-z0-9 .'_-]{0,77} <([^<>\s]+)>")
_TAG = re.compile(r"[A-Za-z0-9_-]{1,256}")
_CONFIGURATION_SET = re.compile(r"[A-Za-z0-9_-]{1,64}")
_SUBDOMAIN = re.compile(r"[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?")

Recipients = Union[str, Sequence[str]]


_factories: "dict[str, Callable[[str | None], MailDriver]]" = {}


def register_mail_driver(provider: str, factory: "Callable[[str | None], MailDriver]") -> None:
    """factory(region) makes the driver of a provider."""
    _factories[provider] = factory


@dataclass
class Message:
    """A message ready to send: addresses and text are already checked."""

    sender: str
    to: list[str]
    cc: list[str]
    bcc: list[str]
    reply_to: list[str]
    subject: str
    text: str | None = None
    html: str | None = None
    tags: dict[str, str] = field(default_factory=dict)
    configuration_set: str | None = None


class MailDriver(Protocol):
    def send(self, message: Message) -> str:
        """Returns the provider's message id."""
        ...


def address_domain(value: str) -> str:
    named = _NAMED.fullmatch(value) if isinstance(value, str) else None
    bare = named.group(1) if named else value
    match = _ADDRESS.fullmatch(bare) if isinstance(bare, str) and len(bare) <= 254 else None
    if not match or len(match.group(1)) > 64:
        hint = ": a display name is plain words, letters, digits, spaces and . _ ' -" if isinstance(value, str) and "<" in value and not named else ""
        raise ValueError(f'Invalid email address "{value}"{hint}')
    return match.group(2).lower()


def _list(value: Recipients | None) -> list[str]:
    if value is None:
        return []
    return [value] if isinstance(value, str) else list(value)


class Mailer:
    """Sends mail from a domain that cloudgear verified."""

    def __init__(
        self,
        provider: str,
        domain: str,
        *,
        sender: str | None = None,
        region: str | None = None,
        mail_from_subdomain: str | None = None,
        dmarc_policy: str | None = None,
        configuration_set: str | None = None,
        driver: MailDriver | None = None,
    ) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Mail provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        if domain.startswith("*."):
            raise ValueError(f'A wildcard domain cannot send mail; use "{domain[2:]}"')
        self.provider = provider
        self.domain = domain
        self.region = region
        self.configuration_set = configuration_set
        self._sender = sender
        self._driver = driver
        self._lock = threading.Lock()
        if sender is not None and not self._on_domain(sender):
            raise ValueError(f'The sender "{sender}" is not on the domain {domain}')
        if mail_from_subdomain is not None and not _SUBDOMAIN.fullmatch(mail_from_subdomain):
            raise ValueError(f'Invalid mail-from subdomain "{mail_from_subdomain}": use one label of lower case letters, digits and "-"')
        if dmarc_policy is not None and dmarc_policy not in DMARC_POLICIES:
            raise ValueError(f'Invalid DMARC policy "{dmarc_policy}": use {", ".join(DMARC_POLICIES)}')
        if configuration_set is not None and not _CONFIGURATION_SET.fullmatch(configuration_set):
            raise ValueError(f'Invalid configuration set "{configuration_set}": use letters, digits, "_" and "-", up to 64')

    @staticmethod
    def env_var_for(domain: str) -> str:
        return "CLOUDGEAR_MAILER_" + re.sub(r"[^A-Z0-9]", "_", domain.upper())

    @property
    def sender(self) -> str:
        return os.environ.get(Mailer.env_var_for(self.domain)) or self._sender or f"noreply@{self.domain}"

    def _on_domain(self, value: str) -> bool:
        domain = address_domain(value)
        return domain == self.domain or domain.endswith("." + self.domain)

    def _checked(
        self,
        *,
        to: Recipients,
        subject: str,
        text: str | None,
        html: str | None,
        cc: Recipients | None,
        bcc: Recipients | None,
        reply_to: Recipients | None,
        sender: str | None,
        tags: dict[str, str] | None,
    ) -> Message:
        to_, cc_, bcc_, reply_ = _list(to), _list(cc), _list(bcc), _list(reply_to)
        if not to_:
            raise ValueError("A message needs at least one recipient in `to`")
        if len(to_) + len(cc_) + len(bcc_) > MAX_RECIPIENTS:
            raise ValueError(f"A message goes to at most {MAX_RECIPIENTS} recipients")
        for value in (*to_, *cc_, *bcc_, *reply_):
            address_domain(value)
        from_environment = sender is None and bool(os.environ.get(Mailer.env_var_for(self.domain)))
        from_ = sender if sender is not None else self.sender
        if not self._on_domain(from_):
            source = f" (from {Mailer.env_var_for(self.domain)})" if from_environment else ""
            raise ValueError(f'The sender "{from_}"{source} is not on the domain {self.domain}, which is the one that is verified')
        if not isinstance(subject, str) or subject == "" or len(subject.encode("utf-16-le", "replace")) // 2 > 998 or re.search(r"[\r\n]", subject):
            raise ValueError("The subject must be one line of 1 to 998 characters")
        for name, body in (("text", text), ("html", html)):
            if body is not None and not isinstance(body, str):
                raise ValueError(f"The {name} body must be a string")
        if text is None and html is None:
            raise ValueError("A message needs a `text` or an `html` body")
        if sum(len((v or "").encode("utf-8", "replace")) for v in (subject, text, html)) > MAX_BODY_BYTES:
            raise ValueError(f"The message is over {MAX_BODY_BYTES} bytes")
        tags_ = dict(tags or {})
        if len(tags_) > _MAX_TAGS:
            raise ValueError(f"A message has at most {_MAX_TAGS} tags")
        for name, value in tags_.items():
            if not isinstance(name, str) or not isinstance(value, str) or not _TAG.fullmatch(name) or not _TAG.fullmatch(value):
                raise ValueError(f'Invalid tag "{name}": names and values use letters, digits, "_" and "-" (1 to 256 characters)')
        return Message(from_, to_, cc_, bcc_, reply_, subject, text, html, tags_, self.configuration_set)

    def send(
        self,
        *,
        to: Recipients,
        subject: str,
        text: str | None = None,
        html: str | None = None,
        cc: Recipients | None = None,
        bcc: Recipients | None = None,
        reply_to: Recipients | None = None,
        sender: str | None = None,
        tags: dict[str, str] | None = None,
    ) -> str:
        """Returns the provider's message id."""
        message = self._checked(to=to, subject=subject, text=text, html=html, cc=cc, bcc=bcc, reply_to=reply_to, sender=sender, tags=tags)
        return self._driver_().send(message)

    def _driver_(self) -> MailDriver:
        with self._lock:
            if self._driver is None:
                if os.environ.get("CLOUDGEAR_MAIL_DRIVER") == "memory":
                    from .drivers.memory_mail import MemoryMailDriver

                    self._driver = MemoryMailDriver()
                elif self.provider in _factories:
                    self._driver = _factories[self.provider](self.region)
                else:
                    from .drivers.ses import SesMailDriver

                    self._driver = SesMailDriver(self.region)
            return self._driver
