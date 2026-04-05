package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"

	"albumshare/internal/albumshare"
)

func main() {
	selectorFlag := flag.String("selector", "auto", "selection UI: auto, rofi, or fzf")
	fzfFlag := flag.Bool("fzf", false, "use fzf for selection")
	flag.Parse()

	selectorMode, err := selectorModeFromFlags(*selectorFlag, *fzfFlag)
	if err != nil {
		failf("%v", err)
	}

	cfg := albumshare.LoadClientConfig()

	fmt.Println("--- Local MPD Album Selector ---")

	mpdClient, err := albumshare.DialMPD(cfg.MPDAddr)
	if err != nil {
		failf("could not connect to MPD at %s: %v", cfg.MPDAddr, err)
	}
	defer mpdClient.Close()

	artists, err := mpdClient.List("albumartist")
	if err != nil {
		failf("failed to fetch artist list: %v", err)
	}
	if len(artists) == 0 {
		failf("no artists found in MPD library")
	}

	artist, err := albumshare.ChooseItem("Select an Artist", artists, selectorMode)
	if err != nil {
		handleSelectionExit(err, "artist")
	}

	albumChoices, err := mpdClient.AlbumsByArtist(artist)
	if err != nil {
		failf("failed to fetch albums for %q: %v", artist, err)
	}
	if len(albumChoices) == 0 {
		failf("no albums found for artist %q", artist)
	}

	albumLabels := make([]string, 0, len(albumChoices))
	for _, choice := range albumChoices {
		albumLabels = append(albumLabels, choice.Label)
	}

	albumLabel, err := albumshare.ChooseItem(fmt.Sprintf("Select Album for %s", artist), albumLabels, selectorMode)
	if err != nil {
		handleSelectionExit(err, "album")
	}

	selectedAlbum, ok := findAlbumChoice(albumChoices, albumLabel)
	if !ok {
		failf("selected album %q was not found in the available choices", albumLabel)
	}

	files, err := mpdClient.AlbumFiles(artist, selectedAlbum.AlbumName, selectedAlbum.Date)
	if err != nil {
		failf("failed to fetch album files for %q: %v", selectedAlbum.Label, err)
	}
	if len(files) == 0 {
		failf("no FLAC files found for %q", selectedAlbum.Label)
	}

	commonDir := albumshare.CommonDir(files)
	if commonDir == "" {
		failf("could not determine a common directory for the selected album")
	}

	req := albumshare.ShareAlbumRequest{
		Artist:    artist,
		AlbumName: selectedAlbum.AlbumName,
		Date:      selectedAlbum.Date,
		CommonDir: commonDir,
	}

	resp, err := albumshare.CallShareAPI(cfg.APIURL, req)
	if err != nil {
		failf("API request failed: %v", err)
	}
	if resp.Status != "success" {
		failf("API returned %q: %s", resp.Status, resp.Message)
	}

	fmt.Printf("Download URL: %s\n", resp.URL)

	clipboardMessage := "download URL copied to clipboard"
	if err := albumshare.CopyToClipboard(resp.URL); err != nil {
		clipboardMessage = fmt.Sprintf("clipboard copy skipped: %v", err)
	}
	fmt.Println(clipboardMessage)

	if err := albumshare.SendNotification("Album Share Complete", fmt.Sprintf("%q by %q is ready.\n%s", selectedAlbum.AlbumName, artist, resp.URL)); err != nil {
		fmt.Fprintf(os.Stderr, "warning: desktop notification skipped: %v\n", err)
	}
}

func findAlbumChoice(choices []albumshare.AlbumChoice, label string) (albumshare.AlbumChoice, bool) {
	for _, choice := range choices {
		if choice.Label == label {
			return choice, true
		}
	}
	return albumshare.AlbumChoice{}, false
}

func handleSelectionExit(err error, noun string) {
	if err == nil {
		return
	}
	if err == albumshare.ErrSelectionCanceled {
		fmt.Printf("%s selection cancelled.\n", strings.Title(noun))
		os.Exit(0)
	}
	failf("failed during %s selection: %v", noun, err)
}

func selectorModeFromFlags(selector string, forceFZF bool) (albumshare.SelectorMode, error) {
	if forceFZF {
		if strings.TrimSpace(selector) != "" && selector != "auto" {
			return "", fmt.Errorf("use either --fzf or --selector, not both")
		}
		return albumshare.SelectorFZF, nil
	}
	return albumshare.ParseSelectorMode(selector)
}

func failf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	http.DefaultClient.Timeout = albumshare.DefaultHTTPTimeout
}
