package cloudsigmaapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestNetworkMetaPUTOnlySendsMetaAndChecksIdentity(t *testing.T) {
	for _, tc := range []struct{ kind, uuid, path, body string }{
		{"ip", "185.12.6.183", "/api/2.0/ips/185.12.6.183/", `{"uuid":"185.12.6.183","meta":{"old":"kept","name":"edge"}}`},
		{"vlan", "96537817-f4b6-496b-a861-e74192d3ccb0", "/api/2.0/vlans/96537817-f4b6-496b-a861-e74192d3ccb0/", `{"uuid":"96537817-f4b6-496b-a861-e74192d3ccb0","meta":{"old":"kept","name":"blue"}}`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			calls := 0
			c := remoteSnapshotClient(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodPut || req.URL.Path != tc.path {
					t.Fatalf("route %s %s", req.Method, req.URL.Path)
				}
				b, _ := io.ReadAll(req.Body)
				var got map[string]any
				if err := json.Unmarshal(b, &got); err != nil || len(got) != 1 {
					t.Fatalf("body %s err=%v", b, err)
				}
				meta := got["meta"].(map[string]any)
				if meta["old"] != "kept" || meta["name"] != "edge" && meta["name"] != "blue" {
					t.Fatalf("meta %v", meta)
				}
				return remoteSnapshotResponse(http.StatusOK, tc.body), nil
			})
			meta := map[string]interface{}{"old": "kept", "name": "edge"}
			var err error
			if tc.kind == "ip" {
				_, err = c.UpdateIPMeta(context.Background(), tc.uuid, meta)
			} else {
				_, err = c.UpdateVLANMeta(context.Background(), tc.uuid, meta)
			}
			if err != nil || calls != 1 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
		})
	}
}

func TestNetworkMetaPUTRejectsIdentityMismatch(t *testing.T) {
	c := remoteSnapshotClient(func(*http.Request) (*http.Response, error) {
		return remoteSnapshotResponse(http.StatusOK, `{"uuid":"other","meta":{}}`), nil
	})
	if _, err := c.UpdateIPMeta(context.Background(), "185.12.6.183", map[string]interface{}{}); err == nil {
		t.Fatal("expected mismatch rejection")
	}
	if _, err := c.UpdateVLANMeta(context.Background(), "96537817-f4b6-496b-a861-e74192d3ccb0", map[string]interface{}{}); err == nil {
		t.Fatal("expected mismatch rejection")
	}
}

func TestNetworkMetaIdentifiersAreStrict(t *testing.T) {
	calls := 0
	c := remoteSnapshotClient(func(*http.Request) (*http.Response, error) {
		calls++
		return remoteSnapshotResponse(http.StatusOK, `{"uuid":"x","meta":{}}`), nil
	})
	for _, id := range []string{"185.12.6.183/extra", "185.12.6.999", "2001:db8::1", "0185.12.6.183"} {
		if _, err := c.UpdateIPMeta(context.Background(), id, map[string]interface{}{}); err == nil {
			t.Fatalf("accepted invalid IP %q", id)
		}
	}
	for _, id := range []string{"vlan", "not-a-uuid", "11111111-1111-1111-1111-11111111111x"} {
		if _, err := c.UpdateVLANMeta(context.Background(), id, map[string]interface{}{}); err == nil {
			t.Fatalf("accepted invalid VLAN UUID %q", id)
		}
	}
	if calls != 0 {
		t.Fatalf("invalid identifiers reached transport %d times", calls)
	}
}
