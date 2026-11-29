package statestore

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

type request struct {
	method, path, ifMatch, ifNoneMatch, auth, body string
}

func s3Error(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>m</Message></Error>`, code)
}

func sdkAgainst(t *testing.T, handler http.HandlerFunc) (*SDK, *[]request) {
	t.Helper()
	var mu sync.Mutex
	var seen []request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := new(strings.Builder)
		buf := make([]byte, 4096)
		for {
			n, err := r.Body.Read(buf)
			body.Write(buf[:n])
			if err != nil {
				break
			}
		}
		mu.Lock()
		seen = append(seen, request{r.Method, r.URL.Path, r.Header.Get("If-Match"), r.Header.Get("If-None-Match"), r.Header.Get("Authorization"), body.String()})
		mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	sdk, err := NewSDK(ctx, S3Location{Bucket: bucket, Prefix: "p/", Region: "us-east-1"}, SDKOptions{
		Endpoint: server.URL,
		Config: func(c *aws.Config) {
			c.Credentials = credentials.NewStaticCredentialsProvider("AKID", "secret", "")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return sdk, &seen
}

func TestSDKPutSendsPreconditionsAndReturnsTheETag(t *testing.T) {
	sdk, seen := sdkAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"abc"`)
	})
	etag, err := sdk.Put(ctx, "p/state.json", "hello", Condition{IfNoneMatch: "*"})
	if err != nil || etag != `"abc"` {
		t.Fatalf("%q %v", etag, err)
	}
	if _, err := sdk.Put(ctx, "p/state.json", "again", Condition{IfMatch: `"abc"`}); err != nil {
		t.Fatal(err)
	}
	got := *seen
	if got[0].method != "PUT" || got[0].path != "/"+bucket+"/p/state.json" || got[0].ifNoneMatch != "*" || got[0].ifMatch != "" || got[0].body != "hello" {
		t.Fatalf("first request: %+v", got[0])
	}
	if got[1].ifMatch != `"abc"` || got[1].ifNoneMatch != "" {
		t.Fatalf("second request: %+v", got[1])
	}
}

func TestSDKGetAndDelete(t *testing.T) {
	sdk, seen := sdkAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			w.Header().Set("ETag", `"e1"`)
			fmt.Fprint(w, "body")
		case "DELETE":
			w.WriteHeader(http.StatusNoContent)
		}
	})
	obj, err := sdk.Get(ctx, "p/state.lock")
	if err != nil || obj.Text != "body" || obj.ETag != `"e1"` {
		t.Fatalf("%+v %v", obj, err)
	}
	if err := sdk.Delete(ctx, "p/state.lock", Condition{IfMatch: `"e1"`}); err != nil {
		t.Fatal(err)
	}
	if (*seen)[1].method != "DELETE" || (*seen)[1].ifMatch != `"e1"` {
		t.Fatalf("%+v", (*seen)[1])
	}
}

func TestSDKErrorsMapToSentinels(t *testing.T) {
	cases := []struct {
		status int
		code   string
		want   error
	}{
		{412, "PreconditionFailed", ErrPreconditionFailed},
		{409, "ConditionalRequestConflict", ErrConflict},
		{404, "NoSuchKey", ErrNotFound},
		{404, "NoSuchBucket", ErrNoSuchBucket},
		{403, "AccessDenied", ErrAccessDenied},
	}
	for _, c := range cases {
		sdk, _ := sdkAgainst(t, func(w http.ResponseWriter, r *http.Request) { s3Error(w, c.status, c.code) })
		_, err := sdk.Put(ctx, "k", "x", Condition{})
		if !errorsIs(err, c.want) {
			t.Errorf("%s: %v", c.code, err)
		}
		if _, err := sdk.Get(ctx, "k"); !errorsIs(err, c.want) {
			t.Errorf("get %s: %v", c.code, err)
		}
	}
}

func TestSDKFollowsARegionRedirect(t *testing.T) {
	calls := 0
	sdk, seen := sdkAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("X-Amz-Bucket-Region", "eu-west-1")
			s3Error(w, 301, "PermanentRedirect")
			return
		}
		w.Header().Set("ETag", `"ok"`)
	})
	if etag, err := sdk.Put(ctx, "k", "x", Condition{}); err != nil || etag != `"ok"` {
		t.Fatalf("%q %v", etag, err)
	}
	got := *seen
	if len(got) != 2 || !strings.Contains(got[0].auth, "/us-east-1/s3/") || !strings.Contains(got[1].auth, "/eu-west-1/s3/") {
		t.Fatalf("requests: %+v", got)
	}
}

func TestSDKFollowsA400WithARegionHeader(t *testing.T) {
	calls := 0
	sdk, _ := sdkAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("X-Amz-Bucket-Region", "eu-west-1")
			s3Error(w, 400, "AuthorizationHeaderMalformed")
			return
		}
		w.Header().Set("ETag", `"ok"`)
	})
	if _, err := sdk.Put(ctx, "k", "x", Condition{}); err != nil || calls != 2 {
		t.Fatalf("calls %d err %v", calls, err)
	}
}
