# SabFLACer

Headless CLI build of [SpotiFLAC](https://github.com/afkarxyz/SpotiFLAC) for downloading lossless audio from Spotify URLs.

Downloads FLAC from Tidal, Amazon Music, and Qobuz using Spotify track/album/playlist URLs. No API credentials required.

## Features

- Lossless FLAC downloads (16-bit/44.1kHz) from Tidal, Amazon Music, Qobuz
- Automatic service fallback (Tidal > Amazon > Qobuz)
- Embedded cover art (max quality) and synced lyrics
- JSON output mode for programmatic use
- No GUI dependencies -- fully headless, single static binary

## Build

Requires Go 1.26+.

```bash
CGO_ENABLED=0 go build -tags headless -o sabflacer .
```

## Usage

```bash
# Download a track
./sabflacer https://open.spotify.com/track/...

# Download to a specific directory with JSON output
./sabflacer -json -o /tmp/music https://open.spotify.com/track/...

# Album/playlist with concurrency and fallback
./sabflacer -fallback -c 3 -o /tmp/music https://open.spotify.com/album/...
```

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `-o` | `.` | Output directory |
| `-json` | `false` | Output results as JSON |
| `-fallback` | `true` | Allow service fallback (tidal > amazon > qobuz) |
| `-service` | `tidal` | Download service: tidal, qobuz, amazon |
| `-format` | `LOSSLESS` | Audio format/quality |
| `-c` | `1` | Max concurrent downloads |
| `-lyrics` | `true` | Embed lyrics |
| `-max-cover` | `true` | Embed maximum quality cover art |
| `-filename` | `title-artist` | Filename format |
| `-separator` | `, ` | Artist separator |
| `-track-number` | `false` | Include track number in filename |
| `-first-artist` | `false` | Use only the first artist name |
| `-genre` | `false` | Embed genre metadata |
| `-single-genre` | `false` | Use only one genre tag |
| `-delay` | `1` | Delay between metadata fetches (seconds) |

### JSON Output

When using `-json`, the output ends with a JSON object:

```json
{
  "success": 1,
  "failed": 0,
  "skipped": 0,
  "total": 1,
  "results": [
    {
      "track_name": "Shape of You",
      "artist": "Ed Sheeran",
      "file": "/tmp/music/Shape of You - Ed Sheeran.flac",
      "service": "tidal",
      "success": true
    }
  ],
  "output_dir": "/tmp/music"
}
```

## Architecture

This is a fork of [afkarxyz/SpotiFLAC](https://github.com/afkarxyz/SpotiFLAC) (a Wails GUI app) modified for headless CLI operation. The GUI is replaced with a CLI dispatcher using Go build tags:

- `headless` tag: Stubs out Wails GUI and runtime calls
- No `headless` tag: Original Wails GUI (requires frontend dependencies)

Key files:

| File | Build Tag | Purpose |
|------|-----------|---------|
| `main.go` | none | CLI dispatcher -- parses flags, runs downloads |
| `gui.go` | `!headless` | Wails GUI startup wrapper |
| `headless.go` | `headless` | Stub GUI (errors if called) |
| `runtime_wails.go` | `!headless` | Wails runtime function wrappers |
| `runtime_headless.go` | `headless` | No-op runtime stubs |
| `app.go` | none | Core download logic (patched for runtime wrappers) |
| `backend/` | none | Tidal/Amazon/Qobuz/Spotify API clients |

## License

MIT -- see [LICENSE](LICENSE). Original work by [afkarxyz](https://github.com/afkarxyz/SpotiFLAC).
