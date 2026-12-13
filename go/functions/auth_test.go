package functions

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

type issuer struct {
	t      *testing.T
	server *httptest.Server
	key    jwk.Key
}

func newIssuer(t *testing.T) *issuer { return newIssuerWithKid(t, "k1") }

func newIssuerWithKid(t *testing.T, kid string) *issuer {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := jwk.FromRaw(priv)
	_ = key.Set(jwk.KeyIDKey, kid)
	_ = key.Set(jwk.AlgorithmKey, jwa.ES256)
	pub, _ := jwk.PublicKeyOf(key)
	set := jwk.NewSet()
	_ = set.AddKey(pub)
	body, _ := json.Marshal(set)
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/jwks.json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &issuer{t: t, server: server, key: key}
}

func (i *issuer) token(mutate func(jwt.Token)) string {
	i.t.Helper()
	tok := jwt.New()
	_ = tok.Set(jwt.IssuerKey, i.server.URL)
	_ = tok.Set(jwt.SubjectKey, "u1")
	_ = tok.Set(jwt.AudienceKey, []string{"api"})
	_ = tok.Set(jwt.ExpirationKey, time.Now().Add(time.Hour))
	_ = tok.Set("role", "admin")
	if mutate != nil {
		mutate(tok)
	}
	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.ES256, i.key))
	if err != nil {
		i.t.Fatal(err)
	}
	return string(signed)
}

func call(auth Authenticator, header, value string) (*Principal, error) {
	req := httptest.NewRequest("GET", "/", nil)
	if value != "" {
		req.Header.Set(header, value)
	}
	return auth(req)
}

