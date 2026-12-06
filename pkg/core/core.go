// Package core combines authorization checks and guards handlers.
package core

import (
	"context"
	"reflect"

	"github.com/elaous/cloudgear/pkg/functions"
)

type Check func(ctx context.Context, req *functions.Request) (bool, error)

func Authenticated() Check {
	return func(_ context.Context, req *functions.Request) (bool, error) {
		return req != nil && req.Auth != nil, nil
	}
}

func claims(req *functions.Request) map[string]any {
	if req == nil || req.Auth == nil {
		return nil
	}
	return req.Auth.Claims
}

func Claim(name string) Check {
	return func(_ context.Context, req *functions.Request) (bool, error) {
		_, present := claims(req)[name]
		return present, nil
	}
}

func ClaimEquals(name string, expected any) Check {
	return func(_ context.Context, req *functions.Request) (bool, error) {
		value, present := claims(req)[name]
		return present && equal(value, expected), nil
	}
}

func ClaimMatches(name string, predicate func(value any) bool) Check {
	return func(_ context.Context, req *functions.Request) (bool, error) {
		value, present := claims(req)[name]
		return present && predicate(value), nil
	}
}

// equal is strict like ===; numbers compare by value.
func equal(a, b any) bool {
	if x, ok := number(a); ok {
		y, ok := number(b)
		return ok && x == y
	}
	if _, ok := number(b); ok {
		return false
	}
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	return ta == tb && ta.Comparable() && a == b
}

func number(value any) (float64, bool) {
	if value == nil {
		return 0, false
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(rv.Uint()), true
	case reflect.Float32, reflect.Float64:
		return rv.Float(), true
	}
	return 0, false
}

func AllOf(checks ...Check) Check {
	return func(ctx context.Context, req *functions.Request) (bool, error) {
		for _, check := range checks {
			if ok, err := check(ctx, req); err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	}
}

func AnyOf(checks ...Check) Check {
	return func(ctx context.Context, req *functions.Request) (bool, error) {
		for _, check := range checks {
			if ok, err := check(ctx, req); err != nil || ok {
				return ok, err
			}
		}
		return false, nil
	}
}

func Not(check Check) Check {
	return func(ctx context.Context, req *functions.Request) (bool, error) {
		ok, err := check(ctx, req)
		return !ok && err == nil, err
	}
}

func Guard(checks ...Check) func(functions.Handler) functions.Handler {
	allowed := AllOf(checks...)
	return func(handler functions.Handler) functions.Handler {
		return func(ctx context.Context, req *functions.Request) (any, error) {
			ok, err := allowed(ctx, req)
			if err != nil {
				return nil, err
			}
			if ok {
				return handler(ctx, req)
			}
			if req != nil && req.Auth != nil {
				return functions.Respond(map[string]any{"error": "Forbidden"}, functions.WithStatus(403)), nil
			}
			return functions.Respond(map[string]any{"error": "Unauthorized"}, functions.WithStatus(401), functions.WithHeader("www-authenticate", "Bearer")), nil
		}
	}
}
