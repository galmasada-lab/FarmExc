package rescue

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/csv"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

// Market check of a live lot (No Harvest Wasted §4): the origin country's loss history, where in
// the world the product is in demand, producer prices at origin and destination, whether fresh
// shipping fits the shelf life and pays, and the processing routes when it does not.
//
// Every figure is either published (FAOSTAT, with its year and reference) or an estimate that
// says so and how it was made. Nothing here is tradable: the lot itself is the only live record.

// Reference is the published-data store the market check reads (package marketintel).
type Reference interface {
	FAOItemCountry(ctx context.Context, item int, country string) ([]marketintel.FAOYear, error)
	FAOImporters(ctx context.Context, item, limit int) ([]marketintel.FAOMarket, error)
}

// Transit estimate where no rate-table route exists: sea distance is taken as 1.3 × the
// great-circle distance (the road factor the rate tables use), sailed at 600 km a day (about
// 13.5 knots, below typical container service speeds of 14–18 knots), plus 4 days of port
// handling and clearance at both ends. Air is 2 days door to door.
const (
	estRouteFactorPermille = 1300
	estSeaKmPerDay         = 600
	estPortDays            = 4
	estAirDays             = 2
)

// Market check verdicts.
const (
	VerdictViable    = "viable"     // fresh shipping fits the shelf life and leaves a margin
	VerdictMarginal  = "marginal"   // fits, but time or margin is tight, or only by air
	VerdictNotViable = "not_viable" // not economic to ship raw: see processing routes
)

//go:embed seed/country_points.csv
var countryPointsCSV []byte

var (
	countryPointsOnce sync.Once
	countryPoints     map[string]logistics.Point
)

// CountryPoint is a country's reference point (Google DSPL canonical countries).
func CountryPoint(iso2 string) (logistics.Point, bool) {
	countryPointsOnce.Do(func() {
		countryPoints = map[string]logistics.Point{}
		var body bytes.Buffer
		sc := bufio.NewScanner(bytes.NewReader(countryPointsCSV))
		for sc.Scan() {
			if !strings.HasPrefix(sc.Text(), "#") {
				body.WriteString(sc.Text() + "\n")
			}
		}
		recs, _ := csv.NewReader(&body).ReadAll()
		for _, r := range recs[min(1, len(recs)):] {
			lat, err1 := strconv.ParseFloat(r[1], 64)
			lon, err2 := strconv.ParseFloat(r[2], 64)
			if err1 == nil && err2 == nil {
				countryPoints[r[0]] = logistics.Point{LatE6: int64(math.Round(lat * 1e6)), LonE6: int64(math.Round(lon * 1e6))}
			}
		}
	})
	p, ok := countryPoints[strings.ToUpper(iso2)]
	return p, ok
}

// LossYear is one year of the origin country's supply of the product (tonnes, FAOSTAT).
type LossYear struct {
	Year         int    `json:"year"`
	ProductionT  *int64 `json:"productionT,omitempty"`
	LossT        *int64 `json:"lossT,omitempty"`
	LossPermille *int64 `json:"lossPermille,omitempty"` // of production
	ImportsT     *int64 `json:"importsT,omitempty"`
	ExportsT     *int64 `json:"exportsT,omitempty"`
	ProcessedT   *int64 `json:"processedT,omitempty"`
	FeedT        *int64 `json:"feedT,omitempty"`
}

// OriginHistory is the origin country's record for the product: how much it loses every year,
// whether that repeats, the trend, and its newest producer price.
type OriginHistory struct {
	Country string     `json:"country"`
	Years   []LossYear `json:"years"`
	// Over the newest five years with a loss figure.
	LossAvgT        int64  `json:"lossAvgT"`
	LossAvgPermille *int64 `json:"lossAvgPermille,omitempty"`
	YearsWithLoss   int    `json:"yearsWithLoss"`
	Recurring       bool   `json:"recurring"` // a loss in every one of the newest five years
	// Trend compares the newest year's loss with the average of the four before it: rising or
	// falling past ±5%, else flat; TrendPermille is the change.
	Trend         string `json:"trend,omitempty"`
	TrendPermille int64  `json:"trendPermille"`
	// Producer price (FAOSTAT PP), US cents per tonne, newest year.
	PriceCentsPerT *int64 `json:"priceCentsPerT,omitempty"`
	PriceYear      int    `json:"priceYear,omitempty"`
	Refs           []Ref  `json:"refs"`
}

