package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestMergeNetworkMetaPreservesUnmanagedStringKeys(t *testing.T) {
	got, err := mergeNetworkMeta(map[string]interface{}{"keep": "remote", "other": "untouched"}, map[string]types.String{"name": types.StringValue("edge"), "keep": types.StringValue("managed")})
	if err != nil || got["keep"] != "managed" || got["name"] != "edge" || got["other"] != "untouched" {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if !networkMetaMatches(got, map[string]types.String{"name": types.StringValue("edge")}) {
		t.Fatal("managed keys should match")
	}
	if networkMetaMatches(got, map[string]types.String{"name": types.StringValue("stale")}) {
		t.Fatal("drift not detected")
	}
}

func TestMergeNetworkMetaRejectsUnsafeValues(t *testing.T) {
	for _, remote := range []map[string]interface{}{{"count": float64(3)}, nil} {
		if _, err := mergeNetworkMeta(remote, map[string]types.String{"bad": types.StringUnknown()}); err == nil {
			t.Fatal("expected rejection of unknown or unsafe metadata")
		}
	}
	if _, err := mergeNetworkMeta(map[string]interface{}{"count": float64(3)}, map[string]types.String{"name": types.StringValue("edge")}); err == nil {
		t.Fatal("expected rejection of non-string remote value")
	}
}
