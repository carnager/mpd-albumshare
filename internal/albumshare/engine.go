package albumshare

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

const engineTimeout = 30 * time.Second

// How many entries one page may hold; the engine's own cap. One page is the
// fastest way to list a whole library: every page re-sorts it.
const enginePageSize = 100000

// The catalogue.query kinds.
const (
	engineKindArtist = 0
	engineKindAlbum  = 1
	engineKindTrack  = 2
)

type AlbumChoice struct {
	Label     string
	AlbumName string
	Date      string
	// The engine's keys for the album, as it sent them (base64): more than
	// one when the engine tells apart what is one folder -- a track tagged
	// with another release's id.
	Keys []string
}

type Artist struct {
	Name string
	// The engine's key for the album artist, as it sent it (base64).
	Key string
}

// EngineClient talks to a Melody engine (melodyd): one JSON message per
// line, requests matched to responses by id, events ignored.
type EngineClient struct {
	conn   net.Conn
	reader *bufio.Reader
	writer *bufio.Writer
	nextID int64
}

type engineError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type engineResponse struct {
	ID     *int64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *engineError    `json:"error"`
}

type engineEntry struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
	Date   string `json:"date"`
}

type enginePage struct {
	Entries []engineEntry `json:"entries"`
	More    bool          `json:"more"`
}

// DialEngine connects to an engine: a unix socket when addr is a path,
// otherwise host:port over TCP, which needs the engine's password.
func DialEngine(addr, password string) (*EngineClient, error) {
	network := "tcp"
	if strings.HasPrefix(addr, "/") {
		network = "unix"
	}
	conn, err := net.DialTimeout(network, addr, engineTimeout)
	if err != nil {
		return nil, err
	}
	client := &EngineClient{
		conn:   conn,
		reader: bufio.NewReaderSize(conn, 1<<20),
		writer: bufio.NewWriter(conn),
	}
	if network == "tcp" {
		if password == "" {
			conn.Close()
			return nil, errors.New("the engine needs its password over TCP; set ALBUMSHARE_ENGINE_PASSWORD_FILE")
		}
		if err := client.call("session.authenticate", map[string]any{"password": password}, nil); err != nil {
			conn.Close()
			return nil, fmt.Errorf("authenticate: %w", err)
		}
	}
	return client, nil
}

func (c *EngineClient) Close() error {
	return c.conn.Close()
}

// AlbumArtists lists the library's album artists, sorted by name.
func (c *EngineClient) AlbumArtists() ([]Artist, error) {
	entries, err := c.query(map[string]any{"kind": engineKindArtist, "fields": []string{"label"}})
	if err != nil {
		return nil, err
	}
	artists := make([]Artist, 0, len(entries))
	for _, entry := range entries {
		name := strings.TrimSpace(entry.Label)
		if name == "" {
			continue
		}
		artists = append(artists, Artist{Name: name, Key: entry.Key})
	}
	sort.Slice(artists, func(i, j int) bool { return artists[i].Name < artists[j].Name })
	return artists, nil
}

// AlbumsByArtist lists an album artist's albums as "YYYY Album". Albums
// of one name and year in one folder are one choice; in different folders,
// each is labelled with its folder.
func (c *EngineClient) AlbumsByArtist(artist Artist) ([]AlbumChoice, error) {
	entries, err := c.query(map[string]any{
		"kind":   engineKindAlbum,
		"artist": artist.Key,
		"fields": []string{"album", "date"},
	})
	if err != nil {
		return nil, err
	}
	byLabel := make(map[string][]AlbumChoice)
	var labels []string
	for _, entry := range entries {
		date := trimYear(entry.Date)
		if date == "" {
			date = "YYYY"
		}
		album := strings.TrimSpace(entry.Album)
		if album == "" {
			album = "Unknown Album"
		}
		label := fmt.Sprintf("%s %s", date, album)
		if _, known := byLabel[label]; !known {
			labels = append(labels, label)
		}
		byLabel[label] = append(byLabel[label], AlbumChoice{Label: label, AlbumName: album, Date: date, Keys: []string{entry.Key}})
	}

	choices := make([]AlbumChoice, 0, len(entries))
	for _, label := range labels {
		same := byLabel[label]
		if len(same) == 1 {
			choices = append(choices, same[0])
			continue
		}
		// One name, several albums: by folder.
		byDir := make(map[string]*AlbumChoice)
		var dirs []string
		for _, choice := range same {
			files, err := c.AlbumFiles(choice)
			if err != nil {
				return nil, err
			}
			dir := AlbumDir(files)
			if merged, ok := byDir[dir]; ok {
				merged.Keys = append(merged.Keys, choice.Keys...)
				continue
			}
			copied := choice
			byDir[dir] = &copied
			dirs = append(dirs, dir)
		}
		for _, dir := range dirs {
			choice := *byDir[dir]
			if len(dirs) > 1 {
				choice.Label = fmt.Sprintf("%s [%s]", label, dir)
			}
			choices = append(choices, choice)
		}
	}
	sort.Slice(choices, func(i, j int) bool { return choices[i].Label < choices[j].Label })
	return choices, nil
}