// MarketCheck is one demand market for the lot.
type MarketCheck struct {
	Country   string `json:"country"`
	Year      int    `json:"year"`
	ImportsT  int64  `json:"importsT"`
	ImportBps *int64 `json:"importBps,omitempty"` // imports as a share of the country's supply (production + imports − exports)
	// Producer prices (FAOSTAT PP, US cents per tonne): a farm-gate reference, not an import price.
	DestPriceCentsPerT   *int64 `json:"destPriceCentsPerT,omitempty"`
	DestPriceYear        int    `json:"destPriceYear,omitempty"`
	OriginPriceCentsPerT *int64 `json:"originPriceCentsPerT,omitempty"`
	GrossCentsPerT       *int64 `json:"grossCentsPerT,omitempty"` // destination − origin, before logistics
	// Shipping.
	Mode              logistics.Mode `json:"mode"`
	Route             string         `json:"route,omitempty"`
	TransitDays       int64          `json:"transitDays"`
	TransitBasis      string         `json:"transitBasis"` // rate_table | live_quote | distance_estimate
	DistanceKm        int64          `json:"distanceKm,omitempty"`
	FreightCentsPerT  *int64         `json:"freightCentsPerT,omitempty"` // only from a rate table or a live quote
	SpoilageCentsPerT *int64         `json:"spoilageCentsPerT,omitempty"`
	NetCentsPerT      *int64         `json:"netCentsPerT,omitempty"` // gross − freight − spoilage
	ShelfLeftDays     int64          `json:"shelfLeftDays"`          // in cold chain (reefer) or ambient for durable goods
	MinDaysAtArrival  int64          `json:"minDaysAtArrival"`       // the fresh pathway's need on arrival
	SlackDays         int64          `json:"slackDays"`
	Corridor          string         `json:"corridor"`
	Verdict           string         `json:"verdict"`
	Reasons           []string       `json:"reasons"`
	Refs              []Ref          `json:"refs"`
}

// ProcessingPath is one valorisation route for the lot.
type ProcessingPath struct {
	Pathway          string `json:"pathway"`
	Kind             Kind   `json:"kind"`
	YieldPermille    int64  `json:"yieldPermille"`
	ShelfAfter       string `json:"shelfAfter"`
	MinDaysAtArrival int64  `json:"minDaysAtArrival"`
	FitsNow          bool   `json:"fitsNow"`      // the lot still has the shelf life this route needs
	Destinations     int    `json:"destinations"` // FarmExc destinations that take it
}

// Insight is the market check of one lot.
type Insight struct {
	Kind       string           `json:"kind"` // "reference": history and estimates, not tradable
	Lot        FeedItem         `json:"lot"`  // the live record it is about
	FAOItem    int              `json:"faoItem,omitempty"`
	Origin     *OriginHistory   `json:"origin,omitempty"`
	Markets    []MarketCheck    `json:"markets"`
	Processing []ProcessingPath `json:"processing"`
	// FreshVerdict is the best verdict over the demand markets; not_viable sends the lot to
	// processing first.
	FreshVerdict string   `json:"freshVerdict"`
	Method       []string `json:"method"`
	Problem      string   `json:"problem,omitempty"` // why reference data is missing, if it is
	AsOfMs       int64    `json:"asOfMs"`
	Simulated    bool     `json:"simulated"`
}

func faoRef(dataset string, year int) Ref {
	r := Ref{Kind: DataReference, Source: "FAO FAOSTAT", Year: year, Licence: "CC BY 4.0"}
	switch dataset {
	case "SCL":
		r.Dataset, r.URL = "Supply Utilization Accounts (SCL)", "https://www.fao.org/faostat/en/#data/SCL"
	case "PP":
		r.Dataset, r.URL = "Producer Prices (PP)", "https://www.fao.org/faostat/en/#data/PP"
	case "QCL":
		r.Dataset, r.URL = "Production: Crops and livestock products (QCL)", "https://www.fao.org/faostat/en/#data/QCL"
	}
	return r
}

func tonnes(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p / 100
	return &v
}

func ptr(v int64) *int64 { return &v }

