from __future__ import annotations

import json
import re
from typing import Any

from ._js import truthy, utf16_length

PROVIDERS = ("aws",)

# IAM caps the inline policies of a role at 10,240 characters in all; one policy is held to that too.
MAX_POLICY_CHARS = 10_240

_NAME = re.compile(r"[\w+=,.@-]{1,128}", re.ASCII)
_S3_ARN = "arn:aws:s3:::"


def assert_policy_name(name: str) -> str:
    if not _NAME.fullmatch(name):
        raise ValueError(f'Invalid policy name "{name}": 1 to 128 letters, digits and + = , . @ _ -')
    if name.lower().startswith("cloudgear"):
        raise ValueError(f'Policy name "{name}" is reserved: names starting with "cloudgear" belong to the policies cloudgear writes')
    return name


def _json(value: Any) -> str:
    return json.dumps(value, separators=(",", ":"), ensure_ascii=False)


def _filled(value: Any) -> bool:
    if isinstance(value, list):
        return len(value) > 0
    return value is not None and value != ""


def assert_policy_document(document: Any, name: str = "policy") -> None:
    if not isinstance(document, dict):
        raise ValueError(f"The document of {name} must be an object")
    if document.get("Version") != "2012-10-17":
        raise ValueError(f'The document of {name} needs Version "2012-10-17"')
    statement = document.get("Statement")
    if isinstance(statement, list):
        statements = statement
    elif truthy(statement):
        statements = [statement]
    else:
        statements = []
    if not statements:
        raise ValueError(f"The document of {name} needs at least one Statement")
    sids: set[str] = set()
    for index, s in enumerate(statements):
        if not isinstance(s, dict):
            raise ValueError(f"Statement {index} of {name} must be an object")
        if s.get("Effect") not in ("Allow", "Deny"):
            raise ValueError(f'Statement {index} of {name} needs Effect "Allow" or "Deny"')
        if not _filled(s.get("Action")) and not _filled(s.get("NotAction")):
            raise ValueError(f"Statement {index} of {name} needs an Action")
        if not _filled(s.get("Resource")) and not _filled(s.get("NotResource")):
            raise ValueError(f"Statement {index} of {name} needs a Resource")
        if "Principal" in s or "NotPrincipal" in s:
            raise ValueError(f"Statement {index} of {name} has a Principal, which an identity policy cannot have")
        if "Condition" in s and not isinstance(s["Condition"], dict):
            raise ValueError(f"Statement {index} of {name}: Condition must be an object of operators")
        if "Sid" in s:
            sid = s["Sid"]
            if not isinstance(sid, str) or sid in sids:
                raise ValueError(f"Statement {index} of {name}: Sid {_json(sid)} is not a string, or is used twice")
            sids.add(sid)
    if utf16_length(_json(document)) > MAX_POLICY_CHARS:
        raise ValueError(f"The document of {name} is over IAM's {MAX_POLICY_CHARS} characters")


def _has_bucket_wildcard(arn: str) -> bool:
    if not arn.startswith(_S3_ARN):
        return False
    bucket = arn[len(_S3_ARN):].split("/")[0]
    return "*" in bucket or "?" in bucket


def _many(value: Any) -> list[Any]:
    return value if isinstance(value, list) else [value]


def broad_statements(document: dict[str, Any]) -> list[str]:
    """What a reader of a `plan` should look at twice: Allow statements that name every action or every resource."""
    statements = _many(document.get("Statement"))
    found: list[str] = []
    for index, s in enumerate(statements):
        if not isinstance(s, dict) or s.get("Effect") != "Allow":
            continue
        if "*" in [a for a in _many(s.get("Action")) if isinstance(a, str)]:
            found.append(f'statement {index} allows every action ("Action": "*")')
        resources = _many(s.get("Resource"))
        if "*" in [r for r in resources if isinstance(r, str)]:
            found.append(f'statement {index} applies to every resource ("Resource": "*")')
        for resource in resources:
            if isinstance(resource, str) and resource != "*" and _has_bucket_wildcard(resource):
                found.append(f'statement {index} names a wildcard bucket in "{resource}"')
    return found


class Policy:
    """An inline IAM policy for a function's role. Constructing it does nothing."""

    kind = "policy"

    def __init__(self, provider: str, *, name: str, document: dict[str, Any]) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Policy provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        assert_policy_name(name)
        assert_policy_document(document, name)
        self.provider = provider
        self.name = name
        self.document = document
