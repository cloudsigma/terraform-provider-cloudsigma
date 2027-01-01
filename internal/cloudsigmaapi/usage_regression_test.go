package cloudsigmaapi

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

func TestUsagePollTimeAPIFilterQuery(t *testing.T) {
	cases := []struct {
		name  string
		query UsageQuery
		want  map[string]string
	}{
		{"lower", UsageQuery{PollTimeGT: "2024-04-01"}, map[string]string{"poll_time__gt": "2024-04-01"}},
		{"upper", UsageQuery{PollTimeLT: "2024-04-02"}, map[string]string{"poll_time__lt": "2024-04-02"}},
		{"both and limit", UsageQuery{PollTimeGT: "2024-04-01", PollTimeLT: "2024-04-02", Limit: 1500}, map[string]string{"poll_time__gt": "2024-04-01", "poll_time__lt": "2024-04-02", "limit": "1500"}},
		{"absent", UsageQuery{}, map[string]string{}},
		{"limit only", UsageQuery{Limit: 1500}, map[string]string{"limit": "1500"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got url.Values
			client := remoteSnapshotClient(func(req *http.Request) (*http.Response, error) {
				got = req.URL.Query()
				return remoteSnapshotResponse(http.StatusOK, `{}`), nil
			})
			if _, err := client.Usage(context.Background(), tc.query); err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("query keys/values = %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got.Get(k) != v {
					t.Errorf("%s=%q, want %q (query %v)", k, got.Get(k), v, got)
				}
			}
		})
	}
}
