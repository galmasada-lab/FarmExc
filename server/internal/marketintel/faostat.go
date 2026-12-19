package marketintel

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FAOSTAT (FAO's statistical database, CC BY 4.0) behind the product pages:
//   - QCL "Production: Crops and livestock products": yearly production, harvested area, yield
//     and live-animal numbers for every country and about 300 items.
//   - PP "Producer Prices": yearly prices farmers receive, US dollars per tonne.
//
// Both come as bulk zip files from bulks-faostat.fao.org, listed with their last update in
// datasets_E.json. A sync reads the list and downloads a file only when FAO has updated it, then
// replaces that dataset's rows in ref_fao. Only years since faoFirstYear are kept; regions,
// groups and countries that no longer exist are left out, the World total is kept as WLD.

const faoFirstYear = 2000

// FAO measures kept, by dataset and FAOSTAT element code, with a multiplier for "1000 An".
var faoElements = map[string]map[string]struct {
	measure string
	mul     int64
}{
	"QCL": {
		"5510": {"production", 1}, // t
		"5312": {"area", 1},       // ha
		"5412": {"yield", 1},      // kg/ha
		"5111": {"stocks", 1},     // An
		"5112": {"stocks", 1000},  // 1000 An
		"5114": {"stocks", 1},     // No (beehives)
	},
	"PP": {
		"5532": {"price", 1}, // USD/tonne, annual
	},
	// PA "Producer Prices (archive)": 1966-1990, local currency per tonne only.
	"PA": {
		"5530": {"price_lcu", 1}, // LCU/tonne, annual
	},
	// SCL "Supply Utilization Accounts": what happens to each country's supply of an item. Only
	// the parts No Harvest Wasted reads are kept (production comes from QCL).
	"SCL": {
		"5016": {"loss", 1},      // t lost between harvest and retail (post-harvest, storage, transport, processing)
		"5610": {"imports", 1},   // t
		"5910": {"exports", 1},   // t
		"5023": {"processed", 1}, // t sent to processing
		"5520": {"feed", 1},      // t fed to animals
	},
}

// faoFromYear is the first year kept per dataset (default faoFirstYear). SCL is large; ten
// years are enough for multi-year averages and trends.
var faoFromYear = map[string]int{"SCL": 2014, "PA": 1966}

// PP lists meat prices by live weight under their own "(biological)" codes; they are kept with
// the meat item as price_lw.
var faoLiveWeight = map[string]string{
	"1121": "1097", "1123": "1108", "973": "947", "1138": "1127", "945": "867", "1095": "1058", "1071": "1069",
	"1078": "1073", "1033": "1017", "1125": "1111", "1162": "1158", "1155": "1151", "1056": "1035", "1085": "1089",
	"1145": "1141", "1013": "977", "1088": "1080",
}

// FAOMeasures says what each measure is, for the API and the pages.
var FAOMeasures = map[string]string{
	"production": "t", "area": "ha", "yield": "kg/ha", "stocks": "head", "price": "USD/t", "price_lw": "USD/t live weight", "price_lcu": "local currency/t", "price_lcu_lw": "local currency/t live weight",
	"loss": "t", "imports": "t", "exports": "t", "processed": "t", "feed": "t",
}

// FAOSCLAttribution credits the Supply Utilization Accounts (loss, trade, processing, feed).
const FAOSCLAttribution = "Source: FAO. FAOSTAT, Supply Utilization Accounts. Rome. CC BY 4.0"

const faoAttribution = "Source: FAO. FAOSTAT, Production: Crops and livestock products, and Producer Prices. Rome. CC BY 4.0"

type faoRow struct {
	item    int
	country string
	measure string
	year    int
	value   int64
	flag    string
}

func fetchNothing(context.Context, *Service, time.Time) ([]Obs, error) { return nil, nil }

// faoLoader returns the loader of one FAOSTAT dataset ("QCL" or "PP").
func faoLoader(dataset string) func(ctx context.Context, s *Service) (int, error) {
	return func(ctx context.Context, s *Service) (int, error) {
		b, err := s.get(ctx, s.Cfg.FAOSTATURL+"/datasets_E.json", nil, 8<<20)
		if err != nil {
			return 0, err
		}
		file, updated, err := faoCatalogue(b, dataset)
		if err != nil {
			return 0, err
		}
		var have string
		var rows int64
		_ = s.DB.QueryRowContext(ctx, `SELECT updated, rows FROM ref_fao_meta WHERE dataset = $1`, dataset).Scan(&have, &rows)
		if have == updated && rows > 0 {
			return 0, nil // FAO has not updated the dataset since the last load
		}
		z, err := s.get(ctx, s.Cfg.FAOSTATURL+"/"+file, nil, 256<<20)
		if err != nil {
			return 0, err
		}
		return s.storeFAO(ctx, dataset, updated, func(emit func(faoRow) error) error { return parseFAOZip(z, dataset, emit) })
	}
}

// faoCatalogue finds a dataset's file name and last update in datasets_E.json.
func faoCatalogue(b []byte, dataset string) (file, updated string, err error) {
	var cat struct {
		Datasets struct {
			Dataset []struct {
				DatasetCode  string
				FileLocation string
				DateUpdate   string
			}
		}
	}
	if err := json.Unmarshal(b, &cat); err != nil {
		return "", "", fmt.Errorf("FAOSTAT catalogue: %w", err)
	}
	for _, d := range cat.Datasets.Dataset {
		if d.DatasetCode == dataset && d.FileLocation != "" {
			// Only the file name: the download goes to the configured host.
			f := path.Base(strings.ReplaceAll(d.FileLocation, "\\", "/"))
			if f == "" || f == "." || f == "/" || !strings.HasSuffix(f, ".zip") {
				break
			}
			return f, d.DateUpdate, nil
		}
	}
	return "", "", fmt.Errorf("FAOSTAT catalogue: no %s file", dataset)
}

// parseFAOZip reads the normalized "All_Data" CSV inside a FAOSTAT bulk zip, row by row.
func parseFAOZip(b []byte, dataset string, emit func(faoRow) error) error {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return fmt.Errorf("FAOSTAT %s zip: %w", dataset, err)
	}
	for _, f := range zr.File {
		if strings.Contains(f.Name, "All_Data") && strings.HasSuffix(f.Name, ".csv") {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			return parseFAOCSV(rc, dataset, emit)
		}
	}
	return fmt.Errorf("FAOSTAT %s zip: no All_Data CSV", dataset)
}

