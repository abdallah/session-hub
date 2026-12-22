package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"testing"
)

// The dashboard and the JSON reads are gzipped for a client that accepts it,
// and only then.
func TestCompress(t *testing.T) {
	e := newEnv(t)
	cookie, _ := e.webSession("gzip-phone")
	get := func(enc string) ([]byte, string) {
		code, b, h := e.doHdr("GET", "/", "", cookie, map[string]string{"Accept-Encoding": enc}, nil)
		if code != 200 {
			t.Fatalf("GET / with %q: %d", enc, code)
		}
		return b, h.Get("Content-Encoding")
	}
	if b, enc := get("identity"); enc != "" || !bytes.Equal(b, dashboardHTML) {
		t.Errorf("identity: encoding %q, %d bytes", enc, len(b))
	}
	b, enc := get("gzip")
	if enc != "gzip" || len(b) > len(dashboardHTML)/2 {
		t.Fatalf("gzip: encoding %q, %d bytes", enc, len(b))
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if out, err := io.ReadAll(zr); err != nil || !bytes.Equal(out, dashboardHTML) {
		t.Errorf("gunzip: %v, %d bytes", err, len(out))
	}
}
