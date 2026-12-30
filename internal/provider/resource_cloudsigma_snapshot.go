package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

var snapshotTagUUIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

var (
	_ resource.Resource                = (*snapshotResource)(nil)
	_ resource.ResourceWithConfigure   = (*snapshotResource)(nil)
	_ resource.ResourceWithImportState = (*snapshotResource)(nil)
)

func snapshotTagUUIDsValid(tags []cloudsigmaapi.Tag) bool {
	for _, tag := range tags {
		if !snapshotTagUUIDPattern.MatchString(tag.UUID) {
			return false
		}
	}
	return true
}

// snapshotResource is the snapshot resource implementation.
type snapshotResource struct {
	native *cloudsigmaapi.Client
}

// snapshotResourceModel maps the snapshot resource schema data.
type snapshotResourceModel struct {
	Drive       types.String `tfsdk:"drive"`
	Name        types.String `tfsdk:"name"`
	ID          types.String `tfsdk:"id"`
	ResourceURI types.String `tfsdk:"resource_uri"`
	Status      types.String `tfsdk:"status"`
	Timestamp   types.String `tfsdk:"timestamp"`
	UUID        types.String `tfsdk:"uuid"`
}

func NewSnapshotResource() resource.Resource {
	return &snapshotResource{}
}

func (r *snapshotResource) Metadata(_ context.Context, _ resource.MetadataRequest, response *resource.MetadataResponse) {
	response.TypeName = "cloudsigma_snapshot"
}

