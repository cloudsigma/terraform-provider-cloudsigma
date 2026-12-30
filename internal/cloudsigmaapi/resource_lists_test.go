package cloudsigmaapi

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestResourceLists(t *testing.T) {
	keypairs := func(c *Client) ([]string, error) {
		list, err := c.Keypairs(context.Background())
		var names []string
		for _, v := range list {
			names = append(names, v.UUID+"="+v.Name)
		}
		return names, err
	}
	snapshots := func(c *Client) ([]string, error) {
		list, err := c.Snapshots(context.Background())
		var names []string
		for _, v := range list {
			names = append(names, v.UUID+"="+v.Name)
		}
		return names, err
	}
	servers := func(c *Client) ([]string, error) {
		list, err := c.Servers(context.Background())
		var names []string
		for _, v := range list {
			names = append(names, v.UUID+"="+v.Name)
		}
		return names, err
	}
	for _, tc := range []struct {
		route string
		list  func(*Client) ([]string, error)
	}{{"/api/2.0/keypairs/?limit=0", keypairs}, {"/api/2.0/snapshots/detail/?limit=0", snapshots}, {"/api/2.0/servers/detail/?limit=0", servers}} {
		for _, response := range []struct {
			code int
			body string
			want []string
			ok   bool
		}{
			{200, `{"objects":[{"uuid":"a","name":"first"},{"uuid":"b","name":"second"}],"meta":{"total_count":2}}`, []string{"a=first", "b=second"}, true},
			{200, `{"objects":[]}`, nil, true},
			{200, `{"objects":{}}`, nil, false},
			{200, `{"objects":[{"name":7}]}`, nil, false},
			{200, ``, nil, false},
			{403, `{"objects":[]}`, nil, false},
			{500, `PRIVATE`, nil, false},
		} {
			calls := 0
			c := reviewNativeNew(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.route || r.Header.Get("Authorization") == "" {
					t.Fatal(r.Method, r.URL)
				}
				return &http.Response{StatusCode: response.code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response.body))}, nil
			})
			got, err := tc.list(c)
			if (err == nil) != response.ok || calls != 1 || !reflect.DeepEqual(got, response.want) {
				t.Fatal(tc.route, response.body, got, err, calls)
			}
			if err != nil && strings.Contains(err.Error(), "PRIVATE") {
				t.Fatal(err)
			}
		}
	}
}
