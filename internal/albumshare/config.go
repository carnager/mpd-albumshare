package albumshare

import (
	"os"
	"path/filepath"
	"strings"
)

const DefaultHTTPTimeoutSeconds = 300
const ShareAlbumAPIPath = "/api/share_album"

type ClientConfig struct {
	APIURL  string
	APIHost string
	APIPort string
	MPDAddr string
}

type APIConfig struct {
	BindAddr          string
	SSHHost           string
	SSHPath           string
	ShareFolder       string
	LocalAlbumBaseDir string
	PublicBaseURL     string
}

func LoadClientConfig() ClientConfig {
	apiHost := getenv("ALBUMSHARE_API_HOST", "localhost")
	apiPort := getenv("ALBUMSHARE_API_PORT", "6600")
	apiURL := strings.TrimSpace(os.Getenv("ALBUMSHARE_API_URL"))
	if apiURL == "" {
		apiURL = "http://" + apiHost + ":" + apiPort + ShareAlbumAPIPath
	}

	return ClientConfig{
		APIURL:  apiURL,
		APIHost: apiHost,
		APIPort: apiPort,
		MPDAddr: getenv("ALBUMSHARE_MPD_ADDR", "localhost:6600"),
	}
}

func LoadAPIConfig() APIConfig {
	sshHost := getenv("ALBUMSHARE_SSH_HOST", getenv("ALBUMSHARE_SSH_TARGET", "music-host"))
	sshPath := getenv("ALBUMSHARE_SSH_PATH", getenv("ALBUMSHARE_REMOTE_ROOT", "/srv/music"))
	shareFolder := getenv("ALBUMSHARE_SHARE_FOLDER", "albums")
	localShareRoot := getenv("ALBUMSHARE_LOCAL_SHARE_ROOT", "/var/lib/albumshare/public")
	publicRootURL := getenv("ALBUMSHARE_PUBLIC_ROOT_URL", "https://example.com/downloads")

	return APIConfig{
		BindAddr:          getenv("ALBUMSHARE_BIND_ADDR", ":6600"),
		SSHHost:           sshHost,
		SSHPath:           sshPath,
		ShareFolder:       shareFolder,
		LocalAlbumBaseDir: getenv("ALBUMSHARE_LOCAL_ALBUM_BASE_DIR", filepath.Join(localShareRoot, shareFolder)),
		PublicBaseURL:     getenv("ALBUMSHARE_PUBLIC_BASE_URL", strings.TrimRight(publicRootURL, "/")+"/"+shareFolder),
	}
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
