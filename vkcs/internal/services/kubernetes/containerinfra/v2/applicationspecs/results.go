package applicationspecs

import "encoding/json"

type Summary struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Status            string `json:"status"`
	ResourceVersion   int64  `json:"resource_version,string"`
	UpdateTimestamp   string `json:"update_timestamp"`
	StatusMessage     string `json:"status_message"`
	StatusMessageCode int64  `json:"status_message_code,string"`
}

type Spec struct {
	Summary
	ClusterID         string                     `json:"cluster_id"`
	TemplateID        string                     `json:"app_template_id"`
	Type              string                     `json:"type"`
	Labels            map[string]string          `json:"labels"`
	CreationTimestamp string                     `json:"creation_timestamp"`
	UserValues        map[string]json.RawMessage `json:"user_values"`
}
