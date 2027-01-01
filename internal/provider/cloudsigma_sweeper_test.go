package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

func TestMain(m *testing.M) {
	resource.TestMain(m)
}

func sharedClient(_ string) (*cloudsigmaapi.Client, error) {
	location := os.Getenv("CLOUDSIGMA_LOCATION")
	if location == "" {
		return nil, fmt.Errorf("empty CLOUDSIGMA_LOCATION")
	}

	username := os.Getenv("CLOUDSIGMA_USERNAME")
	if username == "" {
		return nil, fmt.Errorf("CLOUDSIGMA_USERNAME must be set for acceptance tests")
	}

	password := os.Getenv("CLOUDSIGMA_PASSWORD")
	if password == "" {
		return nil, fmt.Errorf("CLOUDSIGMA_PASSWORD must be set for acceptance tests")
	}

	return cloudsigmaapi.New(location, username, password, "terraform-provider-cloudsigma/sweeper")
}
