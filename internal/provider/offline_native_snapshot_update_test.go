package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A rename first reads current tags, then carries their UUIDs through the PUT.
func TestOfflineNativeSnapshotUpdate(t *testing.T) {
	const updated = `{"uuid":"prior","drive":{"uuid":"drive"},"name":"updated","status":"available","resource_uri":"uri","timestamp":"time","tags":[{"uuid":"tag"}]}`
	for _, mode := range []authMode{authBasic, authToken} {
		for _, tc := range []struct {
			name string
			code int
			body string
			ok   bool
		}{
			{"success", http.StatusOK, updated, true},
			{"accepted", http.StatusAccepted, updated, false},
			{"forbidden", http.StatusForbidden, `{}`, false},
			{"not found", http.StatusNotFound, `{}`, false},
			{"other identity", http.StatusOK, `{"uuid":"other","drive":{"uuid":"drive"}}`, false},
			{"mismatched pre-read drive", http.StatusOK, `{"uuid":"prior","drive":{"uuid":"other"}}`, false},
			{"mismatched pre-read snapshot", http.StatusOK, updated, false},
			{"missing drive", http.StatusOK, `{"uuid":"prior","name":"updated"}`, false},
			{"malformed", http.StatusOK, `{`, false},
		} {
			t.Run(fmt.Sprintf("auth%d/%s", mode, tc.name), func(t *testing.T) {
				ctx := context.Background()
				calls := 0
				var sent map[string]any
				token := ""
				if mode == authToken {
					token = "fixture-token"
				}
				native := n28Client(t, fixtureRT(func(req *http.Request) (*http.Response, error) {
					calls++
					if req.URL.Path != "/api/2.0/snapshots/prior/" {
						t.Fatalf("request=%s %s", req.Method, req.URL)
					}
					if req.Method == http.MethodGet {
						getBody := `{"uuid":"prior","drive":{"uuid":"drive"},"tags":[{"uuid":"tag","name":"private-label","resource_uri":"/api/2.0/tags/tag/","owner":{"uuid":"owner"}}]}`
						if tc.name == "mismatched pre-read drive" {
							getBody = `{"uuid":"prior","drive":{"uuid":"other"},"tags":[{"uuid":"tag"}]}`
						}
						if tc.name == "mismatched pre-read snapshot" {
							getBody = `{"uuid":"other","drive":{"uuid":"drive"},"tags":[{"uuid":"tag"}]}`
						}
						return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(getBody)), Request: req}, nil
					}
					if req.Method != http.MethodPut {
						t.Fatalf("request=%s", req.Method)
					}
					if token != "" && req.Header.Get("Authorization") != "Bearer "+token {
						t.Fatal("missing bearer authorization")
					}
					if err := json.NewDecoder(req.Body).Decode(&sent); err != nil {
						t.Fatal(err)
					}
					return &http.Response{StatusCode: tc.code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: req}, nil
				}), token)
				r := &snapshotResource{}
				var conf resource.ConfigureResponse
				r.Configure(ctx, resource.ConfigureRequest{ProviderData: &ProviderClients{Auth: mode, Native: native}}, &conf)
				if conf.Diagnostics.HasError() {
					t.Fatal(conf.Diagnostics)
				}
				var sc resource.SchemaResponse
				r.Schema(ctx, resource.SchemaRequest{}, &sc)
				model := snapshotResourceModel{ID: types.StringValue("prior"), UUID: types.StringValue("prior"), Drive: types.StringValue("drive"), Name: types.StringValue("old")}
				state := tfsdk.State{Schema: sc.Schema}
				if d := state.Set(ctx, &model); d.HasError() {
					t.Fatal(d)
				}
				model.Name = types.StringValue("updated")
				plan := tfsdk.Plan{Schema: sc.Schema}
				if d := plan.Set(ctx, &model); d.HasError() {
					t.Fatal(d)
				}
				out := resource.UpdateResponse{State: state}
				r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &out)
				want := map[string]any{"drive": map[string]any{"uuid": "drive"}, "name": "updated", "tags": []any{map[string]any{"uuid": "tag"}}}
				if strings.HasPrefix(tc.name, "mismatched pre-read ") {
					if calls != 1 || sent != nil {
						t.Fatalf("mismatched identity was not rejected before PUT: calls=%d payload=%#v", calls, sent)
					}
				} else if calls != 2 || !reflect.DeepEqual(sent, want) {
					t.Fatalf("calls=%d payload=%#v", calls, sent)
				}
				if out.Diagnostics.HasError() == tc.ok {
					t.Fatal(out.Diagnostics)
				}
				if !tc.ok {
					if !out.State.Raw.Equal(state.Raw) {
						t.Fatal("failed update changed state", out.State.Raw)
					}
					return
				}
				var got snapshotResourceModel
				if d := out.State.Get(ctx, &got); d.HasError() || got.ID.ValueString() != "prior" || got.Name.ValueString() != "updated" || got.Status.ValueString() != "available" {
					t.Fatalf("state=%+v diagnostics=%v", got, d)
				}
			})
		}
	}
}

// An unconfigured resource must report an error rather than dispatch or panic.
func TestOfflineSnapshotUnconfigured(t *testing.T) {
	ctx := context.Background()
	r := &snapshotResource{}
	var create resource.CreateResponse
	r.Create(ctx, resource.CreateRequest{}, &create)
	var read resource.ReadResponse
	r.Read(ctx, resource.ReadRequest{}, &read)
	var update resource.UpdateResponse
	r.Update(ctx, resource.UpdateRequest{}, &update)
	var remove resource.DeleteResponse
	r.Delete(ctx, resource.DeleteRequest{}, &remove)
	if !create.Diagnostics.HasError() || !read.Diagnostics.HasError() || !update.Diagnostics.HasError() || !remove.Diagnostics.HasError() {
		t.Fatal("unconfigured client accepted")
	}
}
