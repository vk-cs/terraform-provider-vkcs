package applicationspecs

import (
	"encoding/json"

	"github.com/gophercloud/gophercloud"
)

func List(c *gophercloud.ServiceClient, clusterID string) ([]Summary, error) {
	var result struct {
		Items []Summary `json:"application_specs"`
	}
	_, err := c.Get(collectionURL(c, clusterID), &result, nil)
	return result.Items, err
}

func Get(c *gophercloud.ServiceClient, clusterID, identifier string) (*Spec, error) {
	var result Spec
	_, err := c.Get(specURL(c, clusterID, identifier), &result, nil)
	return &result, err
}

func Update(c *gophercloud.ServiceClient, clusterID, identifier string, values map[string]json.RawMessage) (*Spec, error) {
	body := struct {
		Values map[string]json.RawMessage `json:"user_values"`
	}{Values: values}
	var result Spec
	_, err := c.Patch(specURL(c, clusterID, identifier), body, &result, &gophercloud.RequestOpts{OkCodes: []int{200}})
	return &result, err
}
