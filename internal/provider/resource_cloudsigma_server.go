package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

const (
	serverDefaultTimeout = 30 * time.Minute
	// serverKeyMetadata is managed through ssh_keys, never through meta.
	serverKeyMetadata = "ssh_public_key"
)

var (
	_ resource.Resource                   = (*serverResource)(nil)
	_ resource.ResourceWithConfigure      = (*serverResource)(nil)
	_ resource.ResourceWithImportState    = (*serverResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*serverResource)(nil)
	_ resource.ResourceWithValidateConfig = (*serverResource)(nil)
)

var (
	serverDriveType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"device": types.StringType,
		"uuid":   types.StringType,
	}}
	serverNetworkType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"ipv4_address": types.StringType,
		"type":         types.StringType,
		"vlan_uuid":    types.StringType,
	}}
)

// serverResource is the server resource implementation.
type serverResource struct {
	native *cloudsigmaapi.Client
}

// serverResourceModel maps the server resource schema data.
type serverResourceModel struct {
	CPU               types.Int64    `tfsdk:"cpu"`
	Drives            types.List     `tfsdk:"drive"`
	EnclavePageCaches types.List     `tfsdk:"enclave_page_caches"`
	FirmwareType      types.String   `tfsdk:"firmware_type"`
	ID                types.String   `tfsdk:"id"`
	IPv4Address       types.String   `tfsdk:"ipv4_address"`
	Memory            types.Int64    `tfsdk:"memory"`
	Meta              types.Map      `tfsdk:"meta"`
	Name              types.String   `tfsdk:"name"`
	Networks          types.List     `tfsdk:"network"`
	ResourceURI       types.String   `tfsdk:"resource_uri"`
	SMP               types.Int64    `tfsdk:"smp"`
	SSHKeys           types.Set      `tfsdk:"ssh_keys"`
	Tags              types.Set      `tfsdk:"tags"`
	Timeouts          timeouts.Value `tfsdk:"timeouts"`
	VNCPassword       types.String   `tfsdk:"vnc_password"`
}

func NewServerResource() resource.Resource {
	return &serverResource{}
}

func (r *serverResource) Metadata(_ context.Context, _ resource.MetadataRequest, response *resource.MetadataResponse) {
	response.TypeName = "cloudsigma_server"
}

