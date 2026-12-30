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

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

const (
	serverCreate = "POST servers/"
	serverGet    = "GET servers/server/"
	serverPut    = "PUT servers/server/"
	serverStop   = "POST servers/server/action/?do=stop"
	serverStart  = "POST servers/server/action/?do=start"
	serverDelete = "DELETE servers/server/"
)

// serverAPI is one in-memory server. It records every change request.
type serverAPI struct {
	t         *testing.T
	token     string
	server    map[string]any
	fail      map[string]int
	ignoreCPU bool
	onPut     func()
	changes   []string
	created   map[string]any
	put       map[string]any
}

func (a *serverAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	if a.token != "" && req.Header.Get("Authorization") != "Bearer "+a.token {
		a.t.Error("missing bearer authorization")
	}
	reply := func(code int, value any) (*http.Response, error) {
		body, _ := json.Marshal(value)
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body))), Request: req}, nil
	}
	route := req.Method + " " + strings.TrimPrefix(req.URL.RequestURI(), "/api/2.0/")
	if req.Method != http.MethodGet {
		a.changes = append(a.changes, route)
	}
	if route == serverPut {
		a.put = nil
		_ = json.NewDecoder(req.Body).Decode(&a.put)
		if a.onPut != nil {
			a.onPut()
		}
	}
	if code, ok := a.fail[route]; ok {
		return reply(code, []any{"PRIVATE"})
	}
	if route == serverCreate {
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		a.created = body["objects"].([]any)[0].(map[string]any)
		a.server = map[string]any{"uuid": "server", "resource_uri": "uri", "status": "stopped", "smp": 1}
		for key, value := range a.created {
			a.server[key] = value
		}
		return reply(http.StatusCreated, map[string]any{"objects": []any{a.server}})
	}
	if a.server == nil {
		return reply(http.StatusNotFound, []any{})
	}
	switch route {
	case serverGet:
		return reply(http.StatusOK, a.server)
	case serverPut:
		for key, value := range a.put {
			if key != "cpu" || !a.ignoreCPU {
				a.server[key] = value
			}
		}
		return reply(http.StatusOK, a.server)
	case serverStop, serverStart:
		action, status := "stop", "stopped"
		if route == serverStart {
			action, status = "start", "running"
		}
		a.server["status"] = status
		return reply(http.StatusAccepted, map[string]any{"action": action, "result": "success", "uuid": "operation"})
	case serverDelete:
		a.server = nil
		return reply(http.StatusNoContent, nil)
	}
	a.t.Errorf("unexpected request %s", route)
	return reply(http.StatusInternalServerError, []any{})
}

func uuids(values ...string) []any {
	list := make([]any, len(values))
	for i, value := range values {
		list[i] = map[string]any{"uuid": value}
	}
	return list
}

func newServerAPI(t *testing.T) *serverAPI {
	return &serverAPI{t: t, server: map[string]any{
		"uuid": "server", "name": "name", "cpu": 2000, "mem": 1 << 30, "smp": 1, "status": "running", "vnc_password": "PRIVATE", "resource_uri": "uri",
		"meta": map[string]any{"role": "web", "ssh_public_key": "key text"}, "tags": uuids("tag"), "pubkeys": uuids("key"),
		"epcs":   []any{map[string]any{"size": 4096}},
		"drives": []any{map[string]any{"boot_order": 1, "dev_channel": "0:1", "device": "virtio", "drive": map[string]any{"uuid": "drive"}}},
		"nics": []any{
			map[string]any{"mac": "22:00", "model": "virtio", "ip_v4_conf": map[string]any{"conf": "dhcp"}},
			map[string]any{"mac": "22:01", "model": "virtio", "vlan": map[string]any{"uuid": "vlan"}},
		},
		"runtime": map[string]any{"nics": []any{
			map[string]any{"interface_type": "private"},
			map[string]any{"interface_type": "public", "ip_v4": map[string]any{"uuid": "192.0.2.1"}},
		}},
	}}
}

