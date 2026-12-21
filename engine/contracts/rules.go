package contracts

import (
	"fmt"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
)

// Exchange rules beyond the contract table (ARCHITECTURE.md §1a): the holiday calendar, trading
// hours, daily limits that follow the settlement price, and position limits. FarmExc design
// values, modelled on exchange practice; to be reviewed by a commodity specialist before any
// real-money launch.

// ---- Holiday calendar ----

// easter returns Easter Sunday (Gregorian, anonymous algorithm).
func easter(year int) time.Time {
	a, b, c := year%19, year/100, year%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

// observed moves a fixed-date holiday that falls on a weekend to the nearest business day
// (Saturday → Friday, Sunday → Monday).
func observed(d time.Time) time.Time {
	switch d.Weekday() {
	case time.Saturday:
		return d.AddDate(0, 0, -1)
	case time.Sunday:
		return d.AddDate(0, 0, 1)
	}
	return d
}

// Holiday is one exchange holiday.
type Holiday struct {
	Date time.Time `json:"date"`
	Name string    `json:"name"`
}

// Holidays lists FarmExc's exchange holidays observed in year: New Year's Day, Good Friday,
// Christmas Day and Boxing Day (the days the large agricultural exchanges close in common).
// When 26 December is moved to Monday because 25 December is observed on Monday, Boxing Day is
// observed on Tuesday.
func Holidays(year int) []Holiday {
	var out []Holiday
	add := func(d time.Time, name string) {
		if d.Year() == year {
			out = append(out, Holiday{d, name})
		}
	}
	add(observed(time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)), "New Year's Day")
	add(observed(time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC)), "New Year's Day") // 1 Jan on a Saturday is observed on 31 Dec
	add(easter(year).AddDate(0, 0, -2), "Good Friday")
	xmas := observed(time.Date(year, 12, 25, 0, 0, 0, 0, time.UTC))
	add(xmas, "Christmas Day")
	boxing := observed(time.Date(year, 12, 26, 0, 0, 0, 0, time.UTC))
	if boxing.Equal(xmas) || boxing.Before(xmas) {
		boxing = xmas.AddDate(0, 0, 1)
		for boxing.Weekday() == time.Saturday || boxing.Weekday() == time.Sunday {
			boxing = boxing.AddDate(0, 0, 1)
		}
	}
	add(boxing, "Boxing Day")
	return out
}

func day(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// HolidayName returns the holiday's name if t's UTC date is an exchange holiday.
func HolidayName(t time.Time) (string, bool) {
	d := day(t)
	for _, h := range Holidays(d.Year()) {
		if h.Date.Equal(d) {
			return h.Name, true
		}
	}
	return "", false
}

// IsTradingDay reports whether t's UTC date is a weekday that is not an exchange holiday.
func IsTradingDay(t time.Time) bool {
	d := day(t)
	if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		return false
	}
	_, hol := HolidayName(d)
	return !hol
}

// ---- Trading hours ----

// Hours is a product's trading session, Monday to Friday on trading days, in UTC.
type Hours struct {
	Open, Close time.Duration // offsets from midnight UTC; Close is before the daily settlement
}

func (h Hours) String() string {
	f := func(d time.Duration) string { return fmt.Sprintf("%02d:%02d", int(d.Hours()), int(d.Minutes())%60) }
	return f(h.Open) + "–" + f(h.Close) + " UTC"
}

// groupHours: grains and inputs trade the longest (Asian, European and American hours); softs
// follow European and New York hours; livestock follows the American cash market.
var groupHours = map[Group]Hours{
	Grains:    {1 * time.Hour, 19*time.Hour + 20*time.Minute},
	Softs:     {7 * time.Hour, 18*time.Hour + 30*time.Minute},
	Livestock: {13*time.Hour + 30*time.Minute, 18*time.Hour + 5*time.Minute},
	Inputs:    {6 * time.Hour, 19 * time.Hour},
}

// Hours is the product's trading session.
func (p Product) Hours() Hours { return groupHours[p.Group] }

// LastDayClose: futures stop trading at 12:00 UTC on their last trading day.
const LastDayClose = 12 * time.Hour

// Expired reports whether trading in the contract has ended for good (after its last trading day's
// close). Spot never expires.
func (c Contract) Expired(now time.Time) bool {
	return !c.IsSpot() && !now.UTC().Before(c.LastDay.Add(LastDayClose))
}