func (r *serverResource) Schema(ctx context.Context, _ resource.SchemaRequest, response *resource.SchemaResponse) {
	response.Schema = schema.Schema{
		MarkdownDescription: `
The server resource allows you to manage CloudSigma servers.

The name, metadata and tags of a running server can be changed in place. For any other change
the server is stopped and then started again. A server that is already stopped stays stopped.
`,
		Version: 0,
		Attributes: map[string]schema.Attribute{
			"cpu": schema.Int64Attribute{
				MarkdownDescription: "Server's CPU Clock speed measured in MHz.",
				Required:            true,
				Validators:          []validator.Int64{int64validator.Between(250, 124000)},
			},
			"enclave_page_caches": schema.ListAttribute{
				MarkdownDescription: "SGX enclaves defined with its size in bytes. Set it to `[]` to remove them.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.Int64Type,
				PlanModifiers:       []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"firmware_type": schema.StringAttribute{
				MarkdownDescription: "Server firmware (`bios` or `uefi`). Omit to use the platform default at creation and leave firmware unmanaged thereafter.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.OneOf("bios", "uefi")},
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the server.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"ipv4_address": schema.StringAttribute{
				MarkdownDescription: "The public IPv4 address.",
				Computed:            true,
			},
			"memory": schema.Int64Attribute{
				MarkdownDescription: "Server's RAM measured in bytes.",
				Required:            true,
			},
			"meta": schema.MapAttribute{
				MarkdownDescription: "The field can be used to store arbitrary information in key-value form. " +
					"It replaces all metadata on the server. Set it to `{}` to remove all metadata. " +
					"Use `ssh_keys` instead of an `ssh_public_key` entry.",
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
				Validators: []validator.Map{
					mapvalidator.KeysAre(stringvalidator.LengthAtMost(32), stringvalidator.NoneOf(serverKeyMetadata)),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Human readable name of server.",
				Required:            true,
			},
			// An attribute rather than a block because it is also computed.
			// Terraform still accepts `network { }` blocks for this type.
			"network": schema.ListAttribute{
				MarkdownDescription: "Network interface cards attached to the server, written as `network` blocks. " +
					"Each has either a `type` (`dhcp` or `static`, which also needs `ipv4_address`) or a `vlan_uuid`. " +
					"A server created without any gets one that uses `dhcp`.",
				Optional:      true,
				Computed:      true,
				ElementType:   serverNetworkType,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"resource_uri": schema.StringAttribute{
				MarkdownDescription: "The unique resource identifier of the server.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"smp": schema.Int64Attribute{
				MarkdownDescription: "Symmetric Multiprocessing (SMP) i.e. number of CPU cores. Each needs at least 1000 MHz of `cpu`.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"ssh_keys": schema.SetAttribute{
				MarkdownDescription: "A list of the SSH key UUIDs to be applied to the server. Set it to `[]` to remove every key.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				PlanModifiers:       []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:          []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"tags": schema.SetAttribute{
				MarkdownDescription: "A list of the tags UUIDs to be applied to the server. Set it to `[]` to remove every tag.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				PlanModifiers:       []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:          []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"vnc_password": schema.StringAttribute{
				MarkdownDescription: "VNC Password to connect to server.",
				Required:            true,
				Sensitive:           true,
			},
		},
		Blocks: map[string]schema.Block{
			"drive": schema.ListNestedBlock{
				MarkdownDescription: "Drive attached to the server. " +
					"The server will boot from the first defined drive in this resource, which get `boot_order = 1`. " +
					"Removing a block detaches the drive but does not delete it.",
				NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{
					"device": schema.StringAttribute{
						MarkdownDescription: "Device emulation type. Valid values: `ide`, `virtio`(default), `scsi`.",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString("virtio"),
						Validators:          []validator.String{stringvalidator.OneOf("ide", "virtio", "scsi")},
					},
					"uuid": schema.StringAttribute{
						MarkdownDescription: "The UUID of the drive.",
						Required:            true,
					},
				}},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true}),
		},
	}
}

func (r *serverResource) Configure(_ context.Context, request resource.ConfigureRequest, response *resource.ConfigureResponse) {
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

func (r *serverResource) ValidateConfig(ctx context.Context, request resource.ValidateConfigRequest, response *resource.ValidateConfigResponse) {
	var config serverResourceModel
	response.Diagnostics.Append(request.Config.Get(ctx, &config)...)
	if response.Diagnostics.HasError() {
		return
	}
	config.validateSMP(&response.Diagnostics)
	for i, network := range serverNetworks(config.Networks) {
		if network.Type.IsUnknown() || network.IPv4Address.IsUnknown() || network.VLANUUID.IsUnknown() {
			continue
		}
		at := path.Root("network").AtListIndex(i)
		kind, address, vlan := network.Type.ValueString(), network.IPv4Address.ValueString(), network.VLANUUID.ValueString()
		switch {
		case kind != "" && vlan != "":
			response.Diagnostics.AddAttributeError(at, "Invalid network", "cannot assign both network type and vlan")
		case kind == "" && vlan == "":
			response.Diagnostics.AddAttributeError(at, "Invalid network", "network needs either a type or a vlan_uuid")
		case kind != "" && kind != "dhcp" && kind != "static":
			response.Diagnostics.AddAttributeError(at, "Invalid network", fmt.Sprintf("network type must be dhcp or static, got: %s", kind))
		case kind == "static" && address == "":
			response.Diagnostics.AddAttributeError(at, "Invalid network", "network address cannot be empty if type is static")
		}
	}
}

func (r *serverResource) ModifyPlan(ctx context.Context, request resource.ModifyPlanRequest, response *resource.ModifyPlanResponse) {
	if request.Plan.Raw.IsNull() {
		return
	}
	var plan serverResourceModel
	response.Diagnostics.Append(request.Plan.Get(ctx, &plan)...)
	if response.Diagnostics.HasError() {
		return
	}
	plan.validateSMP(&response.Diagnostics)
	if request.State.Raw.IsNull() || response.Diagnostics.HasError() {
		return
	}
	var state serverResourceModel
	response.Diagnostics.Append(request.State.Get(ctx, &state)...)
	if response.Diagnostics.HasError() {
		return
	}
	// An empty network value means the same as no value, so do not show a change.
	if sameNetworks(plan.Networks, state.Networks) {
		plan.Networks = state.Networks
	}
	// The address can only change when the server is restarted.
	if plan.CPU.Equal(state.CPU) && plan.Memory.Equal(state.Memory) && plan.SMP.Equal(state.SMP) && plan.FirmwareType.Equal(state.FirmwareType) &&
		plan.VNCPassword.Equal(state.VNCPassword) && plan.Drives.Equal(state.Drives) && plan.Networks.Equal(state.Networks) &&
		plan.SSHKeys.Equal(state.SSHKeys) && plan.EnclavePageCaches.Equal(state.EnclavePageCaches) {
		plan.IPv4Address = state.IPv4Address
	}
	response.Diagnostics.Append(response.Plan.Set(ctx, &plan)...)
}

func (r *serverResource) Create(ctx context.Context, request resource.CreateRequest, response *resource.CreateResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var plan serverResourceModel

	// read plan data into the model
	response.Diagnostics.Append(request.Plan.Get(ctx, &plan)...)
	if response.Diagnostics.HasError() {
		return
	}
	timeout, diags := plan.Timeouts.Create(ctx, serverDefaultTimeout)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	tflog.Trace(ctx, "Creating server")
	created, err := r.native.CreateServer(ctx, plan.createRequest())
	// An acknowledged server exists even if a later step fails, so record it first.
	if created != nil {
		response.Diagnostics.Append(response.State.Set(ctx, plan.acknowledged(created.UUID))...)
	}
	if err != nil {
		response.Diagnostics.AddError("Unable to create server", err.Error())
	}
	if response.Diagnostics.HasError() {
		return
	}
	tflog.Trace(ctx, "Created server")

	if drives := plan.driveAttachments(); len(drives) > 0 {
		update := plan.requiredFields()
		update.Drives = &drives
		tags := references(plan.Tags)
		update.Tags = &tags
		if _, err := r.native.UpdateServer(ctx, created.UUID, update); err != nil {
			response.Diagnostics.AddError("Unable to attach drives to server", err.Error())
			return
		}
	}
	if _, err := r.native.StartServerAndWaitRunning(ctx, created.UUID, timeout, 0); err != nil {
		response.Diagnostics.AddError("Unable to start server", err.Error())
		return
	}
	server, err := r.native.Server(ctx, created.UUID)
	if err != nil {
		response.Diagnostics.AddError("Unable to get server", err.Error())
		return
	}
	r.saveApplied(ctx, plan, server, func(state *serverResourceModel) diag.Diagnostics { return response.State.Set(ctx, state) }, &response.Diagnostics)
}

func (r *serverResource) Read(ctx context.Context, request resource.ReadRequest, response *resource.ReadResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var data serverResourceModel

	// read state data into the model
	response.Diagnostics.Append(request.State.Get(ctx, &data)...)
	if response.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "Getting server")
	server, err := r.native.Server(ctx, data.ID.ValueString())
	if err != nil {
		if isNotFound(err) {
			// if the server is somehow already destroyed, mark as successfully gone
			response.State.RemoveResource(ctx)
			return
		}
		response.Diagnostics.AddError("Unable to get server", err.Error())
		return
	}
	tflog.Trace(ctx, "Got server")

	// Only an import has no name yet. It adopts the attached drives. Otherwise
	// drives attached elsewhere to a server without drive blocks are left alone.
	adoptDrives := data.Name.IsNull() || len(data.Drives.Elements()) > 0
	if err := data.refresh(server, adoptDrives); err != nil {
		response.Diagnostics.AddError("Unable to read server", err.Error())
		return
	}
	response.Diagnostics.Append(response.State.Set(ctx, &data)...)
}

func (r *serverResource) Update(ctx context.Context, request resource.UpdateRequest, response *resource.UpdateResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var plan, state serverResourceModel

	// read plan and state data into the models
	response.Diagnostics.Append(request.Plan.Get(ctx, &plan)...)
	response.Diagnostics.Append(request.State.Get(ctx, &state)...)
	if response.Diagnostics.HasError() {
		return
	}
	timeout, diags := plan.Timeouts.Update(ctx, serverDefaultTimeout)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	uuid := state.ID.ValueString()
	server, err := r.native.Server(ctx, uuid)
	if err != nil {
		response.Diagnostics.AddError("Unable to get server", err.Error())
		return
	}
	update, changed, needsStop, err := plan.changes(state, server)
	if err != nil {
		response.Diagnostics.AddError("Unable to read server", err.Error())
		return
	}
	if changed {
		tflog.Trace(ctx, "Updating server")
		var stopped []string
		if needsStop {
			stopped, err = stopRunningServers(ctx, r.native, []cloudsigmaapi.ResourceLink{{UUID: uuid}})
		}
		if err == nil {
			_, err = r.native.UpdateServer(ctx, uuid, update)
		}
		if err != nil {
			response.Diagnostics.AddError("Unable to update server", err.Error())
		}
		// Start it again whether or not the update worked, even if it was cancelled.
		for _, id := range stopped {
			if err := startServerAgain(context.WithoutCancel(ctx), r.native, id); err != nil {
				response.Diagnostics.AddError("Unable to start server again after updating it", err.Error())
			}
		}
		if err != nil {
			return
		}
		tflog.Trace(ctx, "Updated server")

		if server, err = r.native.Server(ctx, uuid); err != nil {
			response.Diagnostics.AddError("Unable to get server", err.Error())
			return
		}
		if int64(server.CPU) != plan.CPU.ValueInt64() || int64(server.Memory) != plan.Memory.ValueInt64() {
			if err := state.refresh(server, len(state.Drives.Elements()) > 0); err == nil {
				response.Diagnostics.Append(response.State.Set(ctx, &state)...)
			}
			response.Diagnostics.AddError("Server change was not applied", "The API accepted the request but the server still has its previous CPU or memory.")
			return
		}
	}
	r.saveApplied(ctx, plan, server, func(state *serverResourceModel) diag.Diagnostics { return response.State.Set(ctx, state) }, &response.Diagnostics)
}

func (r *serverResource) Delete(ctx context.Context, request resource.DeleteRequest, response *resource.DeleteResponse) {
	if r.native == nil {
		response.Diagnostics.AddError("Unconfigured CloudSigma client", "Please report this issue to the provider developers.")
		return
	}
	var data serverResourceModel

	// read state data into the model
	response.Diagnostics.Append(request.State.Get(ctx, &data)...)
	if response.Diagnostics.HasError() {
		return
	}

	uuid := data.ID.ValueString()
	if _, err := stopRunningServers(ctx, r.native, []cloudsigmaapi.ResourceLink{{UUID: uuid}}); err != nil {
		response.Diagnostics.AddError("Unable to stop server before deleting it", err.Error())
		return
	}
	tflog.Trace(ctx, "Deleting server")
	if err := r.native.DeleteServer(ctx, uuid); err != nil && !isNotFound(err) {
		response.Diagnostics.AddError("Unable to delete server", err.Error())
		return
	}
	tflog.Trace(ctx, "Deleted server")
}

func (r *serverResource) ImportState(ctx context.Context, request resource.ImportStateRequest, response *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), request, response)
}

