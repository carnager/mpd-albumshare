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
const ClientConfigFileName = "client.env"

type ClientConfig struct {
	APIURL  string
	APIHost string
	APIPort string
	// A Melody engine: a unix socket path, or host:port over TCP.
	EngineAddr     string
	EnginePassword string
	Path           string
}

type APIConfig struct {
	BindAddr string
	// The music-backup restic repository, and where in its snapshots the
	// library is.
	ResticRepository  string
	ResticLibrary     string
	ResticSnapshot    string
	ResticHost        string
	ResticTag         string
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

	engineAddr := firstNonEmpty(
		os.Getenv("ALBUMSHARE_ENGINE_ADDR"),
		fileValues["ALBUMSHARE_ENGINE_ADDR"],
		DefaultClientEngineAddr(),
	)
	enginePassword, err := loadEnginePassword(fileValues)
	if err != nil {
		return ClientConfig{}, err
	}

	return ClientConfig{
		APIURL:         apiURL,
		APIHost:        apiHost,
		APIPort:        apiPort,
		EngineAddr:     engineAddr,
		EnginePassword: enginePassword,
		Path:           configPath,
	}, nil
}

// The engine on this computer, as Trackknife starts it.
func DefaultClientEngineAddr() string {
	runtimeDir := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR"))
	if runtimeDir == "" {
		runtimeDir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return filepath.Join(runtimeDir, "melodyd.sock")
}

// The engine's password: given, or the first line of a file.
func loadEnginePassword(fileValues map[string]string) (string, error) {
	if password := firstNonEmpty(os.Getenv("ALBUMSHARE_ENGINE_PASSWORD"), fileValues["ALBUMSHARE_ENGINE_PASSWORD"]); password != "" {
		return password, nil
	}
	path := firstNonEmpty(os.Getenv("ALBUMSHARE_ENGINE_PASSWORD_FILE"), fileValues["ALBUMSHARE_ENGINE_PASSWORD_FILE"])
	if path == "" {
		return "", nil
	}
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[2:])
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read engine password file: %w", err)
	}
	line, _, _ := strings.Cut(string(content), "\n")
	password := strings.TrimRight(line, " \r")
	if password == "" {
		return "", fmt.Errorf("no password in %s", path)
	}
	return password, nil
}

func LoadAPIConfig() APIConfig {
	shareFolder := getenv("ALBUMSHARE_SHARE_FOLDER", "albums")
	localShareRoot := getenv("ALBUMSHARE_LOCAL_SHARE_ROOT", "/var/lib/albumshare/public")
	publicRootURL := getenv("ALBUMSHARE_PUBLIC_ROOT_URL", "https://example.com/downloads")

	return APIConfig{
		BindAddr:          getenv("ALBUMSHARE_BIND_ADDR", ":6600"),
		ResticRepository:  getenv("ALBUMSHARE_RESTIC_REPOSITORY", getenv("RESTIC_REPOSITORY", "sftp:scorpia:Backup/MEDIA/restic-music")),
		ResticLibrary:     getenv("ALBUMSHARE_RESTIC_LIBRARY", "/mnt/nas/Music"),
		ResticSnapshot:    getenv("ALBUMSHARE_RESTIC_SNAPSHOT", "latest"),
		ResticHost:        lookupenv("ALBUMSHARE_RESTIC_HOST", "music-library"),
		ResticTag:         lookupenv("ALBUMSHARE_RESTIC_TAG", "ok"),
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

// lookupenv is getenv, but a variable set empty stays empty.
func lookupenv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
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
	engineAddr, err := promptConfigValue(reader, "Melody engine (socket path, or host:port)", DefaultClientEngineAddr())
	if err != nil {
		return nil, err
	}
	passwordFile := ""
	if !strings.HasPrefix(engineAddr, "/") {
		passwordFile, err = promptConfigValue(reader, "Engine password file", "")
		if err != nil {
			return nil, err
		}
	}

	values := map[string]string{
		"ALBUMSHARE_API_HOST":             apiHost,
		"ALBUMSHARE_API_PORT":             apiPort,
		"ALBUMSHARE_ENGINE_ADDR":          engineAddr,
		"ALBUMSHARE_ENGINE_PASSWORD_FILE": passwordFile,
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
		"ALBUMSHARE_ENGINE_ADDR=" + values["ALBUMSHARE_ENGINE_ADDR"],
		"ALBUMSHARE_ENGINE_PASSWORD_FILE=" + values["ALBUMSHARE_ENGINE_PASSWORD_FILE"],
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
