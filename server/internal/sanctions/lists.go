// Package sanctions screens participants against the free official sanctions lists
// (ARCHITECTURE.md §8a): the UN Security Council Consolidated List, the EU Consolidated
// Financial Sanctions List and the US Treasury OFAC SDN list. The lists are downloaded from their
// publishers once a day (when FARMEXC_SANCTIONS=live), parsed into one index and kept in the
// ledger database, so a restart does not need the network.
//
// Every participant profile is screened when it is submitted and again after each list update:
// the legal name, the organisation and the beneficial owner are matched against every listed
// name and alias, and the country against the comprehensively embargoed jurisdictions. A
// possible match holds the profile for the operator, who records it as a false positive (with a
// note) or a confirmed match; the identity review cannot approve an account while a match is
// open or confirmed. A screening is a fuzzy name comparison, not a legal determination; the
// operator decides, and the records keep who decided what and when.
package sanctions

import (
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// List names.
const (
	UN   = "un"
	EU   = "eu"
	OFAC = "ofac"
)

// Entry kinds.
const (
	Person = "person"
	Entity = "entity"
)

// Entry is one listed person or entity.
type Entry struct {
	List      string   `json:"list"`
	Ref       string   `json:"ref"`  // the publisher's id (UN reference number, EU logical id, OFAC ent_num)
	Kind      string   `json:"kind"` // person | entity
	Name      string   `json:"name"`
	Aliases   []string `json:"aliases,omitempty"`
	Countries []string `json:"countries,omitempty"` // as published (ISO codes for EU, names for UN and OFAC)
	Programme string   `json:"programme,omitempty"`
}

// Names returns the entry's name and aliases.
func (e Entry) Names() []string { return append([]string{e.Name}, e.Aliases...) }

func addUnique(list []string, v string) []string {
	v = strings.Join(strings.Fields(v), " ")
	if v == "" {
		return list
	}
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return list
		}
	}
	return append(list, v)
}

// ParseUN reads the UN Security Council Consolidated List XML
// (https://scsanctions.un.org/resources/xml/en/consolidated.xml).
func ParseUN(r io.Reader) ([]Entry, error) {
	type alias struct {
		Quality string `xml:"QUALITY"`
		Name    string `xml:"ALIAS_NAME"`
	}
	type rec struct {
		DataID    string   `xml:"DATAID"`
		First     string   `xml:"FIRST_NAME"`
		Second    string   `xml:"SECOND_NAME"`
		Third     string   `xml:"THIRD_NAME"`
		Fourth    string   `xml:"FOURTH_NAME"`
		ListType  string   `xml:"UN_LIST_TYPE"`
		Reference string   `xml:"REFERENCE_NUMBER"`
		Original  string   `xml:"NAME_ORIGINAL_SCRIPT"`
		Nation    []string `xml:"NATIONALITY>VALUE"`
		IAlias    []alias  `xml:"INDIVIDUAL_ALIAS"`
		EAlias    []alias  `xml:"ENTITY_ALIAS"`
		IAddr     []string `xml:"INDIVIDUAL_ADDRESS>COUNTRY"`
		EAddr     []string `xml:"ENTITY_ADDRESS>COUNTRY"`
	}
	dec := xml.NewDecoder(r)
	var out []Entry
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("UN list: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || (se.Name.Local != "INDIVIDUAL" && se.Name.Local != "ENTITY") {
			continue
		}
		var x rec
		if err := dec.DecodeElement(&x, &se); err != nil {
			return nil, fmt.Errorf("UN list: %w", err)
		}
		e := Entry{List: UN, Ref: strings.TrimSpace(x.Reference), Kind: Person, Programme: strings.TrimSpace(x.ListType)}
		if e.Ref == "" {
			e.Ref = "dataid:" + strings.TrimSpace(x.DataID)
		}
		if se.Name.Local == "ENTITY" {
			e.Kind = Entity
		}
		e.Name = strings.Join(strings.Fields(strings.Join([]string{x.First, x.Second, x.Third, x.Fourth}, " ")), " ")
		for _, a := range append(x.IAlias, x.EAlias...) {
			if !strings.EqualFold(strings.TrimSpace(a.Quality), "Low") { // "low quality" aliases are too vague to screen on
				e.Aliases = addUnique(e.Aliases, a.Name)
			}
		}
		e.Aliases = addUnique(e.Aliases, x.Original)
		for _, c := range append(append(x.Nation, x.IAddr...), x.EAddr...) {
			e.Countries = addUnique(e.Countries, c)
		}
		if e.Name != "" {
			out = append(out, e)
		}
	}
	return out, nil
}