func (a *serverAPI) resource() (*serverResource, schema.Schema) {
	var out resource.SchemaResponse
	r := &serverResource{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &out)
	mode := authBasic
	if a.token != "" {
		mode = authToken
	}
	var configured resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: &ProviderClients{Auth: mode, Native: n28Client(a.t, a, a.token)}}, &configured)
	if configured.Diagnostics.HasError() {
		a.t.Fatal(configured.Diagnostics)
	}
	return r, out.Schema
}

func serverDrives(drives ...string) types.List {
	values := make([]attr.Value, len(drives))
	for i, uuid := range drives {
		values[i] = types.ObjectValueMust(serverDriveType.AttrTypes, map[string]attr.Value{"device": types.StringValue("virtio"), "uuid": types.StringValue(uuid)})
	}
	return types.ListValueMust(serverDriveType, values)
}

// serverCards takes type, address and VLAN for each card. An empty string means no value.
func serverCards(cards ...[3]string) types.List {
	values := make([]attr.Value, len(cards))
	for i, card := range cards {
		values[i] = types.ObjectValueMust(serverNetworkType.AttrTypes, map[string]attr.Value{
			"type": optionalString(card[0]), "ipv4_address": optionalString(card[1]), "vlan_uuid": optionalString(card[2]),
		})
	}
	return types.ListValueMust(serverNetworkType, values)
}

func serverMeta(role string) types.Map {
	return types.MapValueMust(types.StringType, map[string]attr.Value{"role": types.StringValue(role)})
}

// serverModel is the plan for a new server with only the required settings.
func serverModel() serverResourceModel {
	return serverResourceModel{
		CPU: types.Int64Value(2000), Memory: types.Int64Value(1 << 30), Name: types.StringValue("name"), VNCPassword: types.StringValue("PRIVATE"),
		Drives: serverDrives(), EnclavePageCaches: types.ListUnknown(types.Int64Type), ID: types.StringUnknown(), IPv4Address: types.StringUnknown(),
		Meta: types.MapUnknown(types.StringType), Networks: types.ListUnknown(serverNetworkType), ResourceURI: types.StringUnknown(),
		SMP: types.Int64Unknown(), SSHKeys: types.SetUnknown(types.StringType), Tags: types.SetUnknown(types.StringType),
		Timeouts: timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{"create": types.StringType, "update": types.StringType})},
	}
}

func serverState(t *testing.T, s schema.Schema, m serverResourceModel) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: s}
	if d := state.Set(context.Background(), &m); d.HasError() {
		t.Fatal(d)
	}
	return state
}

func readServer(t *testing.T, state tfsdk.State) serverResourceModel {
	t.Helper()
	var m serverResourceModel
	if d := state.Get(context.Background(), &m); d.HasError() {
		t.Fatal(d)
	}
	return m
}

// currentServer refreshes state in which the drive is managed.
func currentServer(t *testing.T, r *serverResource, s schema.Schema) tfsdk.State {
	t.Helper()
	m := serverModel()
	m.ID, m.Drives = types.StringValue("server"), serverDrives("drive")
	out := resource.ReadResponse{State: serverState(t, s, m)}
	r.Read(context.Background(), resource.ReadRequest{State: out.State}, &out)
	if out.Diagnostics.HasError() || !out.State.Raw.IsFullyKnown() {
		t.Fatal(out.Diagnostics, out.State.Raw)
	}
	return out.State
}

