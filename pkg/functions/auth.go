package functions

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

// Asymmetric algorithms only; no shared-secret validation.
var jwtAlgorithms = []jwa.SignatureAlgorithm{
	jwa.RS256, jwa.RS384, jwa.RS512, jwa.PS256, jwa.PS384, jwa.PS512,
	jwa.ES256, jwa.ES384, jwa.ES512, jwa.EdDSA,
}

var (
	bearerOnly     = regexp.MustCompile(`(?i)^Bearer\s+(\S+)$`)
	optionalBearer = regexp.MustCompile(`(?i)^(?:Bearer\s+)?(\S+)$`)
)

// JWTOptions configures JWTAuth.
type JWTOptions struct {
	Issuer string
	// Strongly recommended: without it, any token from the issuer is accepted.
	Audience []string
	// Defaults to <issuer>/.well-known/jwks.json.
	JWKSURI        string
	ClockTolerance time.Duration
	// Defaults to "authorization", which takes "Bearer <jwt>"; other headers take a bare token.
	Header string
}

// JWTAuth returns an Authenticator verifying tokens against the issuer's JWKS: a bad token yields
// no principal (401), an unreachable JWKS yields an error (503).
func JWTAuth(options JWTOptions) (Authenticator, error) {
	if options.Issuer == "" {
		return nil, fmt.Errorf("JWTAuth needs an issuer")
	}
	header := strings.ToLower(options.Header)
	if header == "" {
		header = "authorization"
	}
	jwksURI := options.JWKSURI
	if jwksURI == "" {
		jwksURI = strings.TrimSuffix(options.Issuer, "/") + "/.well-known/jwks.json"
	}
	if _, err := url.ParseRequestURI(jwksURI); err != nil {
		return nil, fmt.Errorf("invalid JWKS URI %q: %w", jwksURI, err)
	}
	cache := jwk.NewCache(context.Background())
	if err := cache.Register(jwksURI); err != nil {
		return nil, err
	}

	return func(r *http.Request) (*Principal, error) {
		value := strings.TrimSpace(r.Header.Get(header))
		pattern := optionalBearer
		if header == "authorization" {
			pattern = bearerOnly
		}
		match := pattern.FindStringSubmatch(value)
		if match == nil {
			return nil, nil
		}
		token := match[1]
		if !algorithmAllowed(token) {
			return nil, nil
		}
		keys, err := cache.Get(r.Context(), jwksURI)
		if err != nil {
			return nil, err
		}
		parsed, err := jwt.ParseString(token,
			jwt.WithKeySet(keys, jws.WithInferAlgorithmFromKey(true)),
			jwt.WithValidate(true),
			jwt.WithIssuer(options.Issuer),
			jwt.WithAcceptableSkew(options.ClockTolerance),
		)
		if err != nil {
			return nil, nil
		}
		if len(options.Audience) > 0 && !slices.ContainsFunc(parsed.Audience(), func(a string) bool { return slices.Contains(options.Audience, a) }) {
			return nil, nil
		}
		if parsed.Subject() == "" {
			return nil, nil
		}
		claims, err := parsed.AsMap(r.Context())
		if err != nil {
			return nil, nil
		}
		return &Principal{Subject: parsed.Subject(), Claims: claims}, nil
	}, nil
}

func algorithmAllowed(token string) bool {
	message, err := jws.Parse([]byte(token))
	if err != nil || len(message.Signatures()) != 1 {
		return false
	}
	return slices.Contains(jwtAlgorithms, message.Signatures()[0].ProtectedHeaders().Algorithm())
}
