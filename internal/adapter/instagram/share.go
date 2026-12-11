package instagram

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"video_download_bot/internal/adapter/web"
	"video_download_bot/internal/domain"
)

const maxShareHops = 5

// ShareResolver follows instagram.com/share/… redirects until they land on a
// reel or a post. The final page is not downloaded.
type ShareResolver struct {
	http    *http.Client
	timeout time.Duration
	allow   func(*url.URL) bool
}

func NewShareResolver(timeout time.Duration) *ShareResolver {
	return &ShareResolver{
		http: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		timeout: timeout,
		allow:   instagramHost,
	}
}

// Resolve returns the reel or post a share URL redirects to.
func (r *ShareResolver) Resolve(ctx context.Context, shareURL string) (domain.Link, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	current := shareURL
	for hop := 0; hop < maxShareHops; hop++ {
		if link, ok := concreteMedia(current); ok {
			return link, nil
		}
		next, err := r.redirect(ctx, current)
		if err != nil {
			return domain.Link{}, fmt.Errorf("resolve %s: %w", shareURL, err)
		}
		current = next
	}
	return domain.Link{}, fmt.Errorf("resolve %s: too many redirects", shareURL)
}

func concreteMedia(raw string) (domain.Link, bool) {
	link, ok := domain.FindLink(raw)
	if !ok || link.Source != domain.SourceInstagram || link.Kind == domain.LinkShare {
		return domain.Link{}, false
	}
	return link, true
}

func (r *ShareResolver) redirect(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if !r.allow(u) {
		return "", fmt.Errorf("disallowed host %q", u.Host)
	}

	resp, err := r.request(ctx, http.MethodHead, raw)
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusMethodNotAllowed {
		resp.Body.Close()
		resp, err = r.request(ctx, http.MethodGet, raw)
		if err != nil {
			return "", err
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return "", fmt.Errorf("unexpected status %d for %s", resp.StatusCode, raw)
	}

	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", fmt.Errorf("redirect without location from %s", raw)
	}
	ref, err := url.Parse(loc)
	if err != nil {
		return "", fmt.Errorf("location %q: %w", loc, err)
	}
	next := u.ResolveReference(ref)
	if !r.allow(next) {
		return "", fmt.Errorf("redirect to disallowed host %q", next.Host)
	}
	return next.String(), nil
}

func (r *ShareResolver) request(ctx context.Context, method, raw string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", web.UserAgentFacebook)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	return r.http.Do(req)
}

func instagramHost(u *url.URL) bool {
	if u == nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "instagram.com" || strings.HasSuffix(host, ".instagram.com")
}