// ParseEU reads the EU Consolidated Financial Sanctions List, XML version 1.1
// (https://webgate.ec.europa.eu/fsd/fsf/public/files/xmlFullSanctionsList_1_1/content?token=...).
func ParseEU(r io.Reader) ([]Entry, error) {
	type attrName struct {
		Whole string `xml:"wholeName,attr"`
		First string `xml:"firstName,attr"`
		Mid   string `xml:"middleName,attr"`
		Last  string `xml:"lastName,attr"`
	}
	type country struct {
		ISO2 string `xml:"countryIso2Code,attr"`
	}
	type rec struct {
		LogicalID string `xml:"logicalId,attr"`
		EURef     string `xml:"euReferenceNumber,attr"`
		Subject   struct {
			Code string `xml:"code,attr"`
		} `xml:"subjectType"`
		Regulation []struct {
			Programme string `xml:"programme,attr"`
		} `xml:"regulation"`
		Names       []attrName `xml:"nameAlias"`
		Citizenship []country  `xml:"citizenship"`
		Address     []country  `xml:"address"`
		Birth       []country  `xml:"birthdate"`
	}
	dec := xml.NewDecoder(r)
	var out []Entry
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("EU list: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "sanctionEntity" {
			continue
		}
		var x rec
		if err := dec.DecodeElement(&x, &se); err != nil {
			return nil, fmt.Errorf("EU list: %w", err)
		}
		e := Entry{List: EU, Ref: x.EURef, Kind: Entity}
		if e.Ref == "" {
			e.Ref = "logical:" + x.LogicalID
		}
		if x.Subject.Code == "person" {
			e.Kind = Person
		}
		if len(x.Regulation) > 0 {
			e.Programme = x.Regulation[0].Programme
		}
		var names []string
		for _, n := range x.Names {
			w := n.Whole
			if strings.TrimSpace(w) == "" {
				w = strings.Join([]string{n.First, n.Mid, n.Last}, " ")
			}
			names = addUnique(names, w)
		}
		if len(names) == 0 {
			continue
		}
		e.Name, e.Aliases = names[0], names[1:]
		for _, c := range append(append(x.Citizenship, x.Address...), x.Birth...) {
			if c.ISO2 != "" && c.ISO2 != "00" {
				e.Countries = addUnique(e.Countries, c.ISO2)
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// ofacNull is OFAC's empty-field marker.
const ofacNull = "-0-"

func ofacField(rec []string, i int) string {
	if i >= len(rec) {
		return ""
	}
	v := strings.TrimSpace(rec[i])
	if v == ofacNull || strings.Trim(v, "\x1a ") == "" {
		return ""
	}
	return v
}

func ofacReader(r io.Reader) *csv.Reader {
	c := csv.NewReader(r)
	c.FieldsPerRecord = -1
	c.LazyQuotes = true
	c.ReuseRecord = false
	return c
}

// ofacName turns "LAST, First Middle" into "First Middle LAST" (the token matcher does not care
// about order, but people reading a hit do).
func ofacName(n string, person bool) string {
	if !person {
		return n
	}
	if last, first, ok := strings.Cut(n, ","); ok && strings.TrimSpace(first) != "" {
		return strings.TrimSpace(first) + " " + strings.TrimSpace(last)
	}
	return n
}

// ParseOFAC reads the OFAC SDN list in its legacy CSV files: SDN.CSV (required), ALT.CSV and
// ADD.CSV (each may be nil) from https://sanctionslistservice.ofac.treas.gov/api/PublicationPreview/exports/.
// Vessels and aircraft are skipped: they are not counterparties.
func ParseOFAC(sdn, alt, add io.Reader) ([]Entry, error) {
	byID := map[string]int{}
	var out []Entry
	c := ofacReader(sdn)
	for {
		rec, err := c.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("OFAC SDN.CSV: %w", err)
		}
		id, name, typ := ofacField(rec, 0), ofacField(rec, 1), strings.ToLower(ofacField(rec, 2))
		if id == "" || name == "" || typ == "vessel" || typ == "aircraft" {
			continue
		}
		person := typ == "individual"
		e := Entry{List: OFAC, Ref: id, Kind: Entity, Name: ofacName(name, person), Programme: ofacField(rec, 3)}
		if person {
			e.Kind = Person
		}
		byID[id] = len(out)
		out = append(out, e)
	}
	if alt != nil {
		c := ofacReader(alt)
		for {
			rec, err := c.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("OFAC ALT.CSV: %w", err)
			}
			if i, ok := byID[ofacField(rec, 0)]; ok {
				if n := ofacField(rec, 3); n != "" {
					out[i].Aliases = addUnique(out[i].Aliases, ofacName(n, out[i].Kind == Person))
				}
			}
		}
	}
	if add != nil {
		c := ofacReader(add)
		for {
			rec, err := c.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("OFAC ADD.CSV: %w", err)
			}
			if i, ok := byID[ofacField(rec, 0)]; ok {
				if n := ofacField(rec, 4); n != "" {
					out[i].Countries = addUnique(out[i].Countries, n)
				}
			}
		}
	}
	return out, nil
}