// originHistory condenses FAOSTAT years of the product in the origin country.
func originHistory(country string, ys []marketintel.FAOYear) *OriginHistory {
	h := &OriginHistory{Country: country, Years: []LossYear{}, Refs: []Ref{}}
	var losses []LossYear
	for _, y := range ys {
		ly := LossYear{Year: y.Year, ProductionT: tonnes(y.Production), LossT: tonnes(y.Loss), ImportsT: tonnes(y.Imports),
			ExportsT: tonnes(y.Exports), ProcessedT: tonnes(y.Processed), FeedT: tonnes(y.Feed)}
		if ly.LossT != nil && ly.ProductionT != nil && *ly.ProductionT > 0 {
			ly.LossPermille = ptr(*ly.LossT * 1000 / *ly.ProductionT)
		}
		if y.Price != nil {
			h.PriceCentsPerT, h.PriceYear = ptr(*y.Price), y.Year // hundredths of USD = cents
		}
		if ly.LossT != nil || ly.ImportsT != nil || ly.ExportsT != nil || ly.ProcessedT != nil || ly.FeedT != nil {
			h.Years = append(h.Years, ly)
		}
		if ly.LossT != nil {
			losses = append(losses, ly)
		}
	}
	if n := len(losses); n > 0 {
		last := losses[max(0, n-5):]
		var sum, prodSum int64
		prodAll := true
		for _, l := range last {
			sum += *l.LossT
			if *l.LossT > 0 {
				h.YearsWithLoss++
			}
			if l.ProductionT == nil || *l.ProductionT <= 0 {
				prodAll = false
			} else {
				prodSum += *l.ProductionT
			}
		}
		h.LossAvgT = sum / int64(len(last))
		if prodAll && prodSum > 0 {
			h.LossAvgPermille = ptr(sum * 1000 / prodSum)
		}
		h.Recurring = len(last) == 5 && h.YearsWithLoss == 5
		if len(last) >= 2 {
			var prev int64
			for _, l := range last[:len(last)-1] {
				prev += *l.LossT
			}
			prev /= int64(len(last) - 1)
			if prev > 0 {
				h.TrendPermille = (*last[len(last)-1].LossT - prev) * 1000 / prev
				switch {
				case h.TrendPermille > 50:
					h.Trend = "rising"
				case h.TrendPermille < -50:
					h.Trend = "falling"
				default:
					h.Trend = "flat"
				}
			}
		}
		h.Refs = append(h.Refs, faoRef("SCL", last[len(last)-1].Year))
	}
	if h.PriceCentsPerT != nil {
		h.Refs = append(h.Refs, faoRef("PP", h.PriceYear))
	}
	return h
}

