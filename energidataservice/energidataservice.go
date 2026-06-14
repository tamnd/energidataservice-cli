// Package energidataservice is the library behind the energidataservice command line:
// the HTTP client, request shaping, and the typed data models for the Danish
// electricity grid data from Energidataservice.dk. No API key required.
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public API throws under load.
package energidataservice

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// DefaultUserAgent identifies the client to Energidataservice.
const DefaultUserAgent = "energidataservice-cli/dev (+https://github.com/tamnd/energidataservice-cli)"

// Host is the API host this client talks to.
const Host = "api.energidataservice.dk"

// BaseURL is the dataset endpoint root.
const BaseURL = "https://api.energidataservice.dk/dataset"

// Config holds runtime configuration for the client.
type Config struct {
	BaseURL string
	Rate    time.Duration
	Retries int
	Timeout time.Duration
}

// DefaultConfig returns sensible defaults for Energidataservice.
func DefaultConfig() Config {
	return Config{
		BaseURL: BaseURL,
		Rate:    300 * time.Millisecond,
		Retries: 3,
		Timeout: 20 * time.Second,
	}
}

// Client talks to Energidataservice over HTTP.
type Client struct {
	http      *http.Client
	userAgent string
	baseURL   string
	rate      time.Duration
	retries   int
	last      time.Time
}

// NewClient returns a Client using DefaultConfig.
func NewClient() *Client {
	return NewClientWithConfig(DefaultConfig())
}

// NewClientWithConfig returns a Client configured with cfg.
func NewClientWithConfig(cfg Config) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	retries := cfg.Retries
	if retries <= 0 {
		retries = 3
	}
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = BaseURL
	}
	return &Client{
		http:      &http.Client{Timeout: timeout},
		userAgent: DefaultUserAgent,
		baseURL:   baseURL,
		rate:      cfg.Rate,
		retries:   retries,
	}
}

// get fetches url and unmarshals JSON into dst.
func (c *Client) get(ctx context.Context, rawURL string, dst any) error {
	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			if jerr := json.Unmarshal(body, dst); jerr != nil {
				return fmt.Errorf("decode %s: %w", rawURL, jerr)
			}
			return nil
		}
		lastErr = err
		if !retry {
			return fmt.Errorf("get %s: %w", rawURL, lastErr)
		}
	}
	return fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.rate <= 0 {
		return
	}
	if wait := c.rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}

// --- wire types (match the raw Energidataservice JSON) ---

type wireResponse struct {
	Records []json.RawMessage `json:"records"`
	Total   int               `json:"total"`
}

type wireCO2 struct {
	Minutes5UTC string  `json:"Minutes5UTC"`
	CO2Emission float64 `json:"CO2Emission"`
	PriceArea   string  `json:"PriceArea"`
}

type wireProd struct {
	Minutes5UTC       string  `json:"Minutes5UTC"`
	PriceArea         string  `json:"PriceArea"`
	SolarPower        float64 `json:"SolarPower"`
	OffshoreWindPower float64 `json:"OffshoreWindPower"`
	OnshoreWindPower  float64 `json:"OnshoreWindPower"`
	CentralPower      float64 `json:"CentralPower"`
	LocalPower        float64 `json:"LocalPower"`
}

type wirePrice struct {
	HourUTC      string  `json:"HourUTC"`
	PriceArea    string  `json:"PriceArea"`
	SpotPriceDKK float64 `json:"SpotPriceDKK"`
	SpotPriceEUR float64 `json:"SpotPriceEUR"`
}

// --- output types ---

// CO2Record is one 5-minute CO2 emission intensity reading.
type CO2Record struct {
	Time string  `json:"time" kit:"id"`
	Area string  `json:"area"`
	CO2  float64 `json:"co2_g_per_kwh"`
}

// PowerRecord is one 5-minute electricity production snapshot.
type PowerRecord struct {
	Time    string  `json:"time" kit:"id"`
	Area    string  `json:"area"`
	Solar   float64 `json:"solar_mw"`
	WindOff float64 `json:"wind_offshore_mw"`
	WindOn  float64 `json:"wind_onshore_mw"`
	Central float64 `json:"central_mw"`
	Local   float64 `json:"local_mw"`
	Total   float64 `json:"total_production_mw"`
}

