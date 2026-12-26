package downloads

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQbit415IsReleaseRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/add":
			w.WriteHeader(http.StatusUnsupportedMediaType)
			_, _ = w.Write([]byte("Unsupported Media Type"))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{}"))
		}
	}))
	defer srv.Close()

	_, err := NewQbittorrent(srv.URL, nil).Add(context.Background(), AddRequest{
		File:     []byte("d4:infod4:name4:Dunee"),
		InfoHash: hash,
	})
	var rr releaseRefused
	if !errors.As(err, &rr) {
		t.Fatalf("want releaseRefused on HTTP 415, got %v", err)
	}
}

// Another app or a proxy on the address is not qBittorrent.
func TestQbit415FromAnotherAppIsNotARefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/torrents/add" {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusUnsupportedMediaType)
			_, _ = w.Write([]byte("<html><title>Sonarr</title></html>"))
		}
	}))
	defer srv.Close()
	_, err := NewQbittorrent(srv.URL, nil).Add(context.Background(), AddRequest{File: []byte("d4:infod4:name4:Dunee"), InfoHash: hash})
	var rr releaseRefused
	if err == nil || errors.As(err, &rr) {
		t.Fatalf("want a Downloader error, got %v", err)
	}
}

func TestSabnzbdRefusalIsReleaseRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		req  AddRequest
		body string
		want bool
	}{
		{"broken NZB", AddRequest{File: []byte("<nzb><file></nzb>"), Name: "bad"}, `{"status":false,"nzo_ids":[]}`, true},
		{"good NZB: full disk, script or duplicate", AddRequest{File: []byte("<nzb><file></file></nzb>"), Name: "good"}, `{"status":false,"nzo_ids":[]}`, false},
		{"addurl status false", AddRequest{URL: "http://fake-indexer/x.nzb"}, `{"status":false}`, false},
		{"addurl empty nzo_ids", AddRequest{URL: "http://fake-indexer/x.nzb"}, `{"status":true,"nzo_ids":[]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("mode") {
				case "queue":
					_, _ = w.Write([]byte(`{"queue":{"slots":[]}}`))
				case "history":
					_, _ = w.Write([]byte(`{"history":{"slots":[]}}`))
				case "warnings":
					_, _ = w.Write([]byte(`{"warnings":[]}`))
				default:
					_, _ = w.Write([]byte(tc.body))
				}
			}))
			defer srv.Close()

			_, err := NewSabnzbd(srv.URL, "key", nil).Add(context.Background(), tc.req)
			var rr releaseRefused
			if err == nil || errors.As(err, &rr) != tc.want {
				t.Fatalf("final = %v, want %v: %v", !tc.want, tc.want, err)
			}
		})
	}
}
