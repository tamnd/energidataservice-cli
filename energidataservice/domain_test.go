package energidataservice

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and the host wiring, which need no network. The client's HTTP behaviour is
// covered in energidataservice_test.go.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "energidataservice" {
		t.Errorf("Scheme = %q, want energidataservice", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "energidataservice" {
		t.Errorf("Identity.Binary = %q, want energidataservice", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in  string
		typ string
		id  string
	}{
		{"DK1", "area", "DK1"},
		{"DK2", "area", "DK2"},
		{"CO2Emis", "dataset", "CO2Emis"},
		{"ElectricityProdex5MinRealtime", "dataset", "ElectricityProdex5MinRealtime"},
		{"Elspotprices", "dataset", "Elspotprices"},
		{"2024-01-01", "date", "2024-01-01"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil {
			t.Errorf("Classify(%q) error: %v", tc.in, err)
			continue
		}
		if typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q), want (%q, %q)", tc.in, typ, id, tc.typ, tc.id)
		}
	}
}

func TestClassifyUnknown(t *testing.T) {
	_, _, err := Domain{}.Classify("not-a-valid-input")
	if err == nil {
		t.Error("Classify(unknown) should return error")
	}
}

func TestLocate(t *testing.T) {
	cases := []struct {
		typ  string
		id   string
		want string
	}{
		{"area", "DK1", "https://www.energidataservice.dk/tso-electricity/CO2Emis"},
		{"dataset", "CO2Emis", "https://api.energidataservice.dk/dataset/CO2Emis"},
		{"dataset", "Elspotprices", "https://api.energidataservice.dk/dataset/Elspotprices"},
	}
	for _, tc := range cases {
		got, err := Domain{}.Locate(tc.typ, tc.id)
		if err != nil {
			t.Errorf("Locate(%q, %q) error: %v", tc.typ, tc.id, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Locate(%q, %q) = %q, want %q", tc.typ, tc.id, got, tc.want)
		}
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("unknown", "foo")
	if err == nil {
		t.Error("Locate(unknown) should return error")
	}
}

func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	r := &CO2Record{Time: "2026-06-14T18:35:00", Area: "DK1", CO2: 53.0}
	u, err := h.Mint(r)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if want := "energidataservice://co2/2026-06-14T18:35:00"; u.String() != want {
		t.Errorf("Mint = %q, want %q", u.String(), want)
	}
}
