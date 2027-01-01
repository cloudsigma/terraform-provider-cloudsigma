package provider

import (
	"context"
	"fmt"

	"github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"
)

// stopRunningServers stops the servers that are on and returns the ones to start again.
// It also returns those already stopped when a later one fails.
func stopRunningServers(ctx context.Context, native *cloudsigmaapi.Client, servers []cloudsigmaapi.ResourceLink) ([]string, error) {
	var stopped []string
	for _, link := range servers {
		server, err := native.Server(ctx, link.UUID)
		if isNotFound(err) {
			continue
		}
		if err != nil {
			return stopped, fmt.Errorf("server %s: %w", link.UUID, err)
		}
		switch server.Status {
		case "stopped":
			continue
		case "stopping":
			// Something else is stopping it, so leave it off afterwards.
			_, err = native.WaitServerStopped(ctx, link.UUID, 0, 0)
		default:
			// The stop may take effect even if confirming it fails.
			stopped = append(stopped, link.UUID)
			_, err = native.StopServerAndWaitStopped(ctx, link.UUID, 0, 0)
		}
		if err != nil {
			return stopped, fmt.Errorf("server %s: %w", link.UUID, err)
		}
	}
	return stopped, nil
}

// startServerAgain starts a server that stopRunningServers turned off. A refused stop leaves
// the server running, and a slow one may still be in progress.
func startServerAgain(ctx context.Context, native *cloudsigmaapi.Client, uuid string) error {
	server, err := native.Server(ctx, uuid)
	if err != nil {
		return err
	}
	switch server.Status {
	case "running":
		return nil
	case "starting":
		_, err = native.WaitServerRunning(ctx, uuid, 0, 0)
		return err
	case "stopping":
		if _, err := native.WaitServerStopped(ctx, uuid, 0, 0); err != nil {
			return err
		}
	}
	_, err = native.StartServerAndWaitRunning(ctx, uuid, 0, 0)
	return err
}
