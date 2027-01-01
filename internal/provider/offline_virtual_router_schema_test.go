package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

func TestOfflineVirtualRouterSchemaDataSource(t *testing.T) {
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	http.DefaultClient = &http.Client{Transport: virtualRouterSchemaRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.RequestURI() != "/api/2.0/virtual_routers/schema/" {
			t.Fatalf("route=%s", req.URL.RequestURI())
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"status":{"type":"string","readonly":true,"required":false,"help_text":"Router state"},"uuid":{"type":"string","readonly":true,"required":true},"configuration":{"type":"related","readonly":false,"required":true,"default":{"password":"secret"}},"password":{"type":"string","readonly":false,"required":false}}`))}, nil
	})}
	native, err := cloudsigmaapi.NewToken("zrh", "fixture-token", "test")
	if err != nil {
		t.Fatal(err)
	}
	d := NewVirtualRouterSchemaDataSource()
	var cfg datasource.ConfigureResponse
	d.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &ProviderClients{Auth: authToken, Native: native}}, &cfg)
	if cfg.Diagnostics.HasError() {
		t.Fatal(cfg.Diagnostics)
	}
	var s datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &s)
	out := datasource.ReadResponse{State: tfsdk.State{Schema: s.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{}, &out)
	if out.Diagnostics.HasError() {
		t.Fatal(out.Diagnostics)
	}
	var got virtualRouterSchemaModel
	if diags := out.State.Get(context.Background(), &got); diags.HasError() {
		t.Fatal(diags)
	}
	if got.ID.ValueString() != "virtual-router-schema" || len(got.Fields) != 2 {
		t.Fatalf("state=%+v", got)
	}
}

type virtualRouterSchemaRoundTrip func(*http.Request) (*http.Response, error)

func (f virtualRouterSchemaRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