func (r *serverResource) saveApplied(_ context.Context, plan serverResourceModel, server *cloudsigmaapi.Server, save func(*serverResourceModel) diag.Diagnostics, diags *diag.Diagnostics) {
	state, err := plan.applied(server)
	if err != nil {
		diags.AddError("Unable to read server", err.Error())
		return
	}
	diags.Append(save(state)...)
}

func (m serverResourceModel) validateSMP(diags *diag.Diagnostics) {
	if m.CPU.IsNull() || m.CPU.IsUnknown() || m.SMP.IsNull() || m.SMP.IsUnknown() || m.SMP.ValueInt64() < 1 {
		return
	}
	if each := m.CPU.ValueInt64() / m.SMP.ValueInt64(); each < 1000 {
		diags.AddAttributeError(path.Root("smp"), "Invalid number of CPU cores", fmt.Sprintf("the minimum amount of cpu per smp is 1000 (currently is %v)", each))
	}
}

func (m serverResourceModel) createRequest() cloudsigmaapi.ServerCreateRequest {
	input := cloudsigmaapi.ServerCreateRequest{
		CPU:               int(m.CPU.ValueInt64()),
		EnclavePageCaches: enclaveSizes(m.EnclavePageCaches),
		FirmwareType:      m.FirmwareType.ValueString(),
		Memory:            int(m.Memory.ValueInt64()),
		Name:              m.Name.ValueString(),
		SMP:               int(m.SMP.ValueInt64()),
		VNCPassword:       m.VNCPassword.ValueString(),
	}
	for _, key := range setStrings(m.SSHKeys) {
		input.PublicKeys = append(input.PublicKeys, cloudsigmaapi.Keypair{UUID: key})
	}
	for _, tag := range setStrings(m.Tags) {
		input.Tags = append(input.Tags, cloudsigmaapi.Tag{UUID: tag})
	}
	if len(m.Meta.Elements()) > 0 {
		input.Meta = metadataPayload(m.Meta, nil)
	}
	if m.Networks.IsNull() || m.Networks.IsUnknown() {
		input.NICs = []cloudsigmaapi.ServerNIC{{IP4Configuration: &cloudsigmaapi.ServerIPConfiguration{Type: "dhcp"}, Model: "virtio"}}
	}
	for _, network := range serverNetworks(m.Networks) {
		var nic cloudsigmaapi.ServerNIC
		if vlan := network.VLANUUID.ValueString(); vlan != "" {
			nic.VLAN = &cloudsigmaapi.VLAN{UUID: vlan}
		} else {
			nic.IP4Configuration = &cloudsigmaapi.ServerIPConfiguration{Type: network.Type.ValueString()}
			if network.Type.ValueString() == "static" {
				nic.IP4Configuration.IPAddress = &cloudsigmaapi.IP{UUID: network.IPv4Address.ValueString()}
			}
		}
		input.NICs = append(input.NICs, nic)
	}
	return input
}

