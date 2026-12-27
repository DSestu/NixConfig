package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuardTailnet(t *testing.T) {
	h := guard(4780, func() tailnet { return tailnet{host: "box.tail.test:4780", login: "me@example.test"} }, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, c := range []struct {
		host, login string
		want        int
	}{
		{"box.tail.test:4780", "me@example.test", 200},
		{"BOX.tail.test:4780", "Me@Example.test", 200},
		{"box.tail.test:4780", "colleague@example.test", 403},
		{"box.tail.test:4780", "", 403}, // Funnel, or a tagged device
		{"box.tail.test", "me@example.test", 403},
		{"evil.test:4780", "me@example.test", 403},
		{"127.0.0.1:4780", "", 200},
		{"127.0.0.1:4780", "colleague@example.test", 403},
		{"127.0.0.1:4780", "forwarded", 403}, // Funnel, claiming to be local
	} {
		req := httptest.NewRequest("GET", "/api/state", nil)
		req.Host = c.host
		if c.login == "forwarded" {
			req.Header.Set("X-Forwarded-For", "100.1.1.1")
		} else if c.login != "" {
			req.Header.Set("Tailscale-User-Login", c.login)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%+v: %d", c, rec.Code)
		}
	}
}

func TestParseStatus(t *testing.T) {
	const user = `"User":{"7":{"LoginName":"me@example.test"},"8":{"LoginName":"tagged-devices"}}`
	got, err := parseStatus([]byte(`{"BackendState":"Running","Self":{"DNSName":"box.tail.test.","UserID":7},`+user+`}`), 4781)
	if err != nil || got != (tailnet{"box.tail.test:4781", "me@example.test", "https://box.tail.test:4781"}) {
		t.Errorf("%+v, %v", got, err)
	}
	for _, bad := range []string{
		`{"BackendState":"Stopped","Self":{"DNSName":"box.tail.test.","UserID":7},` + user + `}`,
		`{"BackendState":"Running","Self":{"DNSName":"box.tail.test.","UserID":8},` + user + `}`,
		`not json`,
	} {
		if got, err := parseStatus([]byte(bad), 4781); err == nil {
			t.Errorf("%s: %+v", bad, got)
		}
	}
}
