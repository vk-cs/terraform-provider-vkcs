package compute

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
)

func TestComputeInstancePreemptibleCreate(t *testing.T) {
	for name, value := range map[string]cty.Value{
		"omitted": cty.NullVal(cty.Bool), "false": cty.False, "true": cty.True,
	} {
		t.Run(name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "POST", r.Method)
				assert.Equal(t, "/servers", r.URL.Path)
				var body struct{ Server map[string]any }
				if assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
					if value.IsNull() {
						assert.NotContains(t, body.Server, "preemptible")
					} else {
						assert.Equal(t, value.True(), body.Server["preemptible"])
					}
				}
				http.Error(w, "captured create request", http.StatusBadRequest)
			}))
			t.Cleanup(api.Close)
			opts := clients.ConfigOpts{
				Token: "test", SkipAuth: true, IdentityEndpoint: api.URL,
				EndpointOverrides: map[string]any{"compute": api.URL + "/", "image": api.URL + "/"},
			}
			meta, err := opts.LoadAndValidate()
			require.NoError(t, err)

			resource := ResourceComputeInstance()
			block := resource.CoreConfigSchema()
			raw, err := block.CoerceValue(cty.ObjectVal(map[string]cty.Value{
				"name": cty.StringVal("vm"), "flavor_id": cty.StringVal("flavor"),
				"image_id": cty.StringVal("image"), "preemptible": value,
			}))
			require.NoError(t, err)
			diff, err := resource.Diff(t.Context(), nil, terraform.NewResourceConfigShimmed(raw, block), meta)
			require.NoError(t, err)
			diff.RawConfig = raw
			_, diags := resource.Apply(t.Context(), nil, diff, meta)
			require.True(t, diags.HasError())
			require.Contains(t, diags[0].Summary, "captured create request")
		})
	}
}

func TestComputeInstancePreemptibleCheckpointConflict(t *testing.T) {
	config := terraform.NewResourceConfigRaw(map[string]any{
		"name":          "vm",
		"checkpoint_id": "checkpoint",
		"preemptible":   false,
	})
	diags := ResourceComputeInstance().Validate(config)
	require.Len(t, diags, 1)
	require.True(t, diags.HasError())
	require.Contains(t, diags[0].Detail, `"checkpoint_id": conflicts with preemptible`)
}
