package cloudsigmaapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCompleteTagPages(t *testing.T) {
	const first = `{"objects":[{"uuid":"A"}],"meta":{"offset":0,"total_count":2,"limit":1,"next":"https://example.invalid/do-not-follow"}}`
	const second = `{"objects":[{"uuid":"B"}],"meta":{"offset":1,"total_count":2,"limit":1}}`
	for _, tc := range []struct {
		name, body string
		status     int
		pass       bool
	}{
		{"short-page", second, 200, true}, {"wrong-offset", strings.Replace(second, `"offset":1`, `"offset":100`, 1), 200, false}, {"changed-total", strings.Replace(second, `"total_count":2`, `"total_count":3`, 1), 200, false}, {"duplicate", strings.Replace(second, `"B"`, `"a"`, 1), 200, false}, {"empty", `{"objects":[],"meta":{"offset":1,"total_count":2}}`, 200, false}, {"no-meta", `{"objects":[{"uuid":"b"}]}`, 200, false}, {"no-total", `{"objects":[{"uuid":"b"}],"meta":{"offset":1}}`, 200, false}, {"overrun", `{"objects":[{"uuid":"b"},{"uuid":"c"}],"meta":{"offset":1,"total_count":2}}`, 200, false}, {"http-failure", `PRIVATE`, 503, false}, {"trailing", second + `{}`, 200, false}} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := reviewNativeNew(func(r *http.Request) (*http.Response, error) {
				calls++
				query := ""
				code := 200
				body := first
				if calls == 2 {
					query = "limit=100&offset=1"
					code = tc.status
					body = tc.body
				}
				if calls > 2 || r.URL.Host != "zrh.cloudsigma.com" || r.URL.Path != "/api/2.0/tags/" || r.Method != "GET" || r.URL.RawQuery != query {
					t.Fatalf("request %d %v", calls, r.URL)
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			v, e := c.AllTags(context.Background())
			if calls != 2 || tc.pass != (e == nil) || tc.pass && (len(v) != 2 || v[1].UUID != "B") || !tc.pass && (v != nil || strings.Contains(e.Error(), "PRIVATE")) {
				t.Fatal(calls, v, e)
			}
		})
	}
}
func TestTagPageBoundAndCancellation(t *testing.T) {
	calls := 0
	c := reviewNativeNew(func(r *http.Request) (*http.Response, error) {
		body := fmt.Sprintf(`{"objects":[{"uuid":"v%d"}],"meta":{"offset":%d,"total_count":1001}}`, calls, calls)
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if v, e := c.AllTags(ctx); e == nil || v != nil || calls != 0 {
		t.Fatal(calls, v, e)
	}
	if v, e := c.AllTags(context.Background()); e == nil || v != nil || calls != 1000 || e.Error() != "tag_page_limit" {
		t.Fatal(calls, len(v), e)
	}
}
