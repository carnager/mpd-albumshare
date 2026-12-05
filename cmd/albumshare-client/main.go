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
	artistFlag := flag.String("artist", "", "album artist to use without interactive artist selection")
	albumFlag := flag.String("album", "", "album name to use without interactive album selection")
	dateFlag := flag.String("date", "", "release date or year to use without interactive album selection")
	flag.Parse()

	selectorMode, err := selectorModeFromFlags(*selectorFlag, *fzfFlag)
	if err != nil {
		failf("%v", err)
	}
	if err := validateAlbumFlags(*artistFlag, *albumFlag, *dateFlag); err != nil {
		failf("%v", err)
	}

	cfg, err := albumshare.LoadClientConfig()
	if err != nil {
		failf("load client config: %v", err)
	}

	fmt.Println("--- Melody Album Selector ---")

	engine, err := albumshare.DialEngine(cfg.EngineAddr, cfg.EnginePassword)
	if err != nil {
		failf("could not connect to the Melody engine at %s: %v", cfg.EngineAddr, err)
	}
	defer engine.Close()

	artists, err := engine.AlbumArtists()
	if err != nil {
		failf("failed to fetch artist list: %v", err)
	}
	if len(artists) == 0 {
		failf("the library of the engine at %s has no album artists", cfg.EngineAddr)
	}

	artist, err := resolveArtist(artists, *artistFlag, selectorMode)
	if err != nil {
		handleSelectionExit(err, "artist")
	}

	albumChoices, err := engine.AlbumsByArtist(artist)
	if err != nil {
		failf("failed to fetch albums for %q: %v", artist.Name, err)
	}
	if len(albumChoices) == 0 {
		failf("no albums found for artist %q", artist.Name)
	}

	selectedAlbum, err := resolveAlbumChoice(albumChoices, artist.Name, *albumFlag, *dateFlag, selectorMode)
	if err != nil {
		handleSelectionExit(err, "album")
	}

	files, err := engine.AlbumFiles(selectedAlbum)
	if err != nil {
		failf("failed to fetch album files for %q: %v", selectedAlbum.Label, err)
	}
	if len(files) == 0 {
		failf("no files found for %q", selectedAlbum.Label)
	}

	commonDir := albumshare.AlbumDir(files)
	if commonDir == "" {
		failf("could not determine a common directory for the selected album")
	}

	req := albumshare.ShareAlbumRequest{
		Artist:    artist.Name,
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

	if err := albumshare.SendNotification("Album Share Complete", fmt.Sprintf("%q by %q is ready.\n%s", selectedAlbum.AlbumName, artist.Name, resp.URL)); err != nil {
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

func resolveArtist(artists []albumshare.Artist, requested string, selectorMode albumshare.SelectorMode) (albumshare.Artist, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		names := make([]string, 0, len(artists))
		for _, artist := range artists {
			names = append(names, artist.Name)
		}
		chosen, err := albumshare.ChooseItem("Select an Artist", names, selectorMode)
		if err != nil {
			return albumshare.Artist{}, err
		}
		requested = chosen
	}

	for _, artist := range artists {
		if strings.EqualFold(strings.TrimSpace(artist.Name), requested) {
			return artist, nil
		}
	}

	return albumshare.Artist{}, fmt.Errorf("artist %q not found in the library", requested)
}

func resolveAlbumChoice(choices []albumshare.AlbumChoice, artist, requestedAlbum, requestedDate string, selectorMode albumshare.SelectorMode) (albumshare.AlbumChoice, error) {
	requestedAlbum = strings.TrimSpace(requestedAlbum)
	requestedDate = normalizeRequestedDate(requestedDate)

	switch {
	case requestedAlbum == "" && requestedDate == "":
		return chooseAlbumInteractively(choices, artist, selectorMode)
	case requestedAlbum == "":
		return albumshare.AlbumChoice{}, fmt.Errorf("use --date together with --album")
	default:
		return findRequestedAlbumChoice(choices, artist, requestedAlbum, requestedDate)
	}
}

func chooseAlbumInteractively(choices []albumshare.AlbumChoice, artist string, selectorMode albumshare.SelectorMode) (albumshare.AlbumChoice, error) {
	albumLabels := make([]string, 0, len(choices))
	for _, choice := range choices {
		albumLabels = append(albumLabels, choice.Label)
	}

	albumLabel, err := albumshare.ChooseItem(fmt.Sprintf("Select Album for %s", artist), albumLabels, selectorMode)
	if err != nil {
		return albumshare.AlbumChoice{}, err
	}

	selectedAlbum, ok := findAlbumChoice(choices, albumLabel)
	if !ok {
		return albumshare.AlbumChoice{}, fmt.Errorf("selected album %q was not found in the available choices", albumLabel)
	}
	return selectedAlbum, nil
}

func findRequestedAlbumChoice(choices []albumshare.AlbumChoice, artist, requestedAlbum, requestedDate string) (albumshare.AlbumChoice, error) {
	matches := make([]albumshare.AlbumChoice, 0)
	for _, choice := range choices {
		if !strings.EqualFold(strings.TrimSpace(choice.AlbumName), requestedAlbum) {
			continue
		}
		if requestedDate != "" && normalizeRequestedDate(choice.Date) != requestedDate {
			continue
		}
		matches = append(matches, choice)
	}

	switch len(matches) {
	case 0:
		if requestedDate == "" {
			return albumshare.AlbumChoice{}, fmt.Errorf("album %q by %q not found in the library", requestedAlbum, artist)
		}
		return albumshare.AlbumChoice{}, fmt.Errorf("album %q by %q with date %q not found in the library", requestedAlbum, artist, requestedDate)
	case 1:
		return matches[0], nil
	default:
		available := make([]string, 0, len(matches))
		for _, match := range matches {
			available = append(available, match.Label)
		}
		return albumshare.AlbumChoice{}, fmt.Errorf("album %q by %q is ambiguous; pass --date to choose one of: %s", requestedAlbum, artist, strings.Join(available, ", "))
	}
}

func validateAlbumFlags(artist, album, date string) error {
	artist = strings.TrimSpace(artist)
	album = strings.TrimSpace(album)
	date = strings.TrimSpace(date)

	if artist == "" && (album != "" || date != "") {
		return fmt.Errorf("use --album and --date only together with --artist")
	}
	return nil
}

func normalizeRequestedDate(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 4 {
		return value[:4]
	}
	return value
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
