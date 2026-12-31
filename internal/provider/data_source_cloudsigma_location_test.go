package provider

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const locationAcceptanceEnv = "CLOUDSIGMA_LOCATION_FIXTURE"

func acceptanceLocationFixture(value string) (string, error) {
	if value == "" {
		return "ZRH", nil
	}
	if value != strings.TrimSpace(value) || len(value) < 1 || len(value) > 8 {
		return "", fmt.Errorf("%s must be a 1-8 character location ID without surrounding whitespace", locationAcceptanceEnv)
	}
	for _, r := range value {
		if !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return "", fmt.Errorf("%s must contain only ASCII letters and digits", locationAcceptanceEnv)
		}
	}
	return value, nil
}

func TestAcceptanceLocationFixture(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want string
		bad  bool
	}{
		{name: "default", want: "ZRH"},
		{name: "custom", in: "WDC", want: "WDC"},
		{name: "whitespace", in: " ZRH", bad: true},
		{name: "invalid punctuation", in: "zrh/other", bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := acceptanceLocationFixture(tc.in)
			if (err != nil) != tc.bad {
				t.Fatalf("fixture(%q) error=%v, want bad=%t", tc.in, err, tc.bad)
			}
			if err == nil && got != tc.want {
				t.Fatalf("fixture(%q)=%q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestAccDataSourceCloudSigmaLocation_basic(t *testing.T) {
	fixture, err := acceptanceLocationFixture(os.Getenv(locationAcceptanceEnv))
	if err != nil {
		t.Fatal(err)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories,

		Steps: []resource.TestStep{{
			Config: testAccCloudSigmaLocationDataSourceForFixture(fixture),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.cloudsigma_location.zrh", "api_endpoint"),
				resource.TestCheckResourceAttrSet("data.cloudsigma_location.zrh", "country_code"),
				resource.TestCheckResourceAttrSet("data.cloudsigma_location.zrh", "display_name"),
				resource.TestCheckResourceAttrSet("data.cloudsigma_location.zrh", "id"),
				resource.TestCheckResourceAttrSet("data.cloudsigma_location.zrh", "uuid"),
				resource.TestCheckResourceAttr("data.cloudsigma_location.zrh", "id", fixture),
				resource.TestCheckResourceAttr("data.cloudsigma_location.zrh", "uuid", fixture),
			),
		}},
	})
}

func TestAccDataSourceCloudSigmaLocation_expectError(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories,

		Steps: []resource.TestStep{
			{
				Config:      testAccCloudSigmaLocationDataSourceWithoutUUID(),
				ExpectError: regexp.MustCompile(`The attribute "uuid" must be defined.`),
			},
		},
	})
}

func TestAccDataSourceCloudSigmaLocation_upgradeFromSDK(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },

		Steps: []resource.TestStep{
			{
				ExternalProviders: map[string]resource.ExternalProvider{
					"cloudsigma": {
						VersionConstraint: "2.1.0",
						Source:            "cloudsigma/cloudsigma",
					},
				},
				Config: testAccCloudSigmaLocationDataSourceWithFilter(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudsigma_location.zrh", "id", "ZRH"),
				),
			},
			{
				ProtoV6ProviderFactories: testAccProviderFactories,
				Config:                   testAccCloudSigmaLocationDataSourceZRH(),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func testAccCloudSigmaLocationDataSourceZRH() string {
	return testAccCloudSigmaLocationDataSourceForFixture("ZRH")
}

func testAccCloudSigmaLocationDataSourceForFixture(fixture string) string {
	return fmt.Sprintf(`
data "cloudsigma_location" "zrh" {
  uuid = %q
}
`, fixture)
}

func testAccCloudSigmaLocationDataSourceWithFilter() string {
	return `
data "cloudsigma_location" "zrh" {
  filter {
    name   = "id"
    values = ["ZRH"]
  }
}
`
}

func testAccCloudSigmaLocationDataSourceWithoutUUID() string {
	return `
data "cloudsigma_location" "zrh" {}
`
}