// requiredFields are the ones the API expects in every edit.
func (m serverResourceModel) requiredFields() cloudsigmaapi.ServerUpdateRequest {
	cpu, memory := int(m.CPU.ValueInt64()), int(m.Memory.ValueInt64())
	name, password := m.Name.ValueString(), m.VNCPassword.ValueString()
	update := cloudsigmaapi.ServerUpdateRequest{CPU: &cpu, Memory: &memory, Name: &name, VNCPassword: &password}
	if !m.SMP.IsNull() && !m.SMP.IsUnknown() {
		smp := int(m.SMP.ValueInt64())
		update.SMP = &smp
	}
	return update
}

// changes compares the plan with a fresh server read. Tags must be sent on
// every PUT even if only an unrelated field changed.
func (m serverResourceModel) changes(state serverResourceModel, server *cloudsigmaapi.Server) (update cloudsigmaapi.ServerUpdateRequest, changed, needsStop bool, err error) {
	current := state
	if err = current.refresh(server, true); err != nil {
		return
	}
	differs := func(planned, now attr.Value) bool {
		return !planned.IsNull() && !planned.IsUnknown() && !planned.Equal(now)
	}
	update = m.requiredFields()
	// Omitted tags are cleared by the API; preserve the freshly read UUIDs
	// unless the Terraform plan explicitly changes the managed tag set.
	currentTags := references(current.Tags)
	update.Tags = &currentTags

	// The API ignores all of these while the server is running.
	needsStop = differs(m.CPU, current.CPU) || differs(m.Memory, current.Memory) || differs(m.SMP, current.SMP) || differs(m.VNCPassword, current.VNCPassword)
	if managed := len(m.Drives.Elements()) > 0 || len(state.Drives.Elements()) > 0; managed && !m.Drives.Equal(current.Drives) {
		drives := m.driveAttachments()
		update.Drives, needsStop = &drives, true
	}
	if differs(m.EnclavePageCaches, current.EnclavePageCaches) {
		sizes := enclaveSizes(m.EnclavePageCaches)
		update.EnclavePageCaches, needsStop = &sizes, true
	}
	if !m.FirmwareType.IsNull() && !m.FirmwareType.IsUnknown() && m.FirmwareType.ValueString() != server.FirmwareType {
		firmware := m.FirmwareType.ValueString()
		update.FirmwareType, needsStop = &firmware, true
	}
	if !m.Networks.IsNull() && !m.Networks.IsUnknown() && !sameNetworks(m.Networks, current.Networks) {
		nics := networkCards(serverNetworks(m.Networks), server.NICs)
		update.NICs, needsStop = &nics, true
	}
	if differs(m.SSHKeys, current.SSHKeys) {
		keys := references(m.SSHKeys)
		update.PublicKeys, needsStop = &keys, true
	}

	changed = needsStop || differs(m.Name, current.Name)
	if differs(m.Meta, current.Meta) {
		meta := metadataPayload(m.Meta, server.Meta)
		update.Meta, changed = &meta, true
	}
	if differs(m.Tags, current.Tags) {
		tags := references(m.Tags)
		update.Tags, changed = &tags, true
	}
	return
}

