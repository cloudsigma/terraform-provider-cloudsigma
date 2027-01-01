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
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

const driveGiB = 1 << 30

// driveAPI is an in-memory drive and its servers. It records every change request.
type driveAPI struct {
	t          *testing.T
	token      string
	drive      map[string]any
	servers    map[string]string
	putCode    int
	fail       map[string]int
	ignoreSize bool
	onPut      func()
	changes    []string
	cloneRoute string
	created    map[string]any
	put        map[string]any
}

func (a *driveAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	if a.token != "" && req.Header.Get("Authorization") != "Bearer "+a.token {
		a.t.Error("missing bearer authorization")
	}
	reply := func(code int, value any) (*http.Response, error) {
		body, _ := json.Marshal(value)
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body))), Request: req}, nil
	}
	route := strings.TrimPrefix(req.URL.RequestURI(), "/api/2.0/")
	if req.Method != http.MethodGet {
		a.changes = append(a.changes, req.Method+" "+route)
	}
	if code, ok := a.fail[req.Method+" "+route]; ok {
		return reply(code, []any{"PRIVATE"})
	}
	if name, ok := strings.CutPrefix(route, "servers/"); ok {
		name, action, _ := strings.Cut(name, "/")
		if req.Method == http.MethodGet {
			status := a.servers[name]
			if status == "stopping" {
				a.servers[name] = "stopped"
			}
			return reply(http.StatusOK, map[string]any{"uuid": name, "status": status})
		}
		action = strings.TrimPrefix(action, "action/?do=")
		a.servers[name] = map[string]string{"stop": "stopped", "start": "running"}[action]
		return reply(http.StatusAccepted, map[string]any{"action": action, "result": "success", "uuid": "operation"})
	}
	switch req.Method + " " + route {
	case "POST drives/", "POST drives/source/action/?do=clone", "POST libdrives/source/action/?do=clone":
		a.cloneRoute = route
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		code := http.StatusAccepted
		if route == "drives/" {
			code, body = http.StatusCreated, body["objects"].([]any)[0].(map[string]any)
		}
		a.created = body
		a.drive = map[string]any{"uuid": "drive", "resource_uri": "uri", "status": "unmounted", "storage_type": "dssd", "meta": map[string]any{"note": "keep"}}
		for key, value := range body {
			a.drive[key] = value
		}
		return reply(code, map[string]any{"objects": []any{a.drive}})
	case "GET drives/drive/":
		if a.drive == nil {
			return reply(http.StatusNotFound, []any{})
		}
		return reply(http.StatusOK, a.drive)
	case "PUT drives/drive/":
		a.put = nil
		_ = json.NewDecoder(req.Body).Decode(&a.put)
		if a.onPut != nil {
			a.onPut()
		}
		if a.putCode != 0 {
			return reply(a.putCode, []any{})
		}
		for key, value := range a.put {
			if key != "size" || !a.ignoreSize {
				a.drive[key] = value
			}
		}
		return reply(http.StatusOK, a.drive)
	case "DELETE drives/drive/":
		a.drive = nil
		return reply(http.StatusNoContent, nil)
	}
	a.t.Errorf("unexpected request %s %s", req.Method, route)
	return reply(http.StatusInternalServerError, []any{})
}

func newDriveAPI(t *testing.T) *driveAPI {
	return &driveAPI{t: t, servers: map[string]string{"web": "running", "db": "stopped"}, drive: map[string]any{
		"uuid": "drive", "name": "name", "media": "disk", "size": driveGiB, "status": "mounted", "storage_type": "dssd", "resource_uri": "uri",
		"meta": map[string]any{"note": "keep"}, "tags": []any{map[string]any{"uuid": "tag", "name": "not-writable", "resource_uri": "/api/2.0/tags/tag/"}},
		"mounted_on": []any{map[string]any{"uuid": "web", "resource_uri": "/web/"}, map[string]any{"uuid": "db", "resource_uri": "/db/"}},
	}}
}

