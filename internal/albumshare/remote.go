package albumshare

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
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
	albumPath := path.Join(cfg.ResticLibrary, path.Clean("/"+filepath.ToSlash(req.CommonDir)))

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

	logger.Printf("restoring %s from %s", albumPath, cfg.ResticRepository)
	if err := restoreAlbum(ctx, cfg, albumPath, localAlbumDir); err != nil {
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

// restoreAlbum puts albumPath, as the chosen snapshot holds it, into dir.
func restoreAlbum(ctx context.Context, cfg APIConfig, albumPath, dir string) error {
	args := []string{"restore", "--target", dir}
	if cfg.ResticHost != "" {
		args = append(args, "--host", cfg.ResticHost)
	}
	if cfg.ResticTag != "" {
		args = append(args, "--tag", cfg.ResticTag)
	}
	if os.Getenv("RESTIC_PASSWORD") == "" && os.Getenv("RESTIC_PASSWORD_FILE") == "" && os.Getenv("RESTIC_PASSWORD_COMMAND") == "" {
		// music-backup's repository has no password.
		args = append(args, "--insecure-no-password")
	}
	// snapshot:subfolder restores the folder's contents straight into dir.
	args = append(args, cfg.ResticSnapshot+":"+albumPath)

	cmd := exec.CommandContext(ctx, "restic", args...)
	cmd.Env = append(os.Environ(), "RESTIC_REPOSITORY="+cfg.ResticRepository)
	// Interrupted, restic can release its lock.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 30 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("restic restore %q: %s", albumPath, msg)
	}

	files := 0
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			files++
		}
		return nil
	})
	if files == 0 {
		return fmt.Errorf("no files under %q in the backup — the album moved, or is newer than the snapshot", albumPath)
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
