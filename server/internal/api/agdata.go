package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
)

// Outside agricultural data (package agdata). All public and read-only: weather and crop risk for
// a position, satellite field mapping around it, and the open-data catalogue.

// AgData is the outside-data service.
type AgData interface {
	Weather(ctx context.Context, c agdata.Coord) (agdata.Report, error)
	Fields(ctx context.Context, c agdata.Coord) (agdata.Fields, error)
	Sources() []agdata.Source
}

func (s *Server) agdataRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/agdata/sources", s.agSources)
	m.HandleFunc("GET /api/v1/agdata/languages", s.agLanguages)
	m.HandleFunc("GET /api/v1/agdata/weather", s.agWeather)
	m.HandleFunc("GET /api/v1/agdata/fields", s.agFields)
}

func (s *Server) agSources(w http.ResponseWriter, _ *http.Request) {
	if s.AgData == nil {
		fail(w, http.StatusServiceUnavailable, "outside data not configured")
		return
	}
	writeJSON(w, http.StatusOK, s.AgData.Sources(), "")
}

func (s *Server) agLanguages(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"languages": agdata.Languages(), "datasets": agdata.Datasets()}, "")
}

func (s *Server) agCoord(w http.ResponseWriter, r *http.Request) (agdata.Coord, bool) {
	if s.AgData == nil {
		fail(w, http.StatusServiceUnavailable, "outside data not configured")
		return agdata.Coord{}, false
	}
	c, err := agdata.ParseCoord(r.URL.Query().Get("lat"), r.URL.Query().Get("lon"))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return c, false
	}
	return c, true
}

func (s *Server) agWeather(w http.ResponseWriter, r *http.Request) {
	c, ok := s.agCoord(w, r)
	if !ok {
		return
	}
	rep, err := s.AgData.Weather(r.Context(), c)
	switch {
	case errors.Is(err, agdata.ErrOff):
		fail(w, http.StatusServiceUnavailable, "weather data is not switched on")
	case err != nil:
		s.logger().Warn("agdata weather", "err", err)
		fail(w, http.StatusBadGateway, "weather sources unavailable, try again later")
	default:
		writeJSON(w, http.StatusOK, rep, "")
	}
}

func (s *Server) agFields(w http.ResponseWriter, r *http.Request) {
	c, ok := s.agCoord(w, r)
	if !ok {
		return
	}
	f, err := s.AgData.Fields(r.Context(), c)
	if err != nil {
		s.logger().Warn("agdata fields", "err", err)
		fail(w, http.StatusBadGateway, "field mapping unavailable, try again later")
		return
	}
	writeJSON(w, http.StatusOK, f, "")
}