// refresh maps the response body to attributes.
func (m *serverResourceModel) refresh(server *cloudsigmaapi.Server, drives bool) error {
	metadata := make(map[string]attr.Value, len(server.Meta))
	for key, value := range server.Meta {
		if key == serverKeyMetadata {
			continue
		}
		text, ok := value.(string)
		if !ok {
			return errors.New("invalid server metadata response: expected string values")
		}
		metadata[key] = types.StringValue(text)
	}
	m.CPU = types.Int64Value(int64(server.CPU))
	if !m.FirmwareType.IsNull() && !m.FirmwareType.IsUnknown() {
		m.FirmwareType = types.StringValue(server.FirmwareType)
	}
	m.IPv4Address = types.StringValue(publicIPv4(server))
	m.Memory = types.Int64Value(int64(server.Memory))
	m.Meta = types.MapValueMust(types.StringType, metadata)
	m.Name = types.StringValue(server.Name)
	m.ResourceURI = types.StringValue(server.ResourceURI)
	m.SMP = types.Int64Value(int64(server.SMP))
	if server.VNCPassword != "" {
		m.VNCPassword = types.StringValue(server.VNCPassword)
	}

	sizes := make([]attr.Value, len(server.EnclavePageCaches))
	for i, enclave := range server.EnclavePageCaches {
		sizes[i] = types.Int64Value(int64(enclave.Size))
	}
	m.EnclavePageCaches = types.ListValueMust(types.Int64Type, sizes)

	keys := make([]attr.Value, len(server.PublicKeys))
	for i, key := range server.PublicKeys {
		keys[i] = types.StringValue(key.UUID)
	}
	m.SSHKeys = types.SetValueMust(types.StringType, keys)

	tags := make([]attr.Value, len(server.Tags))
	for i, tag := range server.Tags {
		tags[i] = types.StringValue(tag.UUID)
	}
	m.Tags = types.SetValueMust(types.StringType, tags)

	networks := make([]attr.Value, len(server.NICs))
	for i, nic := range server.NICs {
		kind, address, vlan := cardSettings(nic)
		networks[i] = types.ObjectValueMust(serverNetworkType.AttrTypes, map[string]attr.Value{
			"ipv4_address": optionalString(address),
			"type":         optionalString(kind),
			"vlan_uuid":    optionalString(vlan),
		})
	}
	m.Networks = types.ListValueMust(serverNetworkType, networks)

	if drives && server.Drives != nil {
		attached := make([]attr.Value, len(server.Drives))
		for i, drive := range server.Drives {
			if drive.Drive == nil || drive.Drive.UUID == "" {
				// An incomplete response must not erase a known attachment.
				return nil
			}
			attached[i] = types.ObjectValueMust(serverDriveType.AttrTypes, map[string]attr.Value{
				"device": types.StringValue(drive.Device),
				"uuid":   types.StringValue(drive.Drive.UUID),
			})
		}
		m.Drives = types.ListValueMust(serverDriveType, attached)
	}
	return nil
}