func TestOfflineServerResourceCreate(t *testing.T) {
	for _, token := range []string{"", "fixture-token"} {
		api := &serverAPI{t: t, token: token}
		r, s := api.resource()
		m := serverModel()
		m.FirmwareType = types.StringValue("uefi")
		m.Drives, m.Tags, m.SSHKeys, m.Meta = serverDrives("boot", "data"), driveTags("tag"), driveTags("key"), serverMeta("web")
		out := resource.CreateResponse{State: tfsdk.State{Schema: s}}
		r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: serverState(t, s, m).Raw}}, &out)
		if out.Diagnostics.HasError() {
			t.Fatal(out.Diagnostics)
		}
		if want := []string{serverCreate, serverPut, serverStart}; !reflect.DeepEqual(api.changes, want) {
			t.Fatal(api.changes)
		}
		nics := []any{map[string]any{"model": "virtio", "ip_v4_conf": map[string]any{"conf": "dhcp"}}}
		if api.created["firmware_type"] != "uefi" || !reflect.DeepEqual(api.created["nics"], nics) || !reflect.DeepEqual(api.created["tags"], uuids("tag")) ||
			!reflect.DeepEqual(api.created["meta"], map[string]any{"role": "web"}) || api.created["pubkeys"].([]any)[0].(map[string]any)["uuid"] != "key" {
			t.Fatal(api.created)
		}
		drives := []any{
			map[string]any{"boot_order": float64(1), "dev_channel": "0:1", "device": "virtio", "drive": map[string]any{"uuid": "boot"}},
			map[string]any{"boot_order": float64(2), "dev_channel": "0:2", "device": "virtio", "drive": map[string]any{"uuid": "data"}},
		}
		if !reflect.DeepEqual(api.put["drives"], drives) || !reflect.DeepEqual(api.put["tags"], uuids("tag")) {
			t.Fatal(api.put)
		}
		got := readServer(t, out.State)
		if !out.State.Raw.IsFullyKnown() || got.ID.ValueString() != "server" || !got.Drives.Equal(m.Drives) || !got.Networks.Equal(serverCards([3]string{"dhcp"})) {
			t.Fatalf("%+v", got)
		}
	}
}

// A server that exists must stay in state even when a later step fails.
func TestOfflineServerResourceCreateFailures(t *testing.T) {
	for route, changes := range map[string][]string{
		serverCreate: {serverCreate},
		serverPut:    {serverCreate, serverPut},
		serverStart:  {serverCreate, serverPut, serverStart},
		serverGet:    {serverCreate, serverPut, serverStart},
	} {
		api := &serverAPI{t: t, fail: map[string]int{route: http.StatusForbidden}}
		r, s := api.resource()
		m := serverModel()
		m.Drives = serverDrives("boot")
		out := resource.CreateResponse{State: tfsdk.State{Schema: s}}
		r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: serverState(t, s, m).Raw}}, &out)
		if !out.Diagnostics.HasError() || strings.Contains(fmt.Sprint(out.Diagnostics), "PRIVATE") || !reflect.DeepEqual(api.changes, changes) {
			t.Fatal(route, out.Diagnostics, api.changes)
		}
		if route == serverCreate {
			if !out.State.Raw.IsNull() {
				t.Fatal("state for a server that was not created")
			}
		} else if got := readServer(t, out.State); got.ID.ValueString() != "server" || !out.State.Raw.IsFullyKnown() || len(got.Drives.Elements()) != 0 {
			t.Fatalf("%s: %+v", route, got)
		}
	}
}

