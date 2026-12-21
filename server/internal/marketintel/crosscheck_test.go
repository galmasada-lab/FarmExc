package marketintel

import (
	"math"
	"testing"
)

func TestKgOf(t *testing.T) {
	for unit, want := range map[string]float64{"kg": 1, "t": 1000, "100kg": 100, "$/caja 18 kg": 18, "cwt": 45.359237, "lb": 0.45359237,
		"quintal": 100, "1kg": 1, "Tonnes": 1000, "$/kilo": 1, "500 g": 0.5, "catty": 0.60478982} {
		got, ok := kgOf(unit)
		if !ok || math.Abs(got-want) > 1e-9 {
			t.Errorf("%q: %v %v, want %v", unit, got, ok, want)
		}
	}
	for _, unit := range []string{"bu", "dozen", "head", "box", "", "%", "$/unidad"} {
		if _, ok := kgOf(unit); ok {
			t.Errorf("%q counted as a weight", unit)
		}
	}
}

func TestCompare(t *testing.T) {
	by := map[checkKey]map[string][]float64{
		{"MY", "retail", "MYR", 388}:    {"my-pricecatcher": {7.75}, "agriculturalwholesaleprices.com": {7.1, 8.0, 7.5}},
		{"CL", "wholesale", "CLP", 388}: {"cl-odepa": {580}, "wfp": {2900}},
		{"TW", "wholesale", "TWD", 388}: {"tw-moa": {40}}, // one source: nothing to compare
	}
	rows := compare(by)
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	if rows[0].OK || rows[0].Country != "CL" || rows[0].Spread != 5 {
		t.Errorf("disagreement first: %+v", rows[0])
	}
	if !rows[1].OK || rows[1].PerKg["agriculturalwholesaleprices.com"] != 7.5 {
		t.Errorf("agreement %+v", rows[1])
	}
}

func TestParseAWP(t *testing.T) {
	b := []byte(`{"data":[
		{"market":{"id":"mk_1","name":"W.P. Kuala Lumpur","country":"MY"},"product":"TOMATO","price":7.9,"currency":"MYR","unit":"kg","type":"retail","kind":"average"},
		{"market":{"id":"mk_2","name":"CEAGESP São Paulo","country":"BR"},"product":"ABACATE","price":40,"currency":"BRL","unit":"box","type":"wholesale","kind":"modal"},
		{"market":{"id":"mk_3","name":"Kalimati","country":"NP"},"product":"Tomato Big","price":6000,"currency":"NPR","unit":"quintal","type":"wholesale","kind":"modal"},
		{"market":{"id":"mk_3","name":"Kalimati","country":"NP"},"product":"Tomato Big","price":5000,"currency":"NPR","unit":"quintal","type":"wholesale","kind":"min"}],"meta":{}}`)
	ps, err := parseAWP(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].fao != 388 || ps[0].perKg != 7.9 || ps[1].perKg != 60 || ps[1].stage != "wholesale" {
		t.Fatalf("parsed %+v", ps)
	}
	if _, err := parseAWP([]byte(`{"error":{"code":"unauthorized","message":"bad key"}}`)); err == nil {
		t.Error("error answer accepted")
	}
}
