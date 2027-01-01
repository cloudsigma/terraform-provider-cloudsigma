package cloudsigmaapi

import (
	"context"
	"encoding/json"
	"time"
)

// ReadRemoteSnapshot fetches one remote snapshot by its explicit identifier.
// The remote-snapshot endpoint is kept separate from the ordinary snapshot route.
func (c *Client) ReadRemoteSnapshot(ctx context.Context, uuid string) (*RemoteSnapshot, error) {
	if !driveSegment.MatchString(uuid) {
		return nil, &Error{Category: "transport"}
	}
	v, err := c.getLibraryDrives(ctx, remoteSnapshotEndpoint, "remotesnapshots/"+uuid+"/")
	if err != nil {
		return nil, err
	}
	result := v.(*RemoteSnapshot)
	if result.UUID != uuid {
		return nil, &Error{Category: "decode_error"}
	}
	return result, nil
}

func decodeRemoteSnapshot(body []byte) (*RemoteSnapshot, error) {
	var v RemoteSnapshot
	if err := json.Unmarshal(body, &v); err != nil || !driveSegment.MatchString(v.UUID) || (v.Timestamp != "" && !validRemoteSnapshotTimestamp(v.Timestamp)) || (v.AllocatedSize != nil && *v.AllocatedSize < 0) {
		return nil, &Error{Category: "decode_error"}
	}
	return &v, nil
}

func validRemoteSnapshotTimestamp(value string) bool {
	_, err := time.Parse("2006-01-02 15:04:05.999999-07:00", value)
	return err == nil
}