// applied is the state after a successful change. Terraform requires every value
// known in the plan to stay the same; the next read reports any difference.
func (m serverResourceModel) applied(server *cloudsigmaapi.Server) (*serverResourceModel, error) {
	state := m
	if err := state.refresh(server, false); err != nil {
		return nil, err
	}
	state.ID = types.StringValue(server.UUID)
	if !m.FirmwareType.IsNull() && !m.FirmwareType.IsUnknown() {
		state.FirmwareType = m.FirmwareType
	}
	state.CPU, state.Memory, state.Name, state.VNCPassword = m.CPU, m.Memory, m.Name, m.VNCPassword
	if !m.EnclavePageCaches.IsUnknown() {
		state.EnclavePageCaches = m.EnclavePageCaches
	}
	if !m.IPv4Address.IsUnknown() {
		state.IPv4Address = m.IPv4Address
	}
	if !m.Meta.IsUnknown() {
		state.Meta = m.Meta
	}
	if !m.Networks.IsUnknown() {
		state.Networks = m.Networks
	}
	if !m.ResourceURI.IsUnknown() {
		state.ResourceURI = m.ResourceURI
	}
	if !m.SMP.IsUnknown() {
		state.SMP = m.SMP
	}
	if !m.SSHKeys.IsUnknown() {
		state.SSHKeys = m.SSHKeys
	}
	if !m.Tags.IsUnknown() {
		state.Tags = m.Tags
	}
	return &state, nil
}

