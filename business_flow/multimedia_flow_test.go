package businessflow

import (
	"bytes"
	"context"
	"image/jpeg"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type multimediaFallbackRepository struct {
	repository.MultimediaAssetRepository
	asset *models.MultimediaAsset
}

func (r *multimediaFallbackRepository) ByUUID(context.Context, string) (*models.MultimediaAsset, error) {
	return r.asset, nil
}

func TestMultimediaRetrievalReturnsDefaultWhenMediaDoesNotExist(t *testing.T) {
	endpoints := []struct {
		name string
		call func(context.Context, repository.MultimediaAssetRepository) (string, string, []byte, error)
	}{
		{
			name: "customer download",
			call: func(ctx context.Context, repo repository.MultimediaAssetRepository) (string, string, []byte, error) {
				return NewMultimediaFlow(nil, repo).DownloadMultimedia(ctx, 42, "missing")
			},
		},
		{
			name: "customer preview",
			call: func(ctx context.Context, repo repository.MultimediaAssetRepository) (string, string, []byte, error) {
				return NewMultimediaFlow(nil, repo).PreviewMultimedia(ctx, 42, "missing")
			},
		},
		{
			name: "admin download",
			call: func(ctx context.Context, repo repository.MultimediaAssetRepository) (string, string, []byte, error) {
				return NewMultimediaAdminFlow(nil, repo).DownloadMultimediaByAdmin(ctx, "missing")
			},
		},
		{
			name: "admin preview",
			call: func(ctx context.Context, repo repository.MultimediaAssetRepository) (string, string, []byte, error) {
				return NewMultimediaAdminFlow(nil, repo).PreviewMultimediaByAdmin(ctx, "missing")
			},
		},
		{
			name: "bot download",
			call: func(ctx context.Context, repo repository.MultimediaAssetRepository) (string, string, []byte, error) {
				return NewMultimediaBotFlow(repo).DownloadMultimediaByBot(ctx, "missing")
			},
		},
	}

	mediaStates := []struct {
		name  string
		asset *models.MultimediaAsset
	}{
		{name: "missing asset record"},
		{
			name: "missing stored file",
			asset: &models.MultimediaAsset{
				CustomerID: 42,
				StoredPath: "data/uploads/multimedia/missing.jpg",
				MediaType:  "image",
			},
		},
	}

	for _, mediaState := range mediaStates {
		t.Run(mediaState.name, func(t *testing.T) {
			for _, endpoint := range endpoints {
				t.Run(endpoint.name, func(t *testing.T) {
					repo := &multimediaFallbackRepository{asset: mediaState.asset}
					filename, contentType, data, err := endpoint.call(context.Background(), repo)
					if err != nil {
						t.Fatalf("retrieval returned error: %v", err)
					}
					if filename != "preview.jpg" {
						t.Fatalf("filename = %q, want preview.jpg", filename)
					}
					if contentType != "image/jpeg" {
						t.Fatalf("content type = %q, want image/jpeg", contentType)
					}
					img, err := jpeg.Decode(bytes.NewReader(data))
					if err != nil {
						t.Fatalf("default response is not a valid JPEG: %v", err)
					}
					if got := img.Bounds().Size(); got.X != 512 || got.Y != 512 {
						t.Fatalf("default image size = %dx%d, want 512x512", got.X, got.Y)
					}
				})
			}
		})
	}
}