// parseFAOCSV calls emit with every row FarmExc keeps (faoElements, years since faoFirstYear,
// countries and the World).
func parseFAOCSV(r io.Reader, dataset string, emit func(faoRow) error) error {
	elems := faoElements[dataset]
	from := faoFirstYear
	if y, ok := faoFromYear[dataset]; ok {
		from = y
	}
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.ReuseRecord = true
	head, err := cr.Read()
	if err != nil {
		return fmt.Errorf("FAOSTAT %s: %w", dataset, err)
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.TrimPrefix(strings.TrimSpace(h), "\ufeff")] = i
	}
	need := []string{"Area Code", "Area Code (M49)", "Item Code", "Element Code", "Year", "Value"}
	for _, n := range need {
		if _, ok := col[n]; !ok {
			return fmt.Errorf("FAOSTAT %s: no column %q", dataset, n)
		}
	}
	months, hasMonths := col["Months Code"]
	flagCol, hasFlag := col["Flag"]
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("FAOSTAT %s: %w", dataset, err)
		}
		if len(rec) < len(head)-2 {
			continue
		}
		el, ok := elems[rec[col["Element Code"]]]
		if !ok {
			continue
		}
		if hasMonths && rec[months] != "7021" { // annual values only
			continue
		}
		year, err := strconv.Atoi(rec[col["Year"]])
		if err != nil || year < from {
			continue
		}
		country := ""
		if rec[col["Area Code"]] == "5000" {
			country = "WLD"
		} else {
			m49, err := strconv.Atoi(strings.TrimLeft(rec[col["Area Code (M49)"]], "'"))
			if err != nil {
				continue
			}
			if country = m49to2[m49]; country == "" {
				continue
			}
		}
		itemCode := rec[col["Item Code"]]
		measure := el.measure
		if dataset == "PP" || dataset == "PA" {
			if meat, ok := faoLiveWeight[itemCode]; ok {
				itemCode, measure = meat, measure+"_lw" // price_lw, or price_lcu_lw in the archive
			}
		}
		item, err := strconv.Atoi(itemCode)
		if err != nil {
			continue
		}
		v, err := hundredths(rec[col["Value"]])
		if err != nil {
			continue
		}
		fl := ""
		if hasFlag && flagCol < len(rec) {
			fl = rec[flagCol]
		}
		if err := emit(faoRow{item: item, country: country, measure: measure, year: year, value: v * el.mul, flag: fl}); err != nil {
			return err
		}
	}
	return nil
}

