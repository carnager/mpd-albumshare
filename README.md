# mpd-albumshare

`mpd-albumshare` is a small Go project for sharing albums from an MPD library through a simple HTTP API.

The intended setup is:

- you have a VPS
- that VPS has access to a copy of your MPD `music_directory`
- you run `albumshare-api` on the VPS
- you run `albumshare-client` on your desktop or laptop
- the client lets you pick an album from MPD and asks the server to prepare a tar archive
- the server copies that album into a public share directory and returns a download URL

This is split into two programs because the machine that can browse MPD is not necessarily the same machine that should host downloadable archives.

It is also useful when the music copy lives on a backup server or some other remote box. In that setup, `albumshare-api` can prepare the archive close to the music files, which avoids an extra upload step and makes sharing much faster.

## Components

### `albumshare-api`

`albumshare-api` is the server.

It exposes:

- `POST /api/share_album`

Given an artist, album name, year, and the album's path relative to the music library, it:

1. connects to the remote music tree over SSH/SFTP
2. copies the selected album into a local share directory
3. creates a tar archive from that copied album
4. removes the temporary copied directory
5. returns the public download URL for the tar file

The server does not need MPD. It only needs filesystem access to the music files, via SSH/SFTP.

In practice this often means running it on a VPS or server that already has fast access to a backup copy of the music library.

### `albumshare-client`

`albumshare-client` is the interactive picker.

It:

1. connects to MPD
2. fetches artists and albums
3. lets you select an album with `rofi` or `fzf`
4. determines the album directory from the track list
5. sends a request to `albumshare-api`
6. prints the returned download URL
7. tries to copy the URL to the clipboard
8. tries to send a desktop notification

The client does not copy files itself. It only talks to MPD and the HTTP API.

On first run, if the client config file does not exist yet, the client creates it interactively.

## Build

```sh
go build ./cmd/albumshare-api
go build ./cmd/albumshare-client
```

This produces:

- `./albumshare-api`
- `./albumshare-client`

## Server Setup

Run the server directly:

```sh
./albumshare-api
```

The server is configured through environment variables.

Important server-side values:

- where to bind the HTTP server
- which SSH host contains the music tree
- which path on that host is the root of the music tree
- where to place generated archives locally
- which public base URL maps to that local share directory

Example:

```sh
export ALBUMSHARE_BIND_ADDR=:6600
export ALBUMSHARE_SSH_HOST=music-host
export ALBUMSHARE_SSH_PATH=/srv/music
export ALBUMSHARE_SHARE_FOLDER=albums
export ALBUMSHARE_LOCAL_SHARE_ROOT=/var/lib/albumshare/public
export ALBUMSHARE_PUBLIC_ROOT_URL=https://example.com/downloads

./albumshare-api
```

About `ALBUMSHARE_BIND_ADDR`:

- `:6600` means "listen on port 6600 on all interfaces"
- `127.0.0.1:6600` means "listen only on localhost"
- `0.0.0.0:6600` is the explicit IPv4 form of "all interfaces"

With those values, generated archives end up under:

```text
/var/lib/albumshare/public/albums
```

and are exposed under:

```text
https://example.com/downloads/albums
```

## Client Usage

Run with automatic picker selection:

```sh
./albumshare-client
```

If `~/.config/albumshare/client.env` does not exist yet, the client will ask for:

- API host
- API port
- MPD address

and then write that file for future runs.

Force `fzf`:

```sh
./albumshare-client --fzf
```

Skip the pickers entirely:

```sh
./albumshare-client --artist "Album Artist" --album "Album Name" --date "1999"
```

You can also provide only `--artist` and still pick the album interactively.

Or choose explicitly:

```sh
./albumshare-client --selector rofi
./albumshare-client --selector fzf
./albumshare-client --selector auto
```

Selector behavior:

- `auto`: use `rofi` when `DISPLAY` or `WAYLAND_DISPLAY` is present, otherwise use `fzf`
- `rofi`: force `rofi`
- `fzf`: force `fzf`

In `auto` mode, if `rofi` is selected but not installed, the client falls back to `fzf`.

Argument behavior:

