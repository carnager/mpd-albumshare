# mpd-albumshare

`mpd-albumshare` is a small Go project for sharing albums from a Melody library through a simple HTTP API.

The intended setup is:

- you have a VPS
- that VPS can reach the restic repository that `music-backup` backs your library up to
- you run `albumshare-api` on the VPS
- you run `albumshare-client` on your desktop or laptop
- the client lets you pick an album from a Melody engine (`melodyd`) and asks the server to prepare a tar archive
- the server restores that album from the backup into a public share directory and returns a download URL

This is split into two programs because the machine that can browse the library is not necessarily the same machine that should host downloadable archives.

Running `albumshare-api` close to the backup repository avoids an extra upload step and makes sharing much faster.

## Components

### `albumshare-api`

`albumshare-api` is the server.

It exposes:

- `POST /api/share_album`

Given an artist, album name, year, and the album's path relative to the music library, it:

1. runs `restic restore` to put the album, as the latest good `music-backup` snapshot holds it, into a local share directory
2. creates a tar archive from that restored album
3. removes the temporary restored directory
4. returns the public download URL for the tar file

The server does not need Melody, nor the library itself. It only needs `restic` and access to the backup repository.

### `albumshare-client`

`albumshare-client` is the interactive picker.

It:

1. connects to a Melody engine (`melodyd`)
2. fetches album artists and albums
3. lets you select an album with `rofi` or `fzf`
4. determines the album directory from the track list, relative to the engine's library folder
5. sends a request to `albumshare-api`
6. prints the returned download URL
7. tries to copy the URL to the clipboard
8. tries to send a desktop notification

The client does not copy files itself. It only talks to the engine and the HTTP API.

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
- which restic repository holds the music backup
- which path inside its snapshots is the root of the library
- where to place generated archives locally
- which public base URL maps to that local share directory

Example:

```sh
export ALBUMSHARE_BIND_ADDR=:6600
export ALBUMSHARE_RESTIC_REPOSITORY=sftp:scorpia:Backup/MEDIA/restic-music
export ALBUMSHARE_RESTIC_LIBRARY=/mnt/nas/Music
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
- the Melody engine: a unix socket path, or `host:port`
- for `host:port`, a file holding the engine's password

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

- `--artist` skips artist selection when it matches an album artist in the library
- `--artist` + `--album` + `--date` skips both selection steps
- `--date` currently matches by year, so `1999-09-14` and `1999` are treated the same
- if the same artist has multiple albums with the same name, `--date` is required to disambiguate
- albums of one name and year in one folder are one choice (the engine may tell them apart, e.g. when a track carries another release's MusicBrainz id); in different folders, each is labelled with its folder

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

- `ALBUMSHARE_ENGINE_ADDR`
  The Melody engine to browse: a unix socket path, or `host:port` over TCP.
  Default: `$XDG_RUNTIME_DIR/melodyd.sock`, the engine Trackknife runs on this computer.

- `ALBUMSHARE_ENGINE_PASSWORD_FILE`
  A file whose first line is the engine's password. Required for `host:port`:
  every TCP connection to an engine authenticates. A unix socket needs none.

- `ALBUMSHARE_ENGINE_PASSWORD`
  The password itself, instead of a file.

### Server

- `ALBUMSHARE_BIND_ADDR`
  Default: `:6600`
  This means "listen on all interfaces on port 6600".

- `ALBUMSHARE_RESTIC_REPOSITORY`
  The repository `music-backup` backs up to. Falls back to `RESTIC_REPOSITORY`.
  Default: `sftp:scorpia:Backup/MEDIA/restic-music`

- `ALBUMSHARE_RESTIC_LIBRARY`
  The library's path as the snapshots hold it, `MUSIC` in `music-backup`'s config.
  The client's album paths are relative to it.
  Default: `/mnt/nas/Music`

- `ALBUMSHARE_RESTIC_SNAPSHOT`
  The snapshot to share from: an ID, or `latest` of those matching host and tag.
  Default: `latest`

- `ALBUMSHARE_RESTIC_HOST`
  Default: `music-library`, the host `music-backup` gives its snapshots. Set empty for any host.

- `ALBUMSHARE_RESTIC_TAG`
  Default: `ok`, so albums come from the last backup made with no audio flagged.
  Set empty to take the latest snapshot whatever its tag, which includes albums added since.

The repository has no password with `music-backup`, so restic runs with
`--insecure-no-password`, unless `RESTIC_PASSWORD`, `RESTIC_PASSWORD_FILE`
or `RESTIC_PASSWORD_COMMAND` is set.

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

- access to a Melody engine (`melodyd`), and its password when reached over TCP
- `rofi` for GUI selection
- `fzf` for terminal selection or fallback
- a clipboard-capable session if clipboard copying should work
- a D-Bus desktop session if notifications should work

### Server

- `restic` 0.17 or newer (for `--insecure-no-password` and `snapshot:path`)
- access to the restic repository; for an `sftp:` repository, restic runs `ssh`, so
  `~/.ssh/config`, keys, agent and `known_hosts` must let it in without a prompt
- write access to the local share directory
- an HTTP server or static file setup that exposes the generated archives from the public base URL

## systemd

A user service is included at:

- `systemd/user/albumshare-api.service`

This is a user unit because restic reaches an `sftp:` repository with the account's SSH config, keys, agent, and `known_hosts`, and keeps its cache in `~/.cache/restic`. It goes without `PrivateTmp=` and `Protect*=`: in a user unit they put the service in a user namespace, where ssh refuses the root-owned `/etc/ssh/ssh_config.d` files as owned by nobody.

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