func TestOfflineServerResourceUpdate(t *testing.T) {
	restart := []string{serverStop, serverPut, serverStart}
	cpu := func(m *serverResourceModel) { m.CPU = types.Int64Value(3000) }
	dhcp := map[string]any{"mac": "22:00", "model": "virtio", "ip_v4_conf": map[string]any{"conf": "dhcp"}}
	vlan := map[string]any{"mac": "22:01", "model": "virtio", "vlan": map[string]any{"uuid": "vlan"}}
	for _, tc := range []struct {
		name    string
		plan    func(*serverResourceModel)
		api     func(*serverAPI, context.CancelFunc)
		changes []string
		sent    map[string]any // optional fields expected in the request
		fails   bool
		after   string // power state afterwards; running by default
	}{
		{name: "nothing changed"},
		{name: "explicit UEFI", plan: func(m *serverResourceModel) { m.FirmwareType = types.StringValue("uefi") }, changes: restart, sent: map[string]any{"firmware_type": "uefi"}},
		{name: "rename preserves unmanaged tags", plan: func(m *serverResourceModel) { m.Name = types.StringValue("new") }, changes: []string{serverPut}, sent: map[string]any{"tags": uuids("tag")}},
		{name: "metadata keeps the managed key", plan: func(m *serverResourceModel) { m.Meta = serverMeta("db") }, changes: []string{serverPut},
			sent: map[string]any{"meta": map[string]any{"role": "db", "ssh_public_key": "key text"}, "tags": uuids("tag")}},
		{name: "clear tags", plan: func(m *serverResourceModel) { m.Tags = driveTags() }, changes: []string{serverPut}, sent: map[string]any{"tags": []any{}}},
		{name: "cpu", plan: cpu, changes: restart},
		{name: "ssh keys", plan: func(m *serverResourceModel) { m.SSHKeys = driveTags("other") }, changes: restart, sent: map[string]any{"pubkeys": uuids("other")}},
		{name: "clear ssh keys", plan: func(m *serverResourceModel) { m.SSHKeys = driveTags() }, changes: restart, sent: map[string]any{"pubkeys": []any{}}},
		{name: "clear enclaves", plan: func(m *serverResourceModel) {
			m.EnclavePageCaches = types.ListValueMust(types.Int64Type, []attr.Value{})
		},
			changes: restart, sent: map[string]any{"epcs": []any{}}},
		{name: "detach drive", plan: func(m *serverResourceModel) { m.Drives = serverDrives() }, changes: restart, sent: map[string]any{"drives": []any{}}},
		{name: "remove first card", plan: func(m *serverResourceModel) { m.Networks = serverCards([3]string{"", "", "vlan"}) }, changes: restart,
			sent: map[string]any{"nics": []any{vlan}}},
		{name: "add card in front", plan: func(m *serverResourceModel) {
			m.Networks = serverCards([3]string{"", "", "new"}, [3]string{"dhcp"}, [3]string{"", "", "vlan"})
		}, changes: restart, sent: map[string]any{"nics": []any{map[string]any{"vlan": map[string]any{"uuid": "new"}}, dhcp, vlan}}},
		{name: "change card in place", plan: func(m *serverResourceModel) {
			m.Networks = serverCards([3]string{"static", "192.0.2.9"}, [3]string{"", "", "vlan"})
		}, changes: restart, sent: map[string]any{"nics": []any{
			map[string]any{"mac": "22:00", "model": "virtio", "ip_v4_conf": map[string]any{"conf": "static", "ip": map[string]any{"uuid": "192.0.2.9"}}}, vlan}}},
		{name: "stopped server stays stopped", plan: cpu, api: func(a *serverAPI, _ context.CancelFunc) { a.server["status"] = "stopped" },
			changes: []string{serverPut}, after: "stopped"},
		{name: "refused edit starts it again", plan: cpu, api: func(a *serverAPI, _ context.CancelFunc) { a.fail = map[string]int{serverPut: 409} }, changes: restart, fails: true},
		{name: "cancelled edit starts it again", plan: cpu, api: func(a *serverAPI, cancel context.CancelFunc) { a.onPut = cancel }, changes: restart, fails: true},
		{name: "ignored edit is an error", plan: cpu, api: func(a *serverAPI, _ context.CancelFunc) { a.ignoreCPU = true }, changes: restart, fails: true},
		{name: "refused stop sends nothing else", plan: cpu, api: func(a *serverAPI, _ context.CancelFunc) { a.fail = map[string]int{serverStop: 500} },
			changes: []string{serverStop}, fails: true},
		{name: "refused start is an error", plan: cpu, api: func(a *serverAPI, _ context.CancelFunc) { a.fail = map[string]int{serverStart: 500} },
			changes: restart, fails: true, after: "stopped"},
		{name: "unreadable server", plan: cpu, api: func(a *serverAPI, _ context.CancelFunc) { a.fail = map[string]int{serverGet: 500} }, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			api := newServerAPI(t)
			r, s := api.resource()
			state := currentServer(t, r, s)
			if tc.api != nil {
				tc.api(api, cancel)
			}
			m := readServer(t, state)
			m.IPv4Address = types.StringUnknown()
			if tc.plan != nil {
				tc.plan(&m)
			}
			out := resource.UpdateResponse{State: state}
			r.Update(ctx, resource.UpdateRequest{State: state, Plan: tfsdk.Plan{Schema: s, Raw: serverState(t, s, m).Raw}}, &out)
			if out.Diagnostics.HasError() != tc.fails || strings.Contains(fmt.Sprint(out.Diagnostics), "PRIVATE") {
				t.Fatal(out.Diagnostics)
			}
			if !reflect.DeepEqual(api.changes, tc.changes) {
				t.Fatalf("changes %q", api.changes)
			}
			after := tc.after
			if after == "" {
				after = "running"
			}
			if api.server["status"] != after {
				t.Fatal("power state", api.server["status"])
			}
			if api.put != nil {
				wantSent := tc.sent
				if wantSent == nil {
					wantSent = map[string]any{}
				}
				if _, changed := wantSent["tags"]; !changed {
					wantSent = map[string]any{"tags": uuids("tag")}
					for k, v := range tc.sent {
						wantSent[k] = v
					}
				}
				for _, key := range []string{"tags", "meta", "nics", "pubkeys", "epcs", "drives", "firmware_type"} {
					if !reflect.DeepEqual(api.put[key], wantSent[key]) {
						t.Fatalf("%s sent %#v", key, api.put[key])
					}
				}
			}
			got := readServer(t, out.State)
			if !out.State.Raw.IsFullyKnown() {
				t.Fatal("unknown values in state", out.State.Raw)
			}
			if tc.name != "refused start is an error" && tc.fails && got.CPU.ValueInt64() != 2000 {
				t.Fatalf("failed change recorded: %+v", got)
			}
			if !tc.fails {
				m.IPv4Address = got.IPv4Address
				if !reflect.DeepEqual(got, m) {
					t.Fatalf("state %+v\nplan %+v", got, m)
				}
			}
		})
	}
}

