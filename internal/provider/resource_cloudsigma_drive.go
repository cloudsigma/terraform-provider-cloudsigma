package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

const (
	driveDefaultTimeout = 30 * time.Minute
	driveMinimumSize    = 536870912 // 512MB
)

var (
	_ resource.Resource                = (*driveResource)(nil)
	_ resource.ResourceWithConfigure   = (*driveResource)(nil)
	_ resource.ResourceWithImportState = (*driveResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*driveResource)(nil)
)

var driveServerLinkType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"resource_uri": types.StringType,
	"uuid":         types.StringType,
}}

// driveResource is the drive resource implementation.
type driveResource struct {
	native *cloudsigmaapi.Client
}

// driveResourceModel maps the drive resource schema data.
type driveResourceModel struct {
	CloneDriveID     types.String   `tfsdk:"clone_drive_id"`
	CloneFromLibrary types.Bool     `tfsdk:"clone_from_library"`
	ID               types.String   `tfsdk:"id"`
	Media            types.String   `tfsdk:"media"`
	MountedOn        types.List     `tfsdk:"mounted_on"`
	Name             types.String   `tfsdk:"name"`
	ResourceURI      types.String   `tfsdk:"resource_uri"`
	Size             types.Int64    `tfsdk:"size"`
	Status           types.String   `tfsdk:"status"`
	StorageType      types.String   `tfsdk:"storage_type"`
	Tags             types.Set      `tfsdk:"tags"`
	Timeouts         timeouts.Value `tfsdk:"timeouts"`
	UUID             types.String   `tfsdk:"uuid"`
}

func NewDriveResource() resource.Resource {
	return &driveResource{}
}

func (r *driveResource) Metadata(_ context.Context, _ resource.MetadataRequest, response *resource.MetadataResponse) {
	response.TypeName = "cloudsigma_drive"
}

