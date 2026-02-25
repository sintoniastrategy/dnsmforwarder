package app

import (
	"dnsmforwarder/internal/httputil"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"

	"github.com/go-chi/chi/v5"
)

type OriginModel struct {
	IP       string `json:"ip"`
	Upstream string `json:"upstream"`
}

type UpstreamModel struct {
	Upstream string `json:"upstream"`
}

func (a *App) putUpstreamHandler(w http.ResponseWriter, r *http.Request) {
	var obj UpstreamModel
	err := json.NewDecoder(r.Body).Decode(&obj)
	if err != nil {
		httputil.RetError400(w, r, err.Error())
		return
	}
	httputil.LogMsg(r, fmt.Sprintf("decoded object: %s", obj))

	u, err := netip.ParseAddrPort(obj.Upstream)
	if err != nil {
		httputil.RetError400(w, r, err.Error())
		return
	}

	a.nsUpstreams.Store(u, true)
	resp := UpstreamModel{Upstream: u.String()}
	httputil.LogMsg(r, fmt.Sprintf("returning response: %s", resp))

	httputil.RetJSON(w, r, resp, http.StatusOK)
}

func (a *App) getUpstreamsHandler(w http.ResponseWriter, r *http.Request) {
	oc := a.nsUpstreams.Clone()
	resp := make([]UpstreamModel, 0, len(oc))
	for k := range oc {
		resp = append(resp, UpstreamModel{Upstream: k.String()})
	}

	httputil.RetJSON(w, r, resp, http.StatusOK)
}

func (a *App) deleteUpstreamHandler(w http.ResponseWriter, r *http.Request) {
	u, err := netip.ParseAddrPort(chi.URLParam(r, "upstream"))
	if err != nil {
		httputil.RetError400(w, r, err.Error())
		return
	}
	httputil.LogMsg(r, fmt.Sprintf("decoded params: upstream=%s", u))

	// don't delete from cache, this upstream can appear soon
	_, ok := a.nsUpstreams.LoadAndDelete(u)
	if ok {
		resp := UpstreamModel{Upstream: u.String()}
		httputil.LogMsg(r, fmt.Sprintf("returning response: %s", resp))

		httputil.RetJSON(w, r, resp, http.StatusOK)
	} else {
		httputil.RetError(w, r, "no such upstream: "+u.String(), http.StatusNotFound)
	}
}

func (a *App) putOriginHandler(w http.ResponseWriter, r *http.Request) {
	var obj OriginModel
	err := json.NewDecoder(r.Body).Decode(&obj)
	if err != nil {
		httputil.RetError400(w, r, err.Error())
		return
	}
	httputil.LogMsg(r, fmt.Sprintf("decoded object: %s", obj))

	o, err := netip.ParseAddr(obj.IP)
	if err != nil {
		httputil.RetError400(w, r, err.Error())
		return
	}
	// we don't know what address format will be in dns RemoteAddr and api
	// so convert v4in6 format to v4
	o = CanonAddr(o)

	u, err := netip.ParseAddrPort(obj.Upstream)
	if err != nil {
		httputil.RetError400(w, r, err.Error())
		return
	}

	a.originsToNS.Store(o, u)

	resp := OriginModel{IP: o.String(), Upstream: u.String()}
	httputil.LogMsg(r, fmt.Sprintf("returning response: %s", resp))

	httputil.RetJSON(w, r, resp, http.StatusOK)
}

func (a *App) getOriginsHandler(w http.ResponseWriter, r *http.Request) {
	oc := a.originsToNS.Clone()
	resp := make([]OriginModel, 0, len(oc))
	for k, v := range oc {
		resp = append(resp, OriginModel{IP: k.String(), Upstream: v.String()})
	}

	httputil.RetJSON(w, r, resp, http.StatusOK)
}

func (a *App) deleteOriginHandler(w http.ResponseWriter, r *http.Request) {
	o, err := netip.ParseAddr(chi.URLParam(r, "origin"))
	if err != nil {
		httputil.RetError400(w, r, err.Error())
		return
	}
	httputil.LogMsg(r, fmt.Sprintf("decoded params: origin=%s", o))

	u, ok := a.originsToNS.LoadAndDelete(o)
	if ok {
		resp := OriginModel{IP: o.String(), Upstream: u.String()}
		httputil.LogMsg(r, fmt.Sprintf("returning response: %s", resp))

		httputil.RetJSON(w, r, resp, http.StatusOK)
	} else {
		httputil.RetError(w, r, "no such origin: "+o.String(), http.StatusNotFound)
	}
}
