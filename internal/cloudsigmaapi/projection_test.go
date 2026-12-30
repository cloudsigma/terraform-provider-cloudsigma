package cloudsigmaapi

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

//go:embed testdata/projections.json
var projections []byte

// expectProjection compares a decoded response with testdata/projections.json.
// The file maps each test and API response to the fields the provider must see.
// "error" marks a response that must be refused. The values were recorded from
// cloudsigma-sdk-go v0.15.2-0.20261012002246-888f2cf2d358 before it was removed,
// so they stay independent of this package.
func expectProjection(t *testing.T, response string, got any, err error, ignored ...string) {
	t.Helper()
	var expected map[string]map[string]json.RawMessage
	if e := json.Unmarshal(projections, &expected); e != nil {
		t.Fatal(e)
	}
	name, _, _ := strings.Cut(t.Name(), "/")
	raw, ok := expected[name][response]
	if !ok {
		t.Fatalf("no expected projection for %s", response)
	}
	if string(raw) == `"error"` {
		if err == nil {
			t.Fatalf("accepted %s", response)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	// Numbers are compared as written, so rounding is a failure.
	exact := func(document []byte) (value any) {
		decoder := json.NewDecoder(bytes.NewReader(document))
		decoder.UseNumber()
		if e := decoder.Decode(&value); e != nil {
			t.Fatal(e)
		}
		return value
	}
	have := exact(data)
	if fields, ok := have.(map[string]any); ok {
		for _, key := range ignored {
			delete(fields, key)
		}
	}
	if !reflect.DeepEqual(have, exact(raw)) {
		t.Fatalf("got %s\nwant %s", data, raw)
	}
}
