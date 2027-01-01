package cloudsigmaapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
)

var virtualRouterID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// VirtualRouter is the safe, independently usable projection of a virtual-router
// GET. Configuration is deliberately excluded because it can contain credentials
// and VPN material; this projection is not full SDK field parity.
type VirtualRouter struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Status string `json:"status,omitempty"`
	State  string `json:"state,omitempty"`
}

func (c *Client) VirtualRouter(ctx context.Context, id string) (VirtualRouter, error) {
	if !virtualRouterID.MatchString(id) {
		return VirtualRouter{}, &Error{Category: "transport"}
	}
	v, err := c.getLibraryDrives(ctx, virtualRouterEndpoint, "virtual_routers/"+id+"/")
	if err != nil {
		return VirtualRouter{}, err
	}
	router := v.(VirtualRouter)
	if router.ID != id {
		return VirtualRouter{}, &Error{Category: "decode_error"}
	}
	return router, nil
}

func decodeVirtualRouter(b []byte) (VirtualRouter, error) {
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&raw); err != nil || raw == nil {
		return VirtualRouter{}, fmt.Errorf("invalid virtual router object")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return VirtualRouter{}, fmt.Errorf("trailing JSON")
	}
	var r VirtualRouter
	decodeString := func(key string, target *string) error {
		value, ok := raw[key]
		if !ok {
			return nil
		}
		if string(value) == "null" {
			return fmt.Errorf("null virtual router field")
		}
		if err := json.Unmarshal(value, target); err != nil {
			return fmt.Errorf("invalid virtual router field")
		}
		return nil
	}
	var id, uuid string
	if err := decodeString("id", &id); err != nil {
		return VirtualRouter{}, err
	}
	if err := decodeString("uuid", &uuid); err != nil {
		return VirtualRouter{}, err
	}
	if id != "" && uuid != "" && id != uuid {
		return VirtualRouter{}, fmt.Errorf("conflicting virtual router identity")
	}
	r.ID = uuid
	if r.ID == "" {
		r.ID = id
	}
	if err := decodeString("name", &r.Name); err != nil {
		return VirtualRouter{}, err
	}
	if err := decodeString("status", &r.Status); err != nil {
		return VirtualRouter{}, err
	}
	if err := decodeString("state", &r.State); err != nil {
		return VirtualRouter{}, err
	}
	if r.ID == "" {
		return VirtualRouter{}, fmt.Errorf("virtual router response has no identity")
	}
	return r, nil
}