// acknowledged is the state of a server that exists but has not been read yet.
func (m serverResourceModel) acknowledged(uuid string) *serverResourceModel {
	state := m
	state.ID = types.StringValue(uuid)
	state.Drives = types.ListValueMust(serverDriveType, []attr.Value{}) // attached later
	state.IPv4Address, state.ResourceURI = types.StringNull(), types.StringNull()
	if m.EnclavePageCaches.IsUnknown() {
		state.EnclavePageCaches = types.ListNull(types.Int64Type)
	}
	if m.Meta.IsUnknown() {
		state.Meta = types.MapNull(types.StringType)
	}
	if m.Networks.IsUnknown() {
		state.Networks = types.ListNull(serverNetworkType)
	}
	if m.SMP.IsUnknown() {
		state.SMP = types.Int64Null()
	}
	if m.SSHKeys.IsUnknown() {
		state.SSHKeys = types.SetNull(types.StringType)
	}
	if m.Tags.IsUnknown() {
		state.Tags = types.SetNull(types.StringType)
	}
	return &state
}

func (m serverResourceModel) driveAttachments() []cloudsigmaapi.ServerDriveUpdate {
	drives := make([]cloudsigmaapi.ServerDriveUpdate, 0, len(m.Drives.Elements()))
	for i, element := range m.Drives.Elements() {
		values := element.(types.Object).Attributes()
		drives = append(drives, cloudsigmaapi.ServerDriveUpdate{
			BootOrder:  i + 1,
			DevChannel: fmt.Sprintf("0:%d", i+1),
			Device:     values["device"].(types.String).ValueString(),
			Drive:      cloudsigmaapi.UUIDRef{UUID: values["uuid"].(types.String).ValueString()},
		})
	}
	return drives
}

type serverNetwork struct {
	IPv4Address, Type, VLANUUID types.String
}

// serverNetworks skips entries whose contents are not known yet.
func serverNetworks(list types.List) []serverNetwork {
	networks := make([]serverNetwork, 0, len(list.Elements()))
	for _, element := range list.Elements() {
		object, ok := element.(types.Object)
		if !ok || object.IsNull() || object.IsUnknown() {
			networks = append(networks, serverNetwork{types.StringUnknown(), types.StringUnknown(), types.StringUnknown()})
			continue
		}
		values := object.Attributes()
		networks = append(networks, serverNetwork{
			IPv4Address: values["ipv4_address"].(types.String),
			Type:        values["type"].(types.String),
			VLANUUID:    values["vlan_uuid"].(types.String),
		})
	}
	return networks
}

// sameNetworks treats an empty value and no value as equal.
func sameNetworks(a, b types.List) bool {
	if a.IsNull() || a.IsUnknown() || b.IsNull() || b.IsUnknown() || len(a.Elements()) != len(b.Elements()) {
		return false
	}
	other := serverNetworks(b)
	for i, network := range serverNetworks(a) {
		for _, pair := range [][2]types.String{
			{network.IPv4Address, other[i].IPv4Address}, {network.Type, other[i].Type}, {network.VLANUUID, other[i].VLANUUID},
		} {
			if pair[0].IsUnknown() || pair[1].IsUnknown() || pair[0].ValueString() != pair[1].ValueString() {
				return false
			}
		}
	}
	return true
}

