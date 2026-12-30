package provider

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

func TestOfflineRemoteSnapshotNativeCreate(t *testing.T) {
	serveInMemory(t, func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || req.URL.Path != "/api/2.0/remotesnapshots/" {
			t.Fatalf("route %s %s", req.Method, req.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"objects":[{"uuid":"fixture","resource_uri":"/api/2.0/remotesnapshots/fixture/","location":"far","status":"creating"}]}`)
	})
	native, err := cloudsigmaapi.New("zrh", "fixture", "fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	r := &remoteSnapshotResource{native: native}
	ctx := context.Background()
	var s resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &s)
	plan := tfsdk.Plan{Schema: s.Schema}
	if d := plan.Set(ctx, &remoteSnapshotModel{Drive: types.StringValue("drive"), Location: types.StringValue("far")}); d.HasError() {
		t.Fatal(d)
	}
	out := resource.CreateResponse{State: tfsdk.State{Schema: s.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &out)
	if out.Diagnostics.HasError() {
		t.Fatal(out.Diagnostics)
	}
	var got remoteSnapshotModel
	if d := out.State.Get(ctx, &got); d.HasError() || got.ID.ValueString() != "fixture" {
		t.Fatalf("state=%v diags=%v", got, d)
	}
}
