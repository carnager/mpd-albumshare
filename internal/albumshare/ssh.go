package albumshare

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

type RemoteFS struct {
	SSH  *ssh.Client
	SFTP *sftp.Client
}

type sshHostSettings struct {
	HostName      string
	Port          string
	User          string
	IdentityFiles []string
}

func OpenRemoteFS(alias string) (*RemoteFS, error) {
	settings, err := loadSSHHostSettings(alias)
	if err != nil {
		return nil, err
	}

	authMethods, agentConn, err := buildAuthMethods(settings)
	if err != nil {
		return nil, err
	}
	if agentConn != nil {
		defer agentConn.Close()
	}

	hostKeyCallback, err := hostKeyCallback()
	if err != nil {
		return nil, err
	}

	clientConfig := &ssh.ClientConfig{
		User:            settings.User,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCallback,
		Timeout:         15 * time.Second,
	}

	addr := net.JoinHostPort(settings.HostName, settings.Port)
	sshClient, err := ssh.Dial("tcp", addr, clientConfig)
	if err != nil {
		return nil, fmt.Errorf("dial SSH %s: %w", addr, err)
	}

	sftpClient, err := sftp.NewClient(sshClient)
	if err != nil {
		sshClient.Close()
		return nil, fmt.Errorf("create SFTP client: %w", err)
	}

	return &RemoteFS{
		SSH:  sshClient,
		SFTP: sftpClient,
	}, nil
}

func (r *RemoteFS) Close() error {
	var sftpErr error
	if r.SFTP != nil {
		sftpErr = r.SFTP.Close()
	}
	if r.SSH != nil {
		_ = r.SSH.Close()
	}
	return sftpErr
}

func loadSSHHostSettings(alias string) (sshHostSettings, error) {
	currentUser, err := user.Current()
	if err != nil {
		return sshHostSettings{}, fmt.Errorf("resolve current user: %w", err)
	}

	settings := sshHostSettings{
		HostName: alias,
		Port:     "22",
		User:     currentUser.Username,
	}

	configPath := filepath.Join(currentUser.HomeDir, ".ssh", "config")
	file, err := os.Open(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			settings.IdentityFiles = defaultIdentityFiles(currentUser.HomeDir)
			return settings, nil
		}
		return sshHostSettings{}, fmt.Errorf("open SSH config: %w", err)
	}
	defer file.Close()

	matchesHost := true
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if hash := strings.Index(line, "#"); hash >= 0 {
			line = strings.TrimSpace(line[:hash])
		}
		if line == "" {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}

		key := strings.ToLower(fields[0])
		value := strings.TrimSpace(line[len(fields[0]):])
		value = strings.TrimSpace(strings.Trim(value, `"`))

		if key == "host" {
			matchesHost = hostPatternMatches(alias, strings.Fields(value))
			continue
		}
		if !matchesHost {
			continue
		}

		switch key {
		case "hostname":
			if settings.HostName == alias {
				settings.HostName = value
			}
		case "port":
			if settings.Port == "22" {
				settings.Port = value
			}
		case "user":
			if settings.User == currentUser.Username {
				settings.User = value
			}
		case "identityfile":
			settings.IdentityFiles = append(settings.IdentityFiles, expandIdentityPath(value, currentUser.HomeDir, alias, settings))
		}
	}
	if err := scanner.Err(); err != nil {
		return sshHostSettings{}, fmt.Errorf("read SSH config: %w", err)
	}

	if len(settings.IdentityFiles) == 0 {
		settings.IdentityFiles = defaultIdentityFiles(currentUser.HomeDir)
	}
	return settings, nil
}

func hostPatternMatches(alias string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}

	matched := false
	for _, pattern := range patterns {
		negated := strings.HasPrefix(pattern, "!")
		if negated {
			pattern = strings.TrimPrefix(pattern, "!")
		}

		ok, err := filepath.Match(pattern, alias)
		if err != nil {
			continue
		}
		if ok && negated {
			return false
		}
		if ok {
			matched = true
		}
	}
	return matched
}

func expandIdentityPath(value, homeDir, alias string, settings sshHostSettings) string {
	replacer := strings.NewReplacer(
		"~", homeDir,
		"%d", homeDir,
		"%h", settings.HostName,
		"%n", alias,
		"%r", settings.User,
		"%p", settings.Port,
	)
	expanded := replacer.Replace(value)
	return filepath.Clean(expanded)
}

func defaultIdentityFiles(homeDir string) []string {
	return []string{
		filepath.Join(homeDir, ".ssh", "id_ed25519"),
		filepath.Join(homeDir, ".ssh", "id_ecdsa"),
		filepath.Join(homeDir, ".ssh", "id_rsa"),
	}
}

func buildAuthMethods(settings sshHostSettings) ([]ssh.AuthMethod, net.Conn, error) {
	var authMethods []ssh.AuthMethod
	var agentConn net.Conn

	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		conn, err := net.Dial("unix", sock)
		if err == nil {
			agentConn = conn
			authMethods = append(authMethods, ssh.PublicKeysCallback(agent.NewClient(conn).Signers))
		}
	}

	for _, identityPath := range settings.IdentityFiles {
		keyBytes, err := os.ReadFile(identityPath)
		if err != nil {
			continue
		}

		signer, err := ssh.ParsePrivateKey(keyBytes)
		if err != nil {
			continue
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}

	if len(authMethods) == 0 {
		if agentConn != nil {
			agentConn.Close()
		}
		return nil, nil, fmt.Errorf("no usable SSH auth methods found for host %q", settings.HostName)
	}
	return authMethods, agentConn, nil
}

func hostKeyCallback() (ssh.HostKeyCallback, error) {
	currentUser, err := user.Current()
	if err != nil {
		return nil, fmt.Errorf("resolve current user: %w", err)
	}

	knownHostsPath := filepath.Join(currentUser.HomeDir, ".ssh", "known_hosts")
	if _, err := os.Stat(knownHostsPath); err != nil {
		if os.IsNotExist(err) {
			return ssh.InsecureIgnoreHostKey(), nil
		}
		return nil, fmt.Errorf("stat known_hosts: %w", err)
	}

	callback, err := knownhosts.New(knownHostsPath)
	if err != nil {
		return nil, fmt.Errorf("load known_hosts: %w", err)
	}
	return callback, nil
}
