package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSharedRateLimitHTTPErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantRetry  string
	}{
		{name: "capacity", err: authRateLimitCapacityError{}, wantStatus: http.StatusServiceUnavailable, wantCode: "rate_limit_capacity", wantRetry: authRateLimitRetryAfter},
		{name: "storage", err: errors.New("sensitive database detail"), wantStatus: http.StatusServiceUnavailable, wantCode: "rate_limit_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			if !writeAuthRateLimitError(response, tc.err) {
				t.Fatal("error was not handled")
			}
			if response.Code != tc.wantStatus || response.Header().Get("Retry-After") != tc.wantRetry || !strings.Contains(response.Body.String(), tc.wantCode) || strings.Contains(response.Body.String(), "sensitive database detail") {
				t.Fatalf("status=%d retry=%q body=%q", response.Code, response.Header().Get("Retry-After"), response.Body.String())
			}
		})
	}
}
