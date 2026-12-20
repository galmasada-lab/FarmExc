package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

func TestPrintCheck(t *testing.T) {
	var b bytes.Buffer
	rep := &marketintel.CheckReport{Since: "2026-10-20", Compared: 2, Agree: 1, Rows: []marketintel.CheckRow{
		{Country: "CL", FAO: 388, Stage: "wholesale", Currency: "CLP", PerKg: map[string]float64{"cl-odepa": 580, "wfp": 2900}, Spread: 5},
		{Country: "MY", FAO: 388, Stage: "retail", Currency: "MYR", PerKg: map[string]float64{"my-pricecatcher": 7.75, "wfp": 7.5}, Spread: 1.03, OK: true},
	}}
	err := printCheck(&b, rep)
	if err == nil || !strings.Contains(err.Error(), "1 product") {
		t.Fatalf("err %v", err)
	}
	out := b.String()
	if !strings.Contains(out, "DIFF CL FAO 388 wholesale x5.00  CLP/kg: cl-odepa 580.00, wfp 2900.00") || !strings.Contains(out, "ok   MY FAO 388") {
		t.Fatalf("output:\n%s", out)
	}
	if err := printCheck(&b, &marketintel.CheckReport{Compared: 1, Agree: 1}); err != nil {
		t.Fatal(err)
	}
}
