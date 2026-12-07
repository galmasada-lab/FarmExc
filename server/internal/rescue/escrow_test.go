package rescue

import "testing"

func TestVerdict(t *testing.T) {
	sp := Spec{Grade: "B", MaxDefectBps: 500}
	cases := []struct {
		in   InspectionInput
		ok   bool
		want string
	}{
		{InspectionInput{Grade: "B", DefectBps: 500}, true, ""},
		{InspectionInput{Grade: "a", DefectBps: 0}, true, ""},
		{InspectionInput{Grade: "C"}, false, "grade C is below the agreed grade B"},
		{InspectionInput{Grade: "B", DefectBps: 501}, false, "5.01% out of spec is above the agreed 5%"},
	}
	for _, c := range cases {
		ok, why := sp.Verdict(c.in)
		if ok != c.ok || why != c.want {
			t.Errorf("%+v: %v %q", c.in, ok, why)
		}
	}
	if !gradeMeets("anything", "") || gradeMeets("Extra", "Class I") || !gradeMeets(" class i ", "Class I") {
		t.Fatal("non-letter grades")
	}
	if amountCents(26_000, 29_000) != 754_000 || amountCents(1, 499) != 0 || amountCents(1, 500) != 1 {
		t.Fatal("amount rounding")
	}
}
