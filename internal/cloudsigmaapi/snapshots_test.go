package cloudsigmaapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSnapshots(t *testing.T) {
	for _, body := range []string{`{"uuid":"response","drive":{"uuid":"drive","licenses":[{"name":"x"}]},"meta":{"n":9007199254740993},"tags":[],"unknown":true}`, `null`, `{}`, `{"drive":null}`, `{"drive":{}}`, `{"drive":[]}`, `{"allocated_size":"bad"}`, `{"tags":{}}`, `{"owner":[]}`, `{"name":null}`, ``} {
		t.Run(body, func(t *testing.T) {
			calls := 0
			rt := func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.Path != "/api/2.0/snapshots/fixture/" || r.URL.RawQuery != "" {
					t.Fatal(r.URL)
				}
				if r.Body != nil {
					b, _ := io.ReadAll(r.Body)
					if len(b) != 0 {
						t.Fatal("body")
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
			c := reviewNativeNew(rt)
			got, e := c.Snapshot(context.Background(), "fixture")
			if calls != 1 {
				t.Fatal(calls)
			}
			if e == nil && len(got.Tags) != 0 {
				t.Fatal(got.Tags)
			}
			expectProjection(t, body, got, e, "tags")
		})
	}
}
func TestSnapshotHTTP(t *testing.T) {
	for _, code := range []int{201, 204, 301, 302, 303, 307, 308, 401, 403, 404, 500} {
		b := &trackedBody{Reader: strings.NewReader("PRIVATE")}
		calls := 0
		c := reviewNativeNew(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: code, Body: b}, nil
		})
		v, e := c.Snapshot(context.Background(), "fixture")
		if v != nil || e == nil || strings.Contains(e.Error(), "PRIVATE") || !b.closed || calls != 1 {
			t.Fatal(v, e, calls)
		}
	}
}
func TestSnapshotInvalidID(t *testing.T) {
	for _, id := range []string{"", "../x", "a/b", "a?b", "a#b", "a%2fb", "a\n"} {
		c := reviewNativeNew(func(*http.Request) (*http.Response, error) { t.Fatal("dispatch"); return nil, nil })
		if _, e := c.Snapshot(context.Background(), id); e == nil {
			t.Fatal(id)
		}
	}
}

func snapshotReadError(t *testing.T) {
	b := &trackedBody{Reader: reviewFailReader{}}
	c := reviewNativeNew(func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: 200, Body: b}, nil })
	_, e := c.Snapshot(context.Background(), "fixture")
	if e == nil || e.Error() != "transport status=200" || !b.closed {
		t.Fatalf("%v close=%v", e, b.closed)
	}
}
func snapshotEarlierDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	want, _ := ctx.Deadline()
	c := reviewNativeNew(func(r *http.Request) (*http.Response, error) {
		got, _ := r.Context().Deadline()
		if !got.Equal(want) {
			t.Fatal("deadline extended")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	if _, e := c.Snapshot(ctx, "fixture"); e != nil {
		t.Fatal(e)
	}
}

func snapshotLateCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := &trackedBody{Reader: &reviewCancelReader{cancel: cancel}}
	c := reviewNativeNew(func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: 200, Body: b}, nil })
	p, e := c.Snapshot(ctx, "fixture")
	if p != nil || e == nil || e.Error() != "cancelled status=200" || !b.closed {
		t.Fatalf("accepted profile after cancellation: %+v error=%v closed=%v", p, e, b.closed)
	}
}

func snapshotDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	b := &trackedBody{Reader: &reviewCancelReader{cancel: func() { <-ctx.Done() }}}
	c := reviewNativeNew(func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: 200, Body: b}, nil })
	profile, err := c.Snapshot(ctx, "fixture")
	if profile != nil || err == nil || err.Error() != "timeout status=200" || !b.closed {
		t.Fatalf("deadline: %v %v closed=%v", profile, err, b.closed)
	}
}

func TestSnapshotBoundaries(t *testing.T) {
	t.Run("body-read", snapshotReadError)
	t.Run("earlier-deadline", snapshotEarlierDeadline)
	t.Run("late-cancel", snapshotLateCancel)
	t.Run("deadline", snapshotDeadline)
	for _, body := range []string{strings.Repeat(" ", responseLimit+1), `{"objects":[]}`} {
		c := reviewNativeNew(func(r *http.Request) (*http.Response, error) {
			deadline, ok := r.Context().Deadline()
			if !ok || time.Until(deadline) > requestTimeout {
				t.Fatal("deadline")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Encoding": []string{"gzip"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		if _, err := c.Snapshot(context.Background(), "fixture"); err == nil {
			t.Fatal("encoding accepted")
		}
	}
	c := reviewNativeNew(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat(" ", responseLimit+1)))}, nil
	})
	if _, err := c.Snapshot(context.Background(), "fixture"); err == nil || !strings.Contains(err.Error(), "response_too_large") {
		t.Fatal(err)
	}
}
