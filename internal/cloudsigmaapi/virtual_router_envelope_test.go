package cloudsigmaapi

import "testing"

func TestVirtualRouterSchemaEnvelope(t *testing.T) {
	body := []byte(`{"default_limit":20,"fields":{"uuid":{"type":"string","readonly":true,"required":true},"configuration":{"type":"related","default":"do-not-store"},"state":{"type":"string","readonly":true,"required":false}}}`)
	for i := 0; i < 20; i++ {
		got, err := decodeVirtualRouterSchema(body)
		if err != nil || len(got.Fields) != 2 || got.Fields[0].Name != "state" || got.Fields[1].Name != "uuid" {
			t.Fatalf("bad projection or order: %v, %v", got, err)
		}
	}
	for _, invalid := range []string{`{"fields":null}`, `{"fields":{}}`, `{"fields":[],"state":{}}`, `{"fields":{"configuration":{"type":"related"}}}`} {
		if _, err := decodeVirtualRouterSchema([]byte(invalid)); err == nil {
			t.Fatal("no usable schema")
		}
	}
}
