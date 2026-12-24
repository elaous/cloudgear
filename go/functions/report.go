package functions

import (
	"log"
	"strings"

	"github.com/elaous/otel-utils/report"
)

var messages = report.Registry{
	"CG-001": "cloudgear: authentication failed",
	"CG-002": "cloudgear: handler error",
	"CG-003": "cloudgear: remote call failed",
}

var errorWords = []string{
	"context", "deadline", "exceeded", "canceled", "dial", "tcp", "connection", "refused", "reset",
	"token", "expired", "signature", "accessdenied", "throttling", "resourcenotfound", "panic",
}

// logFailure logs a request error without the values its text holds.
func logFailure(code string, cause error, route ...string) {
	e := messages.New(code, nil, cause, nil, errorWords...)
	e.Stack = e.Stack[min(1, len(e.Stack)):]
	log.Print(strings.Join(append([]string{e.Error()}, route...), " "))
}