// storeFAO replaces a dataset's rows in one transaction, inserting as rows are read so a whole
// FAOSTAT file is never held as rows in memory. FAO lists a few rows twice: the last one wins.
func (s *Service) storeFAO(ctx context.Context, dataset, updated string, read func(emit func(faoRow) error) error) (int, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // after Commit this is a no-op
	if _, err := tx.ExecContext(ctx, `DELETE FROM ref_fao WHERE dataset = $1`, dataset); err != nil {
		return 0, fmt.Errorf("store FAOSTAT: %w", err)
	}
	const batch = 2000
	type key struct {
		i, y int
		c, m string
	}
	buf := make([]faoRow, 0, batch)
	at := make(map[key]int, batch)
	n := 0
	flush := func() error {
		if len(buf) == 0 {
			return nil
		}
		var sb strings.Builder
		args := make([]any, 0, len(buf)*7)
		sb.WriteString(`INSERT INTO ref_fao (dataset, item, country, measure, year, value, flag) VALUES `)
		for i, r := range buf {
			if i > 0 {
				sb.WriteString(",")
			}
			b := len(args)
			fmt.Fprintf(&sb, "($%d,$%d,$%d,$%d,$%d,$%d,$%d)", b+1, b+2, b+3, b+4, b+5, b+6, b+7)
			args = append(args, dataset, r.item, r.country, r.measure, r.year, r.value, r.flag)
		}
		sb.WriteString(` ON CONFLICT (item, country, measure, year) DO UPDATE SET dataset = EXCLUDED.dataset, value = EXCLUDED.value, flag = EXCLUDED.flag`)
		if _, err := tx.ExecContext(ctx, sb.String(), args...); err != nil {
			return fmt.Errorf("store FAOSTAT: %w", err)
		}
		n += len(buf)
		buf = buf[:0]
		clear(at)
		return nil
	}
	err = read(func(r faoRow) error {
		k := key{r.item, r.year, r.country, r.measure}
		if i, ok := at[k]; ok { // a repeat within one batch would fail the INSERT
			buf[i] = r
			return nil
		}
		at[k] = len(buf)
		buf = append(buf, r)
		if len(buf) == batch {
			return flush()
		}
		return nil
	})
	if err == nil {
		err = flush()
	}
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, fmt.Errorf("FAOSTAT %s: no rows", dataset)
	}
	var rows int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM ref_fao WHERE dataset = $1`, dataset).Scan(&rows); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ref_fao_meta (dataset, updated, rows) VALUES ($1, $2, $3)
		ON CONFLICT (dataset) DO UPDATE SET updated = EXCLUDED.updated, rows = EXCLUDED.rows`, dataset, updated, rows); err != nil {
		return 0, fmt.Errorf("store FAOSTAT: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return rows, nil
}

// ---- Reading -------------------------------------------------------------------------------

// FAOYear is one year of one item in one place. Values are hundredths of the measure's unit
// (FAOMeasures); a measure FAO does not publish is left out.
type FAOYear struct {
	Year       int    `json:"year"`
	Production *int64 `json:"production,omitempty"`
	Area       *int64 `json:"area,omitempty"`
	Yield      *int64 `json:"yield,omitempty"`
	Stocks     *int64 `json:"stocks,omitempty"`
	Price      *int64 `json:"price,omitempty"`
	PriceLW    *int64 `json:"priceLw,omitempty"`
	// Supply Utilization Accounts (SCL), tonnes in hundredths.
	Loss      *int64 `json:"loss,omitempty"`
	Imports   *int64 `json:"imports,omitempty"`
	Exports   *int64 `json:"exports,omitempty"`
	Processed *int64 `json:"processed,omitempty"`
	Feed      *int64 `json:"feed,omitempty"`
}

func (y *FAOYear) set(measure string, v int64) {
	p := &v
	switch measure {
	case "production":
		y.Production = p
	case "area":
		y.Area = p
	case "yield":
		y.Yield = p
	case "stocks":
		y.Stocks = p
	case "price":
		y.Price = p
	case "price_lw":
		y.PriceLW = p
	case "loss":
		y.Loss = p
	case "imports":
		y.Imports = p
	case "exports":
		y.Exports = p
	case "processed":
		y.Processed = p
	case "feed":
		y.Feed = p
	}
}

// FAOCountry is a country's newest year of an item and the year before.
type FAOCountry struct {
	Country string   `json:"country"`
	Latest  FAOYear  `json:"latest"`
	Prev    *FAOYear `json:"prev,omitempty"`
}

// FAOProduct is everything FarmExc holds from FAOSTAT about one item.
type FAOProduct struct {
	Item        int               `json:"item"`
	World       []FAOYear         `json:"world"`
	Producers   []FAOCountry      `json:"producers"` // newest production (or animal numbers), largest first
	Prices      []FAOCountry      `json:"prices"`    // newest producer price per country
	Updated     map[string]string `json:"updated"`
	Attribution string            `json:"attribution"`
}

// FAOCountryItem is one item a country produces, with its rank among producers that year.
type FAOCountryItem struct {
	Item    int    `json:"item"`
	Measure string `json:"measure"` // production or stocks
	Year    int    `json:"year"`
	Value   int64  `json:"value"`
	World   *int64 `json:"world,omitempty"`
	Rank    int    `json:"rank"`
}

// ErrNoFAO says FarmExc holds no FAOSTAT data for the item yet.
var ErrNoFAO = errors.New("no FAOSTAT data")

func years(m map[int]*FAOYear) []FAOYear {
	out := make([]FAOYear, 0, len(m))
	for _, y := range m {
		out = append(out, *y)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Year < out[j].Year })
	return out
}

