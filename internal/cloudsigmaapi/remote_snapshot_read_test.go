package cloudsigmaapi

import (
	"context"
	"net/http"
	"testing"
)

func TestReadRemoteSnapshotUsesExplicitRemoteRoute(t *testing.T) {
	c := remoteSnapshotClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/api/2.0/remotesnapshots/snapshot-a/" {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		if req.Header.Get("Authorization") == "" {
			t.Fatal("missing auth")
		}
		return remoteSnapshotResponse(http.StatusOK, `{"uuid":"snapshot-a","drive":{"uuid":"drive-a"},"location":"zrh","status":"available"}`), nil
	})
	got, err := c.ReadRemoteSnapshot(context.Background(), "snapshot-a")
	if err != nil {
		t.Fatal(err)
	}
	if got.UUID != "snapshot-a" || got.Drive == nil || got.Drive.UUID != "drive-a" || got.Location != "zrh" {
		t.Fatalf("unexpected snapshot: %#v", got)
	}
}

func TestReadRemoteSnapshotRejectsInvalidIDAndMalformedBody(t *testing.T) {
	c := remoteSnapshotClient(func(*http.Request) (*http.Response, error) { t.Fatal("invalid ID reached transport"); return nil, nil })
	if _, err := c.ReadRemoteSnapshot(context.Background(), "../bad"); err == nil {
		t.Fatal("expected invalid ID error")
	}
	c = remoteSnapshotClient(func(*http.Request) (*http.Response, error) {
		return remoteSnapshotResponse(http.StatusOK, `{"uuid":""}`), nil
	})
	if _, err := c.ReadRemoteSnapshot(context.Background(), "snapshot-a"); err == nil {
		t.Fatal("expected malformed object error")
	}
	c = remoteSnapshotClient(func(*http.Request) (*http.Response, error) {
		return remoteSnapshotResponse(http.StatusOK, `{"uuid":"snapshot-b"}`), nil
	})
	if _, err := c.ReadRemoteSnapshot(context.Background(), "snapshot-a"); err == nil {
		t.Fatal("expected response identity mismatch")
	}
}

func TestReadRemoteSnapshotOptionalFieldsAndTimestamp(t *testing.T) {
	for _, tc := range []struct {
		body    string
		wantErr bool
		sizeNil bool
	}{
		{`{"uuid":"snapshot-a","allocated_size":0,"timestamp":"2026-12-31 12:13:14.123456+00:00"}`, false, false},
		{`{"uuid":"snapshot-a","allocated_size":null}`, false, true},
		{`{"uuid":"snapshot-a","timestamp":"not-a-timestamp"}`, true, true},
	} {
		c := remoteSnapshotClient(func(*http.Request) (*http.Response, error) {
			return remoteSnapshotResponse(http.StatusOK, tc.body), nil
		})
		got, err := c.ReadRemoteSnapshot(context.Background(), "snapshot-a")
		if (err != nil) != tc.wantErr {
			t.Fatalf("body=%s err=%v", tc.body, err)
		}
		if err == nil && (got.AllocatedSize == nil) != tc.sizeNil {
			t.Fatalf("body=%s size=%v", tc.body, got.AllocatedSize)
		}
	}
}