func cardSettings(nic cloudsigmaapi.ServerNIC) (kind, address, vlan string) {
	if nic.IP4Configuration != nil {
		kind = nic.IP4Configuration.Type
		if nic.IP4Configuration.IPAddress != nil {
			address = nic.IP4Configuration.IPAddress.UUID
		}
	}
	if nic.VLAN != nil {
		vlan = nic.VLAN.UUID
	}
	return
}

// networkCards builds the full list the API expects. Cards that stay, or change in
// place, keep their MAC address and the settings this resource does not manage.
func networkCards(planned []serverNetwork, existing []cloudsigmaapi.ServerNIC) []cloudsigmaapi.ServerNICUpdate {
	match := make([]int, len(planned))
	used := make([]bool, len(existing))
	for i, network := range planned {
		match[i] = -1
		for j, nic := range existing {
			kind, address, vlan := cardSettings(nic)
			if !used[j] && kind == network.Type.ValueString() && address == network.IPv4Address.ValueString() && vlan == network.VLANUUID.ValueString() {
				match[i], used[j] = j, true
				break
			}
		}
	}
	cards := make([]cloudsigmaapi.ServerNICUpdate, len(planned))
	for i, network := range planned {
		if match[i] < 0 && i < len(existing) && !used[i] {
			match[i], used[i] = i, true
		}
		if match[i] >= 0 {
			nic := existing[match[i]]
			cards[i].BootOrder, cards[i].MACAddress, cards[i].Model = nic.BootOrder, nic.MACAddress, nic.Model
			if nic.FirewallPolicy != nil && nic.FirewallPolicy.UUID != "" {
				cards[i].FirewallPolicy = &cloudsigmaapi.UUIDRef{UUID: nic.FirewallPolicy.UUID}
			}
			if nic.IP6Configuration != nil && network.VLANUUID.ValueString() == "" {
				cards[i].IPv6 = &cloudsigmaapi.ServerIPUpdate{Type: nic.IP6Configuration.Type}
				if nic.IP6Configuration.IPAddress != nil {
					cards[i].IPv6.IP = &cloudsigmaapi.UUIDRef{UUID: nic.IP6Configuration.IPAddress.UUID}
				}
			}
		}
		if vlan := network.VLANUUID.ValueString(); vlan != "" {
			cards[i].VLAN = &cloudsigmaapi.UUIDRef{UUID: vlan}
			continue
		}
		cards[i].IPv4 = &cloudsigmaapi.ServerIPUpdate{Type: network.Type.ValueString()}
		if address := network.IPv4Address.ValueString(); address != "" && network.Type.ValueString() == "static" {
			cards[i].IPv4.IP = &cloudsigmaapi.UUIDRef{UUID: address}
		}
	}
	return cards
}

func publicIPv4(server *cloudsigmaapi.Server) string {
	if server.Runtime != nil {
		for _, nic := range server.Runtime.RuntimeNICs {
			if nic.InterfaceType == "public" && nic.IPv4.UUID != "" {
				return nic.IPv4.UUID
			}
		}
	}
	return ""
}

// metadataPayload is never nil, so an empty map is sent as an explicit empty object.
func metadataPayload(planned types.Map, current map[string]interface{}) map[string]interface{} {
	meta := make(map[string]interface{}, len(planned.Elements())+1)
	if key, ok := current[serverKeyMetadata]; ok {
		meta[serverKeyMetadata] = key
	}
	for key, value := range planned.Elements() {
		meta[key] = value.(types.String).ValueString()
	}
	return meta
}

func enclaveSizes(list types.List) []cloudsigmaapi.EnclavePageCache {
	sizes := make([]cloudsigmaapi.EnclavePageCache, 0, len(list.Elements()))
	for _, element := range list.Elements() {
		sizes = append(sizes, cloudsigmaapi.EnclavePageCache{Size: int(element.(types.Int64).ValueInt64())})
	}
	return sizes
}

func setStrings(set types.Set) []string {
	values := make([]string, 0, len(set.Elements()))
	for _, element := range set.Elements() {
		values = append(values, element.(types.String).ValueString())
	}
	return values
}

func references(set types.Set) []cloudsigmaapi.UUIDRef {
	refs := make([]cloudsigmaapi.UUIDRef, 0, len(set.Elements()))
	for _, uuid := range setStrings(set) {
		refs = append(refs, cloudsigmaapi.UUIDRef{UUID: uuid})
	}
	return refs
}

func optionalString(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}
