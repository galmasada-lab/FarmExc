package connect

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Event is one normalised tracking event, whichever source it came from.
type Event struct {
	ID        string    `json:"id"`
	TS        time.Time `json:"ts"`
	Kind      string    `json:"kind"`     // DCSA code: LOAD, DISC, GTIN, GTOT, DEPA, ARRI, ...
	Location  string    `json:"location"` // UN/LOCODE
	Actual    bool      `json:"actual"`   // false: estimated or planned, never moves a shipment
	Container string    `json:"container,omitempty"`
	Source    string    `json:"source"`
}

// Tracker returns the events for one container (equipment reference).
type Tracker interface {
	Events(ctx context.Context, container string) ([]Event, error)
}

// TnT is a DCSA Track & Trace 2.2 client. Maersk's is at
// https://api.maersk.com/track-and-trace-private with the key in a Consumer-Key header.
type TnT struct {
	BaseURL   string
	Key       string
	KeyHeader string // default API-Key
	HTTP      *http.Client
}

type dcsaEvent struct {
	EventID                string `json:"eventID"`
	EventType              string `json:"eventType"`
	EventClassifierCode    string `json:"eventClassifierCode"`
	EventDateTime          string `json:"eventDateTime"`
	EquipmentEventTypeCode string `json:"equipmentEventTypeCode"`
	TransportEventTypeCode string `json:"transportEventTypeCode"`
	EquipmentReference     string `json:"equipmentReference"`
	EventLocation          struct {
		UNLocationCode string `json:"UNLocationCode"`
	} `json:"eventLocation"`
	TransportCall struct {
		UNLocationCode string `json:"UNLocationCode"`
		Location       struct {
			UNLocationCode string `json:"UNLocationCode"`
		} `json:"location"`
	} `json:"transportCall"`
}

// Events implements Tracker.
func (c *TnT) Events(ctx context.Context, container string) ([]Event, error) {
	q := url.Values{}
	q.Set("equipmentReference", container)
	q.Set("eventType", "EQUIPMENT,TRANSPORT")
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(c.BaseURL, "/")+"/events?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	setKey(req, c.KeyHeader, c.Key)
	var raw []dcsaEvent
	if err := doJSON(ctx, c.HTTP, req, &raw); err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(raw))
	for _, e := range raw {
		kind := e.EquipmentEventTypeCode
		if e.EventType == "TRANSPORT" {
			kind = e.TransportEventTypeCode
		}
		loc := e.EventLocation.UNLocationCode
		if loc == "" {
			loc = e.TransportCall.UNLocationCode
		}
		if loc == "" {
			loc = e.TransportCall.Location.UNLocationCode
		}
		ts := parseTime(e.EventDateTime)
		if kind == "" || ts.IsZero() {
			continue
		}
		ctn := e.EquipmentReference
		if ctn == "" {
			ctn = container
		}
		out = append(out, Event{ID: e.EventID, TS: ts, Kind: kind, Location: loc,
			Actual: e.EventClassifierCode == "ACT", Container: ctn, Source: "dcsa-tnt"})
	}
	sortEvents(out)
	return out, nil
}

func sortEvents(es []Event) {
	sort.SliceStable(es, func(i, j int) bool { return es[i].TS.Before(es[j].TS) })
}

// Tracking is the Terminal49 API (https://terminal49.com/docs): the container is looked up by
// number (GET {base}/containers?filter[number]=...) and its transport events read from
// GET {base}/containers/{id}/transport_events, with an "Authorization: Token <key>" header. The
// container must already be tracked (a tracking request for its bill of lading); Terminal49's
// free plan does not allow these reads, so this connector needs a paid plan (owner's decision).
type Tracking struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
}

// Terminal49 event names mapped to DCSA codes; names not listed (rail, availability, delivery)
// do not move a shipment and are dropped.
var trackingKinds = map[string]string{
	"container.transport.empty_out":                 "GTOT",
	"container.transport.full_in":                   "GTIN",
	"container.transport.vessel_loaded":             "LOAD",
	"container.transport.vessel_departed":           "DEPA",
	"container.transport.vessel_arrived":            "ARRI",
	"container.transport.vessel_berthed":            "ARRI",
	"container.transport.vessel_discharged":         "DISC",
	"container.transport.full_out":                  "GTOT",
	"container.transport.empty_in":                  "GTIN",
	"container.transport.estimated.vessel_departed": "DEPA",
	"container.transport.estimated.vessel_arrived":  "ARRI",
}

