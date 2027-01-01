package provider

import (
	"testing"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

func TestNetworkMetaRequiresExplicitProjection(t *testing.T) {
	m, tags := map[string]interface{}{}, []cloudsigmaapi.Tag{}
	if completeNetworkProjection(nil, nil) || completeNetworkProjection(nil, tags) || completeNetworkProjection(m, nil) || !completeNetworkProjection(m, tags) {
		t.Fatal("missing data and an explicitly empty projection must differ")
	}
}
