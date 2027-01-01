package provider

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

func TestOfflineRemoteSnapshotDataSourceRead(t *testing.T) {
	serveInMemory(t, func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.URL.RequestURI() != "/api/2.0/remotesnapshots/remote-1/" {
			t.Fatalf("request=%s %s", req.Method, req.URL.RequestURI())
		}
		if req.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Fatalf("auth=%q", req.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"uuid":"remote-1","drive":{"uuid":"drive-1"},"status":"available","timestamp":"2026-12-31 12:13:14.123456+00:00","allocated_size":null}`)
	})
	native, err := cloudsigmaapi.NewToken("zrh", "fixture-token", "fixture-agent")
	if err != nil {
		t.Fatal(err)
	}
	d := NewRemoteSnapshotDataSource()
	var configured datasource.ConfigureResponse
	d.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &ProviderClients{Auth: authToken, Native: native}}, &configured)
	if configured.Diagnostics.HasError() {
		t.Fatal(configured.Diagnostics)
	}
	var sr datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	out := datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema}}
	state := tfsdk.State{Schema: sr.Schema}
	if diags := state.Set(context.Background(), &remoteSnapshotDataSourceModel{ID: types.StringValue("remote-1")}); diags.HasError() {
		t.Fatal(diags)
	}
	cfg := tfsdk.Config{Schema: sr.Schema, Raw: state.Raw}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &out)
	if out.Diagnostics.HasError() {
		t.Fatal(out.Diagnostics)
	}
	var got remoteSnapshotDataSourceModel
	if diags := out.State.Get(context.Background(), &got); diags.HasError() {
		t.Fatal(diags)
	}
	if got.ID.ValueString() != "remote-1" || got.DriveID.ValueString() != "drive-1" || got.Status.ValueString() != "available" || !got.AllocatedSize.IsNull() {
		t.Fatalf("state=%+v", got)
	}
}

func TestOfflineRemoteSnapshotDataSourceReadErrorAndAuth(t *testing.T) {
	serveInMemory(t, func(w http.ResponseWriter, req *http.Request) { w.WriteHeader(http.StatusNotFound) })
	native, err := cloudsigmaapi.NewToken("zrh", "fixture-token", "fixture-agent")
	if err != nil {
		t.Fatal(err)
	}
	d := NewRemoteSnapshotDataSource().(*remoteSnapshotDataSource)
	var conf datasource.ConfigureResponse
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &ProviderClients{Auth: authMode(99), Native: native}}, &conf)
	if !conf.Diagnostics.HasError() {
		t.Fatal("expected invalid auth mode rejection")
	}
	d.clients = &ProviderClients{Auth: authToken, Native: native}
	var sr datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	state := tfsdk.State{Schema: sr.Schema}
	if diags := state.Set(context.Background(), &remoteSnapshotDataSourceModel{ID: types.StringValue("remote-1")}); diags.HasError() {
		t.Fatal(diags)
	}
	cfg := tfsdk.Config{Schema: sr.Schema, Raw: state.Raw}
	out := datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &out)
	if !out.Diagnostics.HasError() {
		t.Fatal("expected API error diagnostic")
	}
}