type jsonAPIEvents struct {
	Data []struct {
		ID         string `json:"id"`
		Attributes struct {
			Event     string `json:"event"`
			Timestamp string `json:"timestamp"`
			Locode    string `json:"location_locode"`
		} `json:"attributes"`
	} `json:"data"`
}

func (c *Tracking) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(c.BaseURL, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Token "+c.Key)
	return doJSON(ctx, c.HTTP, req, out)
}

// Events implements Tracker.
func (c *Tracking) Events(ctx context.Context, container string) ([]Event, error) {
	var found struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/containers?"+url.Values{"filter[number]": {container}}.Encode(), &found); err != nil {
		return nil, err
	}
	if len(found.Data) == 0 || found.Data[0].ID == "" {
		return nil, ErrUnknownContainer
	}
	var raw jsonAPIEvents
	if err := c.get(ctx, "/containers/"+url.PathEscape(found.Data[0].ID)+"/transport_events", &raw); err != nil {
		return nil, err
	}
	var out []Event
	for _, d := range raw.Data {
		kind, ok := trackingKinds[d.Attributes.Event]
		ts := parseTime(d.Attributes.Timestamp)
		if !ok || ts.IsZero() {
			continue
		}
		out = append(out, Event{ID: d.ID, TS: ts, Kind: kind, Location: d.Attributes.Locode,
			Actual: !strings.Contains(d.Attributes.Event, ".estimated."), Container: container, Source: "terminal49"})
	}
	sortEvents(out)
	return out, nil
}

// Mock is a Tracker with fixed events, for simulation and tests.
type Mock map[string][]Event

// Events implements Tracker.
func (m Mock) Events(_ context.Context, container string) ([]Event, error) {
	es, ok := m[container]
	if !ok {
		return nil, ErrUnknownContainer
	}
	out := append([]Event(nil), es...)
	sortEvents(out)
	return out, nil
}

// ErrUnknownContainer is returned by Mock for a container it has no events for.
var ErrUnknownContainer = errors.New("connect: unknown container")

// FirstAnswer asks each tracker in order and returns the first answer (DCSA before a paid
// tracking provider).
func FirstAnswer(ctx context.Context, ts []Tracker, container string) ([]Event, error) {
	var errs []error
	for _, t := range ts {
		es, err := t.Events(ctx, container)
		if err == nil {
			return es, nil
		}
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		return nil, errors.New("connect: no tracker is on")
	}
	return nil, errors.Join(errs...)
}

// Apply moves a shipment along with actual events (estimated and planned ones are ignored):
//
//	GTIN at the origin port, LOAD or DEPA       → goods_in_transit
//	DISC or ARRI at destPort                     → arrived
//
// inspected is never set from carrier events: the buyer's inspection does that. Apply is safe to
// run again with the same or a longer event list. It returns the number of state changes made.
func Apply(s *logistics.Shipment, originPort, destPort string, es []Event) int {
	n := 0
	sortEvents(es)
	for _, e := range es {
		if !e.Actual {
			continue
		}
		note := e.Source + " " + e.Kind + " " + e.Location
		switch {
		case s.State == logistics.Booked && (e.Kind == "LOAD" || e.Kind == "DEPA" || (e.Kind == "GTIN" && e.Location == originPort)):
			if s.Advance(logistics.GoodsInTransit, note, e.TS) == nil {
				n++
			}
		case (s.State == logistics.Booked || s.State == logistics.GoodsInTransit) && (e.Kind == "DISC" || e.Kind == "ARRI") && e.Location == destPort:
			if s.State == logistics.Booked {
				if s.Advance(logistics.GoodsInTransit, "inferred from "+note, e.TS) == nil {
					n++
				}
			}
			if s.Advance(logistics.Arrived, note, e.TS) == nil {
				n++
			}
		}
	}
	return n
}