// FAOItem returns the world series, the producers and the producer prices of one item.
func (s *Service) FAOItem(ctx context.Context, item int) (*FAOProduct, error) {
	p := &FAOProduct{Item: item, World: []FAOYear{}, Producers: []FAOCountry{}, Prices: []FAOCountry{}, Updated: map[string]string{}, Attribution: faoAttribution}
	rows, err := s.DB.QueryContext(ctx, `SELECT year, measure, value FROM ref_fao WHERE item = $1 AND country = 'WLD' AND dataset <> 'PA'`, item)
	if err != nil {
		return nil, err
	}
	world := map[int]*FAOYear{}
	for rows.Next() {
		var y int
		var m string
		var v int64
		if err := rows.Scan(&y, &m, &v); err != nil {
			rows.Close()
			return nil, err
		}
		if world[y] == nil {
			world[y] = &FAOYear{Year: y}
		}
		world[y].set(m, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	p.World = years(world)

	// Each country's newest year with production (or animals, or a price) and the year before it,
	// left out when that newest year is more than four years older than the item's newest year.
	group := func(measures []string) ([]FAOCountry, error) {
		rows, err := s.DB.QueryContext(ctx, `WITH l AS (
				SELECT country, max(year) AS y FROM ref_fao WHERE item = $1 AND country <> 'WLD' AND measure = ANY($2) AND value > 0 GROUP BY country),
			top AS (SELECT max(y) AS t FROM l)
			SELECT f.country, f.year, f.measure, f.value, l.y FROM ref_fao f JOIN l ON f.country = l.country, top
			WHERE f.item = $1 AND (f.year = l.y OR f.year = l.y - 1) AND l.y >= top.t - 4`, item, pqArray(measures))
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		by := map[string]*FAOCountry{}
		for rows.Next() {
			var c, m string
			var y, ly int
			var v int64
			if err := rows.Scan(&c, &y, &m, &v, &ly); err != nil {
				return nil, err
			}
			x := by[c]
			if x == nil {
				x = &FAOCountry{Country: c, Latest: FAOYear{Year: ly}}
				by[c] = x
			}
			if y == ly {
				x.Latest.set(m, v)
			} else {
				if x.Prev == nil {
					x.Prev = &FAOYear{Year: y}
				}
				x.Prev.set(m, v)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		out := make([]FAOCountry, 0, len(by))
		for _, x := range by {
			out = append(out, *x)
		}
		return out, nil
	}
	val := func(y FAOYear, ms ...string) int64 {
		for _, m := range ms {
			var p *int64
			switch m {
			case "production":
				p = y.Production
			case "stocks":
				p = y.Stocks
			case "price":
				p = y.Price
			case "price_lw":
				p = y.PriceLW
			}
			if p != nil {
				return *p
			}
		}
		return 0
	}
	if p.Producers, err = group([]string{"production", "stocks"}); err != nil {
		return nil, err
	}
	sort.Slice(p.Producers, func(i, j int) bool {
		a, b := val(p.Producers[i].Latest, "production", "stocks"), val(p.Producers[j].Latest, "production", "stocks")
		return a > b || (a == b && p.Producers[i].Country < p.Producers[j].Country)
	})
	// Producer prices: the price measures only, so a country's price year stands on its own.
	if p.Prices, err = group([]string{"price", "price_lw"}); err != nil {
		return nil, err
	}
	for i := range p.Prices {
		keep := func(y *FAOYear) { y.Production, y.Area, y.Yield, y.Stocks = nil, nil, nil, nil }
		keep(&p.Prices[i].Latest)
		if p.Prices[i].Prev != nil {
			keep(p.Prices[i].Prev)
			if p.Prices[i].Prev.Price == nil && p.Prices[i].Prev.PriceLW == nil {
				p.Prices[i].Prev = nil
			}
		}
	}
	sort.Slice(p.Prices, func(i, j int) bool {
		a, b := val(p.Prices[i].Latest, "price", "price_lw"), val(p.Prices[j].Latest, "price", "price_lw")
		return a > b || (a == b && p.Prices[i].Country < p.Prices[j].Country)
	})
	if len(p.World) == 0 && len(p.Producers) == 0 && len(p.Prices) == 0 {
		return nil, ErrNoFAO
	}
	if rows, err := s.DB.QueryContext(ctx, `SELECT dataset, updated FROM ref_fao_meta`); err == nil {
		for rows.Next() {
			var d, u string
			if rows.Scan(&d, &u) == nil {
				p.Updated[d] = u
			}
		}
		rows.Close()
	}
	return p, nil
}

// FAOItemCountry returns every year FarmExc holds of one item in one country, oldest first.
func (s *Service) FAOItemCountry(ctx context.Context, item int, country string) ([]FAOYear, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT year, measure, value FROM ref_fao WHERE item = $1 AND country = $2 AND dataset <> 'PA'`, item, strings.ToUpper(country))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	by := map[int]*FAOYear{}
	for rows.Next() {
		var y int
		var m string
		var v int64
		if err := rows.Scan(&y, &m, &v); err != nil {
			return nil, err
		}
		if by[y] == nil {
			by[y] = &FAOYear{Year: y}
		}
		by[y].set(m, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return years(by), nil
}

// FAOCountryItems lists the items a country produces (or keeps, for animals), newest year each,
// with the country's rank among all producers that year.
func (s *Service) FAOCountryItems(ctx context.Context, country string) ([]FAOCountryItem, error) {
	rows, err := s.DB.QueryContext(ctx, `WITH c AS (
			SELECT item, measure, max(year) AS y FROM ref_fao WHERE country = $1 AND measure IN ('production', 'stocks') AND value > 0 GROUP BY item, measure)
		SELECT c.item, c.measure, c.y, f.value,
			(SELECT count(*) + 1 FROM ref_fao g WHERE g.item = c.item AND g.measure = c.measure AND g.year = c.y AND g.country <> 'WLD' AND g.value > f.value),
			w.value
		FROM c JOIN ref_fao f ON f.item = c.item AND f.measure = c.measure AND f.year = c.y AND f.country = $1
		LEFT JOIN ref_fao w ON w.item = c.item AND w.measure = c.measure AND w.year = c.y AND w.country = 'WLD'
		ORDER BY c.item`, strings.ToUpper(country))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FAOCountryItem{}
	for rows.Next() {
		var x FAOCountryItem
		if err := rows.Scan(&x.Item, &x.Measure, &x.Year, &x.Value, &x.Rank, &x.World); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// pqArray renders a text[] literal for = ANY($n) without importing the driver's helpers.
func pqArray(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = `"` + strings.ReplaceAll(strings.ReplaceAll(x, `\`, `\\`), `"`, `\"`) + `"`
	}
	return "{" + strings.Join(q, ",") + "}"
}

// FAOMarket is one country's demand for an item in FAO's newest supply-utilization year: how
// much it imports, produces and exports, and its newest producer price.
type FAOMarket struct {
	Country    string `json:"country"`
	Year       int    `json:"year"`
	Imports    int64  `json:"imports"`              // t, hundredths
	Production *int64 `json:"production,omitempty"` // t, hundredths (QCL, same year)
	Exports    *int64 `json:"exports,omitempty"`    // t, hundredths
	// Price is the newest producer price (USD/t, hundredths) no older than four years before Year.
	Price     *int64 `json:"price,omitempty"`
	PriceYear int    `json:"priceYear,omitempty"`
}

// FAOImporters returns the countries importing the most of an item in the newest year FAOSTAT's
// supply utilization accounts cover, largest first.
func (s *Service) FAOImporters(ctx context.Context, item, limit int) ([]FAOMarket, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.DB.QueryContext(ctx, `WITH y AS (SELECT max(year) AS y FROM ref_fao WHERE item = $1 AND measure = 'imports' AND country <> 'WLD'),
		top AS (SELECT f.country, f.year, f.value FROM ref_fao f, y WHERE f.item = $1 AND f.measure = 'imports' AND f.year = y.y
			AND f.country <> 'WLD' AND f.value > 0 ORDER BY f.value DESC, f.country LIMIT $2)
		SELECT top.country, top.year, top.value,
			(SELECT value FROM ref_fao WHERE item = $1 AND country = top.country AND measure = 'production' AND year = top.year),
			(SELECT value FROM ref_fao WHERE item = $1 AND country = top.country AND measure = 'exports' AND year = top.year),
			p.value, p.year
		FROM top LEFT JOIN LATERAL (SELECT value, year FROM ref_fao WHERE item = $1 AND country = top.country AND measure = 'price'
			AND year >= top.year - 4 ORDER BY year DESC LIMIT 1) p ON true
		ORDER BY top.value DESC, top.country`, item, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FAOMarket{}
	for rows.Next() {
		var m FAOMarket
		var py sql.NullInt64
		if err := rows.Scan(&m.Country, &m.Year, &m.Imports, &m.Production, &m.Exports, &m.Price, &py); err != nil {
			return nil, err
		}
		m.PriceYear = int(py.Int64)
		out = append(out, m)
	}
	return out, rows.Err()
}
