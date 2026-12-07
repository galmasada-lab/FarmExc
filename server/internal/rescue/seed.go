package rescue

import (
	"embed"
	"fmt"
	"strings"
)

// Seed data exported from the Supabase research database (seed/export.sql). It is checked in
// and embedded so that the engine has no run-time dependency on Supabase.
//
//go:embed seed/*.psv
var seedFS embed.FS

// Org is a candidate destination from the research directory: a processor, importer, food bank,
// humanitarian buyer or logistics partner. It has no price or capacity yet; those come from the
// organisation itself once it joins (simulation until then).
type Org struct {
	Type    string   `json:"type"` // processor | importer | food_bank | humanitarian | logistics
	Country string   `json:"country"`
	Name    string   `json:"name"`
	Sectors []string `json:"sectors"`
	Website string   `json:"website,omitempty"`
}

// SeedPathway is one row of the research use-pathway map.
type SeedPathway struct {
	Commodity, Pathway, Requirements, Conversion, Buyers, Source string
}

func readPSV(name string, cols int) ([][]string, error) {
	b, err := seedFS.ReadFile("seed/" + name)
	if err != nil {
		return nil, err
	}
	var out [][]string
	for i, line := range strings.Split(string(b), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != cols {
			return nil, fmt.Errorf("rescue seed %s line %d: %d fields, want %d", name, i+1, len(f), cols)
		}
		out = append(out, f)
	}
	return out, nil
}

// SeedOrgs returns the research directory of candidate destinations.
func SeedOrgs() ([]Org, error) {
	rows, err := readPSV("organizations.psv", 5)
	if err != nil {
		return nil, err
	}
	out := make([]Org, 0, len(rows))
	for _, r := range rows {
		o := Org{Type: r[0], Country: r[1], Name: r[2], Website: r[4]}
		if r[3] != "" {
			o.Sectors = strings.Split(r[3], ",")
		}
		out = append(out, o)
	}
	return out, nil
}

// SeedPathways returns the research use-pathway map.
func SeedPathways() ([]SeedPathway, error) {
	rows, err := readPSV("use_pathways.psv", 6)
	if err != nil {
		return nil, err
	}
	out := make([]SeedPathway, 0, len(rows))
	for _, r := range rows {
		out = append(out, SeedPathway{r[0], r[1], r[2], r[3], r[4], r[5]})
	}
	return out, nil
}

// OrgKind maps a directory type to the rescue ladder.
func OrgKind(t string) (Kind, bool) {
	switch t {
	case "importer":
		return Commercial, true
	case "processor":
		return Processor, true
	case "humanitarian":
		return Humanitarian, true
	case "food_bank":
		return FoodBank, true
	}
	return 0, false
}
