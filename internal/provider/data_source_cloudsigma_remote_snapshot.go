package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = (*remoteSnapshotDataSource)(nil)
var _ datasource.DataSourceWithConfigure = (*remoteSnapshotDataSource)(nil)

type remoteSnapshotDataSource struct{ clients *ProviderClients }
type remoteSnapshotDataSourceModel struct {
	ID            types.String `tfsdk:"id"`
	DriveID       types.String `tfsdk:"drive_id"`
	Location      types.String `tfsdk:"location"`
	Status        types.String `tfsdk:"status"`
	ResourceURI   types.String `tfsdk:"resource_uri"`
	Timestamp     types.String `tfsdk:"timestamp"`
	AllocatedSize types.Int64  `tfsdk:"allocated_size"`
}

func NewRemoteSnapshotDataSource() datasource.DataSource { return &remoteSnapshotDataSource{} }
func (d *remoteSnapshotDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, r *datasource.MetadataResponse) {
	r.TypeName = "cloudsigma_remote_snapshot"
}
func (d *remoteSnapshotDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, r *datasource.SchemaResponse) {
	r.Schema = schema.Schema{MarkdownDescription: "Reads an existing remote snapshot by explicit ID. This lookup is read-only; it does not create or delete remote snapshots.", Attributes: map[string]schema.Attribute{
		"id":       schema.StringAttribute{Required: true, MarkdownDescription: "Remote snapshot UUID."},
		"drive_id": schema.StringAttribute{Computed: true}, "location": schema.StringAttribute{Computed: true}, "status": schema.StringAttribute{Computed: true},
		"resource_uri": schema.StringAttribute{Computed: true}, "timestamp": schema.StringAttribute{Computed: true}, "allocated_size": schema.Int64Attribute{Computed: true},
	}}
}
func (d *remoteSnapshotDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.clients = nil
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*ProviderClients)
	if !ok || c == nil || c.Native == nil || (c.Auth != authBasic && c.Auth != authToken) {
		resp.Diagnostics.AddError("Unconfigured CloudSigma client", "Remote snapshot reads require the native API client.")
		return
	}
	d.clients = c
}
func (d *remoteSnapshotDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.clients == nil {
		resp.Diagnostics.AddError("Unconfigured CloudSigma client", "Remote snapshot reads require the native API client.")
		return
	}
	var m remoteSnapshotDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v, err := d.clients.Native.ReadRemoteSnapshot(ctx, m.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read remote snapshot", err.Error())
		return
	}
	if v.Drive != nil {
		m.DriveID = types.StringValue(v.Drive.UUID)
	} else {
		m.DriveID = types.StringNull()
	}
	if v.Location != "" {
		m.Location = types.StringValue(v.Location)
	} else {
		m.Location = types.StringNull()
	}
	if v.Status != "" {
		m.Status = types.StringValue(v.Status)
	} else {
		m.Status = types.StringNull()
	}
	if v.ResourceURI != "" {
		m.ResourceURI = types.StringValue(v.ResourceURI)
	} else {
		m.ResourceURI = types.StringNull()
	}
	if v.Timestamp != "" {
		m.Timestamp = types.StringValue(v.Timestamp)
	} else {
		m.Timestamp = types.StringNull()
	}
	if v.AllocatedSize == nil {
		m.AllocatedSize = types.Int64Null()
	} else {
		m.AllocatedSize = types.Int64Value(int64(*v.AllocatedSize))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
