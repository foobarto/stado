package httpx

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestStreamingClient guards the TUI-hang fix: the streaming client keeps a
// zero overall deadline (long generations must not be truncated) but uses a
// dedicated HTTP/2 transport (not the bare http.DefaultTransport, which has no
// dead-connection liveness check) with h2 configured for SendPingTimeout /
// PingTimeout keepalive. Regressing to http.DefaultTransport or a non-zero
// Timeout would reintroduce the cold/after-idle hang or truncate generations.
func TestStreamingClient(t *testing.T) {
	c := StreamingClient()

	if c.Timeout != 0 {
		t.Errorf("streaming client must have no overall deadline; Timeout=%v", c.Timeout)
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected a dedicated *http.Transport; got %T", c.Transport)
	}
	if tr == http.DefaultTransport {
		t.Error("streaming client must NOT use http.DefaultTransport (no h2 keepalive → dead-conn hang)")
	}
	if tr.Protocols == nil || !tr.Protocols.HTTP2() || !tr.Protocols.HTTP1() {
		t.Error("streaming transport must support HTTP/2 and HTTP/1 fallback")
	}
	if tr.HTTP2 == nil || tr.HTTP2.SendPingTimeout != 20*time.Second || tr.HTTP2.PingTimeout != 10*time.Second {
		t.Errorf("streaming HTTP/2 keepalive must use 20s idle and 10s ping timeout; got %+v", tr.HTTP2)
	}
}

func TestStreamingClientNegotiatesHTTP2(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()

	c := StreamingClient()
	defer c.CloseIdleConnections()
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport; got %T", c.Transport)
	}
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.ProtoMajor != 2 || resp.StatusCode != http.StatusNoContent {
		t.Errorf("expected HTTP/2 204; got %s %d", resp.Proto, resp.StatusCode)
	}
}
