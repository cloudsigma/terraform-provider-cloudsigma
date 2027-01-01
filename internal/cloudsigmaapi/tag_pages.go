package cloudsigmaapi

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

// AllTags enumerates tags for data-source lookups. It preserves the initial
// collection request and never uses URLs returned by the remote server.
func (c *Client) AllTags(ctx context.Context) ([]Tag, error) {
	const maxPages, maxItems = 1000, 100000
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	bad := &Error{Category: "inconsistent_tag_page"}
	var tags []Tag
	seen := make(map[string]struct{})
	expected := -1
	for n := 0; n < maxPages; n++ {
		if err := ctx.Err(); err != nil {
			return nil, remoteContextError(ctx, err)
		}
		route := "tags/"
		if n > 0 {
			route += "?limit=100&offset=" + strconv.Itoa(len(tags))
		}
		val, err := c.getLibraryDrivesContext(ctx, tagPageEndpoint, route, true)
		if err != nil {
			return nil, err
		}
		page := val.(tagPage)
		// Preserve legacy non-paginated envelopes only on the initial request.
		if page.Meta == nil {
			if n != 0 {
				return nil, bad
			}
			return page.Objects, nil
		}
		m := page.Meta
		if m.Offset == nil || *m.Offset != len(tags) || m.Total == nil || *m.Total < 0 || *m.Total > maxItems || page.Objects == nil {
			return nil, bad
		}
		if n == 0 {
			expected = *m.Total
		}
		if expected != *m.Total || len(page.Objects) > expected-len(tags) || (n > 0 && len(page.Objects) > 100) {
			return nil, bad
		}
		if m.Limit != nil && (*m.Limit < 0 || (*m.Limit > 0 && len(page.Objects) > *m.Limit)) {
			return nil, bad
		}
		for _, tag := range page.Objects {
			id := strings.ToLower(tag.UUID)
			if id == "" {
				return nil, bad
			}
			if _, ok := seen[id]; ok {
				return nil, bad
			}
			seen[id] = struct{}{}
		}
		tags = append(tags, page.Objects...)
		if len(tags) == expected {
			if m.Next != nil && *m.Next != "" {
				return nil, bad
			}
			return tags, nil
		}
		if len(page.Objects) == 0 {
			return nil, bad
		}
	}
	return nil, &Error{Category: "tag_page_limit"}
}

type tagPage struct {
	Objects []Tag `json:"objects"`
	Meta    *struct {
		Offset *int    `json:"offset"`
		Total  *int    `json:"total_count"`
		Limit  *int    `json:"limit"`
		Next   *string `json:"next"`
	} `json:"meta"`
}

func decodeTagPage(body []byte) (tagPage, error) {
	var page tagPage
	err := json.Unmarshal(body, &page)
	return page, err
}
