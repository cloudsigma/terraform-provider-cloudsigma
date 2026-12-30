package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

func TestAccCloudSigmaServer_basic(t *testing.T) {
	var server cloudsigmaapi.Server
	serverName := fmt.Sprintf("tf-acc-test-%s", acctest.RandString(10))
	tagName := fmt.Sprintf("tf-acc-test-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories,
		CheckDestroy:             testAccCheckCloudSigmaServerDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudSigmaServerConfig_basic(serverName),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckCloudSigmaServerExists("cloudsigma_server.test", &server),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "cpu", "2000"),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "memory", "536870912"),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "name", serverName),
					resource.TestCheckResourceAttrSet("cloudsigma_server.test", "resource_uri"),
				),
			},
			{
				Config: testAccCloudSigmaServerConfig_addTag(tagName, serverName),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckCloudSigmaServerExists("cloudsigma_server.test", &server),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "tags.#", "1"),
				),
			},
			{
				Config: testAccCloudSigmaServerConfig_noTag(serverName),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckCloudSigmaServerExists("cloudsigma_server.test", &server),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "tags.#", "0"),
				),
			},
		},
	})
}

func TestAccCloudSigmaServer_emptySSH(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories,
		CheckDestroy:             testAccCheckCloudSigmaServerDestroy,
		Steps: []resource.TestStep{
			{
				Config:      testAccCloudSigmaServerConfig_emptySSHKey(),
				ExpectError: regexp.MustCompile("string length must be at least 1"),
			},
		},
	})
}

func TestAccCloudSigmaServer_emptyTag(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories,
		CheckDestroy:             testAccCheckCloudSigmaServerDestroy,
		Steps: []resource.TestStep{
			{
				Config:      testAccCloudSigmaServerConfig_emptyTag(),
				ExpectError: regexp.MustCompile("string length must be at least 1"),
			},
		},
	})
}

func TestAccCloudSigmaServer_smp(t *testing.T) {
	var server cloudsigmaapi.Server
	serverName := fmt.Sprintf("tf-acc-test-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories,
		CheckDestroy:             testAccCheckCloudSigmaServerDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudSigmaServerConfig_basic(serverName),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckCloudSigmaServerExists("cloudsigma_server.test", &server),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "cpu", "2000"),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "memory", "536870912"),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "name", serverName),
					resource.TestCheckResourceAttrSet("cloudsigma_server.test", "resource_uri"),
				),
			},
			{
				Config: testAccCloudSigmaServerConfig_addSMP(),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckCloudSigmaServerExists("cloudsigma_server.test", &server),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "smp", "2"),
				),
			},
		},
	})
}

func TestAccCloudSigmaServer_invalidSMP(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories,
		CheckDestroy:             testAccCheckCloudSigmaServerDestroy,
		Steps: []resource.TestStep{
			{
				Config:      testAccCloudSigmaServerConfig_invalidSMP(),
				ExpectError: regexp.MustCompile("the minimum amount of cpu per smp is .*"),
			},
		},
	})
}

func TestAccCloudSigmaServer_withDrive(t *testing.T) {
	var server cloudsigmaapi.Server
	var drive cloudsigmaapi.Drive
	serverName := fmt.Sprintf("tf-acc-test-%s", acctest.RandString(10))
	driveName := fmt.Sprintf("tf-acc-test-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories,
		CheckDestroy:             testAccCheckCloudSigmaServerDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudSigmaServerConfig_withDrive(serverName, driveName),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckCloudSigmaServerExists("cloudsigma_server.test", &server),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "cpu", "2000"),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "memory", "536870912"),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "name", serverName),
					resource.TestCheckResourceAttrSet("cloudsigma_server.test", "resource_uri"),

					testAccCheckCloudSigmaDriveExists("cloudsigma_drive.test", &drive),
					resource.TestCheckResourceAttr("cloudsigma_drive.test", "name", driveName),
					resource.TestCheckResourceAttr("cloudsigma_drive.test", "size", "5368709120"),
				),
			},
			{
				Config: testAccCloudSigmaServerConfig_changeDriveSize(serverName, driveName),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckCloudSigmaServerExists("cloudsigma_server.test", &server),

					testAccCheckCloudSigmaDriveExists("cloudsigma_drive.test", &drive),
					resource.TestCheckResourceAttr("cloudsigma_drive.test", "size", "16106127360"),
				),
			},
		},
	})
}

