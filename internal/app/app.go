package app

import (
	"crypto/sha1"
	"log"
	"net/http"
	"net/netip"
	"time"

	"dnsmforwarder/internal/httputil"
	"dnsmforwarder/internal/syncmap"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jellydator/ttlcache/v3"
	"github.com/miekg/dns"
)

type Config struct {
	ListenAddr           string
	DNSAddr              string
	DNSTimeout           int
	DNSRewriteTTL        int
	DNSCacheTTL          int
	DNSUDPBuffer         int
	UpstreamIgnoreStatus bool
}

type App struct {
	cfg         Config
	originsToNS *syncmap.Map[netip.Addr, netip.AddrPort]
	nsUpstreams *syncmap.Map[netip.AddrPort, bool]
	dnsClient   *dns.Client
	dnsCache    *ttlcache.Cache[[sha1.Size]byte, []byte]
}

func New(cfg Config) *App {
	a := &App{
		cfg:         cfg,
		originsToNS: syncmap.New[netip.Addr, netip.AddrPort](),
		nsUpstreams: syncmap.New[netip.AddrPort, bool](),
	}

	if cfg.DNSCacheTTL > 0 {
		a.dnsCache = ttlcache.New[[sha1.Size]byte, []byte](
			ttlcache.WithTTL[[sha1.Size]byte, []byte](time.Duration(cfg.DNSCacheTTL) * time.Second),
		)
		go a.dnsCache.Start()
	}

	a.dnsClient = new(dns.Client)
	a.dnsClient.Timeout = time.Duration(cfg.DNSTimeout) * time.Second
	a.dnsClient.Net = "udp"
	if cfg.DNSUDPBuffer > 0 {
		a.dnsClient.UDPSize = uint16(cfg.DNSUDPBuffer)
	}

	return a
}

func (a *App) Run() error {
	dns.HandleFunc(".", a.dnsReqHandler)

	go func() {
		// TODO: listen on tcp too
		server := &dns.Server{Addr: a.cfg.DNSAddr, Net: "udp"}
		log.Printf("Starting at %s\n", a.cfg.DNSAddr)
		err := server.ListenAndServe()
		if err != nil {
			log.Fatalf("Failed to start server: %s\n ", err.Error())
		}
	}()

	r := a.newRouter()

	log.Printf("Starting at %s\n", a.cfg.ListenAddr)
	return http.ListenAndServe(a.cfg.ListenAddr, r)
}

func (a *App) newRouter() chi.Router {
	r := chi.NewRouter()
	r.NotFound(httputil.NotFound)

	r.Use(httputil.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.StripSlashes)
	r.Use(middleware.AllowContentType(
		"application/json",
		// used for r.With(AllowContentType(...)).Patch():
		// "application/merge-patch+json",
		// "application/json-patch+json",
	))

	r.Route("/api/v1", func(r chi.Router) {
		r.Put("/origins", a.putOriginHandler)
		r.Get("/origins", a.getOriginsHandler)
		r.Delete("/origins/{origin}", a.deleteOriginHandler)

		r.Put("/upstreams", a.putUpstreamHandler)
		r.Get("/upstreams", a.getUpstreamsHandler)
		r.Delete("/upstreams/{upstream}", a.deleteUpstreamHandler)
	})

	return r
}