func TestOfflineServerResourceRead(t *testing.T) {
	api := newServerAPI(t)
	r, s := api.resource()
	got := readServer(t, currentServer(t, r, s))
	if got.IPv4Address.ValueString() != "192.0.2.1" || !got.Meta.Equal(serverMeta("web")) || !got.Networks.Equal(serverCards([3]string{"dhcp"}, [3]string{"", "", "vlan"})) ||
		!got.SSHKeys.Equal(driveTags("key")) || !got.Tags.Equal(driveTags("tag")) || !got.Drives.Equal(serverDrives("drive")) {
		t.Fatalf("%+v", got)
	}
	// Drives attached elsewhere are not adopted by a server without drive blocks.
	got.Drives = serverDrives()
	state := serverState(t, s, got)
	out := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &out)
	if out.Diagnostics.HasError() || len(readServer(t, out.State).Drives.Elements()) != 0 {
		t.Fatal(out.Diagnostics, out.State.Raw)
	}
	for _, code := range []int{401, 403, 429, 500, 0, -1} {
		api.fail = map[string]int{serverGet: code}
		ctx, cancel := context.WithCancel(context.Background())
		if code <= 0 {
			api.fail = nil
			if code == 0 {
				api.server["meta"] = map[string]any{"PRIVATE": 7}
			} else {
				cancel()
			}
		}
		out := resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, &out)
		cancel()
		if !out.Diagnostics.HasError() || !out.State.Raw.Equal(state.Raw) || strings.Contains(fmt.Sprint(out.Diagnostics), "PRIVATE") {
			t.Fatal(code, out.Diagnostics)
		}
	}
	api.server = nil
	out = resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &out)
	if out.Diagnostics.HasError() || !out.State.Raw.IsNull() {
		t.Fatal("missing server kept in state", out.Diagnostics)
	}
}

func TestOfflineServerResourceDelete(t *testing.T) {
	for _, tc := range []struct {
		name    string
		api     func(*serverAPI)
		changes []string
		fails   bool
	}{
		{"running", func(*serverAPI) {}, []string{serverStop, serverDelete}, false},
		{"stopped", func(a *serverAPI) { a.server["status"] = "stopped" }, []string{serverDelete}, false},
		{"already gone", func(a *serverAPI) { a.server = nil }, []string{serverDelete}, false},
		{"stop refused", func(a *serverAPI) { a.fail = map[string]int{serverStop: 500} }, []string{serverStop}, true},
		{"delete refused", func(a *serverAPI) { a.fail = map[string]int{serverDelete: 409} }, []string{serverStop, serverDelete}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := newServerAPI(t)
			r, s := api.resource()
			state := currentServer(t, r, s)
			tc.api(api)
			out := resource.DeleteResponse{State: state}
			r.Delete(context.Background(), resource.DeleteRequest{State: state}, &out)
			if out.Diagnostics.HasError() != tc.fails || !reflect.DeepEqual(api.changes, tc.changes) {
				t.Fatal(out.Diagnostics, api.changes)
			}
		})
	}
}

