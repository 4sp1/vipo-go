package app

import (
	"fmt"
	"net/http"

	"github.com/4sp1/vipo-go/internal/port/state/sqlite"
	"github.com/4sp1/vipo-go/internal/svc"
)

type Server struct {
	DB      *sqlite.DB
	Handler http.Handler
	hub     *timerHub
}

func NewServer(dbFile string) (*Server, error) {
	db, err := sqlite.New(dbFile)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	hub := newTimerHub()
	timers := &subscribingStore{base: db.SessionStore(), hub: hub}
	s := svc.New(db.NoteStore(), db.EventLog(), timers)
	handler := NewHandler(s, hub)

	return &Server{
		DB:      db,
		Handler: handler,
		hub:     hub,
	}, nil
}

func (s *Server) Close() error {
	return s.DB.Close()
}
