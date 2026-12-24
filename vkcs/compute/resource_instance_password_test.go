package compute

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gophercloud/gophercloud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newServerPasswordClient(t *testing.T, handler http.HandlerFunc) *gophercloud.ServiceClient {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	return &gophercloud.ServiceClient{
		ProviderClient: &gophercloud.ProviderClient{},
		Endpoint:       srv.URL + "/",
	}
}

func TestGetServerPasswordData_blankUntilTimeout(t *testing.T) {
	client := newServerPasswordClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"password": ""}`)
	})

	_, err := getServerPasswordData(context.Background(), client, "server-id", time.Second)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "server-id")
	assert.Contains(t, err.Error(), "Linux")
	assert.Contains(t, err.Error(), "get_password_data")
	assert.Contains(t, err.Error(), "key_pair")
	assert.Contains(t, err.Error(), "admin_pass")
}

func TestGetServerPasswordData_publishedWhileWaiting(t *testing.T) {
	requests := 0
	client := newServerPasswordClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/servers/server-id/os-server-password", r.URL.Path)
		requests++
		if requests == 1 {
			_, _ = fmt.Fprint(w, `{"password": ""}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"password": "encrypted"}`)
	})

	passwordData, err := getServerPasswordData(context.Background(), client, "server-id", 10*time.Second)

	require.NoError(t, err)
	assert.Equal(t, "encrypted", passwordData)
	assert.Equal(t, 2, requests)
}

func TestGetServerPasswordData_apiError(t *testing.T) {
	client := newServerPasswordClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})

	_, err := getServerPasswordData(context.Background(), client, "server-id", 10*time.Second)

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "admin_pass")
}
