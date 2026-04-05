package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"

	"albumshare/internal/albumshare"
)

func main() {
	cfg := albumshare.LoadAPIConfig()
	logger := log.New(os.Stdout, "", log.LstdFlags)
	service := albumshare.NewAPIService(cfg, logger)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/share_album", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, albumshare.ShareAlbumResponse{
				Status:  "error",
				Message: "method not allowed",
			})
			return
		}

		var req albumshare.ShareAlbumRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, albumshare.ShareAlbumResponse{
				Status:  "error",
				Message: "request must be valid JSON",
			})
			return
		}

		resp, status, err := service.ShareAlbum(r.Context(), req)
		if err != nil {
			if errors.Is(err, albumshare.ErrInvalidRequest) {
				writeJSON(w, http.StatusBadRequest, albumshare.ShareAlbumResponse{
					Status:  "error",
					Message: err.Error(),
				})
				return
			}

			logger.Printf("share failed: %v", err)
			writeJSON(w, http.StatusInternalServerError, albumshare.ShareAlbumResponse{
				Status:  "error",
				Message: err.Error(),
			})
			return
		}

		writeJSON(w, status, resp)
	})

	logger.Printf("albumshare-api listening on %s", cfg.BindAddr)
	if err := http.ListenAndServe(cfg.BindAddr, mux); err != nil {
		logger.Fatalf("server failed: %v", err)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
