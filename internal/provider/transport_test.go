package provider

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	utls "github.com/refraction-networking/utls"
)

// parsedHello is the part of a ClientHello a fingerprint (JA3/JA4) is built from.
type parsedHello struct {
	ciphers   []uint16
	exts      []uint16
	groups    []uint16
	keyShares map[uint16][]byte
	shareIDs  []uint16
	sigAlgs   []uint16
	alpn      []string
	versions  []uint16
}

func u16s(b []byte) []uint16 {
	out := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		out = append(out, binary.BigEndian.Uint16(b[i:]))
	}
	return out
}

func parseClientHello(t *testing.T, raw []byte) parsedHello {
	t.Helper()
	if len(raw) < 4 || raw[0] != 1 {
		t.Fatalf("not a ClientHello: % x", raw[:min(len(raw), 8)])
	}
	b := raw[4:]
	b = b[2+32:] // legacy_version, random
	b = b[1+int(b[0]):]
	n := int(binary.BigEndian.Uint16(b))
	h := parsedHello{ciphers: u16s(b[2 : 2+n]), keyShares: map[uint16][]byte{}}
	b = b[2+n:]
	b = b[1+int(b[0]):]
	b = b[2:]
	for len(b) >= 4 {
		typ := binary.BigEndian.Uint16(b)
		l := int(binary.BigEndian.Uint16(b[2:]))
		d := b[4 : 4+l]
		b = b[4+l:]
		h.exts = append(h.exts, typ)
		switch typ {
		case 10:
			h.groups = u16s(d[2:])
		case 13:
			h.sigAlgs = u16s(d[2:])
		case 16:
			for q := d[2:]; len(q) > 0; q = q[1+int(q[0]):] {
				h.alpn = append(h.alpn, string(q[1:1+int(q[0])]))
			}
		case 43:
			h.versions = u16s(d[1:])
		case 51:
			for q := d[2:]; len(q) >= 4; {
				g := binary.BigEndian.Uint16(q)
				kl := int(binary.BigEndian.Uint16(q[2:]))
				h.shareIDs = append(h.shareIDs, g)
				h.keyShares[g] = q[4 : 4+kl]
				q = q[4+kl:]
			}
		}
	}
	return h
}

func (h parsedHello) ja3() string {
	join := func(v []uint16) string {
		s := make([]string, len(v))
		for i, x := range v {
			s[i] = fmt.Sprint(x)
		}
		return strings.Join(s, "-")
	}
	return fmt.Sprintf("771,%s,%s,%s,0", join(h.ciphers), join(h.exts), join(h.groups))
}

func buildClaudeHello(t *testing.T, host string, spec *utls.ClientHelloSpec) parsedHello {
	t.Helper()
	c, s := net.Pipe()
	defer c.Close()
	defer s.Close()
	u := utls.UClient(c, &utls.Config{ServerName: host, OmitEmptyPsk: true}, utls.HelloCustom)
	if err := u.ApplyPreset(spec); err != nil {
		t.Fatal(err)
	}
	if err := u.BuildHandshakeState(); err != nil {
		t.Fatal(err)
	}
	return parseClientHello(t, u.HandshakeState.Hello.Raw)
}

// Captured from Claude Code 2.1.337 (Bun 1.4.6) on darwin-arm64 through a local
// CONNECT proxy. Both hellos are deterministic: no GREASE, no shuffling.
var (
	capturedGroups    = []uint16{0x11ec, 0x001d, 0x0017, 0x0018}
	capturedShares    = []uint16{0x11ec, 0x001d}
	capturedSigAlgs   = []uint16{0x0403, 0x0804, 0x0401, 0x0503, 0x0805, 0x0501, 0x0806, 0x0601, 0x0807, 0x0603, 0x0201}
	capturedVersions  = []uint16{0x0304, 0x0303}
	capturedHelloWant = []struct {
		name    string
		host    string
		spec    func() *utls.ClientHelloSpec
		ciphers []uint16
		exts    []uint16
		alpn    []string
		ja3     string
	}{
		{
			// fetch: POST /v1/messages, /api/event_logging/v2/batch
			name:    "inference",
			host:    "api.anthropic.com",
			spec:    ClaudeInferenceHelloSpec,
			ciphers: []uint16{0x1301, 0x1302, 0x1303, 0xc02b, 0xc02f, 0xc02c, 0xc030, 0xcca9, 0xcca8, 0xc009, 0xc013, 0xc00a, 0xc014, 0x009c, 0x009d, 0x002f, 0x0035},
			exts:    []uint16{0x0000, 0x0017, 0xff01, 0x000a, 0x000b, 0x0023, 0x0010, 0x0005, 0x000d, 0x0012, 0x0033, 0x002d, 0x002b},
			alpn:    []string{"http/1.1"},
			ja3:     "771,4865-4866-4867-49195-49199-49196-49200-52393-52392-49161-49171-49162-49172-156-157-47-53,0-23-65281-10-11-35-16-5-13-18-51-45-43,4588-29-23-24,0",
		},
		{
			// axios: POST platform.claude.com/v1/oauth/token (UA axios/1.15.2)
			name:    "oauth",
			host:    "platform.claude.com",
			spec:    ClaudeOAuthHelloSpec,
			ciphers: []uint16{0x1301, 0x1302, 0x1303, 0xc02f, 0xc02b, 0xc030, 0xc02c, 0xc027, 0xcca9, 0xcca8, 0xc009, 0xc013, 0xc00a, 0xc014, 0x009c, 0x009d, 0x002f, 0x0035},
			exts:    []uint16{0x0000, 0x0017, 0xff01, 0x000a, 0x000b, 0x0023, 0x000d, 0x0033, 0x002d, 0x002b},
			ja3:     "771,4865-4866-4867-49199-49195-49200-49196-49191-52393-52392-49161-49171-49162-49172-156-157-47-53,0-23-65281-10-11-35-13-51-45-43,4588-29-23-24,0",
		},
	}
)

