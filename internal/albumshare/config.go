package albumshare

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const DefaultHTTPTimeoutSeconds = 300
const ShareAlbumAPIPath = "/api/share_album"
const DefaultClientAPIHost = "localhost"
const DefaultClientAPIPort = "6600"
const DefaultClientMPDAddr = "localhost:6600"
const ClientConfigFileName = "client.env"

type ClientConfig struct {
	APIURL  string
	APIHost string
	APIPort string
	MPDAddr string
	Path    string
}

type APIConfig struct {
	BindAddr          string
	SSHHost           string
	SSHPath           string
	ShareFolder       string
	LocalAlbumBaseDir string
	PublicBaseURL     string
}

func LoadClientConfig() (ClientConfig, error) {
	configPath, err := clientConfigPath()
	if err != nil {
		return ClientConfig{}, err
	}

	fileValues, err := ensureClientConfig(configPath)
	if err != nil {
		return ClientConfig{}, err
	}

	apiHost := firstNonEmpty(
		strings.TrimSpace(os.Getenv("ALBUMSHARE_API_HOST")),
		fileValues["ALBUMSHARE_API_HOST"],
		DefaultClientAPIHost,
	)
	apiPort := firstNonEmpty(
		strings.TrimSpace(os.Getenv("ALBUMSHARE_API_PORT")),
		fileValues["ALBUMSHARE_API_PORT"],
		DefaultClientAPIPort,
	)
	apiURL := strings.TrimSpace(os.Getenv("ALBUMSHARE_API_URL"))
	if apiURL == "" {
		apiURL = strings.TrimSpace(fileValues["ALBUMSHARE_API_URL"])
	}
	if apiURL == "" {
		apiURL = "http://" + apiHost + ":" + apiPort + ShareAlbumAPIPath
	}

	return ClientConfig{
		APIURL:  apiURL,
		APIHost: apiHost,
		APIPort: apiPort,
		MPDAddr: firstNonEmpty(
			strings.TrimSpace(os.Getenv("ALBUMSHARE_MPD_ADDR")),
			fileValues["ALBUMSHARE_MPD_ADDR"],
			DefaultClientMPDAddr,
		),
		Path: configPath,
	}, nil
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

func clientConfigPath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(configDir, "albumshare", ClientConfigFileName), nil
}

func ensureClientConfig(path string) (map[string]string, error) {
	values, err := parseSimpleEnvFile(path)
	if err == nil {
		return values, nil
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read client config %q: %w", path, err)
	}
	if !stdinIsInteractive() {
		return nil, fmt.Errorf("client config %q does not exist and interactive setup requires a terminal", path)
	}

	values, err = createClientConfigInteractively(path)
	if err != nil {
		return nil, err
	}
	return values, nil
}

func createClientConfigInteractively(path string) (map[string]string, error) {
	reader := bufio.NewReader(os.Stdin)

	fmt.Printf("Client config not found at %s\n", path)
	fmt.Println("Creating it interactively.")

	apiHost, err := promptConfigValue(reader, "API host", DefaultClientAPIHost)
	if err != nil {
		return nil, err
	}
	apiPort, err := promptConfigValue(reader, "API port", DefaultClientAPIPort)
	if err != nil {
		return nil, err
	}
	mpdAddr, err := promptConfigValue(reader, "MPD address", DefaultClientMPDAddr)
	if err != nil {
		return nil, err
	}

	values := map[string]string{
		"ALBUMSHARE_API_HOST": apiHost,
		"ALBUMSHARE_API_PORT": apiPort,
		"ALBUMSHARE_MPD_ADDR": mpdAddr,
	}

	if err := writeClientConfigFile(path, values); err != nil {
		return nil, err
	}

	fmt.Printf("Wrote client config to %s\n", path)
	return values, nil
}

func promptConfigValue(reader *bufio.Reader, label, fallback string) (string, error) {
	fmt.Printf("%s [%s]: ", label, fallback)
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("read %s: %w", strings.ToLower(label), err)
	}
	value := strings.TrimSpace(line)
	if value == "" {
		return fallback, nil
	}
	return value, nil
}

func writeClientConfigFile(path string, values map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	content := strings.Join([]string{
		"# albumshare client configuration",
		"# Environment variables override these values.",
		"ALBUMSHARE_API_HOST=" + values["ALBUMSHARE_API_HOST"],
		"ALBUMSHARE_API_PORT=" + values["ALBUMSHARE_API_PORT"],
		"ALBUMSHARE_MPD_ADDR=" + values["ALBUMSHARE_MPD_ADDR"],
		"",
	}, "\n")

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write client config %q: %w", path, err)
	}
	return nil
}

func parseSimpleEnvFile(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	values := make(map[string]string)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func stdinIsInteractive() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
