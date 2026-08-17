package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// confirmBookingHTTP drives a battery booking to the confirmed state over HTTP
// and returns the booking and storage ids.
func confirmBookingHTTP(t *testing.T, srv *httptest.Server, voyageID, storageID, container string) string {
	t.Helper()
	resp, body := doJSON(t, srv, "POST", "/api/v1/bookings", map[string]any{
		"idempotency_key": container,
		"cargo_owner_id":  "OWNER-" + container,
		"voyage_id":       voyageID,
		"container_id":    container,
		"cargo_type":      "battery",
		"description":     "power battery",
		"weight_kg":       1000,
		"un_number":       "UN3480",
		"destination":     "Rotterdam",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create booking: status %d body %v", resp.StatusCode, body)
	}
	id := body["id"].(string)

	cert := map[string]any{
		"id":         "DGC-" + container,
		"un_number":  "UN3480",
		"issued_at":  time.Date(2026, 8, 1, 8, 0, 0, 0, time.UTC).Format(time.RFC3339),
		"expires_at": time.Date(2027, 8, 1, 8, 0, 0, 0, time.UTC).Format(time.RFC3339),
	}
	pack := map[string]any{"items": []map[string]any{{"description": "battery", "quantity": 1, "weight_kg": 1000}}}
	steps := []struct {
		path string
		body any
	}{
		{"/documents", map[string]any{"forwarder_id": "FWD-1", "dg_certificate": cert, "packing_list": pack}},
		{"/storage", map[string]any{"storage_location_id": storageID}},
		{"/space", nil},
		{"/deposit", map[string]any{"amount": 5000, "idempotency_key": "DEP-" + container}},
		{"/bind-bill", map[string]any{"bill_of_lading_id": "BL-" + container, "consignee_id": "CONS-" + container}},
		{"/customs/release", nil},
		{"/confirm", nil},
	}
	for _, step := range steps {
		resp, body = doJSON(t, srv, "POST", "/api/v1/bookings/"+id+step.path, step.body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d body %v", step.path, resp.StatusCode, body)
		}
	}
	if body["state"] != "confirmed" {
		t.Fatalf("state = %v, want confirmed", body["state"])
	}
	return id
}

// TestHTTPRefusedCancelKeepsResourcesAllocated asserts the API refusing a
// cancellation leaves capacity, storage and the deposit untouched.
func TestHTTPRefusedCancelKeepsResourcesAllocated(t *testing.T) {
	srv, _ := newTestServer(t)
	departure := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	cutoff := time.Date(2026, 9, 25, 8, 0, 0, 0, time.UTC)
	_, body := doJSON(t, srv, "POST", "/api/v1/voyages", map[string]any{
		"vessel_name":   "Arctic Sea",
		"voyage_number": "AE-300",
		"departure_at":  departure.Format(time.RFC3339),
		"cutoff_at":     cutoff.Format(time.RFC3339),
		"destinations":  []string{"Rotterdam", "Hamburg", "Gdynia"},
		"dg_capacity":   2,
		"gen_capacity":  2,
	})
	voyageID := body["id"].(string)
	_, body = doJSON(t, srv, "POST", "/api/v1/storage-locations", map[string]any{"zone": "DG-A", "capacity": 2})
	storageID := body["id"].(string)

	id := confirmBookingHTTP(t, srv, voyageID, storageID, "CNTR-A")

	resp, body := doJSON(t, srv, "POST", "/api/v1/bookings/"+id+"/cancel", map[string]any{
		"reason": "late cancellation attempt",
	})
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("cancelling a confirmed booking must be refused, got 200 body %v", body)
	}

	resp, body = doJSON(t, srv, "GET", "/api/v1/bookings/"+id, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get booking: status %d", resp.StatusCode)
	}
	if body["state"] != "confirmed" {
		t.Fatalf("state = %v, want confirmed", body["state"])
	}
	if body["storage_locked"] != true {
		t.Fatalf("storage_locked = %v, want true", body["storage_locked"])
	}

	resp, body = doJSON(t, srv, "GET", "/api/v1/voyages/"+voyageID+"/capacity", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("capacity: status %d", resp.StatusCode)
	}
	if int(body["available_dg"].(float64)) != 1 {
		t.Fatalf("available_dg = %v, want 1 – the confirmed slot must stay taken", body["available_dg"])
	}

	resp, body = doJSON(t, srv, "GET", "/api/v1/bookings/"+id+"/deposit", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get deposit: status %d", resp.StatusCode)
	}
	if body["status"] != "confirmed" {
		t.Fatalf("deposit status = %v, want confirmed – no refund should have been issued", body["status"])
	}

	resp, body = doJSON(t, srv, "GET", "/api/v1/storage-locations", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list storage: status %d", resp.StatusCode)
	}
	_ = body
}
