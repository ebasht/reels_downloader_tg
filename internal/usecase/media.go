package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"video_download_bot/internal/domain"
)

type ReelDownloader interface {
	DownloadReel(ctx context.Context, url string) (*domain.Video, error)
}

type PostFetcher interface {
	// FetchPost returns domain.ErrPostIsVideo when the post is a video.
	FetchPost(ctx context.Context, url string) (*domain.Post, error)
}

type ListingFetcher interface {
	FetchListing(ctx context.Context, link domain.Link) (*domain.Listing, error)
}

type ShareResolver interface {
	// Resolve follows a share URL to the reel or post it points at.
	Resolve(ctx context.Context, shareURL string) (domain.Link, error)
}

type DownloadRepository interface {
	// SaveDownload stores the link and increments the chat's counter for its type.
	SaveDownload(ctx context.Context, d domain.Download) error
}

type MediaService struct {
	reels     ReelDownloader
	posts     PostFetcher
	listings  ListingFetcher
	shares    ShareResolver
	downloads DownloadRepository
}

func NewMediaService(reels ReelDownloader, posts PostFetcher, listings ListingFetcher, shares ShareResolver, downloads DownloadRepository) *MediaService {
	return &MediaService{reels: reels, posts: posts, listings: listings, shares: shares, downloads: downloads}
}

// Resolve turns a share link into the reel or post it points at.
// Other links are returned unchanged.
func (s *MediaService) Resolve(ctx context.Context, link domain.Link) (domain.Link, error) {
	if link.Kind != domain.LinkShare {
		return link, nil
	}
	if s.shares == nil {
		return domain.Link{}, fmt.Errorf("resolve share %s: no resolver", link.URL)
	}
	resolved, err := s.shares.Resolve(ctx, link.URL)
	if err != nil {
		return domain.Link{}, err
	}
	if resolved.Kind != domain.LinkReel && resolved.Kind != domain.LinkPost {
		return domain.Link{}, fmt.Errorf("resolve share %s: got %s", link.URL, resolved.URL)
	}
	return resolved, nil
}

// Fetch downloads the media behind link. The caller must call Media.Release
// as soon as the media is sent.
func (s *MediaService) Fetch(ctx context.Context, link domain.Link) (domain.Media, error) {
	link, err := s.Resolve(ctx, link)
	if err != nil {
		return domain.Media{}, err
	}
	switch link.Kind {
	case domain.LinkReel:
		return s.fetchVideo(ctx, link.URL)
	case domain.LinkPost:
		post, err := s.posts.FetchPost(ctx, link.URL)
		if errors.Is(err, domain.ErrPostIsVideo) {
			return s.fetchVideo(ctx, link.URL)
		}
		if err != nil {
			return domain.Media{}, fmt.Errorf("fetch post %s: %w", link.URL, err)
		}
		return domain.Media{Post: post}, nil
	case domain.LinkListing:
		return s.fetchListing(ctx, link)
	default:
		return domain.Media{}, fmt.Errorf("unsupported link kind %d", link.Kind)
	}
}

func (s *MediaService) fetchListing(ctx context.Context, link domain.Link) (domain.Media, error) {
	l, err := s.listings.FetchListing(ctx, link)
	if err != nil {
		return domain.Media{}, fmt.Errorf("fetch listing %s: %w", link.URL, err)
	}
	items := make([]domain.PostItem, len(l.Images))
	for i, img := range l.Images {
		items[i] = domain.PostItem{Data: img}
	}
	return domain.Media{Post: &domain.Post{Items: items, Caption: l.Caption()}}, nil
}

func (s *MediaService) fetchVideo(ctx context.Context, url string) (domain.Media, error) {
	video, err := s.reels.DownloadReel(ctx, url)
	if err != nil {
		return domain.Media{}, fmt.Errorf("download reel %s: %w", url, err)
	}
	return domain.Media{Video: video}, nil
}

// RecordDelivered saves a link whose media of type t was sent to a chat.
func (s *MediaService) RecordDelivered(ctx context.Context, chatID int64, user domain.User, link domain.Link, t domain.MediaType) error {
	d := domain.Download{
		ChatID:    chatID,
		User:      user,
		URL:       link.URL,
		Shortcode: link.ID,
		Type:      t,
		At:        time.Now(),
	}
	if link.Kind == domain.LinkListing {
		d.Type = domain.MediaListing
	}
	if err := s.downloads.SaveDownload(ctx, d); err != nil {
		return fmt.Errorf("save download %s in chat %d: %w", link.URL, chatID, err)
	}
	return nil
}
