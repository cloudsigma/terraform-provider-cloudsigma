package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type virtualRouterDataSource struct{ clients *ProviderClients }
type virtualRouterDataSourceModel struct {
	ID     types.String `tfsdk:"id"`
	Name   types.String `tfsdk:"name"`
	Status types.String `tfsdk:"status"`
	State  types.String `tfsdk:"state"`
}

func NewVirtualRouterDataSource() datasource.DataSource { return &virtualRouterDataSource{} }
func (d *virtualRouterDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, r *datasource.MetadataResponse) {
	r.TypeName = "cloudsigma_virtual_router"
}
func (d *virtualRouterDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, r *datasource.SchemaResponse) {
	r.Schema = schema.Schema{MarkdownDescription: "Reads an allowlisted safe projection of one existing modern virtual router. Router configuration, VPN profiles and secrets are excluded.", Attributes: map[string]schema.Attribute{
		"id":   schema.StringAttribute{Required: true, MarkdownDescription: "Virtual-router identifier."},
		"name": schema.StringAttribute{Computed: true}, "status": schema.StringAttribute{Computed: true}, "state": schema.StringAttribute{Computed: true},
	}}
}
func (d *virtualRouterDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, r *datasource.ConfigureResponse) {
	d.clients = nil
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*ProviderClients)
	if !ok || c == nil || c.Native == nil || (c.Auth != authBasic && c.Auth != authToken) {
		r.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	d.clients = c
}
func (d *virtualRouterDataSource) Read(ctx context.Context, req datasource.ReadRequest, r *datasource.ReadResponse) {
	if d.clients == nil {
		r.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var m virtualRouterDataSourceModel
	r.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if r.Diagnostics.HasError() {
		return
	}
	v, err := d.clients.Native.VirtualRouter(ctx, m.ID.ValueString())
	if err != nil {
		r.Diagnostics.AddError("Unable to fetch CloudSigma virtual router", err.Error())
		return
	}
	m.ID = types.StringValue(v.ID)
	m.Name = types.StringNull()
	if v.Name != "" {
		m.Name = types.StringValue(v.Name)
	}
	m.Status = types.StringNull()
	if v.Status != "" {
		m.Status = types.StringValue(v.Status)
	}
	m.State = types.StringNull()
	if v.State != "" {
		m.State = types.StringValue(v.State)
	}
	r.Diagnostics.Append(r.State.Set(ctx, &m)...)
}
