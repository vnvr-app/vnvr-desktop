// Command vnvr-ai-eval measures line counting on hand-labelled test videos. For each clip in -testdata it
// runs vnvr-ai -file on the video with the clip's line as the filter,
// matches what was counted with the labels (package eval) and prints a
// markdown table: per set and class group, precision, recall and count
// error.
//
//	go build -o /tmp/vnvr-ai ./cmd/vnvr-ai
//	go run ./cmd/vnvr-ai-eval -ai /tmp/vnvr-ai -name "S1, 10 fps" [-args "-model s"] [-keep dir] >> report.md
//
// Videos are not in the repository: scripts/fetch-samples.sh and
// testdata say where they come from. Clips whose video
// is missing are skipped (and named on stderr).
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/eval"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

func main() {
	var (
		testdata = flag.String("testdata", filepath.Join("internal", "ai", "eval", "testdata"), "folder with the clip files")
		samples  = flag.String("samples", filepath.Join("third_party", "samples"), "folder the clips' videos are under")
		ai       = flag.String("ai", "", "vnvr-ai executable (required)")
		fps      = flag.Int("fps", 10, "frames analysed per second")
		args     = flag.String("args", "", "more vnvr-ai flags, space separated (e.g. \"-model s -maxside 960\")")
		filter   = flag.String("filter", "", "JSON merged into every clip's filter (e.g. {\"sensitivity\":\"high\"})")
		name     = flag.String("name", "", "title of the table")
		only     = flag.String("clips", "", "only clips whose name matches this regexp")
		keep     = flag.String("keep", "", "keep each clip's tracks, events and filter in this folder (for scripts/ai-overlay.py)")
		jobs     = flag.Int("j", 2, "clips analysed at once")
		misses   = flag.Bool("misses", false, "list every miss and extra after the table")
		jsonOut  = flag.String("json", "", "also write the results as JSON here")
	)
	flag.Parse()
	if *ai == "" {
		fmt.Fprintln(os.Stderr, "vnvr-ai-eval: -ai is required")
		os.Exit(2)
	}
	clips, err := eval.Load(*testdata)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vnvr-ai-eval:", err)
		os.Exit(2)
	}
	var re *regexp.Regexp
	if *only != "" {
		re = regexp.MustCompile(*only)
	}
	var extra map[string]any
	if *filter != "" {
		if err := json.Unmarshal([]byte(*filter), &extra); err != nil {
			fmt.Fprintln(os.Stderr, "vnvr-ai-eval: -filter:", err)
			os.Exit(2)
		}
	}
	tmp, err := os.MkdirTemp("", "vnvr-ai-eval")
	if err != nil {
		fmt.Fprintln(os.Stderr, "vnvr-ai-eval:", err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmp)
	work := tmp
	if *keep != "" {
		work = *keep
		if err := os.MkdirAll(work, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "vnvr-ai-eval:", err)
			os.Exit(1)
		}
	}

	var todo []eval.Clip
	for _, c := range clips {
		if re != nil && !re.MatchString(c.Name) {
			continue
		}
		if _, err := os.Stat(filepath.Join(*samples, c.Video)); err != nil {
			fmt.Fprintf(os.Stderr, "skip %s: %s missing\n", c.Name, c.Video)
			continue
		}
		todo = append(todo, c)
	}
	results := make([]eval.Result, len(todo))
	errs := make([]error, len(todo))
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(1, *jobs))
	t0 := time.Now()
	for i, c := range todo {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			counted, err := run(context.Background(), *ai, *samples, work, c, *fps, strings.Fields(*args), extra)
			if err != nil {
				errs[i] = fmt.Errorf("%s: %w", c.Name, err)
				return
			}
			results[i] = eval.Score(c, counted)
			fmt.Fprintf(os.Stderr, "%s: %d labels, %d counted\n", c.Name, len(c.Crossings), len(counted))
		}()
	}
	wg.Wait()
	var ok []eval.Result
	for i, err := range errs {
		if err != nil {
			fmt.Fprintln(os.Stderr, "vnvr-ai-eval:", err)
			continue
		}
		ok = append(ok, results[i])
	}
	title := *name
	if title == "" {
		title = strings.TrimSpace(fmt.Sprintf("%d fps %s", *fps, *args))
	}
	fmt.Print(eval.Report(title, ok))
	if *misses {
		for _, r := range ok {
			for _, m := range r.Miss {
				fmt.Printf("- %s thiếu %s %s t=%.1f\n", r.Clip, m.Class, m.Dir, m.T)
			}
			for _, x := range r.Extra {
				fmt.Printf("- %s thừa %s %s t=%.1f\n", r.Clip, x.Class, x.Dir, x.T)
			}
		}
	}
	if *jsonOut != "" {
		b, _ := json.MarshalIndent(ok, "", " ")
		if err := os.WriteFile(*jsonOut, b, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "vnvr-ai-eval:", err)
		}
	}
	fmt.Fprintf(os.Stderr, "%d clips in %s\n", len(ok), time.Since(t0).Round(time.Second))
	if len(ok) < len(todo) {
		os.Exit(1)
	}
}

// run analyses one clip with vnvr-ai and returns its line crossings, in
// seconds from the start of the video.
func run(ctx context.Context, ai, samples, work string, c eval.Clip, fps int, args []string, extra map[string]any) ([]eval.Crossing, error) {
	f := map[string]any{"zones": []zone.Zone{c.Line}}
	for k, v := range extra {
		f[k] = v
	}
	fb, _ := json.Marshal(f)
	filterPath := filepath.Join(work, c.Name+".filter.json")
	if err := os.WriteFile(filterPath, fb, 0o644); err != nil {
		return nil, err
	}
	cmdArgs := append([]string{"-file", filepath.Join(samples, c.Video), "-fps", strconv.Itoa(fps), "-filter", filterPath,
		"-tracks", filepath.Join(work, c.Name+".tracks.jsonl")}, args...)
	cmd := exec.CommandContext(ctx, ai, cmdArgs...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, lastLines(stderr.String(), 3))
	}
	if work != "" {
		_ = os.WriteFile(filepath.Join(work, c.Name+".events.jsonl"), out, 0o644)
	}
	return crossings(out)
}

// crossings reads vnvr-ai's JSON lines. Times are on vnvr-ai's media clock,
// which starts at the first frame; one object may cross the line both ways.
func crossings(out []byte) ([]eval.Crossing, error) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) // as in vnvr-ai's analyseFile
	var res []eval.Crossing
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var m proto.Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			return nil, err
		}
		if m.Type != proto.TypeObject {
			continue
		}
		for _, x := range m.Crossings {
			res = append(res, eval.Crossing{T: x.At.Sub(start).Seconds(), Class: m.Class, Dir: x.Dir})
		}
	}
	return res, sc.Err()
}

func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, " | ")
}
