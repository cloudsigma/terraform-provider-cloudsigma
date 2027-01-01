package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

func TestOfflineVirtualRouterItemDataSource(t *testing.T) {
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	http.DefaultClient = &http.Client{Transport: virtualRouterRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.RequestURI() != "/api/2.0/virtual_routers/router-1/" {
			t.Fatalf("route=%s", req.URL.RequestURI())
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"uuid":"router-1","name":"edge","status":"running","configuration":{"password":"not-state"}}`))}, nil
	})}
	native, err := cloudsigmaapi.NewToken("zrh", "fixture-token", "test")
	if err != nil {
		t.Fatal(err)
	}
	d := NewVirtualRouterDataSource()
	var cfg datasource.ConfigureResponse
	d.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &ProviderClients{Auth: authToken, Native: native}}, &cfg)
	if cfg.Diagnostics.HasError() {
		t.Fatal(cfg.Diagnostics)
	}
	var s datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &s)
	out := datasource.ReadResponse{State: tfsdk.State{Schema: s.Schema}}
	out.State.Raw = tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{"id": tftypes.String, "name": tftypes.String, "status": tftypes.String, "state": tftypes.String}}, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "router-1"), "name": tftypes.NewValue(tftypes.String, nil), "status": tftypes.NewValue(tftypes.String, nil), "state": tftypes.NewValue(tftypes.String, nil)})
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s.Schema, Raw: out.State.Raw}}, &out)
	if out.Diagnostics.HasError() {
		t.Fatal(out.Diagnostics)
	}
	var got virtualRouterDataSourceModel
	if diags := out.State.Get(context.Background(), &got); diags.HasError() {
		t.Fatal(diags)
	}
	if got.ID.ValueString() != "router-1" || got.Name.ValueString() != "edge" || got.Status.ValueString() != "running" {
		t.Fatalf("state=%+v", got)
	}
}

type virtualRouterRoundTrip func(*http.Request) (*http.Response, error)

func (f virtualRouterRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