func (r *driveResource) Schema(ctx context.Context, _ resource.SchemaRequest, response *resource.SchemaResponse) {
	response.Schema = schema.Schema{
		MarkdownDescription: `
The drive resource allows you to manage CloudSigma drives.

Drives can be created via cloning library drives with already installed OS.
Use "cloudsigma_library_drive" data source to find UUID of the library drive.
`,
		Version: 0,
		Attributes: map[string]schema.Attribute{
			"clone_drive_id": schema.StringAttribute{
				MarkdownDescription: "The UUID of the drive that will be cloned.",
				Optional:            true,
				PlanModifiers: []planmodifier.String{
					// An empty value means the same as no value.
					stringplanmodifier.RequiresReplaceIf(func(_ context.Context, request planmodifier.StringRequest, response *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						response.RequiresReplace = request.PlanValue.IsUnknown() || request.PlanValue.ValueString() != request.StateValue.ValueString()
					}, "Changing the source drive creates a new drive.", "Changing the source drive creates a new drive."),
				},
			},
			"clone_from_library": schema.BoolAttribute{
				MarkdownDescription: "Clone `clone_drive_id` from the library drives endpoint instead of the regular drives endpoint. Requires `clone_drive_id`.",
				Optional:            true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplaceIf(func(_ context.Context, request planmodifier.BoolRequest, response *boolplanmodifier.RequiresReplaceIfFuncResponse) {
					response.RequiresReplace = request.PlanValue.IsUnknown() || request.PlanValue.ValueBool() != request.StateValue.ValueBool()
				}, "Changing the clone source route creates a new drive.", "Changing the clone source route creates a new drive.")},
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the drive.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"media": schema.StringAttribute{
				MarkdownDescription: "Media representation type. It can be `cdrom` or `disk`.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf("cdrom", "disk")},
			},
			"mounted_on": schema.ListAttribute{
				MarkdownDescription: "Servers on which this drive is mounted on.",
				Computed:            true,
				ElementType:         driveServerLinkType,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Human readable name of the drive.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"resource_uri": schema.StringAttribute{
				MarkdownDescription: "The unique resource identifier of the drive.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"size": schema.Int64Attribute{
				MarkdownDescription: "Size of the drive in bytes. It can only be increased. " +
					"Running servers that use the drive are stopped during a resize and then started again.",
				Required:   true,
				Validators: []validator.Int64{int64validator.AtLeast(driveMinimumSize)},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "The drive status.",
				Computed:            true,
			},
			"storage_type": schema.StringAttribute{
				MarkdownDescription: "Drive storage type, cannot be changed after drive creation.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"tags": schema.SetAttribute{
				MarkdownDescription: "A list of the tags UUIDs to be applied to the drive. Set it to `[]` to remove every tag.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				PlanModifiers:       []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:          []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"uuid": schema.StringAttribute{
				MarkdownDescription: "The UUID of the drive.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true}),
		},
	}
}

func (r *driveResource) Configure(_ context.Context, request resource.ConfigureRequest, response *resource.ConfigureResponse) {
	r.native = nil
	if request.ProviderData == nil {
		return
	}
	clients, ok := request.ProviderData.(*ProviderClients)
	if !ok || clients == nil || clients.Native == nil || (clients.Auth != authBasic && clients.Auth != authToken) {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	r.native = clients.Native
}

// ValidateConfig checks the source before a create or replacement is planned.
func (r *driveResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config driveResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if !resp.Diagnostics.HasError() && config.CloneFromLibrary.ValueBool() && !config.CloneDriveID.IsUnknown() && config.CloneDriveID.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(path.Root("clone_from_library"), "Library source required", "clone_from_library requires clone_drive_id.")
	}
}

// ModifyPlan refuses in-place changes that the API cannot make.
func (r *driveResource) ModifyPlan(ctx context.Context, request resource.ModifyPlanRequest, response *resource.ModifyPlanResponse) {
	if request.State.Raw.IsNull() || request.Plan.Raw.IsNull() {
		return
	}
	var state, plan driveResourceModel
	response.Diagnostics.Append(request.State.Get(ctx, &state)...)
	response.Diagnostics.Append(request.Plan.Get(ctx, &plan)...)
	if response.Diagnostics.HasError() {
		return
	}
	if plan.CloneDriveID.IsUnknown() || plan.CloneDriveID.ValueString() != state.CloneDriveID.ValueString() ||
		plan.CloneFromLibrary.IsUnknown() || plan.CloneFromLibrary.ValueBool() != state.CloneFromLibrary.ValueBool() {
		return // a new drive replaces this one
	}
	if !plan.Size.IsUnknown() && plan.Size.ValueInt64() < state.Size.ValueInt64() {
		response.Diagnostics.AddAttributeError(path.Root("size"), "Invalid drive size", "drives `size` can only be expanded")
	}
	from, to := state.StorageType.ValueString(), plan.StorageType.ValueString()
	if !plan.StorageType.IsUnknown() && from != "" && to != "" && from != to {
		response.Diagnostics.AddAttributeError(path.Root("storage_type"), "Invalid drive storage type",
			fmt.Sprintf("drives `storage_type` cannot be changed after creation. new: %s != current: %s", to, from))
	}
}

func (r *driveResource) Create(ctx context.Context, request resource.CreateRequest, response *resource.CreateResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var plan driveResourceModel

	// read plan data into the model
	response.Diagnostics.Append(request.Plan.Get(ctx, &plan)...)
	if response.Diagnostics.HasError() {
		return
	}
	if !plan.CloneFromLibrary.IsNull() && plan.CloneFromLibrary.ValueBool() && (plan.CloneDriveID.IsNull() || plan.CloneDriveID.ValueString() == "") {
		response.Diagnostics.AddAttributeError(path.Root("clone_from_library"), "Library source required", "clone_from_library requires clone_drive_id.")
		return
	}
	timeout, diags := plan.Timeouts.Create(ctx, driveDefaultTimeout)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	input := cloudsigmaapi.DriveCreateRequest{
		Media:       plan.Media.ValueString(),
		Name:        plan.Name.ValueString(),
		Size:        int(plan.Size.ValueInt64()),
		StorageType: plan.StorageType.ValueString(),
	}
	tflog.Trace(ctx, "Creating drive")
	var created *cloudsigmaapi.Drive
	var err error
	if source := plan.CloneDriveID.ValueString(); source != "" {
		if !plan.CloneFromLibrary.IsNull() && plan.CloneFromLibrary.ValueBool() {
			created, err = r.native.CloneLibraryDrive(ctx, source, input)
		} else {
			created, err = r.native.CloneDrive(ctx, source, input)
		}
	} else {
		created, err = r.native.CreateDrive(ctx, input)
	}
	// An acknowledged drive exists even if a later step fails, so record it first.
	if created != nil {
		response.Diagnostics.Append(response.State.Set(ctx, plan.acknowledged(created.UUID))...)
	}
	if err != nil {
		response.Diagnostics.AddError("Unable to create drive", err.Error())
	}
	if response.Diagnostics.HasError() {
		return
	}
	tflog.Trace(ctx, "Created drive")

	drive, err := r.native.WaitDriveMountedOrUnmounted(ctx, created.UUID, timeout, 0)
	if err != nil {
		response.Diagnostics.AddError("Drive did not become ready", err.Error())
		return
	}

	// The create and clone requests do not take tags.
	if tags := plan.tagLinks(); len(tags) > 0 {
		update := existingDriveDefinition(drive)
		update.Tags = tags
		if _, err := r.native.UpdateDrive(ctx, drive.UUID, update); err != nil {
			response.Diagnostics.AddError("Unable to tag drive", err.Error())
			return
		}
		if drive, err = r.native.Drive(ctx, drive.UUID); err != nil {
			response.Diagnostics.AddError("Unable to get drive", err.Error())
			return
		}
	}
	response.Diagnostics.Append(response.State.Set(ctx, plan.applied(drive))...)
}

func (r *driveResource) Read(ctx context.Context, request resource.ReadRequest, response *resource.ReadResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var data driveResourceModel

	// read state data into the model
	response.Diagnostics.Append(request.State.Get(ctx, &data)...)
	if response.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "Getting drive")
	drive, err := r.native.Drive(ctx, data.ID.ValueString())
	if err != nil {
		if isNotFound(err) {
			// if the drive is somehow already destroyed, mark as successfully gone
			response.State.RemoveResource(ctx)
			return
		}
		response.Diagnostics.AddError("Unable to get drive", err.Error())
		return
	}
	tflog.Trace(ctx, "Got drive")

	storageType := data.StorageType
	data.refresh(drive)
	if isEmptyString(storageType) {
		data.StorageType = storageType
	}
	response.Diagnostics.Append(response.State.Set(ctx, &data)...)
}

func (r *driveResource) Update(ctx context.Context, request resource.UpdateRequest, response *resource.UpdateResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var plan driveResourceModel

	// read plan data into the model
	response.Diagnostics.Append(request.Plan.Get(ctx, &plan)...)
	if response.Diagnostics.HasError() {
		return
	}
	timeout, diags := plan.Timeouts.Update(ctx, driveDefaultTimeout)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	uuid := plan.ID.ValueString()
	drive, err := r.native.Drive(ctx, uuid)
	if err != nil {
		response.Diagnostics.AddError("Unable to get drive", err.Error())
		return
	}
	var current driveResourceModel
	current.refresh(drive)

	// The API silently ignores these two while a server using the drive is running.
	needsStop := !plan.Size.Equal(current.Size) || !plan.Media.Equal(current.Media)
	tagsChanged := !plan.Tags.IsNull() && !plan.Tags.IsUnknown() && !plan.Tags.Equal(current.Tags)
	if needsStop || tagsChanged || !plan.Name.Equal(current.Name) {
		update := existingDriveDefinition(drive)
		update.Media = plan.Media.ValueString()
		update.Name = plan.Name.ValueString()
		update.Size = int(plan.Size.ValueInt64())
		if tagsChanged {
			update.Tags = plan.tagLinks()
		}

		tflog.Trace(ctx, "Updating drive")
		var stopped []string
		if needsStop {
			stopped, err = stopRunningServers(ctx, r.native, drive.MountedOn)
		}
		if err == nil {
			_, err = r.native.UpdateDrive(ctx, uuid, update)
		}
		if err == nil {
			_, err = r.native.WaitDriveMountedOrUnmounted(ctx, uuid, timeout, 0)
		}
		if err != nil {
			response.Diagnostics.AddError("Unable to update drive", err.Error())
		}
		// Start the servers again whether or not the update worked, even if it was cancelled.
		for _, server := range stopped {
			if err := startServerAgain(context.WithoutCancel(ctx), r.native, server); err != nil {
				response.Diagnostics.AddError("Unable to start server again after updating drive", fmt.Sprintf("Server %s: %v", server, err))
			}
		}
		if err != nil {
			return
		}
		tflog.Trace(ctx, "Updated drive")

		if drive, err = r.native.Drive(ctx, uuid); err != nil {
			response.Diagnostics.AddError("Unable to get drive", err.Error())
			return
		}
		if needsStop && (int64(drive.Size) < plan.Size.ValueInt64() || drive.Media != plan.Media.ValueString()) {
			plan.refresh(drive)
			response.Diagnostics.Append(response.State.Set(ctx, &plan)...)
			response.Diagnostics.AddError("Drive change was not applied", "The API accepted the request but the drive still has its previous size or media.")
			return
		}
	}
	response.Diagnostics.Append(response.State.Set(ctx, plan.applied(drive))...)
}

func (r *driveResource) Delete(ctx context.Context, request resource.DeleteRequest, response *resource.DeleteResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var data driveResourceModel

	// read state data into the model
	response.Diagnostics.Append(request.State.Get(ctx, &data)...)
	if response.Diagnostics.HasError() {
		return
	}

	uuid := data.ID.ValueString()
	drive, err := r.native.Drive(ctx, uuid)
	if isNotFound(err) {
		return
	}
	if err != nil {
		response.Diagnostics.AddError("Unable to get drive", err.Error())
		return
	}
	if _, err := stopRunningServers(ctx, r.native, drive.MountedOn); err != nil {
		response.Diagnostics.AddError("Unable to stop server before deleting drive", err.Error())
		return
	}
	tflog.Trace(ctx, "Deleting drive")
	if err := r.native.DeleteDrive(ctx, uuid); err != nil {
		response.Diagnostics.AddError("Unable to delete drive", err.Error())
		return
	}
	tflog.Trace(ctx, "Deleted drive")
}

func (r *driveResource) ImportState(ctx context.Context, request resource.ImportStateRequest, response *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), request, response)
}

