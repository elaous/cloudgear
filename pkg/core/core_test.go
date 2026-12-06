package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/elaous/cloudgear/pkg/core"
	"github.com/elaous/cloudgear/pkg/functions"
)

func anonymous() *functions.Request { return &functions.Request{} }

func signedIn(claims map[string]any) *functions.Request {
	return &functions.Request{Auth: &functions.Principal{Subject: "u1", Claims: claims}}
}

func passes(t *testing.T, check core.Check, req *functions.Request) bool {
	t.Helper()
	ok, err := check(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestAuthenticated(t *testing.T) {
	if passes(t, core.Authenticated(), anonymous()) || !passes(t, core.Authenticated(), signedIn(nil)) {
		t.Fatal("authenticated follows the principal")
	}
}

func TestClaim(t *testing.T) {
	req := signedIn(map[string]any{"role": "admin", "age": 30.0, "ok": true, "none": nil})
	for name, tc := range map[string]struct {
		check core.Check
		want  bool
	}{
		"present":         {core.Claim("role"), true},
		"missing":         {core.Claim("x"), false},
		"null present":    {core.Claim("none"), true},
		"equal":           {core.ClaimEquals("role", "admin"), true},
		"unequal":         {core.ClaimEquals("role", "user"), false},
		"int vs float":    {core.ClaimEquals("age", 30), true},
		"string vs num":   {core.ClaimEquals("age", "30"), false},
		"bool vs num":     {core.ClaimEquals("ok", 1), false},
		"null":            {core.ClaimEquals("none", nil), true},
		"null vs missing": {core.ClaimEquals("x", nil), false},
		"predicate":       {core.ClaimMatches("age", func(v any) bool { return v.(float64) > 18 }), true},
		"predicate miss":  {core.ClaimMatches("x", func(any) bool { return true }), false},
	} {
		if got := passes(t, tc.check, req); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	if passes(t, core.Claim("role"), anonymous()) {
		t.Error("an anonymous caller has no claims")
	}
}

func TestCombinators(t *testing.T) {
	yes := core.Authenticated()
	no := core.Not(yes)
	req := signedIn(nil)
	if !passes(t, core.AllOf(), req) || passes(t, core.AnyOf(), req) {
		t.Error("empty allOf passes, empty anyOf fails")
	}
	if !passes(t, core.AllOf(yes, yes), req) || passes(t, core.AllOf(yes, no), req) {
		t.Error("allOf")
	}
	if !passes(t, core.AnyOf(no, yes), req) || passes(t, core.AnyOf(no, no), req) {
		t.Error("anyOf")
	}
}

func TestShortCircuitAndErrors(t *testing.T) {
	boom := errors.New("boom")
	failing := core.Check(func(context.Context, *functions.Request) (bool, error) { return false, boom })
	if _, err := core.AllOf(failing)(context.Background(), anonymous()); !errors.Is(err, boom) {
		t.Errorf("allOf error: %v", err)
	}
	if ok, err := core.Not(failing)(context.Background(), anonymous()); ok || !errors.Is(err, boom) {
		t.Errorf("not error: %v %v", ok, err)
	}
	called := false
	probe := core.Check(func(context.Context, *functions.Request) (bool, error) { called = true; return true, nil })
	passes(t, core.AllOf(core.Not(core.Authenticated()), probe), signedIn(nil))
	if called {
		t.Error("allOf continued after a failing check")
	}
}

func TestGuard(t *testing.T) {
	handler := core.Guard(core.Claim("role"))(func(context.Context, *functions.Request) (any, error) { return "ok", nil })

	out, err := handler(context.Background(), signedIn(map[string]any{"role": "x"}))
	if err != nil || out != "ok" {
		t.Fatalf("allowed: %v %v", out, err)
	}

	out, _ = handler(context.Background(), signedIn(map[string]any{}))
	forbidden := out.(*functions.Response)
	if forbidden.Status != 403 || forbidden.Body.(map[string]any)["error"] != "Forbidden" {
		t.Errorf("forbidden: %+v", forbidden)
	}

	out, _ = handler(context.Background(), anonymous())
	unauthorized := out.(*functions.Response)
	if unauthorized.Status != 401 || unauthorized.Headers["www-authenticate"] != "Bearer" || unauthorized.Body.(map[string]any)["error"] != "Unauthorized" {
		t.Errorf("unauthorized: %+v", unauthorized)
	}

	boom := errors.New("boom")
	failing := core.Guard(func(context.Context, *functions.Request) (bool, error) { return false, boom })
	if _, err := failing(func(context.Context, *functions.Request) (any, error) { return nil, nil })(context.Background(), anonymous()); !errors.Is(err, boom) {
		t.Errorf("a failing check surfaces its error: %v", err)
	}
}
