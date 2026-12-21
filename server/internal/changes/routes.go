package changes

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/auth"
	"github.com/Himanxu05/changeboard/server/internal/httpx"
)

// RegisterRoutes mounts /api/changes endpoints behind authentication.
func RegisterRoutes(mux *http.ServeMux, svc *Service, requireAuth func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/changes", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		u, _ := auth.CurrentUser(r)
		q := ListQuery{Limit: 20}
		params := r.URL.Query()
		if raw := params.Get("status"); raw != "" {
			if !IsValidStatus(raw) {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid status"))
				return
			}
			st := Status(raw)
			q.Status = &st
		}
		if raw := params.Get("risk"); raw != "" {
			if !IsValidRisk(raw) {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid risk"))
				return
			}
			rk := Risk(raw)
			q.Risk = &rk
		}
		if raw := params.Get("mine"); raw != "" {
			b, err := strconv.ParseBool(raw)
			if err != nil {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid mine flag"))
				return
			}
			q.Mine = b
		}
		if raw := params.Get("limit"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 1 || n > 100 {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid limit"))
				return
			}
			q.Limit = n
		}
		q.Cursor = params.Get("cursor")

		items, nextCursor, err := svc.List(r.Context(), q, u)
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "nextCursor": nextCursor})
	}))

	mux.Handle("POST /api/changes", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		u, _ := auth.CurrentUser(r)
		var body struct {
			Title        string `json:"title"`
			Description  string `json:"description"`
			System       string `json:"system"`
			Risk         string `json:"risk"`
			RollbackPlan string `json:"rollbackPlan"`
			WindowStart  string `json:"windowStart"`
			WindowEnd    string `json:"windowEnd"`
		}
		if err := httpx.DecodeJSON(w, r, &body, 100*1024); err != nil {
			httpx.WriteErr(w, err)
			return
		}
		title := strings.TrimSpace(body.Title)
		desc := strings.TrimSpace(body.Description)
		sys := strings.TrimSpace(body.System)
		rb := strings.TrimSpace(body.RollbackPlan)
		ws, err1 := parseTime(body.WindowStart)
		we, err2 := parseTime(body.WindowEnd)
		if len(title) < 3 || len(title) > 200 ||
			len(desc) < 1 || len(desc) > 5000 ||
			len(sys) < 1 || len(sys) > 100 ||
			!IsValidRisk(body.Risk) ||
			len(rb) < 1 || len(rb) > 5000 ||
			err1 != nil || err2 != nil || !we.After(ws) {
			httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid request"))
			return
		}
		doc, err := svc.Create(r.Context(), CreateInput{
			Title: title, Description: desc, System: sys,
			Risk: Risk(body.Risk), RollbackPlan: rb,
			WindowStart: ws, WindowEnd: we,
		}, u)
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, ToView(doc, u, time.Now().UTC()))
	}))

	mux.Handle("GET /api/changes/{id}", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		u, _ := auth.CurrentUser(r)
		doc, err := svc.Get(r.Context(), r.PathValue("id"))
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, ToView(doc, u, time.Now().UTC()))
	}))

	mux.Handle("PATCH /api/changes/{id}", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		u, _ := auth.CurrentUser(r)
		r.Body = http.MaxBytesReader(w, r.Body, 100*1024)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var body struct {
			Title        *string `json:"title"`
			Description  *string `json:"description"`
			System       *string `json:"system"`
			Risk         *string `json:"risk"`
			RollbackPlan *string `json:"rollbackPlan"`
			WindowStart  *string `json:"windowStart"`
			WindowEnd    *string `json:"windowEnd"`
		}
		if err := dec.Decode(&body); err != nil {
			httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid request"))
			return
		}
		var in EditInput
		if body.Title != nil {
			v := strings.TrimSpace(*body.Title)
			if len(v) < 3 || len(v) > 200 {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid title"))
				return
			}
			in.Title = &v
		}
		if body.Description != nil {
			v := strings.TrimSpace(*body.Description)
			if len(v) < 1 || len(v) > 5000 {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid description"))
				return
			}
			in.Description = &v
		}
		if body.System != nil {
			v := strings.TrimSpace(*body.System)
			if len(v) < 1 || len(v) > 100 {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid system"))
				return
			}
			in.System = &v
		}
		if body.Risk != nil {
			if !IsValidRisk(*body.Risk) {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid risk"))
				return
			}
			rk := Risk(*body.Risk)
			in.Risk = &rk
		}
		if body.RollbackPlan != nil {
			v := strings.TrimSpace(*body.RollbackPlan)
			if len(v) < 1 || len(v) > 5000 {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid rollbackPlan"))
				return
			}
			in.RollbackPlan = &v
		}
		if body.WindowStart != nil {
			t, err := parseTime(*body.WindowStart)
			if err != nil {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid windowStart"))
				return
			}
			in.WindowStart = &t
		}
		if body.WindowEnd != nil {
			t, err := parseTime(*body.WindowEnd)
			if err != nil {
				httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid windowEnd"))
				return
			}
			in.WindowEnd = &t
		}
		if in.WindowStart != nil && in.WindowEnd != nil && !in.WindowEnd.After(*in.WindowStart) {
			httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "windowEnd must be after windowStart"))
			return
		}
		doc, err := svc.Edit(r.Context(), r.PathValue("id"), in, u)
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, ToView(doc, u, time.Now().UTC()))
	}))

	mux.Handle("POST /api/changes/{id}/actions/{action}", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		u, _ := auth.CurrentUser(r)
		rawAction := r.PathValue("action")
		if !IsValidAction(rawAction) {
			httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid action"))
			return
		}
		var body struct {
			Comment string `json:"comment"`
		}
		if err := httpx.DecodeJSON(w, r, &body, 32*1024); err != nil {
			httpx.WriteErr(w, err)
			return
		}
		comment := strings.TrimSpace(body.Comment)
		if len(comment) > 2000 {
			httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Comment too long"))
			return
		}
		doc, err := svc.ApplyAction(r.Context(), r.PathValue("id"), Action(rawAction), u, comment)
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, ToView(doc, u, time.Now().UTC()))
	}))
}

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, s)
}
