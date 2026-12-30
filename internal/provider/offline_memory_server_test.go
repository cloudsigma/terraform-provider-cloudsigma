package provider

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// serveInMemory answers the API client's requests with handler. It opens no
// socket, so tests that use it also run under the offline suite's network guard.
func serveInMemory(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	old := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = old })
	http.DefaultClient = &http.Client{Transport: fixtureRT(func(r *http.Request) (*http.Response, error) {
		request := r.Clone(r.Context())
		if request.Body == nil {
			request.Body = http.NoBody
		}
		recorder := httptest.NewRecorder()
		handler(recorder, request)
		response := recorder.Result()
		response.Request = r
		return response, nil
	})}
}
