package instagram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"video_download_bot/internal/domain"
)

func TestShareResolver(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Method != http.MethodHead {
			t.Errorf("method = %s", r.Method)
		}
		switch r.URL.Path {
		case "/share/abc":
			http.Redirect(w, r, "/share/abc/", http.StatusFound)
		case "/share/abc/":
			http.Redirect(w, r, "https://www.instagram.com/reel/DgVbHGJuW2w/?cnvx=xyz", http.StatusFound)
		case "/share/post":
			http.Redirect(w, r, "https://www.instagram.com/p/Ddl-FKUDYTH/", http.StatusFound)
		case "/share/evil":
			http.Redirect(w, r, "https://evil.example/reel/x", http.StatusFound)
		case "/share/loop":
			http.Redirect(w, r, "/share/loop", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	r := NewShareResolver(5 * time.Second)
	r.allow = func(u *url.URL) bool {
		if u.Host == srv.Listener.Addr().String() {
			return true
		}
		return instagramHost(u)
	}

	t.Run("reel", func(t *testing.T) {
		hits = 0
		link, err := r.Resolve(context.Background(), srv.URL+"/share/abc")
		if err != nil {
			t.Fatal(err)
		}
		want := domain.Link{Kind: domain.LinkReel, Source: domain.SourceInstagram, ID: "DgVbHGJuW2w", URL: "https://www.instagram.com/reel/DgVbHGJuW2w/"}
		if link != want {
			t.Fatalf("got %+v", link)
		}
		if hits != 2 {
			t.Fatalf("requests = %d, want 2", hits)
		}
	})

	t.Run("post", func(t *testing.T) {
		link, err := r.Resolve(context.Background(), srv.URL+"/share/post")
		if err != nil {
			t.Fatal(err)
		}
		if link.Kind != domain.LinkPost || link.ID != "Ddl-FKUDYTH" {
			t.Fatalf("got %+v", link)
		}
	})

	t.Run("disallowed host", func(t *testing.T) {
		if _, err := r.Resolve(context.Background(), srv.URL+"/share/evil"); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("redirect loop", func(t *testing.T) {
		if _, err := r.Resolve(context.Background(), srv.URL+"/share/loop"); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestInstagramHost(t *testing.T) {
	ok := []string{
		"https://www.instagram.com/share/x",
		"https://instagram.com/reel/x/",
		"https://m.instagram.com/p/x/",
	}
	bad := []string{
		"http://www.instagram.com/share/x",
		"https://evil.example/share/x",
		"https://instagram.com.evil.com/share/x",
		"https://cdninstagram.com/share/x",
	}
	for _, raw := range ok {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !instagramHost(u) {
			t.Errorf("instagramHost(%s) = false", raw)
		}
	}
	for _, raw := range bad {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if instagramHost(u) {
			t.Errorf("instagramHost(%s) = true", raw)
		}
	}
}