// existingDriveDefinition carries over the writable fields this resource does not
// manage. The API clears tags when they are omitted, so preserve their UUIDs.
func existingDriveDefinition(drive *cloudsigmaapi.Drive) cloudsigmaapi.DriveUpdateRequest {
	tags := make([]cloudsigmaapi.Tag, len(drive.Tags))
	for i, tag := range drive.Tags {
		tags[i] = cloudsigmaapi.Tag{UUID: tag.UUID}
	}
	return cloudsigmaapi.DriveUpdateRequest{
		AllowMultimount: &drive.AllowMultimount,
		Media:           drive.Media,
		Meta:            drive.Meta,
		Name:            drive.Name,
		Size:            drive.Size,
		StorageType:     drive.StorageType,
		Tags:            tags,
	}
}

// refresh maps the response body to attributes.
func (m *driveResourceModel) refresh(drive *cloudsigmaapi.Drive) {
	servers := make([]attr.Value, len(drive.MountedOn))
	for i, link := range drive.MountedOn {
		servers[i] = types.ObjectValueMust(driveServerLinkType.AttrTypes, map[string]attr.Value{
			"resource_uri": types.StringValue(link.ResourceURI),
			"uuid":         types.StringValue(link.UUID),
		})
	}
	tags := make([]attr.Value, len(drive.Tags))
	for i, tag := range drive.Tags {
		tags[i] = types.StringValue(tag.UUID)
	}
	m.ID = types.StringValue(drive.UUID)
	m.Media = types.StringValue(drive.Media)
	m.MountedOn = types.ListValueMust(driveServerLinkType, servers)
	m.Name = types.StringValue(drive.Name)
	m.ResourceURI = types.StringValue(drive.ResourceURI)
	m.Size = types.Int64Value(int64(drive.Size))
	m.Status = types.StringValue(drive.Status)
	m.StorageType = types.StringValue(drive.StorageType)
	m.Tags = types.SetValueMust(types.StringType, tags)
	m.UUID = types.StringValue(drive.UUID)
}

