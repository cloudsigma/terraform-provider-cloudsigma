package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

type selectionPageRT func(*http.Request) (*http.Response, error)

func (f selectionPageRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPageTwoLookupAndDirectUUID(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000002"
	const one = `{"name":"first","uuid":"00000000-0000-4000-8000-000000000001","resource_uri":"/api/2.0/tags/00000000-0000-4000-8000-000000000001/","resources":[]}`
	const two = `{"name":"wanted","uuid":"` + id + `","resource_uri":"/api/2.0/tags/` + id + `/","resources":[]}`
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	for _, direct := range []bool{false, true} {
		calls := 0
		http.DefaultClient = &http.Client{Transport: selectionPageRT(func(r *http.Request) (*http.Response, error) {
			calls++
			var body string
			switch r.URL.RequestURI() {
			case "/api/2.0/tags/":
				body = `{"meta":{"offset":0,"total_count":2,"limit":1,"next":"/api/2.0/tags/?offset=1&limit=1"},"objects":[` + one + `]}`
			case "/api/2.0/tags/?limit=100&offset=1":
				body = `{"meta":{"offset":1,"total_count":2,"limit":1,"next":null},"objects":[` + two + `]}`
			case "/api/2.0/tags/" + id + "/":
				body = two
			default:
				t.Fatal(r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		native, e := cloudsigmaapi.New("zrh", "fixture", "fixture", "")
		if e != nil {
			t.Fatal(e)
		}
		ctx := context.Background()
		d := &tagDataSource{clients: &ProviderClients{Auth: authBasic, Native: native}}
		var sr datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &sr)
		st := tfsdk.State{Schema: sr.Schema}
		q := tagDataSourceModel{Name: types.StringValue("wanted"), UUID: types.StringNull()}
		wantCalls := 2
		if direct {
			q.UUID = types.StringValue(id)
			wantCalls = 1
		}
		if x := st.Set(ctx, &q); x.HasError() {
			t.Fatal(x)
		}
		out := datasource.ReadResponse{State: st}
		d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: st.Raw}}, &out)
		var got tagDataSourceModel
		if x := out.State.Get(ctx, &got); x.HasError() || out.Diagnostics.HasError() || got.ID.ValueString() != id || calls != wantCalls {
			t.Fatal(calls, got, x, out.Diagnostics)
		}
	}
}
