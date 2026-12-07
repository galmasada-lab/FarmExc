package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/credentials"
	"github.com/galmasada-lab/farmexc/server/internal/ratelimit"
)

// Credentials checks and stores account passwords (server/internal/credentials).
type Credentials interface {
	// Register stores a new account's password; it fails if the name already has one.
	Register(ctx context.Context, account, password string) error
	// Verify checks a password; unknown accounts and wrong passwords give the same error.
	Verify(ctx context.Context, account, password string) error
}

// Limits are the gateway's rate limits (nil fields = no limit). Keys: client address for
// Requests and Login, account for Orders.
type Limits struct {
	Requests *ratelimit.Limiter // every API request, per client address
	Login    *ratelimit.Limiter // POST /api/v1/session and /api/v1/waitlist, per client address (separate buckets)
	Orders   *ratelimit.Limiter // order entry, amend and cancel, per account
}

// DefaultLimits are the production limits: a person browsing and trading never meets them; a
// script hammering the API or guessing passwords does.
func DefaultLimits() *Limits {
	return &Limits{
		Requests: ratelimit.New(50, 200),   // 50/s sustained per address, bursts of 200
		Login:    ratelimit.New(1.0/6, 10), // 10 logins a minute per address
		Orders:   ratelimit.New(20, 60),    // 20 order actions a second per account
	}
}

// ClientIP is the caller's address. X-Real-IP / X-Forwarded-For are believed only when the
// request comes from a private or loopback address (Caddy in front, in the same Docker network or
// on the same machine); from anywhere else the headers could be forged.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	if peer.IsLoopback() || peer.IsPrivate() {
		if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
			if a, err := netip.ParseAddr(v); err == nil {
				return a.Unmap().String()
			}
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if a, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1])); err == nil {
				return a.Unmap().String()
			}
		}
	}
	return peer.String()
}

func tooMany(w http.ResponseWriter, wait time.Duration) {
	secs := int((wait + time.Second - 1) / time.Second)
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	fail(w, http.StatusTooManyRequests, "too many requests; slow down and try again in "+strconv.Itoa(secs)+" s")
}

// limitByAddress applies the per-address limits before routing. /healthz is never limited.
func (s *Server) limitByAddress(h http.Handler) http.Handler {
	if s.Limits == nil {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			h.ServeHTTP(w, r)
			return
		}
		ip := ClientIP(r)
		if ok, wait := s.Limits.Requests.Allow(ip); !ok {
			tooMany(w, wait)
			return
		}
		if r.Method == http.MethodPost && (r.URL.Path == "/api/v1/session" || r.URL.Path == "/api/v1/waitlist") {
			if ok, wait := s.Limits.Login.Allow(r.URL.Path + "|" + ip); !ok {
				tooMany(w, wait)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// orderLimited reports (and answers) when the account is over its order-entry limit.
func (s *Server) orderLimited(w http.ResponseWriter, account string) bool {
	if s.Limits == nil {
		return false
	}
	if ok, wait := s.Limits.Orders.Allow(account); !ok {
		tooMany(w, wait)
		return true
	}
	return false
}

// checkPassword registers or verifies the password; on failure it has answered the request.
func (s *Server) checkPassword(w http.ResponseWriter, r *http.Request, req sessionReq) bool {
	if req.Password == "" {
		fail(w, http.StatusBadRequest, "password is required")
		return false
	}
	var err error
	if req.Create {
		if p := credentials.PolicyProblem(req.Account, req.Password); p != "" {
			fail(w, http.StatusBadRequest, p)
			return false
		}
		err = s.Credentials.Register(r.Context(), req.Account, req.Password)
	} else {
		err = s.Credentials.Verify(r.Context(), req.Account, req.Password)
	}
	switch {
	case err == nil:
		return true
	case errors.Is(err, credentials.ErrTaken):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, credentials.ErrWrong):
		fail(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, credentials.ErrLocked):
		w.Header().Set("Retry-After", strconv.Itoa(int(credentials.FailureWindow/time.Second)))
		fail(w, http.StatusTooManyRequests, err.Error())
	default:
		s.logger().Error("credentials", "err", err)
		fail(w, http.StatusServiceUnavailable, "account service unavailable")
	}
	return false
}
