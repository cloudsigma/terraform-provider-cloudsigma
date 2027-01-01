package provider

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

func TestOfflineNetworkMetaLifecycle(t *testing.T) {
	ctx := context.Background()
	calls := 0
	current := `{"uuid":"96537817-f4b6-496b-a861-e74192d3ccb0","meta":{"kept":"yes","name":"blue"},"tags":[]}`
	old := http.DefaultTransport
	tr := old.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	tr.DialTLSContext = func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			req, e := http.ReadRequest(bufio.NewReader(b))
			if e != nil {
				return
			}
			calls++
			status := http.StatusOK
			body := current
			if req.Method == http.MethodPut {
				b, _ := io.ReadAll(req.Body)
				payload := string(b)
				if !strings.Contains(payload, `"meta"`) || strings.Contains(payload, `"tags"`) {
					t.Errorf("unexpected payload %s", payload)
				}
				current = `{"uuid":"96537817-f4b6-496b-a861-e74192d3ccb0","meta":{"kept":"yes","name":"green"},"tags":[]}`
				body = current
			}
			_, _ = fmt.Fprintf(b, "HTTP/1.1 %d response\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", status, len(body), body)
		}()
		return a, nil
	}
	http.DefaultTransport = tr
	defer func() { http.DefaultTransport = old }()
	// New captures the custom DefaultTransport into its client.
	native, err := cloudsigmaapi.New("zrh", "fixture-user", "fixture-password", "test")
	if err != nil {
		t.Fatal(err)
	}
	r := &networkMetaResource{native: native, kind: "vlan"}
	schemaResp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	plan := networkMetaModel{ID: types.StringValue("96537817-f4b6-496b-a861-e74192d3ccb0"), Meta: map[string]types.String{"name": types.StringValue("blue")}}
	st := tfsdk.State{Schema: schemaResp.Schema}
	if d := st.Set(ctx, &plan); d.HasError() {
		t.Fatal(d)
	}
	before := calls
	create := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: st.Raw}}, &create)
	if create.Diagnostics.HasError() || calls != before+1 {
		t.Fatalf("create=%v calls=%d before=%d", create.Diagnostics, calls, before)
	}
	plan.Meta["name"] = types.StringValue("green")
	planned := tfsdk.State{Schema: schemaResp.Schema}
	if d := planned.Set(ctx, &plan); d.HasError() {
		t.Fatal(d)
	}
	before = calls
	update := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: planned.Raw}}, &update)
	if update.Diagnostics.HasError() || calls != before+2 {
		t.Fatalf("update=%v calls=%d before=%d", update.Diagnostics, calls, before)
	}
	before = calls
	r.Delete(ctx, resource.DeleteRequest{}, &resource.DeleteResponse{})
	if calls != before {
		t.Fatal("delete issued an API request")
	}
}