// portOf finds a seaport on the rate tables for a country (the route can then use its lanes).
func portOf(country string) string {
	var codes []string
	for code, n := range logistics.DefaultNodes() {
		if n.Country == country && len(code) == 5 {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	if len(codes) == 0 {
		return ""
	}
	return codes[0]
}

// Insight returns the market check of an open lot. Any participant may read it: it shows no
// owner, floor or exact location.
func (s *Service) Insight(ctx context.Context, id string) (Insight, error) {
	v, err := s.Get(ctx, id)
	if err != nil {
		return Insight{}, err
	}
	if v.Status != LotOpen {
		return Insight{}, ErrNotFound
	}
	env := s.env()
	p := s.Catalog[v.Product]
	in := Insight{Kind: DataReference, Lot: feedItem(v), FAOItem: p.FAOItem, Markets: []MarketCheck{}, Processing: []ProcessingPath{},
		AsOfMs: env.Now.UnixMilli(), Simulated: true, Method: []string{
			"Loss, imports, exports, processing and feed: FAO FAOSTAT Supply Utilization Accounts, as published (year shown).",
			"Prices: FAO FAOSTAT producer prices (farm gate, US$/t) at origin and destination; gross margin = destination − origin, before logistics.",
			"Transit: the FarmExc rate tables where a route exists; otherwise an estimate from 1.3 × great-circle distance at 600 km/day plus 4 days in port, marked distance_estimate.",
			"Freight is shown only from a rate table or a live quote; spoilage = destination price × the product's daily loss rate × transit days (halved in cold chain).",
			"Verdict: viable when the lot arrives with the fresh pathway's minimum days left and a margin; marginal when slack is under 3 days, the margin is under 10%, no price is published or only air fits; otherwise not viable to ship raw.",
		}}

	// Processing routes: every processor and feed pathway, with the registered destinations.
	ds, err := s.Destinations(ctx)
	if err != nil {
		return Insight{}, err
	}
	reefer, ambient, _ := env.Clock(v.Lot)
	for _, pw := range p.Pathways {
		if pw.Kind != Processor && pw.Kind != Feed {
			continue
		}
		pp := ProcessingPath{Pathway: pw.Code, Kind: pw.Kind, YieldPermille: pw.YieldPermille, ShelfAfter: pw.ShelfAfter(),
			MinDaysAtArrival: pw.MinDaysAtArrival, FitsNow: max(reefer, ambient) >= pw.MinDaysAtArrival && accepts(pw.Grades, v.Grade)}
		if pw.CheckColdTemp && v.Storage == Cold && v.StorageTempC < pw.MinColdStoreC {
			pp.FitsNow = false
		}
		for _, d := range ds {
			if d.Product == v.Product && d.Pathway == pw.Code && d.Kind == pw.Kind {
				pp.Destinations++
			}
		}
		in.Processing = append(in.Processing, pp)
	}

	if s.Reference == nil || p.FAOItem == 0 {
		in.Problem = "reference data is not connected on this server"
		in.FreshVerdict = ""
		return in, nil
	}
	ys, err := s.Reference.FAOItemCountry(ctx, p.FAOItem, v.Location.Country)
	if err != nil {
		return Insight{}, err
	}
	in.Origin = originHistory(v.Location.Country, ys)
	ms, err := s.Reference.FAOImporters(ctx, p.FAOItem, 30)
	if err != nil {
		return Insight{}, err
	}
	if len(ys) == 0 && len(ms) == 0 {
		in.Problem = "FAOSTAT data has not been loaded yet"
	}

	fresh, _ := p.Pathway("fresh", Commercial)
	for _, x := range p.Pathways {
		if x.Kind == Commercial {
			fresh = x
			break
		}
	}
	durable := p.ShelfDays[Ambient] > 120
	shelf := reefer
	if durable {
		shelf = ambient
	}
	rank := map[string]int{VerdictViable: 3, VerdictMarginal: 2, VerdictNotViable: 1}
	for _, m := range ms {
		if m.Country == v.Location.Country {
			continue
		}
		mc, err := s.marketCheck(ctx, env, p, v, m, in.Origin, fresh, shelf, durable)
		if err != nil {
			return Insight{}, err
		}
		in.Markets = append(in.Markets, mc)
		if rank[mc.Verdict] > rank[in.FreshVerdict] {
			in.FreshVerdict = mc.Verdict
		}
	}
	// The markets worth looking at first: best verdict, then the larger margin, then the larger
	// importer; the eight best are kept.
	margin := func(m MarketCheck) int64 {
		switch {
		case m.NetCentsPerT != nil:
			return *m.NetCentsPerT
		case m.GrossCentsPerT != nil:
			return *m.GrossCentsPerT
		}
		return math.MinInt64
	}
	sort.SliceStable(in.Markets, func(i, j int) bool {
		a, b := in.Markets[i], in.Markets[j]
		if rank[a.Verdict] != rank[b.Verdict] {
			return rank[a.Verdict] > rank[b.Verdict]
		}
		if margin(a) != margin(b) {
			return margin(a) > margin(b)
		}
		return a.ImportsT > b.ImportsT
	})
	if len(in.Markets) > 8 {
		in.Markets = in.Markets[:8]
	}
	return in, nil
}

func (s *Service) marketCheck(ctx context.Context, env Env, p Product, v LotView, m marketintel.FAOMarket, origin *OriginHistory,
	fresh Pathway, shelf int64, durable bool) (MarketCheck, error) {
	mc := MarketCheck{Country: m.Country, Year: m.Year, ImportsT: m.Imports / 100, ShelfLeftDays: shelf,
		MinDaysAtArrival: fresh.MinDaysAtArrival, Reasons: []string{}, Refs: []Ref{faoRef("SCL", m.Year)}}
	supply := m.Imports
	if m.Production != nil {
		supply += *m.Production
	}
	if m.Exports != nil {
		supply -= *m.Exports
	}
	if supply > 0 {
		mc.ImportBps = ptr(min(10000, m.Imports*10000/supply))
	}
	if m.Price != nil {
		mc.DestPriceCentsPerT, mc.DestPriceYear = ptr(*m.Price), m.PriceYear
		mc.Refs = append(mc.Refs, faoRef("PP", m.PriceYear))
	}
	if origin != nil && origin.PriceCentsPerT != nil {
		mc.OriginPriceCentsPerT = ptr(*origin.PriceCentsPerT)
	}
	if mc.DestPriceCentsPerT != nil && mc.OriginPriceCentsPerT != nil {
		mc.GrossCentsPerT = ptr(*mc.DestPriceCentsPerT - *mc.OriginPriceCentsPerT)
	}
	rule := env.Corridors.Rule(v.Location.Country, m.Country, v.Product)
	mc.Corridor = rule.Status

	// Route: the rate tables (or live partner lanes) first, then the distance estimate.
	dp, hasPoint := CountryPoint(m.Country)
	to := logistics.Location{Name: m.Country, Country: m.Country, Point: dp, Port: portOf(m.Country)}
	var best *logistics.Quote
	if env.Rates != nil && hasPoint {
		qs, err := env.Rates.Quotes(ctx, logistics.Request{From: v.Location, To: to, Kg: max(v.Kg, 1), Product: v.Product, Reefer: !durable})
		if err != nil {
			qs = nil // a failing partner must not hide the market
		}
		for i := range qs {
			q := qs[i]
			if q.Mode == logistics.Air {
				continue
			}
			if best == nil || q.CentsPerTonneFull() < best.CentsPerTonneFull() {
				best = &q
			}
		}
	}
	lossPerDay := p.LossBpsPerDay
	if !durable {
		lossPerDay /= 2 // cold chain
	}
	switch {
	case best != nil:
		mc.Mode, mc.Route, mc.TransitDays = best.Mode, best.Route, best.Days
		mc.TransitBasis = "rate_table"
		if !best.Estimate {
			mc.TransitBasis = "live_quote"
		}
		mc.FreightCentsPerT = ptr(best.CentsPerTonneFull() + rule.FeeCentsPerLoad*1000/max(best.LoadKg, 1))
	case hasPoint:
		mc.DistanceKm = logistics.DistanceKm(v.Location.Point, dp)
		mc.Mode, mc.TransitBasis = logistics.Ocean, "distance_estimate"
		mc.TransitDays = (mc.DistanceKm*estRouteFactorPermille/1000+estSeaKmPerDay-1)/estSeaKmPerDay + estPortDays
		mc.Reasons = append(mc.Reasons, "freight_not_on_file")
	default:
		mc.TransitBasis = "unknown"
		mc.Reasons = append(mc.Reasons, "no_route")
	}
	if mc.DestPriceCentsPerT != nil && mc.TransitBasis != "unknown" {
		mc.SpoilageCentsPerT = ptr(*mc.DestPriceCentsPerT * lossPerDay * mc.TransitDays / 10000)
	}
	if mc.GrossCentsPerT != nil && mc.FreightCentsPerT != nil {
		mc.NetCentsPerT = ptr(*mc.GrossCentsPerT - *mc.FreightCentsPerT - *mc.SpoilageCentsPerT)
	}
	mc.SlackDays = shelf - mc.TransitDays - fresh.MinDaysAtArrival

	switch {
	case rule.Status == logistics.Blocked:
		mc.Verdict = VerdictNotViable
		mc.Reasons = append(mc.Reasons, "corridor_blocked")
	case mc.TransitBasis == "unknown":
		mc.Verdict = VerdictNotViable
	case mc.GrossCentsPerT != nil && *mc.GrossCentsPerT <= 0:
		mc.Verdict = VerdictNotViable
		mc.Reasons = append(mc.Reasons, "price_not_higher")
	case mc.SlackDays < 0:
		if !durable && shelf-estAirDays-fresh.MinDaysAtArrival >= 0 {
			mc.Verdict = VerdictMarginal
			mc.Reasons = append(mc.Reasons, "air_only")
		} else {
			mc.Verdict = VerdictNotViable
			mc.Reasons = append(mc.Reasons, "shelf_life_too_short")
		}
	case mc.NetCentsPerT != nil && *mc.NetCentsPerT <= 0:
		mc.Verdict = VerdictNotViable
		mc.Reasons = append(mc.Reasons, "no_margin")
	default:
		mc.Verdict = VerdictViable
		if mc.SlackDays < 3 {
			mc.Verdict = VerdictMarginal
			mc.Reasons = append(mc.Reasons, "tight_time")
		}
		margin := mc.NetCentsPerT
		if margin == nil {
			margin = mc.GrossCentsPerT
		}
		if margin != nil && mc.DestPriceCentsPerT != nil && *margin*10 < *mc.DestPriceCentsPerT {
			mc.Verdict = VerdictMarginal
			mc.Reasons = append(mc.Reasons, "thin_margin")
		}
		if mc.GrossCentsPerT == nil { // time fits, but no price to judge the economics by
			mc.Verdict = VerdictMarginal
			mc.Reasons = append(mc.Reasons, "no_price")
		}
	}
	if rule.Status == logistics.Flagged {
		mc.Reasons = append(mc.Reasons, "corridor_flagged")
	}
	return mc, nil
}
