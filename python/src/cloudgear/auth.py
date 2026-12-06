"""Bearer-token verification against an issuer's JWKS (install `cloudgear[jwt]`)."""

from __future__ import annotations

import re
from typing import Any, Sequence

from .functions import Principal, Request, _js_strip

# Asymmetric algorithms only; no shared-secret validation.
ALGORITHMS = ["RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512", "EdDSA"]

_BEARER = re.compile(r"Bearer\s+(\S+)", re.IGNORECASE)
_OPTIONAL_BEARER = re.compile(r"(?:Bearer\s+)?(\S+)", re.IGNORECASE)


class JwtAuthenticator:
    """Returns the Principal of a valid token, None for a bad one; raises when the JWKS is unreachable."""

    def __init__(
        self,
        issuer: str,
        *,
        audience: str | Sequence[str] | None = None,
        jwks_uri: str | None = None,
        clock_tolerance: float = 0,
        header: str = "authorization",
        timeout: float = 5,
        refresh_cooldown: float = 30,
    ):
        import jwt
        from jwt import PyJWKClient

        if not issuer:
            raise ValueError("jwt_auth needs an issuer")
        self._jwt = jwt
        self.issuer = issuer
        self.audience = [audience] if isinstance(audience, str) else list(audience) if audience else None
        self.header = header.lower()
        self.clock_tolerance = clock_tolerance
        uri = jwks_uri or f"{issuer.rstrip('/')}/.well-known/jwks.json"
        try:
            self._client = PyJWKClient(uri, cache_keys=True, timeout=timeout, cooldown_duration=refresh_cooldown)
        except TypeError:
            self._client = PyJWKClient(uri, cache_keys=True, timeout=timeout)

    def __call__(self, request: Request) -> Principal | None:
        jwt = self._jwt
        value = _js_strip(request.headers.get(self.header, ""))
        pattern = _BEARER if self.header == "authorization" else _OPTIONAL_BEARER
        match = pattern.fullmatch(value)
        if not match:
            return None
        token = match.group(1)
        if token.count(".") != 2:
            return None
        try:
            if jwt.get_unverified_header(token).get("alg") not in ALGORITHMS:
                return None
        except jwt.PyJWTError:
            return None
        try:
            key = self._signing_key(token)
        except jwt.PyJWKClientConnectionError:
            raise
        except jwt.PyJWKClientError as error:
            if str(error).startswith("Unable to find a signing key"):
                return None
            raise
        except jwt.PyJWTError:
            return None
        if key is None:
            return None
        options: dict[str, Any] = {"verify_iat": False, "require": [], "verify_aud": self.audience is not None}
        try:
            claims = jwt.decode(
                token,
                key.key,
                algorithms=ALGORITHMS,
                issuer=self.issuer,
                audience=self.audience,
                leeway=self.clock_tolerance,
                options=options,
            )
        except jwt.PyJWTError:
            return None
        subject = claims.get("sub")
        if not isinstance(subject, str) or not subject:
            return None
        return Principal(subject, claims)


    def _signing_key(self, token: str) -> Any:
        """The key for the token's kid; a kid-less token uses the only key of the set."""
        if self._jwt.get_unverified_header(token).get("kid") is not None:
            return self._client.get_signing_key_from_jwt(token)
        keys = self._client.get_signing_keys()
        return keys[0] if len(keys) == 1 else None


def jwt_auth(issuer: str, **options: Any) -> JwtAuthenticator:
    return JwtAuthenticator(issuer, **options)
