package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/afkarxyz/SpotiFLAC/backend"
)

func main() {
	// If no args, launch GUI
	if len(os.Args) <= 1 {
		app := NewApp()
		startGUI(app)
		return
	}

	// CLI mode
	runCLI()
}

func runCLI() {
	// CLI flags
	outputDir := flag.String("o", ".", "Output directory for downloaded files")
	service := flag.String("service", "tidal", "Download service: tidal, qobuz, amazon")
	audioFormat := flag.String("format", "LOSSLESS", "Audio format/quality (LOSSLESS, MP3, etc.)")
	filenameFormat := flag.String("filename", "title-artist", "Filename format: title-artist, artist-title, title, etc.")
	embedLyrics := flag.Bool("lyrics", true, "Embed lyrics into downloaded files")
	embedMaxCover := flag.Bool("max-cover", true, "Embed maximum quality cover art")
	allowFallback := flag.Bool("fallback", true, "Allow service fallback (tidal->amazon->qobuz)")
	useFirstArtist := flag.Bool("first-artist", false, "Use only the first artist name")
	useSingleGenre := flag.Bool("single-genre", false, "Use only one genre tag")
	embedGenre := flag.Bool("genre", false, "Embed genre metadata")
	trackNumber := flag.Bool("track-number", false, "Include track number in filename")
	useAlbumTrackNum := flag.Bool("album-track-number", false, "Use album track numbering")
	separator := flag.String("separator", ", ", "Artist separator (, or ;)")
	concurrency := flag.Int("c", 1, "Max concurrent downloads")
	delay := flag.Float64("delay", 1.0, "Delay between metadata fetches (seconds)")
	jsonOutput := flag.Bool("json", false, "Output results as JSON (for programmatic use)")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "SabFLACer - Download lossless music from any music service URL\n\n")
		fmt.Fprintf(os.Stderr, "Usage: %s [flags] <music-url>\n\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Supported services: Spotify, Tidal, Deezer, Apple Music, Amazon Music, Qobuz, SoundCloud, YouTube Music\n")
		fmt.Fprintf(os.Stderr, "Non-Spotify URLs are automatically resolved to Spotify, then downloaded lossless.\n\n")
		fmt.Fprintf(os.Stderr, "Examples:\n")
		fmt.Fprintf(os.Stderr, "  %s https://open.spotify.com/track/...\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s https://tidal.com/browse/track/...\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s https://www.deezer.com/track/...\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s https://music.apple.com/us/album/...\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s -o /tmp/music -service amazon https://open.spotify.com/album/...\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s -fallback -c 3 https://open.spotify.com/playlist/...\n\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Flags:\n")
		flag.PrintDefaults()
	}

	flag.Parse()

	if flag.NArg() < 1 {
		flag.Usage()
		os.Exit(1)
	}

	inputURL := flag.Arg(0)

	// Validate URL
	parsed, err := url.Parse(inputURL)
	if err != nil || parsed.Host == "" {
		fmt.Fprintf(os.Stderr, "Error: Invalid URL\n")
		os.Exit(1)
	}

	// Supported music service hosts (non-exhaustive, song.link handles the rest)
	supportedHosts := map[string]bool{
		"open.spotify.com":     true,
		"spotify.com":          true,
		"tidal.com":            true,
		"listen.tidal.com":     true,
		"www.deezer.com":       true,
		"deezer.com":           true,
		"deezer.page.link":     true,
		"music.apple.com":      true,
		"music.amazon.com":     true,
		"www.qobuz.com":        true,
		"play.qobuz.com":       true,
		"open.qobuz.com":       true,
		"soundcloud.com":       true,
		"www.soundcloud.com":   true,
		"m.soundcloud.com":     true,
		"on.soundcloud.com":    true,
		"www.youtube.com":      true,
		"youtube.com":          true,
		"youtu.be":             true,
		"music.youtube.com":    true,
	}

	isSpotify := parsed.Host == "open.spotify.com" || parsed.Host == "spotify.com"

	if !supportedHosts[parsed.Host] {
		fmt.Fprintf(os.Stderr, "Error: Unsupported music service URL. Supported: Spotify, Tidal, Deezer, Apple Music, Amazon Music, Qobuz, SoundCloud, YouTube Music\n")
		os.Exit(1)
	}

	// If non-Spotify URL, resolve to Spotify URL via song.link
	spotifyURL := inputURL
	if !isSpotify {
		if !*jsonOutput {
			fmt.Printf("Resolving %s URL to Spotify...\n", parsed.Host)
		}
		slClient := backend.NewSongLinkClient()
		resolved, err := slClient.ResolveToSpotifyURL(inputURL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: Could not resolve to Spotify URL: %v\n", err)
			os.Exit(1)
		}
		spotifyURL = resolved
		if !*jsonOutput {
			fmt.Printf("Resolved to: %s\n\n", spotifyURL)
		}
		// Re-parse the resolved Spotify URL
		parsed, err = url.Parse(spotifyURL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: Invalid resolved Spotify URL: %v\n", err)
			os.Exit(1)
		}
	}

	// Determine URL type from the (now guaranteed Spotify) URL
	pathParts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(pathParts) < 2 {
		fmt.Fprintf(os.Stderr, "Error: Invalid Spotify URL format. Expected /track/ID, /album/ID, or /playlist/ID\n")
		os.Exit(1)
	}
	urlType := pathParts[0]
	// Handle intl- prefixed paths like /intl-us/track/ID
	if strings.HasPrefix(urlType, "intl-") && len(pathParts) >= 3 {
		urlType = pathParts[1]
	}

	if urlType != "track" && urlType != "album" && urlType != "playlist" {
		fmt.Fprintf(os.Stderr, "Error: Unsupported Spotify URL type: %s (expected track, album, or playlist)\n", urlType)
		os.Exit(1)
	}

	// Create output directory
	absOutput, _ := filepath.Abs(*outputDir)
	if err := os.MkdirAll(absOutput, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error: Cannot create output directory: %v\n", err)
		os.Exit(1)
	}

	// Setup context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Fprintf(os.Stderr, "\nInterrupted. Cleaning up...\n")
		cancel()
	}()

	// Initialize app
	app := NewApp()
	app.startup(ctx)
	defer app.shutdown(ctx)

	// Determine fallback services
	services := []string{*service}
	if *allowFallback {
		switch *service {
		case "tidal":
			services = []string{"tidal", "amazon", "qobuz"}
		case "amazon":
			services = []string{"amazon", "tidal", "qobuz"}
		case "qobuz":
			services = []string{"qobuz", "tidal", "amazon"}
		}
	}

	if !*jsonOutput {
		fmt.Printf("SabFLACer\n")
		fmt.Printf("  URL:      %s\n", inputURL)
		if inputURL != spotifyURL {
			fmt.Printf("  Spotify:  %s\n", spotifyURL)
		}
		fmt.Printf("  Type:     %s\n", urlType)
		fmt.Printf("  Output:   %s\n", absOutput)
		fmt.Printf("  Service:  %s", services[0])
		if len(services) > 1 {
			fmt.Printf(" (fallback: %s)", strings.Join(services[1:], " -> "))
		}
		fmt.Printf("\n  Format:   %s\n", *audioFormat)
		fmt.Printf("  Lyrics:   %v\n\n", *embedLyrics)
	}

	// Fetch metadata
	if !*jsonOutput {
		fmt.Printf("Fetching metadata...\n")
	}

	isBatch := urlType == "album" || urlType == "playlist"
	metadataCtx, metadataCancel := context.WithTimeout(ctx, 300*time.Second)
	defer metadataCancel()

	data, err := backend.GetFilteredSpotifyData(
		metadataCtx,
		spotifyURL,
		isBatch,
		time.Duration(*delay*float64(time.Second)),
		*separator,
		nil, // no callback in CLI mode
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error fetching metadata: %v\n", err)
		os.Exit(1)
	}

	// Parse the metadata into download requests
	type trackInfo struct {
		SpotifyID     string
		Name          string
		Artists       string
		AlbumName     string
		AlbumArtist   string
		ReleaseDate   string
		CoverURL      string
		TrackNumber   int
		DiscNumber    int
		TotalTracks   int
		TotalDiscs    int
		Copyright     string
		Publisher     string
		DurationMS    int
		PlaylistName  string
		PlaylistOwner string
		Position      int
	}

	var tracks []trackInfo

	// Marshal to JSON and back to parse generically
	jsonData, err := json.Marshal(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error marshaling metadata: %v\n", err)
		os.Exit(1)
	}

	switch urlType {
	case "track":
		var resp struct {
			Track struct {
				SpotifyID   string `json:"spotify_id"`
				Name        string `json:"name"`
				Artists     string `json:"artists"`
				AlbumName   string `json:"album_name"`
				AlbumArtist string `json:"album_artist"`
				ReleaseDate string `json:"release_date"`
				Images      string `json:"images"`
				TrackNumber int    `json:"track_number"`
				DiscNumber  int    `json:"disc_number"`
				TotalTracks int    `json:"total_tracks"`
				TotalDiscs  int    `json:"total_discs"`
				Copyright   string `json:"copyright"`
				Publisher   string `json:"publisher"`
				DurationMS  int    `json:"duration_ms"`
			} `json:"track"`
		}
		if err := json.Unmarshal(jsonData, &resp); err != nil {
			fmt.Fprintf(os.Stderr, "Error parsing track metadata: %v\n", err)
			os.Exit(1)
		}
		tracks = append(tracks, trackInfo{
			SpotifyID:   resp.Track.SpotifyID,
			Name:        resp.Track.Name,
			Artists:     resp.Track.Artists,
			AlbumName:   resp.Track.AlbumName,
			AlbumArtist: resp.Track.AlbumArtist,
			ReleaseDate: resp.Track.ReleaseDate,
			CoverURL:    resp.Track.Images,
			TrackNumber: resp.Track.TrackNumber,
			DiscNumber:  resp.Track.DiscNumber,
			TotalTracks: resp.Track.TotalTracks,
			TotalDiscs:  resp.Track.TotalDiscs,
			Copyright:   resp.Track.Copyright,
			Publisher:    resp.Track.Publisher,
			DurationMS:  resp.Track.DurationMS,
			Position:    1,
		})

	case "album":
		var resp struct {
			Album struct {
				Name   string `json:"name"`
				Tracks []struct {
					SpotifyID   string `json:"spotify_id"`
					Name        string `json:"name"`
					Artists     string `json:"artists"`
					AlbumName   string `json:"album_name"`
					AlbumArtist string `json:"album_artist"`
					ReleaseDate string `json:"release_date"`
					Images      string `json:"images"`
					TrackNumber int    `json:"track_number"`
					DiscNumber  int    `json:"disc_number"`
					TotalTracks int    `json:"total_tracks"`
					TotalDiscs  int    `json:"total_discs"`
					DurationMS  int    `json:"duration_ms"`
				} `json:"tracks"`
				Copyright string `json:"copyright,omitempty"`
				Publisher string `json:"publisher,omitempty"`
			} `json:"album"`
		}
		if err := json.Unmarshal(jsonData, &resp); err != nil {
			fmt.Fprintf(os.Stderr, "Error parsing album metadata: %v\n", err)
			os.Exit(1)
		}
		for i, t := range resp.Album.Tracks {
			tracks = append(tracks, trackInfo{
				SpotifyID:   t.SpotifyID,
				Name:        t.Name,
				Artists:     t.Artists,
				AlbumName:   t.AlbumName,
				AlbumArtist: t.AlbumArtist,
				ReleaseDate: t.ReleaseDate,
				CoverURL:    t.Images,
				TrackNumber: t.TrackNumber,
				DiscNumber:  t.DiscNumber,
				TotalTracks: t.TotalTracks,
				TotalDiscs:  t.TotalDiscs,
				Copyright:   resp.Album.Copyright,
				Publisher:    resp.Album.Publisher,
				DurationMS:  t.DurationMS,
				Position:    i + 1,
			})
		}

	case "playlist":
		var resp struct {
			Playlist struct {
				Name   string `json:"name"`
				Owner  string `json:"owner"`
				Tracks []struct {
					SpotifyID   string `json:"spotify_id"`
					Name        string `json:"name"`
					Artists     string `json:"artists"`
					AlbumName   string `json:"album_name"`
					AlbumArtist string `json:"album_artist"`
					ReleaseDate string `json:"release_date"`
					Images      string `json:"images"`
					TrackNumber int    `json:"track_number"`
					DiscNumber  int    `json:"disc_number"`
					TotalTracks int    `json:"total_tracks"`
					TotalDiscs  int    `json:"total_discs"`
					DurationMS  int    `json:"duration_ms"`
				} `json:"tracks"`
			} `json:"playlist"`
		}
		if err := json.Unmarshal(jsonData, &resp); err != nil {
			fmt.Fprintf(os.Stderr, "Error parsing playlist metadata: %v\n", err)
			os.Exit(1)
		}
		for i, t := range resp.Playlist.Tracks {
			tracks = append(tracks, trackInfo{
				SpotifyID:     t.SpotifyID,
				Name:          t.Name,
				Artists:       t.Artists,
				AlbumName:     t.AlbumName,
				AlbumArtist:   t.AlbumArtist,
				ReleaseDate:   t.ReleaseDate,
				CoverURL:      t.Images,
				TrackNumber:   t.TrackNumber,
				DiscNumber:    t.DiscNumber,
				TotalTracks:   t.TotalTracks,
				TotalDiscs:    t.TotalDiscs,
				DurationMS:    t.DurationMS,
				PlaylistName:  resp.Playlist.Name,
				PlaylistOwner: resp.Playlist.Owner,
				Position:      i + 1,
			})
		}
	}

	if len(tracks) == 0 {
		fmt.Fprintf(os.Stderr, "Error: No tracks found in the Spotify URL\n")
		os.Exit(1)
	}

	if !*jsonOutput {
		fmt.Printf("Found %d track(s)\n\n", len(tracks))
	}

	// Download tracks
	type downloadResult struct {
		TrackName string `json:"track_name"`
		Artist    string `json:"artist"`
		File      string `json:"file,omitempty"`
		Service   string `json:"service,omitempty"`
		Success   bool   `json:"success"`
		Error     string `json:"error,omitempty"`
		Skipped   bool   `json:"skipped,omitempty"`
	}

	var results []downloadResult
	var resultsMu sync.Mutex

	sem := make(chan struct{}, *concurrency)
	var wg sync.WaitGroup

	for _, track := range tracks {
		select {
		case <-ctx.Done():
			break
		default:
		}

		wg.Add(1)
		sem <- struct{}{}

		go func(t trackInfo) {
			defer wg.Done()
			defer func() { <-sem }()

			select {
			case <-ctx.Done():
				return
			default:
			}

			if !*jsonOutput {
				fmt.Printf("[%d/%d] Downloading: %s - %s\n", t.Position, len(tracks), t.Artists, t.Name)
			}

			var lastErr error
			var result downloadResult
			result.TrackName = t.Name
			result.Artist = t.Artists

			for _, svc := range services {
				select {
				case <-ctx.Done():
					result.Error = "cancelled"
					resultsMu.Lock()
					results = append(results, result)
					resultsMu.Unlock()
					return
				default:
				}

				req := DownloadRequest{
					Service:              svc,
					TrackName:            t.Name,
					ArtistName:           t.Artists,
					AlbumName:            t.AlbumName,
					AlbumArtist:          t.AlbumArtist,
					ReleaseDate:          t.ReleaseDate,
					CoverURL:             t.CoverURL,
					OutputDir:            absOutput,
					AudioFormat:          *audioFormat,
					FilenameFormat:       *filenameFormat,
					TrackNumber:          *trackNumber,
					Position:             t.Position,
					UseAlbumTrackNumber:  *useAlbumTrackNum,
					SpotifyID:            t.SpotifyID,
					EmbedLyrics:          *embedLyrics,
					EmbedMaxQualityCover: *embedMaxCover,
					Duration:             t.DurationMS / 1000,
					SpotifyTrackNumber:   t.TrackNumber,
					SpotifyDiscNumber:    t.DiscNumber,
					SpotifyTotalTracks:   t.TotalTracks,
					SpotifyTotalDiscs:    t.TotalDiscs,
					Copyright:            t.Copyright,
					Publisher:            t.Publisher,
					PlaylistName:         t.PlaylistName,
					PlaylistOwner:        t.PlaylistOwner,
					AllowFallback:        *allowFallback,
					UseFirstArtistOnly:   *useFirstArtist,
					UseSingleGenre:       *useSingleGenre,
					EmbedGenre:           *embedGenre,
					Separator:            *separator,
				}

				resp, err := app.DownloadTrack(req)
				if err == nil && resp.Success {
					result.Success = true
					result.File = resp.File
					result.Service = svc
					if resp.AlreadyExists {
						result.Skipped = true
						if !*jsonOutput {
							fmt.Printf("  [OK] Already exists: %s\n", filepath.Base(resp.File))
						}
					} else {
						if !*jsonOutput {
							fmt.Printf("  [OK] Downloaded via %s: %s\n", svc, filepath.Base(resp.File))
						}
					}
					break
				}

				lastErr = err
				if err != nil {
					if !*jsonOutput {
						fmt.Printf("  [FAIL] %s: %v\n", svc, err)
					}
				} else if resp.Error != "" {
					lastErr = fmt.Errorf("%s", resp.Error)
					if !*jsonOutput {
						fmt.Printf("  [FAIL] %s: %s\n", svc, resp.Error)
					}
				}
			}

			if !result.Success {
				errMsg := "all services failed"
				if lastErr != nil {
					errMsg = lastErr.Error()
				}
				result.Error = errMsg
				if !*jsonOutput {
					fmt.Printf("  [FAILED] %s - %s: %s\n", t.Artists, t.Name, errMsg)
				}
			}

			resultsMu.Lock()
			results = append(results, result)
			resultsMu.Unlock()
		}(track)
	}

	wg.Wait()

	// Summary
	succeeded := 0
	failed := 0
	skipped := 0
	for _, r := range results {
		if r.Success {
			if r.Skipped {
				skipped++
			} else {
				succeeded++
			}
		} else {
			failed++
		}
	}

	if *jsonOutput {
		out := struct {
			Success   int              `json:"success"`
			Failed    int              `json:"failed"`
			Skipped   int              `json:"skipped"`
			Total     int              `json:"total"`
			Results   []downloadResult `json:"results"`
			OutputDir string           `json:"output_dir"`
		}{
			Success:   succeeded,
			Failed:    failed,
			Skipped:   skipped,
			Total:     len(tracks),
			Results:   results,
			OutputDir: absOutput,
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(out)
	} else {
		fmt.Printf("\n--- Summary ---\n")
		fmt.Printf("  Downloaded: %d\n", succeeded)
		fmt.Printf("  Skipped:    %d\n", skipped)
		fmt.Printf("  Failed:     %d\n", failed)
		fmt.Printf("  Total:      %d\n", len(tracks))
		fmt.Printf("  Output:     %s\n", absOutput)
	}

	if failed > 0 {
		os.Exit(1)
	}
}
