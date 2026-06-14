package energidataservice_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tamnd/energidataservice-cli/energidataservice"
)

func newTestClient(srv *httptest.Server) *energidataservice.Client {
	cfg := energidataservice.DefaultConfig()
	cfg.BaseURL = srv.URL
	cfg.Rate = 0
	return energidataservice.NewClientWithConfig(cfg)
}

func makeCO2Response(records []map[string]any) []byte {
	b, _ := json.Marshal(map[string]any{
		"records": records,
		"total":   len(records),
	})
	return b
}

func TestGetCO2(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(makeCO2Response([]map[string]any{
			{"Minutes5UTC": "2026-06-14T18:35:00", "CO2Emission": 53.0, "PriceArea": "DK1"},
			{"Minutes5UTC": "2026-06-14T18:35:00", "CO2Emission": 68.0, "PriceArea": "DK2"},
		}))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	records, err := c.GetCO2(context.Background(), "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("got %d records, want 2", len(records))
	}
	if records[0].Area != "DK1" {
		t.Errorf("records[0].Area = %q, want DK1", records[0].Area)
	}
	if records[0].CO2 != 53.0 {
		t.Errorf("records[0].CO2 = %v, want 53.0", records[0].CO2)
	}
	if records[1].CO2 != 68.0 {
		t.Errorf("records[1].CO2 = %v, want 68.0", records[1].CO2)
	}
}

func TestGetProduction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		recs := []map[string]any{
			{
				"Minutes5UTC":       "2026-06-14T18:35:00",
				"PriceArea":         "DK1",
				"SolarPower":        200.57,
				"OffshoreWindPower": 812.5,
				"OnshoreWindPower":  500.0,
				"CentralPower":      100.0,
				"LocalPower":        50.0,
			},
		}
		b, _ := json.Marshal(map[string]any{"records": recs, "total": 1})
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	records, err := c.GetProduction(context.Background(), "DK1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
	r := records[0]
	if r.Solar != 200.57 {
		t.Errorf("Solar = %v, want 200.57", r.Solar)
	}
	if r.WindOff != 812.5 {
		t.Errorf("WindOff = %v, want 812.5", r.WindOff)
	}
	if r.WindOn != 500.0 {
		t.Errorf("WindOn = %v, want 500.0", r.WindOn)
	}
	wantTotal := 200.57 + 812.5 + 500.0 + 100.0 + 50.0
	if r.Total != wantTotal {
		t.Errorf("Total = %v, want %v", r.Total, wantTotal)
	}
}

func TestGetPrices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		recs := []map[string]any{
			{
				"HourUTC":      "2026-06-14T18:00:00",
				"PriceArea":    "DK1",
				"SpotPriceDKK": 350.0,
				"SpotPriceEUR": 47.0,
			},
		}
		b, _ := json.Marshal(map[string]any{"records": recs, "total": 1})
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	records, err := c.GetPrices(context.Background(), "", "", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
	r := records[0]
	if r.Price != 47.0 {
		t.Errorf("Price = %v, want 47.0", r.Price)
	}
	if r.Currency != "EUR" {
		t.Errorf("Currency = %q, want EUR", r.Currency)
	}
}

func TestAreaFilter(t *testing.T) {
	var gotURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		b, _ := json.Marshal(map[string]any{"records": []any{}, "total": 0})
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	_, _ = c.GetCO2(context.Background(), "DK1", 5)

	if gotURL == "" {
		t.Fatal("no request received")
	}
	// filter param must appear in the query
	if !contains(gotURL, "filter") {
		t.Errorf("query %q does not contain 'filter'", gotURL)
	}
	if !contains(gotURL, "DK1") {
		t.Errorf("query %q does not contain 'DK1'", gotURL)
	}
}

func TestRetry503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		b, _ := json.Marshal(map[string]any{"records": []any{}, "total": 0})
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	cfg := energidataservice.DefaultConfig()
	cfg.BaseURL = srv.URL
	cfg.Rate = 0
	cfg.Retries = 5
	c := energidataservice.NewClientWithConfig(cfg)

	start := time.Now()
	_, err := c.GetCO2(context.Background(), "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func contains(s, sub string) bool {
	return len(s) > 0 && len(sub) > 0 && (s == sub || len(s) >= len(sub) &&
		func() bool {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}
