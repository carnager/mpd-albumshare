package albumshare

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
)

var ErrInvalidRequest = errors.New("invalid request")

type APIService struct {
	cfg    APIConfig
	logger *log.Logger
}

func NewAPIService(cfg APIConfig, logger *log.Logger) *APIService {
	return &APIService{cfg: cfg, logger: logger}
}

func (s *APIService) ShareAlbum(ctx context.Context, req ShareAlbumRequest) (ShareAlbumResponse, int, error) {
	req.Artist = strings.TrimSpace(req.Artist)
	req.AlbumName = strings.TrimSpace(req.AlbumName)
	req.Date = strings.TrimSpace(req.Date)
	req.CommonDir = strings.TrimSpace(req.CommonDir)

	if req.Artist == "" || req.AlbumName == "" || req.Date == "" || req.CommonDir == "" {
		return ShareAlbumResponse{}, http.StatusBadRequest, fmt.Errorf("%w: missing required data", ErrInvalidRequest)
	}

	s.logger.Printf("share request: artist=%q album=%q date=%q dir=%q", req.Artist, req.AlbumName, req.Date, req.CommonDir)

	url, err := ProcessShareRequest(ctx, s.cfg, req, s.logger)
	if err != nil {
		return ShareAlbumResponse{}, http.StatusInternalServerError, err
	}

	return ShareAlbumResponse{
		Status: "success",
		URL:    url,
	}, http.StatusOK, nil
}
