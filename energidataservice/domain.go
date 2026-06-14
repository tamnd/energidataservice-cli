package energidataservice

import (
	"context"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes Energidataservice as a kit Domain: a driver that a
// multi-domain host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/energidataservice-cli/energidataservice"
//
// exactly as a database/sql program enables a driver with `import _
// "github.com/lib/pq"`. The init below registers it; the host then dereferences
// energidataservice:// URIs by routing to the operations Register installs. The
// same Domain also builds the standalone energidataservice binary (see cli.NewApp),
// so the binary and a host share one source of truth.
func init() { kit.Register(Domain{}) }

// Domain is the energidataservice driver. It carries no state; the per-run client
// is built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against, and
// the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "energidataservice",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "energidataservice",
			Short:  "A command line for Danish electricity grid data.",
			Long: `A command line for Danish electricity grid data.

energidataservice reads live CO2 emissions, electricity production, and spot
prices from api.energidataservice.dk, shapes them into clean records, and
prints output that pipes into the rest of your tools. No API key required.`,
			Site: Host,
			Repo: "https://github.com/tamnd/energidataservice-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{
		Name:    "co2",
		Group:   "read",
		Summary: "Latest CO2 emission intensity by price area (g/kWh)",
		URIType: "co2",
	}, getCO2)

	kit.Handle(app, kit.OpMeta{
		Name:    "production",
		Group:   "read",
		Summary: "Latest 5-minute electricity production by source (MW)",
		URIType: "production",
	}, getProduction)

	kit.Handle(app, kit.OpMeta{
		Name:    "prices",
		Group:   "read",
		Summary: "Latest electricity spot prices (EUR/MWh)",
		URIType: "prices",
	}, getPrices)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	dcfg := DefaultConfig()
	if cfg.Rate > 0 {
		dcfg.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		dcfg.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		dcfg.Timeout = cfg.Timeout
	}
	c := NewClientWithConfig(dcfg)
	if cfg.UserAgent != "" {
		c.userAgent = cfg.UserAgent
	}
	return c, nil
}

// --- inputs ---

type co2Input struct {
	Area   string  `kit:"flag" help:"price area filter: DK1, DK2 (default: all)"`
	Limit  int     `kit:"flag,inherit" help:"max records"`
	Client *Client `kit:"inject"`
}

type productionInput struct {
	Area   string  `kit:"flag" help:"price area filter: DK1, DK2 (default: all)"`
	Limit  int     `kit:"flag,inherit" help:"max records"`
	Client *Client `kit:"inject"`
}

type pricesInput struct {
	Area   string  `kit:"flag" help:"price area: DK1, DK2 (default: all)"`
	Start  string  `kit:"flag" help:"start datetime (2024-01-01)"`
	End    string  `kit:"flag" help:"end datetime (2024-01-31)"`
	Limit  int     `kit:"flag,inherit" help:"max records"`
	Client *Client `kit:"inject"`
}

// --- handlers ---

func getCO2(ctx context.Context, in co2Input, emit func(*CO2Record) error) error {
	records, err := in.Client.GetCO2(ctx, in.Area, in.Limit)
	if err != nil {
		return err
	}
	for _, r := range records {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func getProduction(ctx context.Context, in productionInput, emit func(*PowerRecord) error) error {
	records, err := in.Client.GetProduction(ctx, in.Area, in.Limit)
	if err != nil {
		return err
	}
	for _, r := range records {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func getPrices(ctx context.Context, in pricesInput, emit func(*PriceRecord) error) error {
	records, err := in.Client.GetPrices(ctx, in.Area, in.Start, in.End, in.Limit)
	if err != nil {
		return err
	}
	for _, r := range records {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

// --- Resolver ---

// Classify turns any accepted input into the canonical (type, id).
// It recognizes price areas (DK1/DK2), known dataset names, and date strings.
func (Domain) Classify(input string) (uriType, id string, err error) {
	if input == "" {
		return "", "", errs.Usage("energidataservice: empty input")
	}
	upper := strings.ToUpper(input)
	switch upper {
	case "DK1", "DK2":
		return "area", input, nil
	}
	switch upper {
	case "CO2EMIS", "ELECTRICITYPRODEX5MINREALTIME", "ELSPOTPRICES", "CO2EMISPROG":
		return "dataset", input, nil
	}
	// Date-like: YYYY-MM-DD
	if len(input) == 10 && input[4] == '-' && input[7] == '-' {
		return "date", input, nil
	}
	return "", "", errs.Usage("energidataservice: unrecognized reference %q", input)
}

// Locate returns the live URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "area":
		return "https://www.energidataservice.dk/tso-electricity/CO2Emis", nil
	case "dataset":
		return "https://api.energidataservice.dk/dataset/" + id, nil
	case "date":
		return "https://api.energidataservice.dk/dataset/Elspotprices?start=" + id, nil
	}
	return "", errs.Usage("energidataservice has no resource type %q", uriType)
}