func TestJWTAuth(t *testing.T) {
	iss := newIssuer(t)
	auth, err := JWTAuth(JWTOptions{Issuer: iss.server.URL, Audience: []string{"api"}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := call(auth, "Authorization", "Bearer "+iss.token(nil))
	if err != nil || p == nil || p.Subject != "u1" || p.Claims["role"] != "admin" {
		t.Fatalf("%+v %v", p, err)
	}
	rejected := map[string]string{
		"missing":      "",
		"not bearer":   iss.token(nil),
		"expired":      "Bearer " + iss.token(func(k jwt.Token) { _ = k.Set(jwt.ExpirationKey, time.Now().Add(-time.Hour)) }),
		"wrong issuer": "Bearer " + iss.token(func(k jwt.Token) { _ = k.Set(jwt.IssuerKey, "https://other") }),
		"wrong aud":    "Bearer " + iss.token(func(k jwt.Token) { _ = k.Set(jwt.AudienceKey, []string{"x"}) }),
		"no subject":   "Bearer " + iss.token(func(k jwt.Token) { _ = k.Remove(jwt.SubjectKey) }),
		"garbage":      "Bearer a.b.c",
		"unsigned alg": "Bearer eyJhbGciOiJub25lIn0.e30.",
	}
	for name, value := range rejected {
		if p, err := call(auth, "Authorization", value); p != nil || err != nil {
			t.Errorf("%s: %+v %v", name, p, err)
		}
	}
}

func TestJWTAuthRejectsSharedSecretAlgorithm(t *testing.T) {
	iss := newIssuer(t)
	auth, _ := JWTAuth(JWTOptions{Issuer: iss.server.URL})
	tok := jwt.New()
	_ = tok.Set(jwt.IssuerKey, iss.server.URL)
	_ = tok.Set(jwt.SubjectKey, "u1")
	signed, _ := jwt.Sign(tok, jwt.WithKey(jwa.HS256, []byte("secret")))
	if p, err := call(auth, "Authorization", "Bearer "+string(signed)); p != nil || err != nil {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestJWTAuthCustomHeaderTakesBareToken(t *testing.T) {
	iss := newIssuer(t)
	auth, _ := JWTAuth(JWTOptions{Issuer: iss.server.URL, Header: "X-Token"})
	for _, value := range []string{iss.token(nil), "Bearer " + iss.token(nil)} {
		if p, err := call(auth, "X-Token", value); err != nil || p == nil {
			t.Fatalf("%q: %+v %v", value, p, err)
		}
	}
}

func TestJWTAuthUnreachableJWKSIsAnError(t *testing.T) {
	iss := newIssuer(t)
	token := iss.token(nil)
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	auth, _ := JWTAuth(JWTOptions{Issuer: iss.server.URL, JWKSURI: dead.URL + "/jwks.json"})
	if p, err := call(auth, "Authorization", "Bearer "+token); p != nil || err == nil {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestJWTAuthNeedsIssuer(t *testing.T) {
	if _, err := JWTAuth(JWTOptions{}); err == nil {
		t.Fatal("empty issuer accepted")
	}
}

func TestJWTAuthRefreshesKeysOnUnknownKid(t *testing.T) {
	old := newIssuer(t)
	rotated := newIssuerWithKid(t, "k2")
	var current = old
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, err := http.Get(current.server.URL + r.URL.Path)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(proxy.Close)
	auth, _ := JWTAuth(JWTOptions{Issuer: old.server.URL, JWKSURI: proxy.URL + "/.well-known/jwks.json"})
	if p, err := call(auth, "Authorization", "Bearer "+old.token(nil)); p == nil || err != nil {
		t.Fatalf("%+v %v", p, err)
	}
	current = rotated
	token := rotated.token(func(k jwt.Token) { _ = k.Set(jwt.IssuerKey, old.server.URL) })
	if p, err := call(auth, "Authorization", "Bearer "+token); p == nil || err != nil {
		t.Fatalf("rotated key not picked up: %+v %v", p, err)
	}
}

func TestJWTAuthIgnoresIssuedAtAndAcceptsOnlyCompactTokens(t *testing.T) {
	iss := newIssuer(t)
	auth, _ := JWTAuth(JWTOptions{Issuer: iss.server.URL})
	future := iss.token(func(k jwt.Token) { _ = k.Set(jwt.IssuedAtKey, time.Now().Add(time.Hour)) })
	if p, err := call(auth, "Authorization", "Bearer "+future); p == nil || err != nil {
		t.Fatalf("%+v %v", p, err)
	}
	notYet := iss.token(func(k jwt.Token) { _ = k.Set(jwt.NotBeforeKey, time.Now().Add(time.Hour)) })
	if p, err := call(auth, "Authorization", "Bearer "+notYet); p != nil || err != nil {
		t.Fatalf("%+v %v", p, err)
	}
	if _, allowed := inspectToken(`{"payload":"e30","signatures":[{"protected":"eyJhbGciOiJFUzI1NiJ9","signature":"x"}]}`); allowed {
		t.Fatal("JSON serialization accepted")
	}
}

func TestJWTAuthAcceptsKidlessTokenWhenJWKSHasOneKey(t *testing.T) {
	iss := newIssuer(t)
	auth, _ := JWTAuth(JWTOptions{Issuer: iss.server.URL})
	bare, err := iss.key.Clone()
	if err != nil {
		t.Fatal(err)
	}
	_ = bare.Remove(jwk.KeyIDKey)
	tok := jwt.New()
	_ = tok.Set(jwt.IssuerKey, iss.server.URL)
	_ = tok.Set(jwt.SubjectKey, "u1")
	_ = tok.Set(jwt.ExpirationKey, time.Now().Add(time.Hour))
	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.ES256, bare))
	if err != nil {
		t.Fatal(err)
	}
	if p, err := call(auth, "Authorization", "Bearer "+string(signed)); p == nil || err != nil {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestJWTAuthGarbageTokensDoNotSuppressKeyRotation(t *testing.T) {
	old := newIssuer(t)
	rotated := newIssuerWithKid(t, "k2")
	current := old
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, err := http.Get(current.server.URL + r.URL.Path)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(proxy.Close)
	auth, _ := JWTAuth(JWTOptions{Issuer: old.server.URL, JWKSURI: proxy.URL + "/.well-known/jwks.json"})
	if p, err := call(auth, "Authorization", "Bearer "+old.token(nil)); p == nil || err != nil {
		t.Fatalf("%+v %v", p, err)
	}
	forged := old.token(nil)
	forged = forged[:len(forged)-4] + "AAAA"
	for range 3 {
		if p, err := call(auth, "Authorization", "Bearer "+forged); p != nil || err != nil {
			t.Fatalf("%+v %v", p, err)
		}
	}
	current = rotated
	token := rotated.token(func(k jwt.Token) { _ = k.Set(jwt.IssuerKey, old.server.URL) })
	if p, err := call(auth, "Authorization", "Bearer "+token); p == nil || err != nil {
		t.Fatalf("rotated key not picked up: %+v %v", p, err)
	}
}

func TestJWTAuthRefreshesForKidlessTokenWithSingleKey(t *testing.T) {
	old := newIssuer(t)
	rotated := newIssuerWithKid(t, "k2")
	current := old
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, err := http.Get(current.server.URL + r.URL.Path)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(proxy.Close)
	auth, _ := JWTAuth(JWTOptions{Issuer: old.server.URL, JWKSURI: proxy.URL + "/.well-known/jwks.json"})
	if p, err := call(auth, "Authorization", "Bearer "+old.token(nil)); p == nil || err != nil {
		t.Fatalf("%+v %v", p, err)
	}
	current = rotated
	bare, _ := rotated.key.Clone()
	_ = bare.Remove(jwk.KeyIDKey)
	tok := jwt.New()
	_ = tok.Set(jwt.IssuerKey, old.server.URL)
	_ = tok.Set(jwt.SubjectKey, "u1")
	_ = tok.Set(jwt.ExpirationKey, time.Now().Add(time.Hour))
	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.ES256, bare))
	if err != nil {
		t.Fatal(err)
	}
	if p, err := call(auth, "Authorization", "Bearer "+string(signed)); p == nil || err != nil {
		t.Fatalf("kid-less rotated key not picked up: %+v %v", p, err)
	}
}
