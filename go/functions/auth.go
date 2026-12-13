package functions

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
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
	cache, err := sharedJWKSCache(jwksURI)
	if err != nil {
		return nil, err
	}
	var refresh refreshGate

	verify := func(ctx context.Context, token string) (parsed jwt.Token, keys jwk.Set, invalid, unavailable error) {
		keys, err := cache.Get(ctx, jwksURI)
		if err != nil {
			return nil, nil, nil, err
		}
		parsed, invalid = jwt.ParseString(token, jwt.WithKeySet(keys, jws.WithInferAlgorithmFromKey(true), jws.WithUseDefault(true)), jwt.WithValidate(false))
		return parsed, keys, invalid, nil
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
		kid, allowed := inspectToken(token)
		if !allowed {
			return nil, nil
		}
		parsed, keys, invalid, unavailable := verify(r.Context(), token)
		if unavailable != nil {
			return nil, unavailable
		}
		if invalid != nil {
			_, known := keys.LookupKeyID(kid)
			if (kid != "" && known) || (kid == "" && keys.Len() != 1) || !refresh.allow(time.Now()) {
				return nil, nil
			}
			if _, err := cache.Refresh(r.Context(), jwksURI); err != nil {
				return nil, err
			}
			if parsed, _, invalid, unavailable = verify(r.Context(), token); unavailable != nil {
				return nil, unavailable
			} else if invalid != nil {
				return nil, nil
			}
		}
		if !validClaims(parsed, options, time.Now()) {
			return nil, nil
		}
		claims, err := parsed.AsMap(r.Context())
		if err != nil {
			return nil, nil
		}
		return &Principal{Subject: parsed.Subject(), Claims: claims}, nil
	}, nil
}

// inspectToken returns the kid and whether the token is an allowed compact JWS.
func inspectToken(token string) (kid string, allowed bool) {
	if strings.Count(token, ".") != 2 {
		return "", false
	}
	message, err := jws.Parse([]byte(token))
	if err != nil || len(message.Signatures()) != 1 {
		return "", false
	}
	headers := message.Signatures()[0].ProtectedHeaders()
	return headers.KeyID(), slices.Contains(jwtAlgorithms, headers.Algorithm())
}

var jwksCaches = struct {
	mu         sync.Mutex
	cache      *jwk.Cache
	registered map[string]bool
}{registered: map[string]bool{}}

// sharedJWKSCache returns one process-wide cache with uri registered.
func sharedJWKSCache(uri string) (*jwk.Cache, error) {
	jwksCaches.mu.Lock()
	defer jwksCaches.mu.Unlock()
	if jwksCaches.cache == nil {
		jwksCaches.cache = jwk.NewCache(context.Background())
	}
	if !jwksCaches.registered[uri] {
		if err := jwksCaches.cache.Register(uri, jwk.WithHTTPClient(&http.Client{Timeout: jwksTimeout})); err != nil {
			return nil, err
		}
		jwksCaches.registered[uri] = true
	}
	return jwksCaches.cache, nil
}

// validClaims checks issuer, audience, sub, exp and nbf; iat is not checked.
func validClaims(token jwt.Token, options JWTOptions, now time.Time) bool {
	if token.Issuer() != options.Issuer || token.Subject() == "" {
		return false
	}
	if len(options.Audience) > 0 && !slices.ContainsFunc(token.Audience(), func(a string) bool { return slices.Contains(options.Audience, a) }) {
		return false
	}
	if exp := token.Expiration(); !exp.IsZero() && !now.Before(exp.Add(options.ClockTolerance)) {
		return false
	}
	if nbf := token.NotBefore(); !nbf.IsZero() && now.Add(options.ClockTolerance).Before(nbf) {
		return false
	}
	return true
}

const (
	jwksTimeout         = 5 * time.Second
	jwksRefreshCooldown = 30 * time.Second
)

// refreshGate lets one forced JWKS refresh through per cooldown.
type refreshGate struct {
	mu   sync.Mutex
	last time.Time
}

func (g *refreshGate) allow(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.last.IsZero() && now.Sub(g.last) < jwksRefreshCooldown {
		return false
	}
	g.last = now
	return true
}
