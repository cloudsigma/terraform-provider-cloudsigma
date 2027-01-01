package cloudsigmaapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

// VirtualRouterField is metadata-only schema information for an allowlisted
// non-secret field. It intentionally has no default-value property.
type VirtualRouterField struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	ReadOnly bool   `json:"read_only"`
	Required bool   `json:"required"`
	HelpText string `json:"help_text,omitempty"`
}
type VirtualRouterSchema struct {
	Fields []VirtualRouterField `json:"fields"`
}

var virtualRouterSchemaAllowlist = map[string]bool{
	"applied_configuration_version": true, "config_error_code": true,
	"config_status": true, "desired_configuration_version": true,
	"registration_status": true, "resource_uri": true, "state": true,
	"status": true, "type": true, "uuid": true,
}

func (c *Client) VirtualRouterSchema(ctx context.Context) (VirtualRouterSchema, error) {
	v, err := c.getLibraryDrives(ctx, virtualRouterSchemaEndpoint, "virtual_routers/schema/")
	if err != nil {
		return VirtualRouterSchema{}, err
	}
	return v.(VirtualRouterSchema), nil
}

func decodeVirtualRouterSchema(b []byte) (VirtualRouterSchema, error) {
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&raw); err != nil || raw == nil {
		return VirtualRouterSchema{}, fmt.Errorf("invalid virtual router schema")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return VirtualRouterSchema{}, fmt.Errorf("trailing JSON")
	}
	// Deployed schemas use a fields envelope. Also accept direct field maps.
	if nested, ok := raw["fields"]; ok {
		var inner map[string]json.RawMessage
		if err := json.Unmarshal(nested, &inner); err != nil || inner == nil {
			return VirtualRouterSchema{}, fmt.Errorf("invalid fields envelope")
		}
		raw = inner
	}
	fields := make([]VirtualRouterField, 0, len(virtualRouterSchemaAllowlist))
	for name := range virtualRouterSchemaAllowlist {
		item, ok := raw[name]
		if !ok {
			continue
		}
		var meta struct {
			Type     string `json:"type"`
			ReadOnly *bool  `json:"readonly"`
			Required *bool  `json:"required"`
			HelpText string `json:"help_text"`
		}
		if err := json.Unmarshal(item, &meta); err != nil || meta.Type == "" || meta.ReadOnly == nil || meta.Required == nil {
			return VirtualRouterSchema{}, fmt.Errorf("invalid virtual router schema field")
		}
		if meta.Type != "string" && meta.Type != "integer" {
			return VirtualRouterSchema{}, fmt.Errorf("unsupported virtual router schema type")
		}
		fields = append(fields, VirtualRouterField{Name: name, Type: meta.Type, ReadOnly: *meta.ReadOnly, Required: *meta.Required, HelpText: meta.HelpText})
	}
	if len(fields) == 0 {
		return VirtualRouterSchema{}, fmt.Errorf("no supported fields in schema")
	}
	sort.Slice(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name })
	return VirtualRouterSchema{Fields: fields}, nil
}
