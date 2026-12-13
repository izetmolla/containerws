package novnc

import (
	"net/url"
	"strings"
	"testing"
)

func TestClientURLForSessionEmbedsSessionInPath(t *testing.T) {
	const id = "e61d9b22-a781-4343-9d0b-fc32d7b4c18e"
	raw := ClientURLForSession(id)
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if got := q.Get("session_id"); got != id {
		t.Fatalf("session_id=%q, want %q", got, id)
	}
	path := q.Get("path")
	if path != "websockify?session_id="+id {
		t.Fatalf("path=%q, want websockify?session_id=…", path)
	}
	// Mimic noVNC: resolve path against the vnc.html URL.
	ws, err := url.Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse(raw)
	resolved := base.ResolveReference(ws)
	if !strings.HasPrefix(resolved.Path, "/novnc/websockify") {
		t.Fatalf("resolved path=%q", resolved.Path)
	}
	if got := resolved.Query().Get("session_id"); got != id {
		t.Fatalf("resolved session_id=%q, want %q", got, id)
	}
}

func TestSessionIDFromReferer(t *testing.T) {
	const id = "e61d9b22-a781-4343-9d0b-fc32d7b4c18e"
	got := sessionIDFromReferer(
		"http://localhost:5173/novnc/vnc.html?session_id=" + id + "&path=websockify",
	)
	if got != id {
		t.Fatalf("got %q, want %q", got, id)
	}
	if sessionIDFromReferer("") != "" {
		t.Fatal("empty referer should yield empty id")
	}
}

func TestRfbPasswordTruncatesTo8(t *testing.T) {
	if got := rfbPassword("  secret12extra "); got != "secret12" {
		t.Fatalf("got %q", got)
	}
	if got := rfbPassword("short"); got != "short" {
		t.Fatalf("got %q", got)
	}
	if rfbPassword("   ") != "" {
		t.Fatal("blank should be empty")
	}
}

func TestIsMandatoryJSON(t *testing.T) {
	if !isMandatoryJSON("/mandatory.json") {
		t.Fatal("expected match")
	}
	if isMandatoryJSON("/vnc.html") {
		t.Fatal("vnc.html is not mandatory.json")
	}
}

func TestStripAccessTokenQuery(t *testing.T) {
	got := stripAccessTokenQuery("/websockify?session_id=abc&access_token=secret&shared=1")
	if got != "/websockify?session_id=abc&shared=1" {
		t.Fatalf("got %q", got)
	}
	if stripAccessTokenQuery("/vnc.html") != "/vnc.html" {
		t.Fatal("path-only URI should be unchanged")
	}
}

func TestClientURLOmitsAccessToken(t *testing.T) {
	const id = "e61d9b22-a781-4343-9d0b-fc32d7b4c18e"
	raw := ClientURLForSession(id)
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Query().Get("access_token") != "" {
		t.Fatalf("client URL should not include access_token: %q", raw)
	}
	path := u.Query().Get("path")
	ws, err := url.Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if ws.Query().Get("access_token") != "" {
		t.Fatalf("websockify path should not include access_token: %q", path)
	}
	if ws.Query().Get("session_id") != id {
		t.Fatalf("session_id lost: %q", path)
	}
}

func TestInjectPanelNoVNCChromeAddsHDViewer(t *testing.T) {
	html := []byte("<html><head><title>noVNC</title></head><body></body></html>")
	got := string(injectPanelNoVNCChrome(html, true))
	for _, want := range []string{
		"cws-novnc-hd",
		"border-radius: 0",
		"devicePixelRatio",
		"scaleViewport = true",
		"/display",
		"noVNC_credentials_dlg",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("injected html missing %q", want)
		}
	}
}

func TestIsDisplayTune(t *testing.T) {
	if !isDisplayTune("/display") {
		t.Fatal("expected /display")
	}
	if isDisplayTune("/vnc.html") {
		t.Fatal("vnc.html is not display tune")
	}
}