// PriceRecord is one hourly spot price.
type PriceRecord struct {
	Time     string  `json:"time" kit:"id"`
	Area     string  `json:"area"`
	Currency string  `json:"currency"`
	Price    float64 `json:"price_per_mwh"`
}

// --- client methods ---

// GetCO2 returns the latest CO2 emission intensity records. If area is non-empty,
// only records for that price area (DK1 or DK2) are returned.
func (c *Client) GetCO2(ctx context.Context, area string, limit int) ([]*CO2Record, error) {
	if limit <= 0 {
		limit = 5
	}
	params := url.Values{}
	params.Set("limit", fmt.Sprintf("%d", limit))
	params.Set("sort", "Minutes5UTC desc")
	if area != "" {
		filter, _ := json.Marshal(map[string][]string{"PriceArea": {area}})
		params.Set("filter", string(filter))
	}
	rawURL := c.baseURL + "/CO2Emis?" + params.Encode()

	var resp wireResponse
	if err := c.get(ctx, rawURL, &resp); err != nil {
		return nil, err
	}

	out := make([]*CO2Record, 0, len(resp.Records))
	for _, raw := range resp.Records {
		var w wireCO2
		if err := json.Unmarshal(raw, &w); err != nil {
			return nil, fmt.Errorf("decode CO2 record: %w", err)
		}
		out = append(out, &CO2Record{
			Time: w.Minutes5UTC,
			Area: w.PriceArea,
			CO2:  w.CO2Emission,
		})
	}
	return out, nil
}

// GetProduction returns the latest 5-minute electricity production records.
// If area is non-empty, only records for that price area are returned.
func (c *Client) GetProduction(ctx context.Context, area string, limit int) ([]*PowerRecord, error) {
	if limit <= 0 {
		limit = 5
	}
	params := url.Values{}
	params.Set("limit", fmt.Sprintf("%d", limit))
	params.Set("sort", "Minutes5UTC desc")
	if area != "" {
		filter, _ := json.Marshal(map[string][]string{"PriceArea": {area}})
		params.Set("filter", string(filter))
	}
	rawURL := c.baseURL + "/ElectricityProdex5MinRealtime?" + params.Encode()

	var resp wireResponse
	if err := c.get(ctx, rawURL, &resp); err != nil {
		return nil, err
	}

	out := make([]*PowerRecord, 0, len(resp.Records))
	for _, raw := range resp.Records {
		var w wireProd
		if err := json.Unmarshal(raw, &w); err != nil {
			return nil, fmt.Errorf("decode production record: %w", err)
		}
		total := w.SolarPower + w.OffshoreWindPower + w.OnshoreWindPower + w.CentralPower + w.LocalPower
		out = append(out, &PowerRecord{
			Time:    w.Minutes5UTC,
			Area:    w.PriceArea,
			Solar:   w.SolarPower,
			WindOff: w.OffshoreWindPower,
			WindOn:  w.OnshoreWindPower,
			Central: w.CentralPower,
			Local:   w.LocalPower,
			Total:   total,
		})
	}
	return out, nil
}

// GetPrices returns the latest electricity spot prices.
// area filters by price area; start and end are ISO datetime strings (optional).
func (c *Client) GetPrices(ctx context.Context, area, start, end string, limit int) ([]*PriceRecord, error) {
	if limit <= 0 {
		limit = 5
	}
	params := url.Values{}
	params.Set("limit", fmt.Sprintf("%d", limit))
	params.Set("sort", "HourUTC desc")
	if area != "" {
		filter, _ := json.Marshal(map[string][]string{"PriceArea": {area}})
		params.Set("filter", string(filter))
	}
	if start != "" {
		params.Set("start", start)
	}
	if end != "" {
		params.Set("end", end)
	}
	rawURL := c.baseURL + "/Elspotprices?" + params.Encode()

	var resp wireResponse
	if err := c.get(ctx, rawURL, &resp); err != nil {
		return nil, err
	}

	out := make([]*PriceRecord, 0, len(resp.Records))
	for _, raw := range resp.Records {
		var w wirePrice
		if err := json.Unmarshal(raw, &w); err != nil {
			return nil, fmt.Errorf("decode price record: %w", err)
		}
		out = append(out, &PriceRecord{
			Time:     w.HourUTC,
			Area:     w.PriceArea,
			Currency: "EUR",
			Price:    w.SpotPriceEUR,
		})
	}
	return out, nil
}
