// album-splitter cuts one long full-album file into one audio file
// per song. Track boundaries come either from a timestamps file the
// user supplies, or from the silence gaps between songs, found with
// ffmpeg's silencedetect filter.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// track is one song: where it starts in the album, and its title.
type track struct {
	title string
	start float64 // seconds from the start of the input
}

// silence is one quiet stretch reported by silencedetect.
type silence struct {
	start    float64
	end      float64
	duration float64
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	input := flag.String("input", "", "album file to split (audio or video; only its audio is used)")
	songsPath := flag.String("songs", "", "text file with one song title per line, in album order")
	timestampsPath := flag.String("timestamps", "", "text file with manual track starts, one per line, like \"04:32 TAK SANGGUP LAGI\"")
	outputDir := flag.String("output-dir", "out", "folder the track files are written to")
	artist := flag.String("artist", "", "artist name written into each file's metadata")
	format := flag.String("format", "mp3", "output format: mp3 or m4a")
	silenceDB := flag.Float64("silence-db", -30, "silence threshold in dB for detecting gaps between songs")
	minGap := flag.Float64("min-gap", 1.0, "shortest silence, in seconds, that counts as a gap between songs")
	overwrite := flag.Bool("overwrite", false, "overwrite track files that already exist")
	flag.Parse()

	if *input == "" {
		return fmt.Errorf("--input is required")
	}
	if *songsPath == "" && *timestampsPath == "" {
		return fmt.Errorf("give --songs, --timestamps, or both")
	}
	if *format != "mp3" && *format != "m4a" {
		return fmt.Errorf("invalid --format %q: use mp3 or m4a", *format)
	}
	if *silenceDB > 0 || *silenceDB < -80 {
		return fmt.Errorf("invalid --silence-db %.0f: use a value between -80 and 0", *silenceDB)
	}
	if *minGap <= 0 || *minGap > 30 {
		return fmt.Errorf("invalid --min-gap %.2f: use a value above 0 and at most 30", *minGap)
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("%s was not found on PATH; install FFmpeg first", tool)
		}
	}
	if _, err := os.Stat(*input); err != nil {
		return fmt.Errorf("input file not found: %s", *input)
	}
	total, err := probeDuration(*input)
	if err != nil {
		return err
	}

	// Work out the track list: titles, and where each track starts.
	var tracks []track
	if *timestampsPath != "" {
		tracks, err = readTimestamps(*timestampsPath)
		if err != nil {
			return err
		}
	}
	if *songsPath != "" {
		titles, err := readSongs(*songsPath)
		if err != nil {
			return err
		}
		if len(tracks) > 0 {
			if len(titles) != len(tracks) {
				return fmt.Errorf("--songs lists %d songs but --timestamps lists %d tracks; the counts must match", len(titles), len(tracks))
			}
			for i := range tracks {
				tracks[i].title = titles[i]
			}
		} else {
			for _, title := range titles {
				tracks = append(tracks, track{title: title})
			}
			starts, err := detectStarts(*input, total, len(tracks), *silenceDB, *minGap)
			if err != nil {
				return err
			}
			for i := range tracks {
				tracks[i].start = starts[i]
			}
		}
	}
	if len(tracks) == 0 {
		return fmt.Errorf("no tracks to split")
	}
	for i, t := range tracks {
		if t.start < 0 || t.start >= total {
			return fmt.Errorf("track %d (%s) starts at %s, outside the input length %s", i+1, t.title, formatTime(t.start), formatTime(total))
		}
		if i > 0 && t.start <= tracks[i-1].start {
			return fmt.Errorf("track starts must increase: track %d (%s) does not start after track %d", i+1, t.title, i)
		}
	}

	// Name every output up front, and refuse to clobber anything
	// before a single file is written.
	paths := make([]string, len(tracks))
	for i, t := range tracks {
		name := fmt.Sprintf("%02d - %s.%s", i+1, sanitise(t.title), *format)
		paths[i] = filepath.Join(*outputDir, name)
		if _, err := os.Stat(paths[i]); err == nil && !*overwrite {
			return fmt.Errorf("output file already exists: %s (use --overwrite to replace it)", paths[i])
		}
	}
	if err := os.MkdirAll(*outputDir, 0o755); err != nil {
		return fmt.Errorf("could not create output folder %s: %w", *outputDir, err)
	}

	fmt.Printf("Input: %s (%s, %d tracks)\n", *input, formatTime(total), len(tracks))
	for i, t := range tracks {
		fmt.Printf("  %02d  %s  %s\n", i+1, formatTime(t.start), t.title)
	}

	type result struct {
		track    track
		duration float64
		size     int64
	}
	results := make([]result, 0, len(tracks))
	for i, t := range tracks {
		end := total
		if i+1 < len(tracks) {
			end = tracks[i+1].start
		}
		want := end - t.start
		if err := encodeTrack(*input, paths[i], t, i+1, len(tracks), want, *artist, *format); err != nil {
			return err
		}
		got, err := probeDuration(paths[i])
		if err != nil {
			return err
		}
		if math.Abs(got-want) > 1.0 {
			return fmt.Errorf("track %d (%s) came out %.1fs long, expected %.1fs", i+1, t.title, got, want)
		}
		info, err := os.Stat(paths[i])
		if err != nil {
			return err
		}
		results = append(results, result{track: t, duration: got, size: info.Size()})
	}

	fmt.Printf("\n%-4s %-8s %-8s %-9s %s\n", "#", "Start", "Length", "Size", "Title")
	for i, r := range results {
		fmt.Printf("%-4d %-8s %-8s %-9s %s\n", i+1, formatTime(r.track.start), formatTime(r.duration), formatSize(r.size), r.track.title)
	}
	fmt.Printf("\nWrote %d tracks to %s\n", len(results), *outputDir)
	return nil
}

