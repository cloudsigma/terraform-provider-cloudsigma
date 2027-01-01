package provider

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

type denyRT struct{}

func (denyRT) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("offline network denied")
}
func TestOfflineRegisteredSchemas(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = denyRT{}
	defer func() { http.DefaultTransport = old }()
	p := New("offline")()
	ds := p.DataSources(context.Background())
	rs := p.Resources(context.Background())
	// These manifests are independent of the provider factories. Comparing the
	// complete sorted lists also catches duplicates and same-count substitutions.
	wantDataSources := []string{
		"cloudsigma_acls",
		"cloudsigma_audit_logs",
		"cloudsigma_backup_schedulers",
		"cloudsigma_balance",
		"cloudsigma_burstusage",
		"cloudsigma_capabilities",
		"cloudsigma_current_usage",
		"cloudsigma_dailyburstusage",
		"cloudsigma_discount",
		"cloudsigma_drive",
		"cloudsigma_ip",
		"cloudsigma_jobs",
		"cloudsigma_ledger",
		"cloudsigma_library_drive",
		"cloudsigma_license",
		"cloudsigma_location",
		"cloudsigma_notification_contacts",
		"cloudsigma_notification_preferences",
		"cloudsigma_pricing",
		"cloudsigma_profile",
		"cloudsigma_remote_snapshot",
		"cloudsigma_subscription",
		"cloudsigma_tag",
		"cloudsigma_usage",
		"cloudsigma_virtual_router",
		"cloudsigma_virtual_router_schema",
		"cloudsigma_virtual_routers",
		"cloudsigma_vlan",
	}
	wantResources := []string{
		"cloudsigma_drive",
		"cloudsigma_ip_meta",
		"cloudsigma_scheduler",
		"cloudsigma_scheduler_assignment",
		"cloudsigma_server",
		"cloudsigma_snapshot",
		"cloudsigma_ssh_key",
		"cloudsigma_tag",
		"cloudsigma_vlan_meta",
	}
	dataSourceNames := make([]string, 0, len(ds))
	resourceNames := make([]string, 0, len(rs))
	for _, newDS := range ds {
		d := newDS()
		var md datasource.MetadataResponse
		d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "cloudsigma"}, &md)
		dataSourceNames = append(dataSourceNames, md.TypeName)
		var out datasource.SchemaResponse
		d.Schema(context.Background(), datasource.SchemaRequest{}, &out)
		if out.Diagnostics.HasError() || len(out.Schema.Attributes) == 0 {
			t.Errorf("invalid data source schema for %q: %v", md.TypeName, out.Diagnostics)
		}
	}
	for _, newR := range rs {
		r := newR()
		var md resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "cloudsigma"}, &md)
		resourceNames = append(resourceNames, md.TypeName)
		var out resource.SchemaResponse
		r.Schema(context.Background(), resource.SchemaRequest{}, &out)
		if out.Diagnostics.HasError() || len(out.Schema.Attributes) == 0 {
			t.Errorf("invalid resource schema for %q: %v", md.TypeName, out.Diagnostics)
		}
	}

	slices.Sort(dataSourceNames)
	slices.Sort(resourceNames)
	if !slices.Equal(dataSourceNames, wantDataSources) {
		t.Errorf("data source registrations differ:\n got %q\nwant %q", dataSourceNames, wantDataSources)
	}
	if !slices.Equal(resourceNames, wantResources) {
		t.Errorf("resource registrations differ:\n got %q\nwant %q", resourceNames, wantResources)
	}
}
