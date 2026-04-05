package albumshare

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

var DefaultHTTPTimeout = 300 * time.Second

type ShareAlbumRequest struct {
	Artist    string `json:"artist"`
	AlbumName string `json:"album_name"`
	Date      string `json:"date"`
	CommonDir string `json:"common_dir"`
}

type ShareAlbumResponse struct {
	Status  string `json:"status"`
	URL     string `json:"url,omitempty"`
	Message string `json:"message,omitempty"`
}

func CallShareAPI(apiURL string, req ShareAlbumRequest) (ShareAlbumResponse, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return ShareAlbumResponse{}, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequest(http.MethodPost, apiURL, bytes.NewReader(payload))
	if err != nil {
		return ShareAlbumResponse{}, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return ShareAlbumResponse{}, err
	}
	defer resp.Body.Close()

	var apiResp ShareAlbumResponse
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return ShareAlbumResponse{}, fmt.Errorf("decode API response: %w", err)
	}

	if resp.StatusCode >= 400 && apiResp.Message == "" {
		apiResp.Message = resp.Status
	}

	return apiResp, nil
}
