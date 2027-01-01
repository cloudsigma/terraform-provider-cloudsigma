package cloudsigmaapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"regexp"
)

var vlanUUIDSegment = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type NetworkMetaUpdate struct {
	Meta map[string]interface{} `json:"meta"`
}

// UpdateIPMeta sends the documented metadata-only PUT. It never writes
// attachment, subscription, network configuration, or tag fields.
func (c *Client) UpdateIPMeta(ctx context.Context, uuid string, meta map[string]interface{}) (*IP, error) {
	addr, parseErr := netip.ParseAddr(uuid)
	if parseErr != nil || !addr.Is4() || addr.String() != uuid {
		return nil, &Error{Category: "transport"}
	}
	var out IP
	if err := c.networkMetaPut(ctx, "ips/"+uuid+"/", meta, &out); err != nil {
		return nil, err
	}
	if out.UUID != uuid {
		return nil, &Error{Category: "decode_error"}
	}
	return &out, nil
}

// UpdateVLANMeta sends the documented metadata-only PUT. It never writes
// attachment, subscription, VLAN tags, or permissions.
func (c *Client) UpdateVLANMeta(ctx context.Context, uuid string, meta map[string]interface{}) (*VLAN, error) {
	if !vlanUUIDSegment.MatchString(uuid) {
		return nil, &Error{Category: "transport"}
	}
	var out VLAN
	if err := c.networkMetaPut(ctx, "vlans/"+uuid+"/", meta, &out); err != nil {
		return nil, err
	}
	if out.UUID != uuid {
		return nil, &Error{Category: "decode_error"}
	}
	return &out, nil
}

func (c *Client) networkMetaPut(ctx context.Context, route string, meta map[string]interface{}, out any) error {
	payload, err := json.Marshal(NetworkMetaUpdate{Meta: meta})
	if err != nil {
		return &Error{Category: "transport"}
	}
	if ctx == nil {
		return &Error{Category: "transport"}
	}
	bounded, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	ctx = bounded
	transport := c.transport
	if h, ok := transport.(*http.Client); ok {
		clone := *h
		clone.Timeout = requestTimeout
		transport = &clone
	}
	if err := ctx.Err(); err != nil {
		return remoteContextError(ctx, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.base+route, bytes.NewReader(payload))
	if err != nil {
		return &Error{Category: "transport"}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", c.userAgent)
	c.authenticate(req)
	resp, err := transport.Do(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return remoteContextError(ctx, err)
	}
	if resp == nil {
		return &Error{Category: "transport"}
	}
	if resp.StatusCode != http.StatusOK {
		return &Error{Category: "http_status", Status: resp.StatusCode, RequestID: requestID(resp.Header.Get("X-REQUEST-ID"))}
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
		return &Error{Category: "unsupported_encoding", Status: resp.StatusCode}
	}
	if resp.Body == nil {
		return &Error{Category: "decode_error", Status: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		return &Error{Category: "transport", Status: resp.StatusCode}
	}
	if len(body) > responseLimit {
		return &Error{Category: "response_too_large", Status: resp.StatusCode}
	}
	if err := ctx.Err(); err != nil {
		return remoteContextError(ctx, err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return &Error{Category: "decode_error", Status: resp.StatusCode}
	}
	return nil
}