func TestClaudeHelloMatchesClaudeCodeCapture(t *testing.T) {
	for _, tc := range capturedHelloWant {
		t.Run(tc.name, func(t *testing.T) {
			h := buildClaudeHello(t, tc.host, tc.spec())
			for _, c := range []struct {
				what      string
				got, want any
			}{
				{"ciphers", h.ciphers, tc.ciphers},
				{"extensions", h.exts, tc.exts},
				{"groups", h.groups, capturedGroups},
				{"key shares", h.shareIDs, capturedShares},
				{"signature algorithms", h.sigAlgs, capturedSigAlgs},
				{"supported versions", h.versions, capturedVersions},
				{"alpn", h.alpn, tc.alpn},
				{"ja3", h.ja3(), tc.ja3},
			} {
				if !reflect.DeepEqual(c.got, c.want) {
					t.Errorf("%s:\n got %#v\nwant %#v", c.what, c.got, c.want)
				}
			}
			// X25519MLKEM768 is the ML-KEM-768 key (1184) then an X25519 key (32).
			hybrid, x25519 := h.keyShares[0x11ec], h.keyShares[0x001d]
			if len(hybrid) != 1216 || len(x25519) != 32 {
				t.Fatalf("key share sizes %d/%d, want 1216/32", len(hybrid), len(x25519))
			}
			if bytes.Equal(hybrid[1184:], x25519) {
				t.Fatal("hybrid share reuses the X25519 key; BoringSSL generates them independently")
			}
		})
	}
}

// claudeHandshake dials a local TLS server through claudeDial and returns the
// curve and resumption state the server saw.
func claudeHandshake(t *testing.T, srv *httptest.Server, cache utls.ClientSessionCache, spec func() *utls.ClientHelloSpec) (tls.CurveID, bool) {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	cfg := func(string) *utls.Config {
		return &utls.Config{
			ServerName:                         "example.com",
			RootCAs:                            roots,
			ClientSessionCache:                 cache,
			OmitEmptyPsk:                       true,
			PreferSkipResumptionOnNilExtension: true,
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := claudeDial(ctx, "tcp", srv.Listener.Addr().String(), cfg, spec)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var curve uint16
	var resumed bool
	if _, err := fmt.Sscanf(string(body), "%d %t", &curve, &resumed); err != nil {
		t.Fatalf("body %q: %v", body, err)
	}
	return tls.CurveID(curve), resumed
}

func TestClaudeHelloHandshakes(t *testing.T) {
	specs := map[string]func() *utls.ClientHelloSpec{
		"inference": ClaudeInferenceHelloSpec,
		"oauth":     ClaudeOAuthHelloSpec,
	}
	servers := []struct {
		name   string
		curves []tls.CurveID
		want   tls.CurveID
		resume bool
	}{
		{"hybrid", nil, tls.X25519MLKEM768, true},
		{"x25519 only", []tls.CurveID{tls.X25519}, tls.X25519, true},
		// uTLS can't redo a PSK after a HelloRetryRequest, so only the fresh
		// handshake works against a server that wants neither offered share.
		{"retry to P-256", []tls.CurveID{tls.CurveP256}, tls.CurveP256, false},
	}
	for name, spec := range specs {
		for _, sv := range servers {
			t.Run(name+"/"+sv.name, func(t *testing.T) {
				srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					fmt.Fprintf(w, "%d %t", r.TLS.CurveID, r.TLS.DidResume)
				}))
				srv.TLS = &tls.Config{CurvePreferences: sv.curves}
				srv.StartTLS()
				defer srv.Close()

				cache := utls.NewLRUClientSessionCache(1)
				curve, resumed := claudeHandshake(t, srv, cache, spec)
				if curve != sv.want || resumed {
					t.Fatalf("first handshake: curve %v resumed %v, want %v fresh", curve, resumed, sv.want)
				}
				if !sv.resume {
					return
				}
				curve, resumed = claudeHandshake(t, srv, cache, spec)
				if curve != sv.want || !resumed {
					t.Fatalf("second handshake: curve %v resumed %v, want %v resumed", curve, resumed, sv.want)
				}
			})
		}
	}
}

func TestClaudeOAuthHeaderOrderHasNoALPNNames(t *testing.T) {
	joined := strings.Join(ClaudeOAuthHeaderOrder, ",")
	if strings.Contains(joined, "Authorization") {
		// POST token exchange is unauthenticated; Authorization belongs on inspect GETs.
		t.Fatalf("refresh order should not include Authorization: %s", joined)
	}
	if ClaudeOAuthInspectHeaderOrder[2] != "Authorization" {
		t.Fatalf("%v", ClaudeOAuthInspectHeaderOrder)
	}
}
