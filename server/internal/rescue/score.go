package rescue

import (
	"context"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
	"github.com/lib/pq"
)

// Counterparty performance score (BACKLOG R6), from the account's rescue shipments. Simulated
// like everything else here. As a seller: on-time arrival and inspections that end in release.
// As a buyer: prompt inspection (it is what releases the farmer's money) and disputes the
// operator upheld. The score is the mean of the rates that apply, in basis points; the grade is
// A–D, or "new" below MinScoredDeals finished deals. The ranking charges the buyer's grade as
// extra counterparty risk, so a farmer's best option already allows for an unreliable buyer.

// MinScoredDeals is how many finished deals an account needs before it gets a letter grade.
const MinScoredDeals = 3

// Grade risk added to a destination's RiskBps (on revenue) by its account's grade.
var gradeRiskBps = map[string]int64{"A": 0, "B": 100, "C": 300, "D": 800}

// Score is one account's counterparty score. A rate of -1 means it does not apply yet.
type Score struct {
	Account             string `json:"account"`
	Deals               int    `json:"deals"` // finished: escrow released or refunded
	OnTimeBps           int64  `json:"onTimeBps"`
	InspectionPassBps   int64  `json:"inspectionPassBps"`
	PromptInspectionBps int64  `json:"promptInspectionBps"`
	UpheldDisputeBps    int64  `json:"upheldDisputeBps"`
	ScoreBps            int64  `json:"scoreBps"`
	Grade               string `json:"grade"`
	Simulated           bool   `json:"simulated"`
}

type ratio struct{ ok, n int64 }

func (r *ratio) add(ok bool) {
	r.n++
	if ok {
		r.ok++
	}
}

func (r ratio) bps() int64 {
	if r.n == 0 {
		return -1
	}
	return r.ok * 10_000 / r.n
}

func eventAt(sh logistics.Shipment, state string) (time.Time, bool) {
	for _, e := range sh.Events {
		if e.State == state {
			return e.TS, true
		}
	}
	return time.Time{}, false
}

// PromptInspection is how long a buyer may take to inspect after arrival.
const PromptInspection = 48 * time.Hour

// ScoreOf computes account's score from shipments it is a party to.
func ScoreOf(account string, ships []ShipmentView) Score {
	var onTime, pass, prompt, upheld ratio
	deals := 0
	for _, v := range ships {
		esc := v.Escrow
		if esc.State == EscrowReleased || esc.State == EscrowRefunded || esc.State == EscrowSettled {
			if v.Farmer == account || v.Buyer == account {
				deals++
			}
		}
		booked, _ := eventAt(v.Shipment, logistics.Booked)
		arrived, hasArrived := eventAt(v.Shipment, logistics.Arrived)
		if v.Farmer == account {
			if hasArrived {
				onTime.add(!arrived.After(booked.Add(time.Duration(v.Quote.Days+1) * 24 * time.Hour)))
			}
			if esc.Inspection != nil && esc.State != EscrowDisputed {
				pass.add(esc.State == EscrowReleased)
			}
		}
		if v.Buyer == account {
			if inspected, ok := eventAt(v.Shipment, logistics.Inspected); ok && hasArrived {
				prompt.add(inspected.Sub(arrived) <= PromptInspection)
			}
			if esc.Inspection != nil && !esc.Inspection.Passed && esc.State != EscrowDisputed {
				upheld.add(esc.State != EscrowReleased) // refunded or settled: the claim stood, at least in part
			}
		}
	}
	sc := Score{Account: account, Deals: deals, OnTimeBps: onTime.bps(), InspectionPassBps: pass.bps(),
		PromptInspectionBps: prompt.bps(), UpheldDisputeBps: upheld.bps(), ScoreBps: -1, Grade: "new", Simulated: true}
	var sum, n int64
	for _, b := range []int64{sc.OnTimeBps, sc.InspectionPassBps, sc.PromptInspectionBps, sc.UpheldDisputeBps} {
		if b >= 0 {
			sum, n = sum+b, n+1
		}
	}
	if n > 0 {
		sc.ScoreBps = sum / n
	}
	if deals >= MinScoredDeals && n > 0 {
		switch {
		case sc.ScoreBps >= 9500:
			sc.Grade = "A"
		case sc.ScoreBps >= 8500:
			sc.Grade = "B"
		case sc.ScoreBps >= 7000:
			sc.Grade = "C"
		default:
			sc.Grade = "D"
		}
	}
	return sc
}

// Scores returns the score of each account.
func (s *Service) Scores(ctx context.Context, accounts []string) (map[string]Score, error) {
	out := map[string]Score{}
	if len(accounts) == 0 {
		return out, nil
	}
	ships, err := s.shipmentsWhere(ctx, `farmer = ANY($1) OR buyer = ANY($1) ORDER BY seq`, pq.Array(accounts))
	if err != nil {
		return nil, err
	}
	for _, a := range accounts {
		var mine []ShipmentView
		for _, v := range ships {
			if v.Farmer == a || v.Buyer == a {
				mine = append(mine, v)
			}
		}
		out[a] = ScoreOf(a, mine)
	}
	return out, nil
}

// MyScore is the account's own score.
func (s *Service) MyScore(ctx context.Context, account string) (Score, error) {
	m, err := s.Scores(ctx, []string{account})
	return m[account], err
}

// gradeBuyers sets each FarmExc buyer's grade and charges it as counterparty risk.
func (s *Service) gradeBuyers(ctx context.Context, ds []Destination) error {
	seen := map[string]bool{}
	var accs []string
	for _, d := range ds {
		if d.Account != "" && !seen[d.Account] {
			seen[d.Account] = true
			accs = append(accs, d.Account)
		}
	}
	sc, err := s.Scores(ctx, accs)
	if err != nil {
		return err
	}
	for i := range ds {
		if g, ok := sc[ds[i].Account]; ok {
			ds[i].BuyerGrade = g.Grade
			ds[i].RiskBps += gradeRiskBps[g.Grade]
		}
	}
	return nil
}
