package streams

import (
	"encoding/json"
	"errors"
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

	r.Group(func(member chi.Router) {
		member.Use(auth.RequireUser)
		member.Get("/me/streams", h.listMine)
		member.Delete("/me/streams/{id}", h.withdraw)
		if h.service.VerificationEnabled() {
			member.Get("/me/streams/{id}/twitch-verify", h.startTwitchVerification)
			member.Get("/me/streams/twitch-callback", h.twitchVerificationCallback)
		}
	})
	r.With(auth.RequireGuildMember).Post("/me/streams", h.submit)

	r.Group(func(officer chi.Router) {
		officer.Use(auth.RequireOfficer)
		officer.Get("/streams/manage", h.listManaged)
		officer.Get("/streams/pending-count", h.countPending)
		officer.Patch("/streams/{id}", h.resolve)
		officer.Get("/streams/blocks", h.listBlocks)
		officer.Post("/streams/blocks", h.blockChannel)
		officer.Delete("/streams/blocks/{id}", h.unblock)
		officer.Post("/streams/{id}/block", h.blockFromStream)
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
		{ErrTwitchNotSetUp, http.StatusServiceUnavailable},
		{ErrYouTubeNotFound, http.StatusUnprocessableEntity},
		{ErrYouTubeUnavailable, http.StatusBadGateway},
		{ErrAlreadySubmitted, http.StatusConflict},
		{ErrNotYours, http.StatusForbidden},
		{ErrNotPending, http.StatusConflict},
		{ErrNotWithdrawable, http.StatusConflict},
		{ErrSubmitterBlocked, http.StatusForbidden},
		{ErrChannelBlocked, http.StatusForbidden},
		{ErrAlreadyBlocked, http.StatusConflict},
		{ErrNoSubmitter, http.StatusConflict},
		{ErrNoChannelID, http.StatusConflict},
		{ErrBlockNotFound, http.StatusNotFound},
		{ErrNotVerifiable, http.StatusConflict},
	} {
		if errors.Is(err, mapped.sentinel) {
			if mapped.sentinel == ErrTwitchUnavailable || mapped.sentinel == ErrTwitchNotSetUp || mapped.sentinel == ErrYouTubeUnavailable {
				slog.ErrorContext(r.Context(), action, "error", err)
			}
			writeJSON(w, mapped.status, map[string]string{"error": mapped.sentinel.Error()})
			return
		}
	}
	slog.ErrorContext(r.Context(), action, "error", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": action + " failed"})
}

func (h *Handler) listMine(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFrom(r.Context())
	owned, err := h.service.ListMine(r.Context(), user.ID)
	if err != nil {
		writeError(w, r, "list my streams", err)
		return
	}
	writeJSON(w, http.StatusOK, owned)
}

func (h *Handler) submit(w http.ResponseWriter, r *http.Request) {
	var req SaveRequest
	if !decodeBody(w, r, &req) {
		return
	}
	user, _ := auth.UserFrom(r.Context())
	submitted, err := h.service.Submit(r.Context(), user.ID, req)
	if err != nil {
		writeError(w, r, "submit stream", err)
		return
	}
	writeJSON(w, http.StatusCreated, submitted)
}

func (h *Handler) withdraw(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	user, _ := auth.UserFrom(r.Context())
	if err := h.service.Withdraw(r.Context(), user.ID, id); err != nil {
		writeError(w, r, "withdraw stream", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) resolve(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req ResolveRequest
	if !decodeBody(w, r, &req) {
		return
	}
	officer, _ := auth.UserFrom(r.Context())
	resolved, err := h.service.Resolve(r.Context(), id, officer.ID, req)
	if err != nil {
		writeError(w, r, "resolve stream", err)
		return
	}
	writeJSON(w, http.StatusOK, resolved)
}

func (h *Handler) countPending(w http.ResponseWriter, r *http.Request) {
	n, err := h.service.CountPending(r.Context())
	if err != nil {
		writeError(w, r, "count pending streams", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"pending": n})
}

func (h *Handler) listBlocks(w http.ResponseWriter, r *http.Request) {
	blocks, err := h.service.ListBlocks(r.Context())
	if err != nil {
		writeError(w, r, "list stream blocks", err)
		return
	}
	writeJSON(w, http.StatusOK, blocks)
}

func (h *Handler) blockFromStream(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req BlockFromStreamRequest
	if !decodeBody(w, r, &req) {
		return
	}
	officer, _ := auth.UserFrom(r.Context())
	created, err := h.service.BlockFromStream(r.Context(), officer.ID, id, req)
	if err != nil {
		writeError(w, r, "block from stream", err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handler) blockChannel(w http.ResponseWriter, r *http.Request) {
	var req BlockChannelRequest
	if !decodeBody(w, r, &req) {
		return
	}
	officer, _ := auth.UserFrom(r.Context())
	created, err := h.service.BlockChannel(r.Context(), officer.ID, req)
	if err != nil {
		writeError(w, r, "block channel", err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handler) unblock(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": ErrBlockNotFound.Error()})
		return
	}
	if err := h.service.Unblock(r.Context(), id); err != nil {
		writeError(w, r, "unblock", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) startTwitchVerification(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	member, _ := auth.UserFrom(r.Context())
	if err := h.service.CheckVerifiable(r.Context(), member.ID, id); err != nil {
		writeError(w, r, "start twitch verification", err)
		return
	}
	state, err := auth.StartOAuthState(w, r, id.String())
	if err != nil {
		slog.ErrorContext(r.Context(), "start twitch verification", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "verification could not be started"})
		return
	}
	http.Redirect(w, r, h.service.TwitchVerificationURL(state), http.StatusFound)
}

func (h *Handler) twitchVerificationCallback(w http.ResponseWriter, r *http.Request) {
	detail, ok := auth.FinishOAuthState(w, r)
	id, parseErr := uuid.Parse(detail)
	if !ok || parseErr != nil {
		slog.WarnContext(r.Context(), "twitch verification state missing or differs from cookie", "host", r.Host)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "verification state mismatch"})
		return
	}

	// The member pressed Cancel on Twitch's consent screen.
	if r.URL.Query().Get("error") != "" {
		http.Redirect(w, r, "/dashboard", http.StatusFound)
		return
	}

	member, _ := auth.UserFrom(r.Context())
	_, err := h.service.VerifyTwitch(r.Context(), member.ID, id, r.URL.Query().Get("code"))
	outcomes := []struct {
		sentinel error
		outcome  string
	}{
		{nil, "verified"},
		{ErrTwitchMismatch, "mismatch"},
		{ErrNotPending, "not-pending"},
		{ErrSubmitterBlocked, "blocked"},
		{ErrChannelBlocked, "channel-blocked"},
	}
	for _, o := range outcomes {
		if (o.sentinel == nil && err == nil) || (o.sentinel != nil && errors.Is(err, o.sentinel)) {
			http.Redirect(w, r, "/dashboard?twitch="+o.outcome, http.StatusFound)
			return
		}
	}
	writeError(w, r, "verify twitch channel", err)
}