// readSongs reads one title per line, ignoring blank lines and any
// leading numbering such as "1. " or "01 - ".
func readSongs(path string) ([]string, error) {
	lines, err := readLines(path)
	if err != nil {
		return nil, fmt.Errorf("could not read songs file: %w", err)
	}
	var titles []string
	for _, line := range lines {
		if title := stripNumbering(line); title != "" {
			titles = append(titles, title)
		}
	}
	if len(titles) == 0 {
		return nil, fmt.Errorf("songs file %s is empty", path)
	}
	return titles, nil
}

var timestampLine = regexp.MustCompile(`^(\d+(?::\d{1,2}){1,2})\s+(.+)$`)

// readTimestamps reads manual track starts, one per line, in the
// shape a YouTube description uses: "00:00 DAHLIA".
func readTimestamps(path string) ([]track, error) {
	lines, err := readLines(path)
	if err != nil {
		return nil, fmt.Errorf("could not read timestamps file: %w", err)
	}
	var tracks []track
	for n, line := range lines {
		if line == "" {
			continue
		}
		m := timestampLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("timestamps file %s, line %d: expected a start time and a title, like \"04:32 TAK SANGGUP LAGI\", got %q", path, n+1, line)
		}
		start, err := parseTime(m[1])
		if err != nil {
			return nil, fmt.Errorf("timestamps file %s, line %d: %v", path, n+1, err)
		}
		title := stripNumbering(strings.TrimSpace(m[2]))
		if title == "" {
			return nil, fmt.Errorf("timestamps file %s, line %d: missing song title", path, n+1)
		}
		tracks = append(tracks, track{title: title, start: start})
	}
	if len(tracks) == 0 {
		return nil, fmt.Errorf("timestamps file %s is empty", path)
	}
	return tracks, nil
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, strings.TrimSpace(scanner.Text()))
	}
	return lines, scanner.Err()
}

var numbering = regexp.MustCompile(`^\d{1,3}(?:[.)]\s+|\s+-\s+)`)

func stripNumbering(s string) string {
	return strings.TrimSpace(numbering.ReplaceAllString(strings.TrimSpace(s), ""))
}

// parseTime accepts "mm:ss" and "h:mm:ss".
func parseTime(s string) (float64, error) {
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("invalid time %q: use mm:ss or h:mm:ss", s)
	}
	var total float64
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid time %q: use mm:ss or h:mm:ss", s)
		}
		if i > 0 && n >= 60 {
			return 0, fmt.Errorf("invalid time %q: minutes and seconds must be under 60", s)
		}
		total = total*60 + float64(n)
	}
	return total, nil
}

