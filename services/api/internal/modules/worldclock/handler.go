package worldclock

import (
	"net/http"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

type zoneResponse struct {
	ID       string `json:"id"`
	Timezone string `json:"timezone"`
}

type zonesResponse struct {
	Zones []zoneResponse `json:"zones"`
}

type addZoneRequest struct {
	Timezone string `json:"timezone"`
}

type zoneEnvelope struct {
	Zone zoneResponse `json:"zone"`
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Zones(w http.ResponseWriter, r *http.Request) {
	user, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
		return
	}
	zones, err := h.svc.Zones(r.Context(), user.UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]zoneResponse, 0, len(zones))
	for _, zone := range zones {
		out = append(out, toZoneResponse(zone))
	}
	httpx.WriteJSON(w, http.StatusOK, zonesResponse{Zones: out})
}

func (h *Handler) Add(w http.ResponseWriter, r *http.Request) {
	user, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
		return
	}
	var in addZoneRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	zone, err := h.svc.Add(r.Context(), user.UserID, in.Timezone)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, zoneEnvelope{Zone: toZoneResponse(zone)})
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	user, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
		return
	}
	if err := h.svc.Delete(r.Context(), user.UserID, r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func toZoneResponse(zone Zone) zoneResponse {
	return zoneResponse{ID: zone.ID, Timezone: zone.Timezone}
}