// AlbumFiles lists the album's files, relative to the library folder they
// are in -- as MPD named them relative to its music directory.
func (c *EngineClient) AlbumFiles(album AlbumChoice) ([]string, error) {
	roots, err := c.roots()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, key := range album.Keys {
		entries, err := c.query(map[string]any{
			"kind":      engineKindTrack,
			"album_key": key,
			"fields":    []string{"album"},
		})
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			path, err := decodeRawPath(entry.Key)
			if err != nil {
				return nil, err
			}
			relative, ok := relativeToRoot(path, roots)
			if !ok {
				return nil, fmt.Errorf("%q is in none of the engine's library folders", path)
			}
			files = append(files, relative)
		}
	}
	return files, nil
}

func (c *EngineClient) roots() ([]string, error) {
	var answer struct {
		Roots []struct {
			Path string `json:"path"`
		} `json:"roots"`
	}
	if err := c.call("catalogue.roots", map[string]any{}, &answer); err != nil {
		return nil, err
	}
	roots := make([]string, 0, len(answer.Roots))
	for _, root := range answer.Roots {
		path, err := decodeRawPath(root.Path)
		if err != nil {
			return nil, err
		}
		roots = append(roots, strings.TrimRight(path, "/"))
	}
	// The deepest first, should one folder hold another.
	sort.Slice(roots, func(i, j int) bool { return len(roots[i]) > len(roots[j]) })
	return roots, nil
}

func relativeToRoot(path string, roots []string) (string, bool) {
	for _, root := range roots {
		if strings.HasPrefix(path, root+"/") {
			return strings.TrimPrefix(path, root+"/"), true
		}
	}
	return "", false
}

// Every page of a catalogue.query.
func (c *EngineClient) query(params map[string]any) ([]engineEntry, error) {
	var entries []engineEntry
	for offset := 0; ; {
		params["text"] = ""
		params["offset"] = offset
		params["limit"] = enginePageSize
		var page enginePage
		if err := c.call("catalogue.query", params, &page); err != nil {
			return nil, err
		}
		entries = append(entries, page.Entries...)
		offset += len(page.Entries)
		if !page.More || len(page.Entries) == 0 {
			return entries, nil
		}
	}
}

func (c *EngineClient) call(method string, params map[string]any, result any) error {
	c.nextID++
	id := c.nextID
	request, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	if err := c.conn.SetDeadline(time.Now().Add(engineTimeout)); err != nil {
		return err
	}
	defer c.conn.SetDeadline(time.Time{})
	if _, err := c.writer.Write(append(request, '\n')); err != nil {
		return err
	}
	if err := c.writer.Flush(); err != nil {
		return err
	}
	for {
		line, err := c.reader.ReadBytes('\n')
		if err != nil {
			return err
		}
		var response engineResponse
		if err := json.Unmarshal(line, &response); err != nil {
			return fmt.Errorf("unreadable answer from the engine: %w", err)
		}
		// Events carry no id; answers to others are not ours.
		if response.ID == nil || *response.ID != id {
			continue
		}
		if response.Error != nil {
			return fmt.Errorf("%s: %s", response.Error.Code, response.Error.Message)
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(response.Result, result)
	}
}

// Paths and keys travel base64 encoded: they are bytes, not text.
func decodeRawPath(encoded string) (string, error) {
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("undecodable path from the engine: %w", err)
	}
	return string(decoded), nil
}

func trimYear(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 4 {
		return value[:4]
	}
	return value
}