func (a *driveAPI) resource() (*driveResource, schema.Schema) {
	var out resource.SchemaResponse
	r := &driveResource{}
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

func driveTags(uuids ...string) types.Set {
	values := make([]attr.Value, len(uuids))
	for i, uuid := range uuids {
		values[i] = types.StringValue(uuid)
	}
	return types.SetValueMust(types.StringType, values)
}

func driveModel() driveResourceModel {
	unknown := types.StringUnknown()
	return driveResourceModel{ID: unknown, UUID: unknown, ResourceURI: unknown, Status: unknown, StorageType: unknown,
		Media: types.StringValue("disk"), Name: types.StringValue("name"), Size: types.Int64Value(driveGiB),
		MountedOn: types.ListUnknown(driveServerLinkType), Tags: types.SetUnknown(types.StringType),
		Timeouts: timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{"create": types.StringType, "update": types.StringType})}}
}

func driveState(t *testing.T, s schema.Schema, m driveResourceModel) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: s}
	if d := state.Set(context.Background(), &m); d.HasError() {
		t.Fatal(d)
	}
	return state
}

func readDrive(t *testing.T, state tfsdk.State) driveResourceModel {
	t.Helper()
	var m driveResourceModel
	if d := state.Get(context.Background(), &m); d.HasError() {
		t.Fatal(d)
	}
	return m
}

func TestOfflineDriveResourceCreate(t *testing.T) {
	for _, token := range []string{"", "fixture-token"} {
		for _, source := range []string{"", "source", "library"} {
			api := &driveAPI{t: t, token: token}
			r, s := api.resource()
			m := driveModel()
			m.Tags = driveTags("tag")
			if source != "" {
				m.CloneDriveID = types.StringValue("source")
			}
			if source == "library" {
				m.CloneFromLibrary = types.BoolValue(true)
			}
			out := resource.CreateResponse{State: tfsdk.State{Schema: s}}
			r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: driveState(t, s, m).Raw}}, &out)
			if out.Diagnostics.HasError() {
				t.Fatal(out.Diagnostics)
			}
			first := "POST drives/"
			if source == "source" {
				first = "POST drives/source/action/?do=clone"
			} else if source == "library" {
				first = "POST libdrives/source/action/?do=clone"
			}
			if want := []string{first, "PUT drives/drive/"}; !reflect.DeepEqual(api.changes, want) {
				t.Fatal(api.changes)
			}
			if want := map[string]any{"media": "disk", "name": "name", "size": float64(driveGiB)}; !reflect.DeepEqual(api.created, want) {
				t.Fatal(api.created)
			}
			if !reflect.DeepEqual(api.put["tags"], []any{map[string]any{"uuid": "tag"}}) || !reflect.DeepEqual(api.put["meta"], map[string]any{"note": "keep"}) {
				t.Fatal(api.put)
			}
			got := readDrive(t, out.State)
			if !out.State.Raw.IsFullyKnown() || got.ID.ValueString() != "drive" || got.StorageType.ValueString() != "dssd" || !got.Tags.Equal(driveTags("tag")) {
				t.Fatalf("%+v", got)
			}
		}
	}
}

// A drive that exists must stay in state even when a later step fails.
func TestOfflineDriveResourceCreateKeepsIdentity(t *testing.T) {
	api := &driveAPI{t: t, putCode: http.StatusForbidden}
	r, s := api.resource()
	m := driveModel()
	m.Tags = driveTags("tag")
	out := resource.CreateResponse{State: tfsdk.State{Schema: s}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: driveState(t, s, m).Raw}}, &out)
	if !out.Diagnostics.HasError() || !out.State.Raw.IsFullyKnown() {
		t.Fatal(out.Diagnostics, out.State.Raw)
	}
	if got := readDrive(t, out.State); got.ID.ValueString() != "drive" || !got.Tags.IsNull() {
		t.Fatalf("%+v", got)
	}
}

