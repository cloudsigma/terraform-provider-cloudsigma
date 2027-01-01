package cloudsigmaapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestVirtualRouterSafeProjectionAndRoute(t *testing.T) {
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	http.DefaultClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/2.0/virtual_routers/router-1/" || r.Method != "GET" {
			t.Fatalf("request %s %s", r.Method, r.URL.RequestURI())
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"uuid":"router-1","name":"edge","status":"running","state":"ready","configuration":{"password":"not-state"}}`))}, nil
	})}
	c, err := NewToken("zrh", "fixture-token", "test")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.VirtualRouter(context.Background(), "router-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "router-1" || got.Name != "edge" || got.Status != "running" || got.State != "ready" {
		t.Fatalf("projection=%+v", got)
	}
}
func TestVirtualRouterRejectsBadIDAndResponse(t *testing.T) {
	c, _ := NewToken("zrh", "fixture-token", "test")
	for _, id := range []string{"", "../x", "x/y", "x?foo", "."} {
		if _, err := c.VirtualRouter(context.Background(), id); err == nil {
			t.Fatalf("accepted ID %q", id)
		}
	}
	for _, body := range []string{`[]`, `{}`, `{"uuid":3}`, `{"uuid":null}`, `{"name":null,"uuid":"x"}`, `{"uuid":"x"} trailing`, `{"id":"a","uuid":"b"}`} {
		if _, err := decodeVirtualRouter([]byte(body)); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestVirtualRouterRejectsIdentityMismatch(t *testing.T) {
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	http.DefaultClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"uuid":"other"}`))}, nil
	})}
	c, _ := NewToken("zrh", "fixture-token", "test")
	if _, err := c.VirtualRouter(context.Background(), "requested"); err == nil {
		t.Fatal("accepted mismatched response identity")
	}
}

func TestVirtualRouterSchemaAllowlist(t *testing.T) {
	got, err := decodeVirtualRouterSchema([]byte(`{"status":{"type":"string","readonly":true,"required":false,"help_text":"Status"},"configuration":{"type":"related","readonly":false,"required":true,"help_text":"secret config","default":{"password":"x"}},"password":{"type":"string","readonly":false,"required":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Fields) != 1 || got.Fields[0].Name != "status" || got.Fields[0].HelpText != "Status" {
		t.Fatalf("schema=%+v", got)
	}
	if _, err := decodeVirtualRouterSchema([]byte(`{"status":{"type":"string","readonly":true}}`)); err == nil {
		t.Fatal("accepted missing schema flags")
	}
}
