package provider

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

type networkMetaResource struct {
	native *cloudsigmaapi.Client
	kind   string
}
type networkMetaModel struct {
	ID   types.String            `tfsdk:"id"`
	Meta map[string]types.String `tfsdk:"meta"`
}

var networkMetaVLANID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (r *networkMetaResource) validID(id string) bool {
	if r.kind == "ip" {
		addr, err := netip.ParseAddr(id)
		return err == nil && addr.Is4() && addr.String() == id
	}
	return networkMetaVLANID.MatchString(id)
}

func NewIPMetaResource() resource.Resource   { return &networkMetaResource{kind: "ip"} }
func NewVLANMetaResource() resource.Resource { return &networkMetaResource{kind: "vlan"} }
func (r *networkMetaResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "cloudsigma_" + r.kind + "_meta"
}
func (r *networkMetaResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{MarkdownDescription: "Adopts an existing CloudSigma " + r.kind + " and manages only explicitly configured string metadata keys. It never creates or deletes the underlying product. On destroy, Terraform relinquishes state without an API write. Removing a key from configuration leaves that remote key unmanaged; it is not deleted.", Attributes: map[string]schema.Attribute{
		"id":   schema.StringAttribute{Required: true, Description: "Existing IP address (canonical dotted IPv4) or VLAN UUID. No product is allocated.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
		"meta": schema.MapAttribute{Required: true, ElementType: types.StringType, Description: "String metadata overlay. Existing metadata keys not configured here are preserved."},
	}}
}
func (r *networkMetaResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.native = nil
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*ProviderClients)
	if !ok || clients == nil || clients.Native == nil || (clients.Auth != authBasic && clients.Auth != authToken) {
		resp.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	r.native = clients.Native
}
func (r *networkMetaResource) get(ctx context.Context, id string) (map[string]interface{}, []cloudsigmaapi.Tag, string, error) {
	if r.kind == "ip" {
		v, e := r.native.IP(ctx, id)
		if e != nil {
			return nil, nil, "", e
		}
		return v.Meta, v.Tags, v.UUID, nil
	}
	v, e := r.native.VLAN(ctx, id)
	if e != nil {
		return nil, nil, "", e
	}
	return v.Meta, v.Tags, v.UUID, nil
}
func (r *networkMetaResource) put(ctx context.Context, id string, meta map[string]interface{}) (string, map[string]interface{}, error) {
	if r.kind == "ip" {
		v, e := r.native.UpdateIPMeta(ctx, id, meta)
		if e != nil {
			return "", nil, e
		}
		return v.UUID, v.Meta, nil
	}
	v, e := r.native.UpdateVLANMeta(ctx, id, meta)
	if e != nil {
		return "", nil, e
	}
	return v.UUID, v.Meta, nil
}
func (r *networkMetaResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.native == nil {
		resp.Diagnostics.AddError("Unconfigured CloudSigma client", "No native client is available.")
		return
	}
	var data networkMetaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := data.ID.ValueString()
	if !r.validID(id) {
		resp.Diagnostics.AddError("Invalid resource identity", "Use an existing canonical dotted IPv4 address for an IP or a UUID for a VLAN.")
		return
	}
	meta, tags, identity, err := r.get(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Unable to adopt existing "+r.kind, err.Error())
		return
	}
	if identity != id {
		resp.Diagnostics.AddError("Identity mismatch", "The API returned a different resource identity; refusing update.")
		return
	}
	if !completeNetworkProjection(meta, tags) {
		resp.Diagnostics.AddError("Incomplete network metadata", "The API must return both metadata and an explicit tag list; refusing to infer empty values.")
		return
	}
	if len(tags) > 0 {
		resp.Diagnostics.AddError("Tagged resource is not supported", "The API contract does not establish tag preservation for metadata PUT; refusing update.")
		return
	}
	merged, err := mergeNetworkMeta(meta, data.Meta)
	if err != nil {
		resp.Diagnostics.AddError("Invalid metadata", err.Error())
		return
	}
	if !networkMetaEqual(meta, merged) {
		var observed map[string]interface{}
		identity, observed, err = r.put(ctx, id, merged)
		if err != nil {
			resp.Diagnostics.AddError("Unable to update "+r.kind+" metadata", err.Error())
			return
		}
		if identity != id {
			resp.Diagnostics.AddError("Identity mismatch", "The API returned a different resource identity after update.")
			return
		}
		if err := verifyNetworkMeta(merged, observed); err != nil {
			resp.Diagnostics.AddError("Unable to verify "+r.kind+" metadata update", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
func (r *networkMetaResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data networkMetaModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.native == nil {
		resp.Diagnostics.AddError("Unconfigured CloudSigma client", "No native client is available.")
		return
	}
	if !r.validID(data.ID.ValueString()) {
		resp.Diagnostics.AddError("Invalid resource identity", "The stored IP or VLAN identifier is not in canonical form.")
		return
	}
	meta, tags, identity, err := r.get(ctx, data.ID.ValueString())
	if err != nil {
		var apiErr *cloudsigmaapi.Error
		if errors.As(err, &apiErr) && apiErr.Status == 404 {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read "+r.kind, err.Error())
		return
	}
	if identity != data.ID.ValueString() {
		resp.Diagnostics.AddError("Identity mismatch", "The API returned a different resource identity.")
		return
	}
	if !completeNetworkProjection(meta, tags) {
		resp.Diagnostics.AddError("Incomplete network metadata", "The API must return both metadata and an explicit tag list; refusing to infer empty values.")
		return
	}
	if len(tags) > 0 {
		resp.Diagnostics.AddError("Tagged resource is not supported", "The API contract does not establish tag preservation for metadata PUT; refusing management.")
		return
	}
	data.Meta = refreshNetworkMeta(meta, data.Meta)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
func (r *networkMetaResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data networkMetaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.native == nil {
		resp.Diagnostics.AddError("Unconfigured CloudSigma client", "No native client is available.")
		return
	}
	if !r.validID(data.ID.ValueString()) {
		resp.Diagnostics.AddError("Invalid resource identity", "The planned IP or VLAN identifier is not in canonical form.")
		return
	}
	meta, tags, identity, err := r.get(ctx, data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+r.kind+" before update", err.Error())
		return
	}
	if identity != data.ID.ValueString() {
		resp.Diagnostics.AddError("Identity mismatch", "Refusing to update a different resource.")
		return
	}
	if !completeNetworkProjection(meta, tags) {
		resp.Diagnostics.AddError("Incomplete network metadata", "The API must return both metadata and an explicit tag list; refusing to infer empty values.")
		return
	}
	if len(tags) > 0 {
		resp.Diagnostics.AddError("Tagged resource is not supported", "The API contract does not establish tag preservation for metadata PUT; refusing update.")
		return
	}
	merged, err := mergeNetworkMeta(meta, data.Meta)
	if err != nil {
		resp.Diagnostics.AddError("Invalid metadata", err.Error())
		return
	}
	if !networkMetaEqual(meta, merged) {
		var observed map[string]interface{}
		identity, observed, err = r.put(ctx, data.ID.ValueString(), merged)
		if err != nil {
			resp.Diagnostics.AddError("Unable to update "+r.kind+" metadata", err.Error())
			return
		}
		if identity != data.ID.ValueString() {
			resp.Diagnostics.AddError("Identity mismatch", "The API returned a different resource identity after update.")
			return
		}
		if err := verifyNetworkMeta(merged, observed); err != nil {
			resp.Diagnostics.AddError("Unable to verify "+r.kind+" metadata update", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
func (r *networkMetaResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}
func (r *networkMetaResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
func mergeNetworkMeta(current map[string]interface{}, configured map[string]types.String) (map[string]interface{}, error) {
	out := make(map[string]interface{}, len(current)+len(configured))
	for k, v := range current {
		if _, ok := v.(string); !ok {
			return nil, fmt.Errorf("remote metadata key %q is not a string; refusing to replace unknown value", k)
		}
		out[k] = v
	}
	for k, v := range configured {
		if v.IsNull() || v.IsUnknown() {
			return nil, fmt.Errorf("metadata key %q must have a known string value", k)
		}
		out[k] = v.ValueString()
	}
	return out, nil
}
func networkMetaEqual(a, b map[string]interface{}) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
func verifyNetworkMeta(expected map[string]interface{}, observed map[string]interface{}) error {
	if len(expected) != len(observed) {
		return fmt.Errorf("API response metadata did not preserve the complete merged metadata")
	}
	for key, value := range expected {
		got, ok := observed[key].(string)
		want, wantOK := value.(string)
		if !ok || !wantOK || got != want {
			return fmt.Errorf("API response metadata did not preserve key %q", key)
		}
	}
	return nil
}

func networkMetaMatches(current map[string]interface{}, managed map[string]types.String) bool {
	for k, v := range managed {
		if v.IsNull() || v.IsUnknown() || current[k] != v.ValueString() {
			return false
		}
	}
	return true
}

func refreshNetworkMeta(current map[string]interface{}, managed map[string]types.String) map[string]types.String {
	out := make(map[string]types.String, len(managed))
	for key := range managed {
		if value, ok := current[key].(string); ok {
			out[key] = types.StringValue(value)
		} else {
			out[key] = types.StringNull()
		}
	}
	return out
}

func completeNetworkProjection(meta map[string]interface{}, tags []cloudsigmaapi.Tag) bool {
	return meta != nil && tags != nil
}