// detectStarts finds the start of every track from the silence gaps
// between songs. The first track starts at 0:00; each later track
// starts where a gap ends and the music comes back.
//
// A compilation can contain more quiet stretches than it has songs
// (a soft intro, a breakdown), so when there are more candidate
// gaps than splits needed, the longest gaps win: the pause between
// two songs is normally the longest quiet stretch around it. When
// there are fewer gaps than splits, that is reported as an error
// rather than guessed at, because a wrong split is worse than none.
func detectStarts(input string, total float64, count int, silenceDB, minGap float64) ([]float64, error) {
	starts := make([]float64, count)
	if count == 1 {
		return starts, nil
	}
	gaps, err := detectSilences(input, silenceDB, minGap)
	if err != nil {
		return nil, err
	}
	// Drop the silence before the first song and after the last one:
	// neither is a boundary between tracks.
	var candidates []silence
	for _, g := range gaps {
		if g.start < 1.0 || g.end > total-1.0 {
			continue
		}
		candidates = append(candidates, g)
	}
	need := count - 1
	if len(candidates) < need {
		return nil, fmt.Errorf("found only %d silence gaps between songs, but %d songs need %d splits; try a higher --silence-db (for example -25), a shorter --min-gap, or supply --timestamps with the track starts", len(candidates), count, need)
	}
	if len(candidates) > need {
		byLength := make([]silence, len(candidates))
		copy(byLength, candidates)
		sort.Slice(byLength, func(i, j int) bool {
			if byLength[i].duration != byLength[j].duration {
				return byLength[i].duration > byLength[j].duration
			}
			return byLength[i].start < byLength[j].start
		})
		candidates = byLength[:need]
		sort.Slice(candidates, func(i, j int) bool { return candidates[i].start < candidates[j].start })
	}
	for i, g := range candidates {
		starts[i+1] = g.end
	}
	return starts, nil
}

var (
	silenceStart = regexp.MustCompile(`silence_start:\s*([0-9.]+)`)
	silenceEnd   = regexp.MustCompile(`silence_end:\s*([0-9.]+)\s*\|\s*silence_duration:\s*([0-9.]+)`)
)

func detectSilences(input string, silenceDB, minGap float64) ([]silence, error) {
	filter := fmt.Sprintf("silencedetect=noise=%.0fdB:d=%.2f", silenceDB, minGap)
	cmd := exec.Command("ffmpeg", "-hide_banner", "-nostats", "-i", input,
		"-vn", "-af", filter, "-f", "null", "-")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("silence detection failed: %s", lastLine(string(out)))
	}
	var gaps []silence
	var pending *silence
	for _, line := range strings.Split(string(out), "\n") {
		if m := silenceStart.FindStringSubmatch(line); m != nil {
			start, _ := strconv.ParseFloat(m[1], 64)
			pending = &silence{start: start}
		}
		if m := silenceEnd.FindStringSubmatch(line); m != nil && pending != nil {
			pending.end, _ = strconv.ParseFloat(m[1], 64)
			pending.duration, _ = strconv.ParseFloat(m[2], 64)
			gaps = append(gaps, *pending)
			pending = nil
		}
	}
	return gaps, nil
}

// encodeTrack writes one track, re-encoding the audio so the cut
// lands exactly on the requested start instead of the nearest
// keyframe or audio frame boundary a stream copy would settle for.
func encodeTrack(input, output string, t track, number, totalTracks int, duration float64, artist, format string) error {
	args := []string{"-hide_banner", "-nostats", "-y",
		"-ss", strconv.FormatFloat(t.start, 'f', 3, 64),
		"-i", input,
		"-t", strconv.FormatFloat(duration, 'f', 3, 64),
		"-vn", "-map", "0:a:0",
	}
	if format == "m4a" {
		args = append(args, "-codec:a", "aac", "-b:a", "192k")
	} else {
		args = append(args, "-codec:a", "libmp3lame", "-b:a", "192k", "-id3v2_version", "3")
	}
	args = append(args,
		"-metadata", "title="+t.title,
		"-metadata", fmt.Sprintf("track=%d/%d", number, totalTracks),
	)
	if artist != "" {
		args = append(args, "-metadata", "artist="+artist)
	}
	args = append(args, output)
	cmd := exec.Command("ffmpeg", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("could not write track %d (%s): %s", number, t.title, lastLine(string(out)))
	}
	return nil
}

func probeDuration(path string) (float64, error) {
	cmd := exec.Command("ffprobe", "-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", path)
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("could not read %s with ffprobe", path)
	}
	duration, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("could not read the duration of %s", path)
	}
	return duration, nil
}

// sanitise makes a title safe to use as a file name while keeping
// it recognisable: only characters filesystems reject are replaced.
func sanitise(title string) string {
	replacer := strings.NewReplacer(
		"/", "-", `\`, "-", ":", "-", "*", "", "?", "",
		`"`, "'", "<", "", ">", "", "|", "-",
	)
	name := replacer.Replace(title)
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, " .")
	if name == "" {
		name = "untitled"
	}
	return name
}

// formatTime renders seconds the way a player shows them: "04:32",
// or "1:04:01" once the album passes an hour.
func formatTime(seconds float64) string {
	total := int(math.Round(seconds))
	if total >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", total/3600, (total%3600)/60, total%60)
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

func formatSize(bytes int64) string {
	if bytes >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
	}
	return fmt.Sprintf("%.0f KB", float64(bytes)/1024)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) == 0 {
		return "ffmpeg failed"
	}
	return strings.TrimSpace(lines[len(lines)-1])
}
