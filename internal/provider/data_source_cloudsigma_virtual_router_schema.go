package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type virtualRouterSchemaDataSource struct{ clients *ProviderClients }
type virtualRouterSchemaFieldModel struct {
	Name     types.String `tfsdk:"name"`
	Type     types.String `tfsdk:"type"`
	ReadOnly types.Bool   `tfsdk:"read_only"`
	Required types.Bool   `tfsdk:"required"`
	HelpText types.String `tfsdk:"help_text"`
}
type virtualRouterSchemaModel struct {
	ID     types.String                    `tfsdk:"id"`
	Fields []virtualRouterSchemaFieldModel `tfsdk:"fields"`
}

func NewVirtualRouterSchemaDataSource() datasource.DataSource {
	return &virtualRouterSchemaDataSource{}
}
func (d *virtualRouterSchemaDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, r *datasource.MetadataResponse) {
	r.TypeName = "cloudsigma_virtual_router_schema"
}
func (d *virtualRouterSchemaDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, r *datasource.SchemaResponse) {
	r.Schema = schema.Schema{MarkdownDescription: "Reads metadata for an allowlisted set of non-secret virtual-router schema fields. Configuration, defaults, and credential-bearing fields are excluded.", Attributes: map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true},
		"fields": schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{Computed: true}, "type": schema.StringAttribute{Computed: true}, "read_only": schema.BoolAttribute{Computed: true}, "required": schema.BoolAttribute{Computed: true}, "help_text": schema.StringAttribute{Computed: true, Sensitive: true},
		}}},
	}}
}
func (d *virtualRouterSchemaDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, r *datasource.ConfigureResponse) {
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
func (d *virtualRouterSchemaDataSource) Read(ctx context.Context, _ datasource.ReadRequest, r *datasource.ReadResponse) {
	if d.clients == nil {
		r.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	v, err := d.clients.Native.VirtualRouterSchema(ctx)
	if err != nil {
		r.Diagnostics.AddError("Unable to fetch CloudSigma virtual-router schema", err.Error())
		return
	}
	m := virtualRouterSchemaModel{ID: types.StringValue("virtual-router-schema")}
	for _, f := range v.Fields {
		help := types.StringNull()
		if f.HelpText != "" {
			help = types.StringValue(f.HelpText)
		}
		m.Fields = append(m.Fields, virtualRouterSchemaFieldModel{Name: types.StringValue(f.Name), Type: types.StringValue(f.Type), ReadOnly: types.BoolValue(f.ReadOnly), Required: types.BoolValue(f.Required), HelpText: help})
	}
	r.Diagnostics.Append(r.State.Set(ctx, &m)...)
}