func TestAccCloudSigmaServer_withMeta(t *testing.T) {
	var server cloudsigmaapi.Server
	serverName := fmt.Sprintf("tf-acc-test-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories,
		CheckDestroy:             testAccCheckCloudSigmaServerDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudSigmaServerConfig_withMeta(serverName),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckCloudSigmaServerExists("cloudsigma_server.test", &server),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "meta.%", "2"),
				),
			},
			{
				Config: testAccCloudSigmaServerConfig_changeMeta(serverName),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckCloudSigmaServerExists("cloudsigma_server.test", &server),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "meta.%", "3"),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "meta.base64_fields", "cloudinit-user-data"),
					resource.TestCheckResourceAttr("cloudsigma_server.test", "meta.random-key", "random-value"),
				),
			},
		},
	})
}

func testAccCheckCloudSigmaServerDestroy(s *terraform.State) error {
	client, err := sharedClient("testacc")
	if err != nil {
		return err
	}

	for _, rs := range s.RootModule().Resources {
		if rs.Type != "cloudsigma_server" {
			continue
		}

		server, err := client.Server(context.Background(), rs.Primary.ID)
		if err == nil && server.UUID == rs.Primary.ID {
			return fmt.Errorf("server (%s) still exists", rs.Primary.ID)
		}
	}

	return nil
}

func testAccCheckCloudSigmaServerExists(n string, server *cloudsigmaapi.Server) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("not found: %s", n)
		}

		if rs.Primary.ID == "" {
			return fmt.Errorf("no server ID is set")
		}

		client, err := sharedClient("testacc")
		if err != nil {
			return err
		}
		retrievedServer, err := client.Server(context.Background(), rs.Primary.ID)
		if err != nil {
			return err
		}

		if retrievedServer.UUID != rs.Primary.ID {
			return fmt.Errorf("server not found")
		}

		*server = *retrievedServer
		return nil
	}
}

func testAccCloudSigmaServerConfig_basic(serverName string) string {
	return fmt.Sprintf(`
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "%s"
  vnc_password = "VnC!Pa33w0rd"
}
`, serverName)
}

func testAccCloudSigmaServerConfig_addTag(tagName, serverName string) string {
	return fmt.Sprintf(`
resource "cloudsigma_tag" "test" {
  name = "%s"
}

resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "%s"
  vnc_password = "VnC!Pa33w0rd"

  tags = [cloudsigma_tag.test.id]
}
`, tagName, serverName)
}

func testAccCloudSigmaServerConfig_noTag(serverName string) string {
	return fmt.Sprintf(`
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "%s"
  vnc_password = "VnC!Pa33w0rd"

  tags = []
}
`, serverName)
}

func testAccCloudSigmaServerConfig_emptySSHKey() string {
	return `
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "server-with-invalid-empty-ssh-key-element"
  vnc_password = "VnC!Pa33w0rd"

  ssh_keys = [""]
}
`
}

func testAccCloudSigmaServerConfig_emptyTag() string {
	return `
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "server-with-invalid-empty-tag-element"
  vnc_password = "VnC!Pa33w0rd"

  tags = [""]
}
`
}

func testAccCloudSigmaServerConfig_addSMP() string {
	return `
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "server-with-invalid-empty-tag-element"
  smp          = 2
  vnc_password = "VnC!Pa33w0rd"
}
`
}

func testAccCloudSigmaServerConfig_invalidSMP() string {
	return `
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "server-with-invalid-empty-tag-element"
  smp          = 5
  vnc_password = "VnC!Pa33w0rd"
}
`
}

func testAccCloudSigmaServerConfig_withDrive(serverName, driveName string) string {
	return fmt.Sprintf(`
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "%s"
  vnc_password = "VnC!Pa33w0rd"
}

resource "cloudsigma_drive" "test" {
  media = "disk"
  name  = "%s"
  size  = 5 * 1024 * 1024 * 1024
}
`, serverName, driveName)
}

func testAccCloudSigmaServerConfig_changeDriveSize(serverName, driveName string) string {
	return fmt.Sprintf(`
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "%s"
  vnc_password = "VnC!Pa33w0rd"
}

resource "cloudsigma_drive" "test" {
  media = "disk"
  name  = "%s"
  size  = 15 * 1024 * 1024 * 1024
}
`, serverName, driveName)
}

func testAccCloudSigmaServerConfig_withMeta(serverName string) string {
	return fmt.Sprintf(`
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "%s"
  vnc_password = "VnC!Pa33w0rd"

  meta = {
    base64_fields = "cloudinit-user-data"
    cloudinit-user-data = "I2Nsb3VkLWNvbmZpZw=="
  }
}
`, serverName)
}

func testAccCloudSigmaServerConfig_changeMeta(serverName string) string {
	return fmt.Sprintf(`
resource "cloudsigma_server" "test" {
  cpu          = 2000
  memory       = 536870912
  name         = "%s"
  vnc_password = "VnC!Pa33w0rd"

  meta = {
    base64_fields = "cloudinit-user-data"
    cloudinit-user-data = "I2Nsb3VkLWNvbmZpZw=="
    random-key = "random-value"
  }
}
`, serverName)
}
