package app

import (
	"crypto/sha1"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/jellydator/ttlcache/v3"
	"github.com/miekg/dns"
)

func removeECSOption(msg *dns.Msg) {
	for i, extra := range msg.Extra {
		if opt, ok := extra.(*dns.OPT); ok {
			for j := len(opt.Option) - 1; j >= 0; j-- {
				if _, ok := opt.Option[j].(*dns.EDNS0_SUBNET); ok {
					// Remove the ECS option by filtering it out
					opt.Option = append(opt.Option[:j], opt.Option[j+1:]...)
				}
			}
			// If there are no more options left in the OPT record, remove the OPT record itself
			if len(opt.Option) == 0 {
				msg.Extra = append(msg.Extra[:i], msg.Extra[i+1:]...)
			}
		}
	}
}

// return: dns response, cached flag, error
func (a *App) lookup(server string, online bool, req *dns.Msg) (*dns.Msg, bool, error) {
	var sHash strings.Builder
	sHash.WriteString(server)
	for _, q := range req.Question {
		sHash.WriteString(q.String())
	}
	qHash := sha1.Sum([]byte(sHash.String()))

	if a.dnsCache != nil {
		m := a.dnsCache.Get(qHash, ttlcache.WithDisableTouchOnHit[[sha1.Size]byte, []byte]())
		if m != nil {
			resp := new(dns.Msg)
			err := resp.Unpack(m.Value())
			if err == nil {
				return resp, true, nil
			}
		}
	}

	if !online && !a.cfg.UpstreamIgnoreStatus {
		return nil, false, errors.New("upstream offline, will not try to make request")
	}

	removeECSOption(req)

	resp, _, err := a.dnsClient.Exchange(req, server)

	if a.dnsCache != nil && err == nil && resp != nil && resp.Rcode == dns.RcodeSuccess {
		m, err := resp.Pack()
		if err == nil && m != nil {
			a.dnsCache.Set(qHash, m, 0)
		}
	}
	return resp, false, err
}

func (a *App) dnsReqHandler(w dns.ResponseWriter, req *dns.Msg) {
	var resp *dns.Msg
	var respErr error

	origin := CanonAddrFromStringSilent(w.RemoteAddr().String())
	upstream, _ := a.originsToNS.Load(CanonAddrFromStringSilent(w.RemoteAddr().String()))
	_, upstreamOnline := a.nsUpstreams.Load(upstream)

	reqId := fmt.Sprintf("%v/%v/%v", req.Id, origin, upstream)
	log.Printf("[dns.reqid=%v] received", reqId)

	switch req.Opcode {
	case dns.OpcodeQuery, dns.OpcodeIQuery:
		var cached bool
		resp, cached, respErr = a.lookup(upstream.String(), upstreamOnline, req)
		if cached {
			log.Printf("[dns.reqid=%v] got cached response", reqId)
		}
	}

	if respErr != nil {
		resp = new(dns.Msg).SetRcode(req, dns.RcodeServerFailure)
		log.Printf("[dns.reqid=%v] forward error: %v", reqId, respErr)
	} else if resp != nil {
		resp.SetReply(req)
		if a.cfg.DNSRewriteTTL > 0 {
			for _, rr := range resp.Answer {
				rr.Header().Ttl = uint32(a.cfg.DNSRewriteTTL)
			}
		}
	} else {
		resp = new(dns.Msg).SetRcode(req, dns.RcodeNotImplemented)
		log.Printf("[dns.reqid=%v] method not implemented: %v", reqId, dns.OpcodeToString[req.Opcode])
	}

	if os.Getenv("DEBUG") == "1" {
		log.Printf("[dns.reqid=%v] req:\n%s", reqId, req)
		log.Printf("[dns.reqid=%v] resp:\n%s", reqId, resp)
	}

	err := w.WriteMsg(resp)
	if err != nil {
		log.Printf("[dns.reqid=%v] write msg error: %v", reqId, err)
	}
	log.Printf("[dns.reqid=%v] processed", reqId)
}
