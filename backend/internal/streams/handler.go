package streams

import (
	"errors"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/cageymage/fuzion/backend/internal/auth"
)

type Handler struct {
	service         *Service
	suggestedVideos *SuggestedVideos
}

func NewHandler(service *Service, suggestedVideos *SuggestedVideos) *Handler {
	return &Handler{service: service, suggestedVideos: suggestedVideos}
}

func (h *Handler) Register(r chi.Router) {
	r.Get("/streams", h.listAll)
	r.Get("/streams/live", h.listLive)
	r.Get("/streams/suggested-video", h.suggestedVideo)

	r.Group(func(officer chi.Router) {
		officer.Use(auth.RequireOfficer)
		officer.Get("/streams/manage", h.listManaged)
		officer.Post("/streams", h.create)
		officer.Put("/streams/{id}", h.update)
		officer.Delete("/streams/{id}", h.delete)
	})
}

func (h *Handler) suggestedVideo(w http.ResponseWriter, r *http.Request) {
	video, ok, err := h.suggestedVideos.Suggest(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "suggest video", "error", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "suggested video could not be loaded"})
		return
	}
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": video.ID, "title": video.Title})
}

func (h *Handler) listLive(w http.ResponseWriter, r *http.Request) {
	live, err := h.service.LiveStreams(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "list live streams", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "live streams could not be loaded"})
		return
	}
	writeJSON(w, http.StatusOK, live)
}

func (h *Handler) listAll(w http.ResponseWriter, r *http.Request) {
	all, err := h.service.AllStreams(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "list all streams", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streams could not be loaded"})
		return
	}
	writeJSON(w, http.StatusOK, all)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("encode streams response", "error", err)
	}
}

const maxBodyBytes = 64 << 10

func (h *Handler) listManaged(w http.ResponseWriter, r *http.Request) {
	managed, err := h.service.ListManaged(r.Context())
	if err != nil {
		writeError(w, r, "list managed streams", err)
		return
	}
	writeJSON(w, http.StatusOK, managed)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req SaveRequest
	if !decodeBody(w, r, &req) {
		return
	}
	created, err := h.service.Create(r.Context(), req)
	if err != nil {
		writeError(w, r, "create stream", err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req SaveRequest
	if !decodeBody(w, r, &req) {
		return
	}
	updated, err := h.service.Update(r.Context(), id, req)
	if err != nil {
		writeError(w, r, "update stream", err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.service.Delete(r.Context(), id); err != nil {
		writeError(w, r, "delete stream", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeBody(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body: must be valid JSON"})
		return false
	}
	return true
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": ErrNotFound.Error()})
		return uuid.UUID{}, false
	}
	return id, true
}

func writeError(w http.ResponseWriter, r *http.Request, action string, err error) {
	var validationErr *ValidationError
	if errors.As(err, &validationErr) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": validationErr.Error()})
		return
	}
	for _, mapped := range []struct {
		sentinel error
		status   int
	}{
		{ErrNotFound, http.StatusNotFound},
		{ErrChannelExists, http.StatusConflict},
		{ErrTwitchUserNotFound, http.StatusUnprocessableEntity},
		{ErrTwitchUnavailable, http.StatusBadGateway},
		{ErrYouTubeNotFound, http.StatusUnprocessableEntity},
		{ErrYouTubeUnavailable, http.StatusBadGateway},
	} {
		if errors.Is(err, mapped.sentinel) {
			if mapped.sentinel == ErrTwitchUnavailable || mapped.sentinel == ErrYouTubeUnavailable {
				slog.ErrorContext(r.Context(), action, "error", err)
			}
			writeJSON(w, mapped.status, map[string]string{"error": mapped.sentinel.Error()})
			return
		}
	}
	slog.ErrorContext(r.Context(), action, "error", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": action + " failed"})
}
