package albumshare

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/sftp"
)

func ProcessShareRequest(ctx context.Context, cfg APIConfig, req ShareAlbumRequest, logger *log.Logger) (string, error) {
	sanitizedArtist := SlugifySegment(req.Artist)
	sanitizedAlbum := SlugifySegment(req.AlbumName)
	sanitizedDate := SlugifySegment(req.Date)
	if sanitizedArtist == "" || sanitizedAlbum == "" || sanitizedDate == "" {
		return "", fmt.Errorf("sanitized path components cannot be empty")
	}

	archiveName := fmt.Sprintf("%s-%s-%s.tar", sanitizedArtist, sanitizedAlbum, sanitizedDate)
	artistDir := filepath.Join(cfg.LocalAlbumBaseDir, sanitizedArtist)
	localAlbumDir := filepath.Join(artistDir, sanitizedAlbum)
	archivePath := filepath.Join(artistDir, archiveName)
	remoteAlbumDir := path.Join(cfg.SSHPath, strings.TrimPrefix(filepath.ToSlash(req.CommonDir), "/"))

	logger.Printf("preparing local directory %s", localAlbumDir)
	if err := os.RemoveAll(localAlbumDir); err != nil {
		return "", fmt.Errorf("remove existing album directory: %w", err)
	}
	if err := os.MkdirAll(localAlbumDir, 0o755); err != nil {
		return "", fmt.Errorf("create album directory: %w", err)
	}
	if err := os.MkdirAll(artistDir, 0o755); err != nil {
		return "", fmt.Errorf("create artist directory: %w", err)
	}

	if err := os.Remove(archivePath); err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("remove existing archive: %w", err)
	}

	logger.Printf("copying remote album from %s:%s", cfg.SSHHost, remoteAlbumDir)
	remoteFS, err := OpenRemoteFS(cfg.SSHHost)
	if err != nil {
		return "", err
	}
	defer remoteFS.Close()

	if err := copyRemoteTree(ctx, remoteFS.SFTP, remoteAlbumDir, localAlbumDir); err != nil {
		return "", err
	}

	logger.Printf("creating archive %s", archivePath)
	if err := createTarArchive(archivePath, localAlbumDir); err != nil {
		return "", err
	}

	if err := os.RemoveAll(localAlbumDir); err != nil {
		logger.Printf("warning: cleanup failed for %s: %v", localAlbumDir, err)
	}

	publicBase := strings.TrimRight(cfg.PublicBaseURL, "/")
	artistSegment := url.PathEscape(sanitizedArtist)
	archiveSegment := url.PathEscape(archiveName)
	return publicBase + "/" + artistSegment + "/" + archiveSegment, nil
}

func copyRemoteTree(ctx context.Context, client *sftp.Client, remoteRoot, localRoot string) error {
	info, err := client.Stat(remoteRoot)
	if err != nil {
		return fmt.Errorf("stat remote root %q: %w", remoteRoot, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("remote path %q is not a directory", remoteRoot)
	}

	walker := client.Walk(remoteRoot)
	for walker.Step() {
		if err := walker.Err(); err != nil {
			return fmt.Errorf("walk remote path %q: %w", walker.Path(), err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		relPath, err := remoteRelativePath(remoteRoot, walker.Path())
		if err != nil {
			return fmt.Errorf("compute relative path for %q: %w", walker.Path(), err)
		}
		if relPath == "." {
			continue
		}

		localPath := filepath.Join(localRoot, filepath.FromSlash(relPath))
		mode := walker.Stat().Mode()

		switch {
		case walker.Stat().IsDir():
			if err := os.MkdirAll(localPath, mode.Perm()); err != nil {
				return fmt.Errorf("create local directory %q: %w", localPath, err)
			}
		case mode&os.ModeSymlink != 0:
			target, err := client.ReadLink(walker.Path())
			if err != nil {
				return fmt.Errorf("read symlink %q: %w", walker.Path(), err)
			}
			if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
				return fmt.Errorf("create parent for symlink %q: %w", localPath, err)
			}
			if err := os.Symlink(target, localPath); err != nil {
				return fmt.Errorf("create symlink %q: %w", localPath, err)
			}
		case mode.IsRegular():
			if err := copyRemoteFile(client, walker.Path(), localPath, mode.Perm(), walker.Stat().ModTime()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported remote file mode %s for %q", mode.String(), walker.Path())
		}
	}

	return nil
}

func copyRemoteFile(client *sftp.Client, remotePath, localPath string, perm os.FileMode, modTime time.Time) error {
	if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
		return fmt.Errorf("create parent for %q: %w", localPath, err)
	}

	src, err := client.Open(remotePath)
	if err != nil {
		return fmt.Errorf("open remote file %q: %w", remotePath, err)
	}
	defer src.Close()

	dst, err := os.OpenFile(localPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return fmt.Errorf("create local file %q: %w", localPath, err)
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return fmt.Errorf("copy remote file %q: %w", remotePath, err)
	}
	if err := os.Chtimes(localPath, modTime, modTime); err != nil {
		return fmt.Errorf("set times on %q: %w", localPath, err)
	}
	return nil
}

func createTarArchive(archivePath, sourceDir string) error {
	file, err := os.Create(archivePath)
	if err != nil {
		return fmt.Errorf("create archive %q: %w", archivePath, err)
	}
	defer file.Close()

	tw := tar.NewWriter(file)
	defer tw.Close()

	rootParent := filepath.Dir(sourceDir)
	return filepath.Walk(sourceDir, func(current string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		linkTarget := ""
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(current)
			if err != nil {
				return fmt.Errorf("read symlink %q: %w", current, err)
			}
			linkTarget = target
		}

		header, err := tar.FileInfoHeader(info, linkTarget)
		if err != nil {
			return fmt.Errorf("build tar header for %q: %w", current, err)
		}

		relName, err := filepath.Rel(rootParent, current)
		if err != nil {
			return fmt.Errorf("build tar name for %q: %w", current, err)
		}
		header.Name = filepath.ToSlash(relName)
		if info.IsDir() && !strings.HasSuffix(header.Name, "/") {
			header.Name += "/"
		}

		if err := tw.WriteHeader(header); err != nil {
			return fmt.Errorf("write tar header for %q: %w", current, err)
		}
		if !info.Mode().IsRegular() {
			return nil
		}

		src, err := os.Open(current)
		if err != nil {
			return fmt.Errorf("open %q for tar: %w", current, err)
		}

		if _, err := io.Copy(tw, src); err != nil {
			src.Close()
			return fmt.Errorf("write tar body for %q: %w", current, err)
		}
		if err := src.Close(); err != nil {
			return fmt.Errorf("close %q after tar: %w", current, err)
		}
		return nil
	})
}

func remoteRelativePath(root, full string) (string, error) {
	root = strings.TrimSuffix(path.Clean(root), "/")
	full = path.Clean(full)
	if full == root {
		return ".", nil
	}
	prefix := root + "/"
	if !strings.HasPrefix(full, prefix) {
		return "", fmt.Errorf("%q is not under %q", full, root)
	}
	return strings.TrimPrefix(full, prefix), nil
}
