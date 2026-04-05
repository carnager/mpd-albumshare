package albumshare

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

const mpdTimeout = 10 * time.Second

type AlbumChoice struct {
	Label     string
	AlbumName string
	Date      string
}

type MPDClient struct {
	conn   net.Conn
	reader *bufio.Reader
	writer *bufio.Writer
}

func DialMPD(addr string) (*MPDClient, error) {
	conn, err := net.DialTimeout("tcp", addr, mpdTimeout)
	if err != nil {
		return nil, err
	}

	client := &MPDClient{
		conn:   conn,
		reader: bufio.NewReader(conn),
		writer: bufio.NewWriter(conn),
	}

	if err := conn.SetDeadline(time.Now().Add(mpdTimeout)); err != nil {
		conn.Close()
		return nil, err
	}

	banner, err := client.reader.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, err
	}
	if !strings.HasPrefix(banner, "OK MPD ") {
		conn.Close()
		return nil, fmt.Errorf("unexpected MPD banner: %q", strings.TrimSpace(banner))
	}

	_ = conn.SetDeadline(time.Time{})
	return client, nil
}

func (c *MPDClient) Close() error {
	return c.conn.Close()
}

func (c *MPDClient) List(tag string) ([]string, error) {
	lines, err := c.runCommand("list " + tag)
	if err != nil {
		return nil, err
	}

	values := make([]string, 0, len(lines))
	seen := make(map[string]struct{})
	for _, line := range lines {
		key, value, ok := splitMPDLine(line)
		if !ok || !strings.EqualFold(key, tag) {
			continue
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}

	sort.Strings(values)
	return values, nil
}

func (c *MPDClient) AlbumsByArtist(artist string) ([]AlbumChoice, error) {
	songs, err := c.find(
		"albumartist", artist,
	)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{})
	choices := make([]AlbumChoice, 0)
	for _, song := range songs {
		date := trimYear(song["date"])
		if date == "" {
			date = "YYYY"
		}
		album := strings.TrimSpace(song["album"])
		if album == "" {
			album = "Unknown Album"
		}
		label := fmt.Sprintf("%s %s", date, album)
		if _, exists := seen[label]; exists {
			continue
		}
		seen[label] = struct{}{}
		choices = append(choices, AlbumChoice{
			Label:     label,
			AlbumName: album,
			Date:      date,
		})
	}

	sort.Slice(choices, func(i, j int) bool {
		return choices[i].Label < choices[j].Label
	})
	return choices, nil
}

func (c *MPDClient) AlbumFiles(artist, album, date string) ([]string, error) {
	songs, err := c.find(
		"albumartist", artist,
		"album", album,
		"date", date,
	)
	if err != nil {
		return nil, err
	}

	files := make([]string, 0, len(songs))
	for _, song := range songs {
		file := strings.TrimSpace(song["file"])
		if !strings.HasSuffix(strings.ToLower(file), ".flac") {
			continue
		}
		files = append(files, file)
	}

	return files, nil
}

func (c *MPDClient) find(filters ...string) ([]map[string]string, error) {
	if len(filters) == 0 || len(filters)%2 != 0 {
		return nil, errors.New("filters must be key/value pairs")
	}

	var builder strings.Builder
	builder.WriteString("find")
	for i := 0; i < len(filters); i += 2 {
		builder.WriteByte(' ')
		builder.WriteString(filters[i])
		builder.WriteByte(' ')
		builder.WriteString(mpdQuote(filters[i+1]))
	}

	lines, err := c.runCommand(builder.String())
	if err != nil {
		return nil, err
	}

	items := make([]map[string]string, 0)
	current := make(map[string]string)
	for _, line := range lines {
		key, value, ok := splitMPDLine(line)
		if !ok {
			continue
		}

		if strings.EqualFold(key, "file") && len(current) > 0 {
			items = append(items, current)
			current = make(map[string]string)
		}
		current[strings.ToLower(key)] = value
	}

	if len(current) > 0 {
		items = append(items, current)
	}

	return items, nil
}

func (c *MPDClient) runCommand(command string) ([]string, error) {
	if err := c.conn.SetDeadline(time.Now().Add(mpdTimeout)); err != nil {
		return nil, err
	}
	defer c.conn.SetDeadline(time.Time{})

	if _, err := c.writer.WriteString(command + "\n"); err != nil {
		return nil, err
	}
	if err := c.writer.Flush(); err != nil {
		return nil, err
	}

	var lines []string
	for {
		line, err := c.reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case line == "OK":
			return lines, nil
		case strings.HasPrefix(line, "ACK "):
			return nil, errors.New(line)
		default:
			lines = append(lines, line)
		}
	}
}

func splitMPDLine(line string) (string, string, bool) {
	parts := strings.SplitN(line, ": ", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func mpdQuote(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + replacer.Replace(value) + `"`
}

func trimYear(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 4 {
		return value[:4]
	}
	return value
}