// applied is the state after a successful change. Terraform requires configured
// values to match the plan; the next read reports any difference as drift.
func (m driveResourceModel) applied(drive *cloudsigmaapi.Drive) *driveResourceModel {
	state := m
	state.refresh(drive)
	state.Media, state.Name, state.Size = m.Media, m.Name, m.Size
	if !m.StorageType.IsUnknown() && !m.StorageType.IsNull() {
		state.StorageType = m.StorageType
	}
	if !m.Tags.IsUnknown() && !m.Tags.IsNull() {
		state.Tags = m.Tags
	}
	return &state
}

// acknowledged is the state of a drive that exists but has not been read yet.
func (m driveResourceModel) acknowledged(uuid string) *driveResourceModel {
	state := m
	state.ID, state.UUID = types.StringValue(uuid), types.StringValue(uuid)
	state.MountedOn = types.ListNull(driveServerLinkType)
	state.ResourceURI, state.Status = types.StringNull(), types.StringNull()
	if state.StorageType.IsUnknown() {
		state.StorageType = types.StringNull()
	}
	// Tags are applied later, so do not claim them yet.
	state.Tags = types.SetNull(types.StringType)
	return &state
}

// tagLinks is never nil, so an empty set is sent as an explicit empty list.
func (m driveResourceModel) tagLinks() []cloudsigmaapi.Tag {
	tags := make([]cloudsigmaapi.Tag, 0, len(m.Tags.Elements()))
	for _, element := range m.Tags.Elements() {
		if value, ok := element.(types.String); ok {
			tags = append(tags, cloudsigmaapi.Tag{UUID: value.ValueString()})
		}
	}
	return tags
}

func isEmptyString(value types.String) bool {
	return !value.IsNull() && !value.IsUnknown() && value.ValueString() == ""
}

func isNotFound(err error) bool {
	var failure *cloudsigmaapi.Error
	return errors.As(err, &failure) && failure.Status == http.StatusNotFound
}