func TestOfflineServerResourceValidate(t *testing.T) {
	r, s := newServerAPI(t).resource()
	for _, tc := range []struct {
		name  string
		plan  func(*serverResourceModel)
		fails bool
	}{
		{"minimal", func(*serverResourceModel) {}, false},
		{"enough cpu", func(m *serverResourceModel) { m.SMP = types.Int64Value(2) }, false},
		{"too many cores", func(m *serverResourceModel) { m.SMP = types.Int64Value(5) }, true},
		{"cards", func(m *serverResourceModel) {
			m.Networks = serverCards([3]string{"dhcp"}, [3]string{"static", "192.0.2.9"}, [3]string{"", "", "vlan"})
		}, false},
		{"type and vlan", func(m *serverResourceModel) { m.Networks = serverCards([3]string{"dhcp", "", "vlan"}) }, true},
		{"empty card", func(m *serverResourceModel) { m.Networks = serverCards([3]string{}) }, true},
		{"static without address", func(m *serverResourceModel) { m.Networks = serverCards([3]string{"static"}) }, true},
		{"unknown type", func(m *serverResourceModel) { m.Networks = serverCards([3]string{"manual"}) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := serverModel()
			tc.plan(&m)
			var out resource.ValidateConfigResponse
			r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: serverState(t, s, m).Raw}}, &out)
			if out.Diagnostics.HasError() != tc.fails {
				t.Fatal(out.Diagnostics)
			}
		})
	}
}

func TestOfflineServerResourcePlan(t *testing.T) {
	r, s := newServerAPI(t).resource()
	state := currentServer(t, r, s)
	for _, restart := range []bool{false, true} {
		m := readServer(t, state)
		m.IPv4Address = types.StringUnknown()
		// Earlier provider versions stored empty strings for missing network values.
		empty := types.StringValue("")
		m.Networks = types.ListValueMust(serverNetworkType, []attr.Value{
			types.ObjectValueMust(serverNetworkType.AttrTypes, map[string]attr.Value{"type": types.StringValue("dhcp"), "ipv4_address": empty, "vlan_uuid": empty}),
			types.ObjectValueMust(serverNetworkType.AttrTypes, map[string]attr.Value{"type": empty, "ipv4_address": empty, "vlan_uuid": types.StringValue("vlan")}),
		})
		if restart {
			m.CPU = types.Int64Value(3000)
		}
		planned := tfsdk.Plan{Schema: s, Raw: serverState(t, s, m).Raw}
		out := resource.ModifyPlanResponse{Plan: planned}
		r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{State: state, Plan: planned}, &out)
		if out.Diagnostics.HasError() || out.Plan.Raw.Equal(state.Raw) == restart || out.Plan.Raw.IsFullyKnown() == restart {
			t.Fatal(restart, out.Diagnostics, out.Plan.Raw)
		}
	}
}

func TestOfflineServerResourceUnconfigured(t *testing.T) {
	ctx := context.Background()
	r := &serverResource{}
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

// State written by earlier provider versions must load without an upgrade step.
func TestOfflineServerResourceReadsEarlierState(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(New("offline")())()
	if err != nil {
		t.Fatal(err)
	}
	state := `{"cpu":2000,"drive":[{"device":"virtio","uuid":"drive"}],"enclave_page_caches":null,"id":"server","ipv4_address":"192.0.2.1","memory":1073741824,"meta":{"role":"web"},"name":"name","network":[{"ipv4_address":"","type":"dhcp","vlan_uuid":""}],"resource_uri":"uri","smp":1,"ssh_keys":["key"],"tags":[],"timeouts":null,"vnc_password":"fixture"}`
	out, err := server.UpgradeResourceState(context.Background(), &tfprotov6.UpgradeResourceStateRequest{TypeName: "cloudsigma_server", Version: 0, RawState: &tfprotov6.RawState{JSON: []byte(state)}})
	if err != nil || len(out.Diagnostics) != 0 || out.UpgradedState == nil {
		t.Fatal(err, out)
	}
}
