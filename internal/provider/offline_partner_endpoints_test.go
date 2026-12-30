package provider

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	fp "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Requests carry credentials, so they must go to the published host.
func TestOfflinePartnerEndpoints(t *testing.T) {
	ctx := context.Background()
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	for location, host := range map[string]string{
		"zrh": "zrh.cloudsigma.com", "WDC": "wdc.alpha3cloud.com", "cai": "cai.cloudadore.com", "gbe": "cloud.mascom.bw",
		"gbe2": "clouddr.mascom.bw", "mty": "mty.stratospherecloud.com", "pom": "kumulcloud.com.pg",
	} {
		var hosts []string
		http.DefaultClient = &http.Client{Transport: fixtureRT(func(r *http.Request) (*http.Response, error) {
			hosts = append(hosts, r.URL.Host)
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"uuid":"drive"}`)), Request: r}, nil
		})}
		p := New("fixture")()
		var schema fp.SchemaResponse
		p.Schema(ctx, fp.SchemaRequest{}, &schema)
		typ := schema.Schema.Type().TerraformType(ctx)
		attrs := map[string]tftypes.Value{}
		for name, attrType := range typ.(tftypes.Object).AttributeTypes {
			attrs[name] = tftypes.NewValue(attrType, nil)
		}
		for name, value := range map[string]string{"location": location, "username": "fixture", "password": "fixture", "token": ""} {
			attrs[name] = tftypes.NewValue(tftypes.String, value)
		}
		var out fp.ConfigureResponse
		p.Configure(ctx, fp.ConfigureRequest{Config: tfsdk.Config{Schema: schema.Schema, Raw: tftypes.NewValue(typ, attrs)}}, &out)
		if out.Diagnostics.HasError() {
			t.Fatal(out.Diagnostics)
		}
		clients := out.ResourceData.(*ProviderClients)
		if _, err := clients.Native.Drive(ctx, "drive"); err != nil {
			t.Fatal(err)
		}
		if want := []string{host}; !reflect.DeepEqual(hosts, want) {
			t.Errorf("location %s used %v, want %v", location, hosts, want)
		}
	}
}