func (r *snapshotResource) Schema(_ context.Context, _ resource.SchemaRequest, response *resource.SchemaResponse) {
	response.Schema = schema.Schema{
		MarkdownDescription: `
The snapshot resource allows you to manage CloudSigma snapshots.

Snapshots are point-in-time versions of a drive. They can be cloned to a full drive,
which makes it possible to restore an older version of a VM image.
`,
		Version: 0,
		Attributes: map[string]schema.Attribute{
			"drive": schema.StringAttribute{
				MarkdownDescription: "The UUID of the drive.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the snapshot.",
				Required:            true,
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the snapshot.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"resource_uri": schema.StringAttribute{
				MarkdownDescription: "The unique resource identifier of the snapshot.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "The status of the snapshot.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				}},
			"timestamp": schema.StringAttribute{
				MarkdownDescription: "The timestamp of the snapshot creation.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"uuid": schema.StringAttribute{
				MarkdownDescription: "The unique universal identifier of the snapshot, equal to ID.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *snapshotResource) Configure(_ context.Context, request resource.ConfigureRequest, response *resource.ConfigureResponse) {
	r.native = nil
	if request.ProviderData == nil {
		return
	}

	clients, ok := request.ProviderData.(*ProviderClients)
	if !ok || clients == nil || clients.Native == nil || (clients.Auth != authBasic && clients.Auth != authToken) {
		response.Diagnostics.AddError(
			"Unconfigured CloudSigma client",
			"Please report this issue to the provider developers.",
		)
		return
	}

	r.native = clients.Native
}

func (r *snapshotResource) Create(ctx context.Context, request resource.CreateRequest, response *resource.CreateResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var data snapshotResourceModel

	// read plan data into the model
	diags := request.Plan.Get(ctx, &data)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}

	tflog.Info(ctx, "Checking for drive to be mounted or unmounted")
	driveUUID := data.Drive.ValueString()
	if _, err := r.native.WaitDriveMountedOrUnmounted(ctx, driveUUID, 0, 0); err != nil {
		response.Diagnostics.AddError(
			"Invalid drive status",
			fmt.Sprintf("Drive status must be 'mounted' or 'unmounted': %v", err),
		)
		return
	}

	tflog.Trace(ctx, "Creating snapshot")
	created, err := r.native.CreateSnapshot(ctx, cloudsigmaapi.SnapshotCreateRequest{
		Drive: cloudsigmaapi.SnapshotDriveRef{UUID: driveUUID},
		Name:  data.Name.ValueString(),
	})
	if err != nil {
		response.Diagnostics.AddError("Unable to create snapshot", err.Error())
		return
	}
	// A successful POST without a usable identity cannot establish ownership.
	if created == nil || !regexp.MustCompile(`^[a-zA-Z0-9-]+$`).MatchString(created.UUID) {
		response.Diagnostics.AddError("Unable to create snapshot", "Snapshot acknowledgement is missing a usable identity.")
		return
	}
	// Preserve only acknowledged identity and known plan inputs before any
	// fallible read. Null computed fields deliberately assert no server values.
	// State.Set is local and remains usable when the caller is cancelled.
	data.ID = types.StringValue(created.UUID)
	data.UUID = types.StringValue(created.UUID)
	data.ResourceURI = types.StringNull()
	data.Status = types.StringNull()
	data.Timestamp = types.StringNull()
	response.Diagnostics.Append(response.State.Set(ctx, &data)...)
	if response.Diagnostics.HasError() {
		return
	}
	tflog.Trace(ctx, "Created snapshot")

	tflog.Info(ctx, "Waiting for snapshot to be available")
	if _, err := r.native.WaitSnapshotAvailable(ctx, created.UUID, 0, 0); err != nil {
		response.Diagnostics.AddError(
			"Invalid snapshot status",
			fmt.Sprintf("Snapshot status must be 'available': %v", err.Error()),
		)
		return
	}

	snap, err := r.native.SnapshotWithCallerContext(ctx, created.UUID)
	if err != nil {
		response.Diagnostics.AddError("Unable to create snapshot", err.Error())
		return
	}
	if snap.Drive == nil {
		response.Diagnostics.AddError("Unable to create snapshot", "Snapshot response is missing its drive.")
		return
	}

	// map response body to attributes
	data.Drive = types.StringValue(snap.Drive.UUID)
	data.Name = types.StringValue(snap.Name)
	data.ID = types.StringValue(snap.UUID)
	data.ResourceURI = types.StringValue(snap.ResourceURI)
	data.Status = types.StringValue(snap.Status)
	data.Timestamp = types.StringValue(snap.Timestamp)
	data.UUID = types.StringValue(snap.UUID)

	diags = response.State.Set(ctx, &data)
	response.Diagnostics.Append(diags...)
}

func (r *snapshotResource) Read(ctx context.Context, request resource.ReadRequest, response *resource.ReadResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var data snapshotResourceModel

	// read state data into the model
	diags := request.State.Get(ctx, &data)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "Getting snapshot")
	snap, err := r.native.Snapshot(ctx, data.ID.ValueString())
	if err != nil {
		var failure *cloudsigmaapi.Error
		if errors.As(err, &failure) && failure.Status == http.StatusNotFound {
			// if the snapshot is somehow already destroyed, mark as successfully gone
			response.State.RemoveResource(ctx)
			return
		}
		response.Diagnostics.AddError("Unable to get snapshot", err.Error())
		return
	}
	if snap.Drive == nil {
		response.Diagnostics.AddError("Unable to get snapshot", "Snapshot response is missing its drive.")
		return
	}
	tflog.Trace(ctx, "Got snapshot")

	// map response body to attributes
	data.Drive = types.StringValue(snap.Drive.UUID)
	data.Name = types.StringValue(snap.Name)
	data.ID = types.StringValue(snap.UUID)
	data.ResourceURI = types.StringValue(snap.ResourceURI)
	data.Status = types.StringValue(snap.Status)
	data.Timestamp = types.StringValue(snap.Timestamp)
	data.UUID = types.StringValue(snap.UUID)

	diags = response.State.Set(ctx, &data)
	response.Diagnostics.Append(diags...)
}

func (r *snapshotResource) Update(ctx context.Context, request resource.UpdateRequest, response *resource.UpdateResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var data snapshotResourceModel

	// read plan data into the model
	diags := request.Plan.Get(ctx, &data)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}

	// The API clears tags when omitted. Preserve the current server-managed
	// UUIDs, validated against a fresh snapshot read before the rename.
	current, err := r.native.Snapshot(ctx, data.ID.ValueString())
	if err != nil {
		response.Diagnostics.AddError("Unable to get snapshot before update", err.Error())
		return
	}
	if current.UUID != data.ID.ValueString() || current.Drive == nil || current.Drive.UUID != data.Drive.ValueString() || !snapshotTagUUIDsValid(current.Tags) {
		response.Diagnostics.AddError("Unable to update snapshot", "Snapshot response has a missing or mismatched snapshot, drive or tag identity.")
		return
	}
	tags := make([]cloudsigmaapi.Tag, 0, len(current.Tags))
	for _, tag := range current.Tags {
		tags = append(tags, cloudsigmaapi.Tag{UUID: tag.UUID})
	}
	tflog.Trace(ctx, "Updating snapshot")
	snap, err := r.native.UpdateSnapshot(ctx, data.ID.ValueString(), cloudsigmaapi.SnapshotUpdateRequest{
		Drive: cloudsigmaapi.SnapshotDriveRef{UUID: data.Drive.ValueString()},
		Name:  data.Name.ValueString(),
		Tags:  &tags,
	})
	if err != nil {
		response.Diagnostics.AddError("Unable to update snapshot", err.Error())
		return
	}
	if snap.Drive == nil {
		response.Diagnostics.AddError("Unable to update snapshot", "Snapshot response is missing its drive.")
		return
	}
	tflog.Trace(ctx, "Updated snapshot")

	// map response body to attributes
	data.Drive = types.StringValue(snap.Drive.UUID)
	data.Name = types.StringValue(snap.Name)
	data.ID = types.StringValue(snap.UUID)
	data.ResourceURI = types.StringValue(snap.ResourceURI)
	data.Status = types.StringValue(snap.Status)
	data.Timestamp = types.StringValue(snap.Timestamp)
	data.UUID = types.StringValue(snap.UUID)

	diags = response.State.Set(ctx, &data)
	response.Diagnostics.Append(diags...)
}

func (r *snapshotResource) Delete(ctx context.Context, request resource.DeleteRequest, response *resource.DeleteResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var data snapshotResourceModel

	// read state data into the model
	diags := request.State.Get(ctx, &data)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "Deleting snapshot")
	if err := r.native.DeleteSnapshot(ctx, data.ID.ValueString()); err != nil {
		response.Diagnostics.AddError("Unable to delete snapshot", err.Error())
		return
	}
	tflog.Trace(ctx, "Deleted snapshot")
}

func (r *snapshotResource) ImportState(ctx context.Context, request resource.ImportStateRequest, response *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), request, response)
}
