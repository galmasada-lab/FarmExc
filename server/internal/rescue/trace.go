package rescue

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Farm-level traceability (BACKLOG R1) and cooperative accounts (R2).
//
// A lot may carry the farm's ID, the field plot (one point, or a polygon of 3–200 points, as the
// EU deforestation rules ask for) and, for a cooperative's lot, the member farmer it belongs to.
// The trace travels from lot to offer to shipment: buyers see only that a lot is traceable until
// they buy it; the shipment then carries the full trace for the buyer's due diligence.
//
// A cooperative (participant type "cooperative") keeps a list of member farmers and registers
// lots on their behalf, each attributed to one member. Member records hold a name and village
// only; no phone numbers or IDs of the person (data minimisation).

// MaxPlotPoints bounds a plot polygon.
const MaxPlotPoints = 200

// Trace is a lot's farm-level traceability. Every field is optional.
type Trace struct {
	FarmID   string            `json:"farmId,omitempty"`   // farm or plot registration, e.g. a national farm register ID
	Plot     []logistics.Point `json:"plot,omitempty"`     // one point, or a polygon of 3–200 points
	MemberID string            `json:"memberId,omitempty"` // a cooperative's member farmer (R2)
}

// Traceable reports whether the lot can be traced to a farm or plot.
func (t Trace) Traceable() bool { return t.FarmID != "" || len(t.Plot) > 0 }

func (t Trace) empty() bool { return !t.Traceable() && t.MemberID == "" }

var idRe = regexp.MustCompile(`^[\p{L}\p{N}._/-]{1,40}$`)

func validTrace(t Trace) (Trace, error) {
	t.FarmID, t.MemberID = strings.TrimSpace(t.FarmID), strings.TrimSpace(t.MemberID)
	if t.FarmID != "" && !idRe.MatchString(t.FarmID) {
		return t, invalid("farm ID: 1–40 letters, digits, . _ / or -")
	}
	if t.MemberID != "" && !idRe.MatchString(t.MemberID) {
		return t, invalid("member ID: 1–40 letters, digits, . _ / or -")
	}
	if n := len(t.Plot); n == 2 || n > MaxPlotPoints {
		return t, invalid("the plot is one point or a polygon of 3 to %d points", MaxPlotPoints)
	}
	for _, p := range t.Plot {
		if p.LatE6 < -90_000_000 || p.LatE6 > 90_000_000 || p.LonE6 < -180_000_000 || p.LonE6 > 180_000_000 {
			return t, invalid("a plot point is outside the map")
		}
	}
	return t, nil
}

// Member is one member farmer of a cooperative.
type Member struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Village   string `json:"village,omitempty"`
	Active    bool   `json:"active"`
	CreatedMs int64  `json:"createdMs"`
}

// MemberInput adds or updates a member.
type MemberInput struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Village string `json:"village"`
}

// Members lists the cooperative's members, active first, then by ID.
func (s *Service) Members(ctx context.Context, coop string) ([]Member, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, village, active, created_ms FROM rescue_coop_members
		WHERE coop = $1 ORDER BY active DESC, id LIMIT 5000`, coop)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ID, &m.Name, &m.Village, &m.Active, &m.CreatedMs); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// PutMember adds a member, or renames and reactivates an existing one.
func (s *Service) PutMember(ctx context.Context, coop string, in MemberInput) (Member, error) {
	in.ID, in.Name, in.Village = strings.TrimSpace(in.ID), strings.TrimSpace(in.Name), strings.TrimSpace(in.Village)
	if !idRe.MatchString(in.ID) {
		return Member{}, invalid("member ID: 1–40 letters, digits, . _ / or -")
	}
	if err := text("name", in.Name, 80, true); err != nil {
		return Member{}, err
	}
	if err := text("village", in.Village, 80, false); err != nil {
		return Member{}, err
	}
	m := Member{ID: in.ID, Name: in.Name, Village: in.Village, Active: true, CreatedMs: s.now().UnixMilli()}
	err := s.DB.QueryRowContext(ctx, `INSERT INTO rescue_coop_members (coop, id, name, village, active, created_ms)
		VALUES ($1, $2, $3, $4, true, $5)
		ON CONFLICT (coop, id) DO UPDATE SET name = EXCLUDED.name, village = EXCLUDED.village, active = true
		RETURNING created_ms`, coop, m.ID, m.Name, m.Village, m.CreatedMs).Scan(&m.CreatedMs)
	return m, err
}

// RemoveMember deactivates a member; their past lots keep the attribution.
func (s *Service) RemoveMember(ctx context.Context, coop, id string) (Member, error) {
	var m Member
	err := s.DB.QueryRowContext(ctx, `UPDATE rescue_coop_members SET active = false WHERE coop = $1 AND id = $2
		RETURNING id, name, village, active, created_ms`, coop, id).Scan(&m.ID, &m.Name, &m.Village, &m.Active, &m.CreatedMs)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, ErrNotFound
	}
	return m, err
}

// checkMember requires memberID to be an active member of owner's cooperative.
func (s *Service) checkMember(ctx context.Context, tx *sql.Tx, owner, memberID string) error {
	if memberID == "" {
		return nil
	}
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT active FROM rescue_coop_members WHERE coop = $1 AND id = $2`, owner, memberID).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !active) {
		return invalid("member %q is not an active member of your cooperative", memberID)
	}
	return err
}
