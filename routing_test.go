package main

import (
	"net"
	"testing"

	"github.com/miekg/dns"
)

type captureDNS struct {
	dns.ResponseWriter
	reply *dns.Msg
}

func (w *captureDNS) WriteMsg(m *dns.Msg) error { w.reply = m; return nil }

func TestDiscordOnly(t *testing.T) {
	handler := NewDNSServer(NewMatcher(defaultDomains), net.ParseIP(defaultFakeIP), nil, nil, false)
	check := func(host string, allowed bool) {
		t.Helper()
		w := new(captureDNS)
		handler.ServeDNS(w, new(dns.Msg).SetQuestion(host+".", dns.TypeA))
		if allowed {
			if len(w.reply.Answer) != 1 || w.reply.Answer[0].(*dns.A).A.String() != defaultFakeIP {
				t.Errorf("%s: %v", host, w.reply)
			}
		} else if w.reply.Rcode != dns.RcodeRefused || len(w.reply.Answer) != 0 {
			t.Errorf("unexpected routing: %s", host)
		}
	}
	for _, d := range defaultDomains {
		check(d, true)
		check("CDN.media."+d, true)
		check("not"+d, false)
		check(d+".example.org", false)
	}
	for _, d := range []string{"internal.local", "example.com", "com", "localhost", "printer.lan"} {
		check(d, false)
	}
}