// TradingStatus reports whether orders may be entered at now, and if not, why.
func (c Contract) TradingStatus(now time.Time) (bool, string) {
	now = now.UTC()
	if c.Expired(now) {
		return false, fmt.Sprintf("%s has expired: its last trading day was %s (trading ended %02d:00 UTC)",
			c.Symbol, c.LastDay.Format("2006-01-02"), int(LastDayClose.Hours()))
	}
	h := c.Product.Hours()
	if name, ok := HolidayName(now); ok {
		return false, fmt.Sprintf("market closed for %s; %s trades %s, Monday to Friday", name, c.Symbol, h)
	}
	if !IsTradingDay(now) {
		return false, fmt.Sprintf("market closed for the weekend; %s trades %s, Monday to Friday", c.Symbol, h)
	}
	tod := now.Sub(day(now))
	if tod < h.Open || tod >= h.Close {
		return false, fmt.Sprintf("market closed; %s trades %s, Monday to Friday", c.Symbol, h)
	}
	return true, ""
}

// ---- Daily price limits ----

// limitBps is each product's daily limit in basis points of the previous settlement price. The
// values are the contract table's fixed limits divided by the opening reference price, rounded
// to 50 bp, so the first day's limit and the percentage agree.
var limitBps = map[string]int64{
	"WHT": 1100, "CRN": 1050, "SOY": 1000, "RCE": 950, "BRL": 1000, "CNL": 950,
	"KCA": 950, "CCO": 1400, "SGR": 950, "CTN": 650, "OLV": 1000, "DTE": 1600, "OJC": 900,
	"LCT": 300, "FCT": 300, "LHG": 700, "MLK": 1350,
	"URE": 1500, "POT": 1450, "H2O": 650, "RFR": 1450,
}

// ExpansionPct: the day after a contract settles at its limit, the limit is 150% of normal.
const ExpansionPct = 150

// LimitBps is the product's daily limit in basis points of the settlement price.
func (p Product) LimitBps() int64 { return limitBps[p.Code] }

// DailyLimitTicks is the next session's limit in ticks for a settlement price in ticks:
// LimitBps of the settlement, ×1.5 when expanded, rounded down to a tick and at least one tick.
// Without a settlement the contract table's fixed limit applies.
func (p Product) DailyLimitTicks(settleTicks int64, expanded bool) int64 {
	if settleTicks <= 0 || p.LimitBps() == 0 {
		return p.LimitTicks()
	}
	l := settleTicks * p.LimitBps() / 10_000
	if expanded {
		l = l * ExpansionPct / 100
	}
	return max(l, 1)
}

// SessionLimits returns the price limits for the next session (limit, dynamic band = a quarter
// of it, market-order protection = a tenth), to be sent with the session end.
func (p Product) SessionLimits(settleTicks int64, expanded bool) book.Spec {
	l := p.DailyLimitTicks(settleTicks, expanded)
	return book.Spec{PriceLimit: l, DynamicBand: max(l/4, 1), MarketProtection: max(l/10, 1)}
}

// ---- Position limits and large-trader reporting ----

// PositionLimits are per account, in contracts, net long or short.
type PositionLimits struct {
	SpotMonth int64 `json:"spotMonth"` // the spot market, and a futures month once its delivery month has begun
	OneMonth  int64 `json:"oneMonth"`  // any other single futures month
	AllMonths int64 `json:"allMonths"` // all futures months of the product combined (net)
	Report    int64 `json:"report"`    // reportable level: a position this large raises a large-trader alert
}

var groupLimits = map[Group]PositionLimits{
	Grains:    {SpotMonth: 600, OneMonth: 2_000, AllMonths: 3_000, Report: 50},
	Softs:     {SpotMonth: 300, OneMonth: 1_000, AllMonths: 1_500, Report: 25},
	Livestock: {SpotMonth: 300, OneMonth: 1_000, AllMonths: 1_500, Report: 25},
	Inputs:    {SpotMonth: 200, OneMonth: 600, AllMonths: 1_000, Report: 25},
}

// Limits returns the product's position limits.
func (p Product) Limits() PositionLimits { return groupLimits[p.Group] }

// InSpotMonth reports whether the contract is the spot market or a futures month whose delivery
// month has begun.
func (c Contract) InSpotMonth(now time.Time) bool {
	return c.IsSpot() || !now.UTC().Before(c.Month)
}

// LimitFor is the single-contract position limit that applies to the contract at now.
func (c Contract) LimitFor(now time.Time) int64 {
	l := c.Product.Limits()
	if c.InSpotMonth(now) {
		return l.SpotMonth
	}
	return l.OneMonth
}