func TestOfflineDriveResourceUpdate(t *testing.T) {
	const put, stop, start = "PUT drives/drive/", "POST servers/web/action/?do=stop", "POST servers/web/action/?do=start"
	grow := func(m *driveResourceModel) { m.Size = types.Int64Value(2 * driveGiB) }
	for _, tc := range []struct {
		name    string
		plan    func(*driveResourceModel)
		api     func(*driveAPI, context.CancelFunc)
		changes []string
		fails   bool
		size    int64
		tags    any // expected in the request; nil means no PUT
	}{
		{name: "nothing changed", size: driveGiB},
		{name: "rename preserves unmanaged tags", plan: func(m *driveResourceModel) { m.Name = types.StringValue("new") }, changes: []string{put}, size: driveGiB, tags: []any{map[string]any{"uuid": "tag"}}},
		{name: "clear tags", plan: func(m *driveResourceModel) { m.Tags = driveTags() }, changes: []string{put}, size: driveGiB, tags: []any{}},
		{name: "replace tags", plan: func(m *driveResourceModel) { m.Tags = driveTags("other") }, changes: []string{put}, size: driveGiB, tags: []any{map[string]any{"uuid": "other"}}},
		{name: "resize restarts only the running server", plan: grow, changes: []string{stop, put, start}, size: 2 * driveGiB, tags: []any{map[string]any{"uuid": "tag"}}},
		{name: "failed resize starts it again", plan: grow, api: func(a *driveAPI, _ context.CancelFunc) { a.putCode = http.StatusConflict }, changes: []string{stop, put, start}, fails: true, size: driveGiB, tags: []any{map[string]any{"uuid": "tag"}}},
		{name: "cancelled resize starts it again", plan: grow, api: func(a *driveAPI, cancel context.CancelFunc) { a.onPut = cancel }, changes: []string{stop, put, start}, fails: true, size: driveGiB, tags: []any{map[string]any{"uuid": "tag"}}},
		{name: "ignored resize is an error", plan: grow, api: func(a *driveAPI, _ context.CancelFunc) { a.ignoreSize = true }, changes: []string{stop, put, start}, fails: true, size: driveGiB, tags: []any{map[string]any{"uuid": "tag"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			api := newDriveAPI(t)
			r, s := api.resource()
			m := driveModel()
			m.ID = types.StringValue("drive")
			read := resource.ReadResponse{State: driveState(t, s, m)}
			r.Read(ctx, resource.ReadRequest{State: read.State}, &read)
			if read.Diagnostics.HasError() {
				t.Fatal(read.Diagnostics)
			}
			if tc.api != nil {
				tc.api(api, cancel)
			}
			m = readDrive(t, read.State)
			m.Status, m.MountedOn = types.StringUnknown(), types.ListUnknown(driveServerLinkType)
			if tc.plan != nil {
				tc.plan(&m)
			}
			out := resource.UpdateResponse{State: read.State}
			r.Update(ctx, resource.UpdateRequest{State: read.State, Plan: tfsdk.Plan{Schema: s, Raw: driveState(t, s, m).Raw}}, &out)
			if out.Diagnostics.HasError() != tc.fails {
				t.Fatal(out.Diagnostics)
			}
			if !reflect.DeepEqual(api.changes, tc.changes) {
				t.Fatalf("changes %q", api.changes)
			}
			if api.servers["web"] != "running" || api.servers["db"] != "stopped" {
				t.Fatal("server power changed", api.servers)
			}
			if sent, ok := api.put["tags"]; ok != (tc.tags != nil) || ok && !reflect.DeepEqual(sent, tc.tags) {
				t.Fatalf("tags sent %#v", sent)
			}
			if api.put != nil && !reflect.DeepEqual(api.put["meta"], map[string]any{"note": "keep"}) {
				t.Fatal("metadata not kept", api.put)
			}
			got := readDrive(t, out.State)
			if !out.State.Raw.IsFullyKnown() || got.Size.ValueInt64() != tc.size || len(got.MountedOn.Elements()) != 2 {
				t.Fatalf("%+v", got)
			}
			if !tc.fails && (!got.Name.Equal(m.Name) || !got.Tags.Equal(m.Tags)) {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestOfflineDriveResourcePlan(t *testing.T) {
	ctx := context.Background()
	r, s := newDriveAPI(t).resource()
	prior := driveModel()
	prior.refresh(&cloudsigmaapi.Drive{UUID: "drive", Name: "name", Media: "disk", Size: 2 * driveGiB, StorageType: "dssd", Status: "unmounted"})
	for _, tc := range []struct {
		name  string
		plan  func(*driveResourceModel)
		fails bool
	}{
		{"no change", func(*driveResourceModel) {}, false},
		{"grow", func(m *driveResourceModel) { m.Size = types.Int64Value(3 * driveGiB) }, false},
		{"shrink", func(m *driveResourceModel) { m.Size = types.Int64Value(driveGiB) }, true},
		{"storage type", func(m *driveResourceModel) { m.StorageType = types.StringValue("nvme") }, true},
		{"new source may be smaller", func(m *driveResourceModel) {
			m.CloneDriveID, m.Size = types.StringValue("source"), types.Int64Value(driveGiB)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := prior
			tc.plan(&plan)
			planned := tfsdk.Plan{Schema: s, Raw: driveState(t, s, plan).Raw}
			out := resource.ModifyPlanResponse{Plan: planned}
			r.ModifyPlan(ctx, resource.ModifyPlanRequest{State: driveState(t, s, prior), Plan: planned}, &out)
			if out.Diagnostics.HasError() != tc.fails {
				t.Fatal(out.Diagnostics)
			}
		})
	}
}

func TestOfflineDriveResourceDelete(t *testing.T) {
	api := newDriveAPI(t)
	r, s := api.resource()
	m := driveModel()
	m.ID = types.StringValue("drive")
	for _, want := range [][]string{{"POST servers/web/action/?do=stop", "DELETE drives/drive/"}, nil} {
		api.changes = nil
		out := resource.DeleteResponse{State: driveState(t, s, m)}
		r.Delete(context.Background(), resource.DeleteRequest{State: out.State}, &out)
		if out.Diagnostics.HasError() || !reflect.DeepEqual(api.changes, want) {
			t.Fatal(out.Diagnostics, api.changes)
		}
	}
	read := resource.ReadResponse{State: driveState(t, s, m)}
	r.Read(context.Background(), resource.ReadRequest{State: read.State}, &read)
	if read.Diagnostics.HasError() || !read.State.Raw.IsNull() {
		t.Fatal("missing drive kept in state", read.Diagnostics)
	}
}

func TestOfflineDriveResourceFailures(t *testing.T) {
	const (
		create, get, put, remove = "POST drives/", "GET drives/drive/", "PUT drives/drive/", "DELETE drives/drive/"
		server, stop, start      = "GET servers/web/", "POST servers/web/action/?do=stop", "POST servers/web/action/?do=start"
	)
	for _, tc := range []struct {
		name    string
		op      string
		fail    map[string]int
		web     string // server state before; running by default
		changes []string
		works   bool
		after   string // server state afterwards; running by default
	}{
		{name: "create refused", op: "create", fail: map[string]int{create: 403}, changes: []string{create}},
		{name: "created but unreadable", op: "create", fail: map[string]int{get: 500}, changes: []string{create}},
		{name: "read 401", op: "read", fail: map[string]int{get: 401}},
		{name: "read 403", op: "read", fail: map[string]int{get: 403}},
		{name: "read 429", op: "read", fail: map[string]int{get: 429}},
		{name: "read 500", op: "read", fail: map[string]int{get: 500}},
		{name: "read cancelled", op: "cancelled read"},
		{name: "resize unreadable drive", op: "update", fail: map[string]int{get: 500}},
		{name: "resize stop refused", op: "update", fail: map[string]int{stop: 500}, changes: []string{stop}},
		{name: "resize start refused", op: "update", fail: map[string]int{start: 500}, changes: []string{stop, put, start}, after: "stopped"},
		{name: "resize unreadable server", op: "update", fail: map[string]int{server: 500}},
		{name: "resize server gone", op: "update", fail: map[string]int{server: 404}, changes: []string{put}, works: true},
		{name: "resize server already stopping", op: "update", web: "stopping", changes: []string{put}, works: true, after: "stopped"},
		{name: "delete unreadable drive", op: "delete", fail: map[string]int{get: 500}},
		{name: "delete unreadable server", op: "delete", fail: map[string]int{server: 500}},
		{name: "delete stop refused", op: "delete", fail: map[string]int{stop: 500}, changes: []string{stop}},
		{name: "delete refused", op: "delete", fail: map[string]int{remove: 409}, changes: []string{stop, remove}, after: "stopped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			api := newDriveAPI(t)
			api.fail = tc.fail
			if tc.web != "" {
				api.servers["web"] = tc.web
			}
			r, s := api.resource()
			m := driveModel()
			m.refresh(&cloudsigmaapi.Drive{UUID: "drive", Name: "name", Media: "disk", Size: driveGiB, StorageType: "dssd", Status: "mounted", Tags: []cloudsigmaapi.Tag{{UUID: "tag"}}})
			state := driveState(t, s, m)
			var diags diag.Diagnostics
			switch tc.op {
			case "create":
				out := resource.CreateResponse{State: tfsdk.State{Schema: s}}
				r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: driveState(t, s, driveModel()).Raw}}, &out)
				diags = out.Diagnostics
				if tc.fail[create] != 0 {
					if !out.State.Raw.IsNull() {
						t.Fatal("state for a drive that was not created", out.State.Raw)
					}
				} else if got := readDrive(t, out.State); got.ID.ValueString() != "drive" {
					t.Fatalf("lost identity %+v", got)
				}
			case "read", "cancelled read":
				if tc.op != "read" {
					cancel()
				}
				out := resource.ReadResponse{State: state}
				r.Read(ctx, resource.ReadRequest{State: state}, &out)
				diags = out.Diagnostics
				if !out.State.Raw.Equal(state.Raw) {
					t.Fatal("failed read changed state", out.State.Raw)
				}
			case "update":
				m.Size, m.Status, m.MountedOn = types.Int64Value(2*driveGiB), types.StringUnknown(), types.ListUnknown(driveServerLinkType)
				out := resource.UpdateResponse{State: state}
				r.Update(ctx, resource.UpdateRequest{State: state, Plan: tfsdk.Plan{Schema: s, Raw: driveState(t, s, m).Raw}}, &out)
				diags = out.Diagnostics
				want := int64(driveGiB)
				if api.put != nil {
					want = 2 * driveGiB
				}
				if got := readDrive(t, out.State); got.Size.ValueInt64() != want || !out.State.Raw.IsFullyKnown() {
					t.Fatalf("%+v", got)
				}
			case "delete":
				out := resource.DeleteResponse{State: state}
				r.Delete(ctx, resource.DeleteRequest{State: state}, &out)
				diags = out.Diagnostics
			}
			if diags.HasError() == tc.works || strings.Contains(fmt.Sprint(diags), "PRIVATE") {
				t.Fatal(diags)
			}
			if !reflect.DeepEqual(api.changes, tc.changes) {
				t.Fatalf("changes %q", api.changes)
			}
			after := tc.after
			if after == "" {
				after = "running"
			}
			if api.servers["web"] != after || api.servers["db"] != "stopped" {
				t.Fatal("server power", api.servers)
			}
		})
	}
}

func TestOfflineDriveResourceUnconfigured(t *testing.T) {
	ctx := context.Background()
	r := &driveResource{}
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
func TestOfflineDriveResourceReadsEarlierState(t *testing.T) {
	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(New("offline")())()
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{
		`{"clone_drive_id":null,"id":"drive","media":"disk","mounted_on":[],"name":"name","resource_uri":"uri","size":1073741824,"status":"unmounted","storage_type":"dssd","tags":[],"timeouts":null,"uuid":"drive"}`,
		`{"clone_drive_id":"","id":"drive","media":"disk","mounted_on":[{"resource_uri":"/web/","uuid":"web"}],"name":"name","resource_uri":"uri","size":1073741824,"status":"mounted","storage_type":"dssd","tags":["tag"],"timeouts":{"create":"10m","update":null},"uuid":"drive"}`,
	} {
		out, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{TypeName: "cloudsigma_drive", Version: 0, RawState: &tfprotov6.RawState{JSON: []byte(state)}})
		if err != nil || len(out.Diagnostics) != 0 || out.UpgradedState == nil {
			t.Fatal(err, out)
		}
	}
}
