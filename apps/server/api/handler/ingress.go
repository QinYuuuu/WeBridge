package handler

import (
	"context"
	"net/http"
	"net/netip"
)

type dockerPeer struct{}

// Docker forwards the host loopback mapping from the ingress bridge gateway.
// Never trust forwarded headers or arbitrary peers on either bridge.
func DockerIngress(next http.Handler, gateway netip.Addr) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || peer.Addr() != gateway {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		ctx := context.WithValue(r.Context(), dockerPeer{}, true)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func localPeer(r *http.Request) bool {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && (peer.Addr().IsLoopback() || r.Context().Value(dockerPeer{}) == true)
}
