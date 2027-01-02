package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSetupRouter(t *testing.T) {
	handler := SetupRouter()

	tests := []struct {
		name           string
		method         string
		path           string
		expectedStatus int
	}{
		{
			name:           "Home endpoint",
			method:         http.MethodGet,
			path:           "/",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "Downstream endpoint",
			method:         http.MethodGet,
			path:           "/downstream",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "Healthz endpoint",
			method:         http.MethodGet,
			path:           "/healthz",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "Ready endpoint initially unavailable",
			method:         http.MethodGet,
			path:           "/ready",
			expectedStatus: http.StatusServiceUnavailable,
		},
		{
			name:           "Unknown route returns 404",
			method:         http.MethodGet,
			path:           "/rota-inexistente",
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "DELETE /process returns 405",
			method:         http.MethodDelete,
			path:           "/process",
			expectedStatus: http.StatusMethodNotAllowed,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rr := httptest.NewRecorder()

			handler.ServeHTTP(rr, req)

			if rr.Code != tc.expectedStatus {
				t.Errorf("%s %s: expected status %d, got %d", tc.method, tc.path, tc.expectedStatus, rr.Code)
			}
		})
	}
}
