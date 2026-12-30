package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

func init() {
	resource.AddTestSweepers("cloudsigma_server", &resource.Sweeper{
		Name: "cloudsigma_server",
		F: func(region string) error {
			client, err := sharedClient(region)
			if err != nil {
				return err
			}
			return sweepServers(context.Background(), client)
		},
	})
	resource.AddTestSweepers("cloudsigma_drive", &resource.Sweeper{
		Name: "cloudsigma_drive",
		// A drive cannot be deleted while a server uses it.
		Dependencies: []string{"cloudsigma_server", "cloudsigma_snapshot"},
		F: func(region string) error {
			client, err := sharedClient(region)
			if err != nil {
				return err
			}
			return sweepDrives(context.Background(), client)
		},
	})
}

// sweepServers deletes test servers. It reports every one left behind, because
// they keep costing money.
func sweepServers(ctx context.Context, client *cloudsigmaapi.Client) error {
	servers, err := client.Servers(ctx)
	if err != nil {
		return fmt.Errorf("getting server list: %w", err)
	}
	var failures []error
	for _, server := range servers {
		if !strings.HasPrefix(server.Name, accTestPrefix) {
			continue
		}
		slog.Info("Deleting cloudsigma_server", "name", server.Name, "uuid", server.UUID)
		_, err := stopRunningServers(ctx, client, []cloudsigmaapi.ResourceLink{{UUID: server.UUID}})
		if err == nil {
			err = client.DeleteServer(ctx, server.UUID)
		}
		if err != nil && !isNotFound(err) {
			failures = append(failures, fmt.Errorf("server %s (%s) not deleted: %w", server.Name, server.UUID, err))
		}
	}
	return errors.Join(failures...)
}

// sweepDrives deletes test drives and reports every one left behind.
func sweepDrives(ctx context.Context, client *cloudsigmaapi.Client) error {
	drives, err := client.Drives(ctx, "")
	if err != nil {
		return fmt.Errorf("getting drive list: %w", err)
	}
	var failures []error
	for _, drive := range drives {
		if !strings.HasPrefix(drive.Name, accTestPrefix) {
			continue
		}
		slog.Info("Deleting cloudsigma_drive", "name", drive.Name, "uuid", drive.UUID)
		if err := client.DeleteDrive(ctx, drive.UUID); err != nil && !isNotFound(err) {
			failures = append(failures, fmt.Errorf("drive %s (%s) not deleted: %w", drive.Name, drive.UUID, err))
		}
	}
	return errors.Join(failures...)
}

// Sweepers must never touch a resource without the test prefix, and must not
// hide a failed deletion.
func TestOfflineSweepers(t *testing.T) {
	const stop = "POST servers/on/action/?do=stop"
	for _, refused := range []bool{false, true} {
		status := "running"
		var changes []string
		client := n28Client(t, fixtureRT(func(r *http.Request) (*http.Response, error) {
			route := r.Method + " " + strings.TrimPrefix(r.URL.RequestURI(), "/api/2.0/")
			if r.Method != http.MethodGet {
				changes = append(changes, route)
			}
			code, body := http.StatusOK, ""
			switch route {
			case "GET servers/detail/?limit=0":
				body = `{"objects":[{"uuid":"live","name":"production"},{"uuid":"on","name":"tf-acc-test-on"},{"uuid":"off","name":"tf-acc-test-off"}]}`
			case "GET drives/detail/?limit=0":
				body = `{"objects":[{"uuid":"live","name":"my-tf-acc-test"},{"uuid":"disk","name":"tf-acc-test-disk"}]}`
			case "GET servers/on/":
				body = fmt.Sprintf(`{"uuid":"on","status":%q}`, status)
			case "GET servers/off/":
				body = `{"uuid":"off","status":"stopped"}`
			case stop:
				if refused {
					code = http.StatusInternalServerError
				} else {
					status, code, body = "stopped", http.StatusAccepted, `{"action":"stop","result":"success","uuid":"operation"}`
				}
			case "DELETE servers/on/", "DELETE servers/off/", "DELETE drives/disk/":
				code = http.StatusNoContent
			default:
				t.Errorf("unexpected request %s", route)
				code = http.StatusNotFound
			}
			return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}))
		if err := sweepServers(context.Background(), client); (err != nil) != refused {
			t.Fatal(refused, err)
		}
		if err := sweepDrives(context.Background(), client); err != nil {
			t.Fatal(err)
		}
		want := []string{stop, "DELETE servers/on/", "DELETE servers/off/", "DELETE drives/disk/"}
		if refused {
			want = []string{stop, "DELETE servers/off/", "DELETE drives/disk/"}
		}
		if !reflect.DeepEqual(changes, want) {
			t.Fatalf("refused=%v changes %q", refused, changes)
		}
	}
}
