package albumshare

import (
	"path"
	"path/filepath"
	"strings"
)

// AlbumDir is the folder that holds all of these files: the common
// directory of their folders, so that one file gives its folder, not itself.
func AlbumDir(files []string) string {
	dirs := make([]string, 0, len(files))
	for _, file := range files {
		if dir := path.Dir(filepath.ToSlash(file)); dir != "." && dir != "/" {
			dirs = append(dirs, dir)
		}
	}
	return CommonDir(dirs)
}

func CommonDir(paths []string) string {
	if len(paths) == 0 {
		return ""
	}

	parts := make([][]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		clean := filepath.ToSlash(filepath.Clean(p))
		parts = append(parts, strings.Split(clean, "/"))
	}
	if len(parts) == 0 {
		return ""
	}

	shortest := len(parts[0])
	for _, item := range parts[1:] {
		if len(item) < shortest {
			shortest = len(item)
		}
	}

	common := make([]string, 0, shortest)
	for i := 0; i < shortest; i++ {
		current := parts[0][i]
		match := true
		for _, item := range parts[1:] {
			if item[i] != current {
				match = false
				break
			}
		}
		if !match {
			break
		}
		common = append(common, current)
	}

	return strings.TrimPrefix(strings.Join(common, "/"), "./")
}
