package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/hub"
	"github.com/saanuregh/hearth/internal/view"
)

const (
	largestChange = 16 << 10
	acceptWithin  = 5 * time.Second
	eventsWithin  = 20 * time.Second
	monthsAway    = 5 * 12
)

// change passes a command to the hub. The answer already shows what was asked.
func (s *Server) change(w http.ResponseWriter, r *http.Request) {
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		refuse(w, http.StatusUnsupportedMediaType, "the body must be application/json")
		return
	}
	_, newest := s.screenOf(r)
	if newest == nil { // before the hub does anything
		noScreen(w)
		return
	}
	change, err := readChange(http.MaxBytesReader(w, r.Body, largestChange))
	if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok {
		refuse(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the body may have at most %d bytes", tooLarge.Limit))
		return
	}
	if err != nil {
		refuse(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), acceptWithin)
	defer cancel()
	if err := s.Hub.Do(ctx, r.PathValue("id"), change, r.URL.Query().Get("confirmed") == "1"); err != nil {
		refuse(w, statusOf(err), err.Error())
		return
	}
	if err := s.update(); err != nil {
		s.Log.Error("the view cannot be sent", "error", err)
		refuse(w, http.StatusInternalServerError, "it was accepted, but the view cannot be sent")
		return
	}
	answer(w, http.StatusAccepted, newest.Load().fresh())
}

func readChange(body io.Reader) (change home.Change, err error) {
	in := json.NewDecoder(body)
	in.DisallowUnknownFields()
	if err := in.Decode(&change); err != nil {
		return change, fmt.Errorf("the body is not a change: %w", err)
	}
	switch _, err := in.Token(); {
	case errors.Is(err, io.EOF):
		return change, nil
	case err != nil:
		return change, fmt.Errorf("the body is not a change: %w", err)
	}
	return change, errors.New("the body holds more than one change")
}

func statusOf(err error) int {
	for _, known := range []struct {
		err    error
		status int
	}{
		{hub.ErrInvalid, http.StatusBadRequest},
		{hub.ErrUnknown, http.StatusNotFound},
		{hub.ErrLocked, http.StatusForbidden},
		{hub.ErrSilent, http.StatusConflict},
		{hub.ErrConfirm, http.StatusPreconditionRequired},
	} {
		if errors.Is(err, known.err) {
			return known.status
		}
	}
	return http.StatusServiceUnavailable // the hub did not answer, or has stopped
}

// days lists the events of a month that the calendar turned to.
func (s *Server) days(w http.ResponseWriter, r *http.Request) {
	zone := s.Hub.Snapshot().House.Zone
	first, err := time.ParseInLocation("2006-01", r.PathValue("month"), zone)
	if err != nil {
		refuse(w, http.StatusBadRequest, `a month looks like "2026-12"`)
		return
	}
	now := time.Now().In(zone)
	if away := (first.Year()-now.Year())*12 + int(first.Month()-now.Month()); away < -monthsAway || away > monthsAway {
		refuse(w, http.StatusBadRequest, "the month must be within five years of now")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), eventsWithin)
	defer cancel()
	events, err := s.Hub.Events(ctx, first, first.AddDate(0, 1, 0))
	if err != nil {
		s.Log.Warn("a calendar did not tell a month", "error", err)
		if len(events) == 0 {
			refuse(w, http.StatusBadGateway, "the calendar does not answer")
			return
		}
	}
	answer(w, http.StatusOK, view.BuildMonth(s.Hub.Snapshot(), events, first, now))
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	id, newest := s.screenOf(r)
	if newest == nil {
		noScreen(w)
		return
	}
	snapshot := s.Hub.Snapshot()
	at := slices.IndexFunc(snapshot.Screens, func(o home.Screen) bool { return o.ID == id })
	answer(w, http.StatusOK, view.BuildHistory(snapshot, &snapshot.Screens[at], s.Hub.History()))
}

// chart sums up one fact, such as "purifier.pm25", over the day, week, month or year around a date.
func (s *Server) chart(w http.ResponseWriter, r *http.Request) {
	snapshot, query := s.Hub.Snapshot(), r.URL.Query()
	at := time.Now()
	if date := query.Get("from"); date != "" {
		noon, err := time.ParseInLocation(time.DateOnly+" 15", date+" 12", snapshot.House.Zone)
		if err != nil {
			refuse(w, http.StatusBadRequest, `a day looks like "2026-12-23"`)
			return
		}
		at = noon
	}
	name, span := r.PathValue("name"), home.Span(query.Get("span"))
	if span == "" {
		span = home.SpanDay
	}
	c, err := s.Hub.Chart(name, span, at)
	if err != nil {
		refuse(w, statusOf(err), "there is no such chart")
		return
	}
	answer(w, http.StatusOK, view.BuildChart(snapshot, name, c))
}