- `--artist` skips artist selection when it matches an MPD album artist
- `--artist` + `--album` + `--date` skips both selection steps
- `--date` currently matches by year, so `1999-09-14` and `1999` are treated the same
- if the same artist has multiple albums with the same name, `--date` is required to disambiguate

## API Example

Example request:

```sh
curl \
  -X POST \
  -H 'Content-Type: application/json' \
  -d '{
    "artist": "Bad Religion",
    "album_name": "Suffer",
    "date": "1988",
    "common_dir": "Bad Religion/1988 Suffer"
  }' \
  http://127.0.0.1:6600/api/share_album
```

Example response:

```json
{
  "status": "success",
  "url": "https://example.com/downloads/albums/bad_religion/bad_religion-suffer-1988.tar"
}
```

## Configuration

### Client

The client stores its persistent config in:

- `~/.config/albumshare/client.env`

Environment variables still override the file.

- `ALBUMSHARE_API_HOST`
  Default: `localhost`

- `ALBUMSHARE_API_PORT`
  Default: `6600`

- `ALBUMSHARE_API_URL`
  Optional full override for the API endpoint. If set, it overrides host and port.

- `ALBUMSHARE_MPD_ADDR`
  Default: `localhost:6600`

### Server

- `ALBUMSHARE_BIND_ADDR`
  Default: `:6600`
  This means "listen on all interfaces on port 6600".

- `ALBUMSHARE_SSH_HOST`
  Default: `music-host`

- `ALBUMSHARE_SSH_PATH`
  Default: `/srv/music`

- `ALBUMSHARE_SHARE_FOLDER`
  Default: `albums`

- `ALBUMSHARE_LOCAL_SHARE_ROOT`
  Default: `/var/lib/albumshare/public`

- `ALBUMSHARE_PUBLIC_ROOT_URL`
  Default: `https://example.com/downloads`

- `ALBUMSHARE_LOCAL_ALBUM_BASE_DIR`
  Optional full override for the local output directory. By default this is built from `ALBUMSHARE_LOCAL_SHARE_ROOT` and `ALBUMSHARE_SHARE_FOLDER`.

- `ALBUMSHARE_PUBLIC_BASE_URL`
  Optional full override for the public base URL. By default this is built from `ALBUMSHARE_PUBLIC_ROOT_URL` and `ALBUMSHARE_SHARE_FOLDER`.

## Runtime Requirements

### Client

- access to the MPD server
- `rofi` for GUI selection
- `fzf` for terminal selection or fallback
- a clipboard-capable session if clipboard copying should work
- a D-Bus desktop session if notifications should work

### Server

- network access to the SSH host that holds the music tree
- SSH credentials that allow access to the music tree
- a usable `~/.ssh/config` / `~/.ssh/known_hosts` setup if you use SSH host aliases
- write access to the local share directory
- an HTTP server or static file setup that exposes the generated archives from the public base URL

## SSH Notes

The server connects to the music tree through SSH/SFTP.

It supports common SSH config fields from `~/.ssh/config`:

- `Host`
- `HostName`
- `User`
- `Port`
- `IdentityFile`

It also uses `SSH_AUTH_SOCK` when an SSH agent is available.

The SSH config parsing is intentionally small and does not aim to cover full OpenSSH config behavior.

## systemd

A user service is included at:

- `systemd/user/albumshare-api.service`

This is a user unit because the server uses the account's SSH config, keys, agent, and `known_hosts`.

Suggested install:

```sh
go build -o ~/.local/bin/albumshare-api ./cmd/albumshare-api
mkdir -p ~/.config/systemd/user ~/.config/albumshare
cp systemd/user/albumshare-api.service ~/.config/systemd/user/
cp systemd/user/albumshare-api.env.example ~/.config/albumshare/albumshare-api.env
systemctl --user daemon-reload
systemctl --user enable --now albumshare-api.service
```

If you want the user service to keep running after logout:

```sh
loginctl enable-linger "$USER"
```

The unit reads configuration from:

```sh
~/.config/albumshare/albumshare-api.env
```

## Development

Format and verify:

```sh
gofmt -w $(rg --files -g '*.go')
go test ./...
```
