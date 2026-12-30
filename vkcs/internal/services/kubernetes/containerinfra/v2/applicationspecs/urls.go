package applicationspecs

import (
	"net/url"

	"github.com/gophercloud/gophercloud"
)

func collectionURL(c *gophercloud.ServiceClient, clusterID string) string {
	return c.ServiceURL("clusters", url.PathEscape(clusterID), "applications_specs")
}

func specURL(c *gophercloud.ServiceClient, clusterID, identifier string) string {
	return collectionURL(c, clusterID) + "/" + url.PathEscape(identifier)
}
