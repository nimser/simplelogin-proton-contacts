// Package api exposes the engine to the Android app and the browser
// extension. Neither client holds the SimpleLogin key or the Proton session:
// they hold a bearer token for this service and nothing else.
package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/nimser/simplelogin-proton-contacts/internal/engine"
	"github.com/nimser/simplelogin-proton-contacts/internal/sl"
)

type Server struct {
	Engine *engine.Engine
	Token  string
	Log    *slog.Logger
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /reverse-alias", s.reverseAlias)
	mux.HandleFunc("GET /aliases", s.aliases)
	mux.HandleFunc("POST /aliases", s.createAlias)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return s.authenticated(mux)
}

func (s *Server) authenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) reverseAlias(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Alias   string `json:"alias"`
		Contact string `json:"contact"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	res, err := s.Engine.ReverseAlias(r.Context(), req.Alias, req.Contact)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.write(w, res)
}

func (s *Server) aliases(w http.ResponseWriter, r *http.Request) {
	aliases, err := s.Engine.Aliases(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.write(w, map[string]any{"aliases": aliases})
}

func (s *Server) createAlias(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Prefix string `json:"prefix"`
		Domain string `json:"domain"`
		Note   string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	alias, err := s.Engine.CreateAlias(r.Context(), req.Prefix, req.Domain, req.Note)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.write(w, alias)
}

func (s *Server) write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		s.Log.Error("write response", "err", err)
	}
}

// fail passes the plan-limit refusal through verbatim: a picker that silently
// fails on a free account is worse than one that quotes SimpleLogin.
func (s *Server) fail(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if errors.Is(err, sl.ErrCannotCreateReverseAlias) {
		status = http.StatusPaymentRequired
	}
	s.Log.Error("request failed", "err", err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
