package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Frames are judged by their own address. These tests need the real browser: `./dev qa up`, then
// INTRA_FRAMES_HUB=<the app's run/root/hub> go test -run TestFrames . They act as the browser's
// own program does, with `locked`. With INTRA_FRAMES_KEEP=<a folder> each single picture that shows
// the site is kept there.

// frames is a page with a frame, and what reached either.
type frames struct {
	*httptest.Server
	mu   sync.Mutex
	hits []string
}

// The page is green, the site in its frame magenta; both say when a press or a key reaches them.
func servePages(t *testing.T) *frames {
	t.Helper()
	pages := &frames{}
	pages.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hit" {
			pages.mu.Lock()
			pages.hits = append(pages.hits, r.URL.Query().Get("on"))
			pages.mu.Unlock()
			return
		}
		inner, colour, name := r.URL.Query().Get("frame"), "#00c800", "page"
		if r.URL.Path == "/site" {
			colour, name = "#ff00ff", "site"
		}
		body := name + " words"
		if inner != "" {
			// The innermost frame gets the focus.
			focus := ""
			if !strings.Contains(inner, "frame=") {
				focus = "this.focus()"
			}
			body += fmt.Sprintf(`<iframe src=%q onload=%q style="position:absolute;left:100px;top:100px;width:300px;height:200px;border:0;%s"></iframe>`, inner, focus, r.URL.Query().Get("style"))
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!doctype html><title>%s</title><style>@keyframes go { to { left: 500px } } @keyframes glide { to { transform: translateX(400px) } } @keyframes dart { 0%%, 80%% { left: 100px } 81%%, 100%% { left: 500px } }</style><body style="background:%s;margin:0;height:3000px">%s<script>
for (const what of ["mousedown", "keydown", "keypress"]) addEventListener(what, () => fetch("/hit?on=%s"))
addEventListener("keydown", (e) => { if (e.key == "z") document.body.style.background = "#0000c8" })</script>`, name, colour, body, name)
	}))
	t.Cleanup(pages.Close)
	return pages
}

func (f *frames) at(host, path string) string {
	there, _ := url.Parse(f.URL)
	return "http://" + host + ":" + there.Port() + path
}

// reached is who was reached since the last call, once things had time to arrive.
func (f *frames) reached() string {
	time.Sleep(400 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	hits := strings.Join(f.hits, " ")
	f.hits = nil
	return hits
}

type realHub struct{ URL, Token string }

func (h realHub) call(t *testing.T, route string, in map[string]any) map[string]any {
	t.Helper()
	result, refusal := h.ask(t, route, in)
	if refusal != "" {
		t.Fatalf("%s answered %.400s", route, refusal)
	}
	return result
}

func (h realHub) ask(t *testing.T, route string, in map[string]any) (result map[string]any, refusal string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": route, "params": in})
	req, _ := http.NewRequest(http.MethodPost, strings.TrimSuffix(h.URL, "/")+"/rpc", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var told struct {
		Result map[string]any
		Error  *struct{ Message string }
	}
	if err := json.Unmarshal(raw, &told); err != nil {
		t.Fatalf("%s answered %.400s", route, raw)
	}
	if told.Error != nil {
		return nil, told.Error.Message
	}
	return told.Result, ""
}

// takes logs the time one picture of `url` takes. An address opened before gives its tab back, with
// all that was asked of it, so each is timed on an address of its own.
func (h realHub) takes(t *testing.T, url string, locked string) {
	t.Helper()
	opened, _ := h.call(t, "browser.open", map[string]any{"url": url})["tab"].(map[string]any)
	defer h.call(t, "browser.close", map[string]any{"tabs": []any{opened["id"]}})
	ask := map[string]any{"tab": opened["id"], "awake": true, "locked": []string{locked}, "method": "Page.captureScreenshot", "params": map[string]any{"format": "png"}}
	h.call(t, "browser-native.devtools", ask)
	began := time.Now()
	for range 20 {
		h.call(t, "browser-native.devtools", ask)
	}
	t.Logf("a picture with %s locked takes %v", locked, time.Since(began)/20)
}

// colours counts a picture's pixels of the site and of the page.
func colours(pixels image.Image) (site, page int) {
	for y := pixels.Bounds().Min.Y; y < pixels.Bounds().Max.Y; y++ {
		for x := pixels.Bounds().Min.X; x < pixels.Bounds().Max.X; x++ {
			r, g, b, _ := pixels.At(x, y).RGBA()
			switch {
			case r > 0xa000 && g < 0x7000 && b > 0xa000:
				site++
			case r < 0x7000 && g > 0x9000 && b < 0x7000:
				page++
			}
		}
	}
	return site, page
}

func TestFrames(t *testing.T) {
	where := os.Getenv("INTRA_FRAMES_HUB")
	if where == "" {
		t.Skip("needs the real browser: INTRA_FRAMES_HUB")
	}
	raw, err := os.ReadFile(where)
	if err != nil {
		t.Fatal(err)
	}
	var hub realHub
	if err := json.Unmarshal(raw, &hub); err != nil {
		t.Fatal(err)
	}
	// The hub answers a moment before the browser does.
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		_, refusal := hub.ask(t, "browser-native.tabs", map[string]any{})
		if refusal == "" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("no browser to try: %s", refusal)
		}
	}
	pages := servePages(t)
	query := func(frame, style string) string {
		return "/?" + url.Values{"frame": {frame}, "style": {style}}.Encode()
	}
	sameProcess := pages.at("x.alder.localhost", "/site")
	otherProcess := pages.at("localhost", "/site")
	for _, one := range []struct {
		name, page, locked string
		// How the frame may be reached with nothing locked.
		lands bool
	}{
		{"of the page's own process", pages.at("alder.localhost", query(sameProcess, "")), "x.alder.localhost", true},
		{"of another process", pages.at("127.0.0.1", query(otherProcess, "")), "localhost", false},
		{"in a frame", pages.at("alder.localhost", query(pages.at("b.alder.localhost", query(sameProcess, "left:20px;top:20px")), "")), "x.alder.localhost", true},
		{"of another process, in a frame", pages.at("127.0.0.1", query(pages.at("alder.localhost", query(pages.at("birch.localhost", "/site"), "left:20px;top:20px")), "")), "birch.localhost", false},
		{"that moves", pages.at("alder.localhost", query(sameProcess, "animation:go 1s linear infinite alternate")), "x.alder.localhost", true},
		{"that moves by itself", pages.at("127.0.0.1", query(otherProcess, "animation:glide 1s linear infinite alternate")), "localhost", false},
		{"that moves in jumps", pages.at("alder.localhost", query(sameProcess, "animation:go 1s steps(2) infinite")), "x.alder.localhost", true},
		{"that moves away and back at once", pages.at("alder.localhost", query(sameProcess, "animation:dart 0.17s steps(1) infinite")), "x.alder.localhost", true},
	} {
		t.Run("a frame "+one.name, func(t *testing.T) {
			opened, _ := hub.call(t, "browser.open", map[string]any{"url": one.page})["tab"].(map[string]any)
			tab, _ := opened["id"].(string)
			if tab == "" {
				t.Fatal("no tab")
			}
			defer hub.call(t, "browser.close", map[string]any{"tabs": []any{tab}})
			with := func(more map[string]any, locked ...string) map[string]any {
				in := map[string]any{"tab": tab, "awake": true}
				if len(locked) > 0 {
					in["locked"] = locked
				}
				for key, value := range more {
					in[key] = value
				}
				return in
			}
			picture := func(locked ...string) (site, page int) {
				t.Helper()
				told := hub.call(t, "browser-native.devtools", with(map[string]any{"method": "Page.captureScreenshot", "params": map[string]any{"format": "png"}}, locked...))
				result, _ := told["result"].(map[string]any)
				data, _ := result["data"].(string)
				bytesOf, _ := base64.StdEncoding.DecodeString(data)
				pixels, err := png.Decode(bytes.NewReader(bytesOf))
				if err != nil {
					t.Fatalf("no picture: %v", told["error"])
				}
				if covered, _ := result["covered"].(bool); covered != (len(locked) > 0 && locked[0] == one.locked) {
					t.Errorf("covered is %v with %v locked", covered, locked)
				}
				site, page = colours(pixels)
				if folder := os.Getenv("INTRA_FRAMES_KEEP"); folder != "" && site > 0 && len(locked) > 0 && locked[0] == one.locked {
					kept := filepath.Join(folder, fmt.Sprintf("%s-%d.png", strings.ReplaceAll(one.name, " ", "-"), time.Now().UnixMilli()))
					if err := os.WriteFile(kept, bytesOf, 0o600); err != nil {
						t.Fatal(err)
					}
					t.Logf("%d pixels of the site: %s", site, kept)
				}
				return site, page
			}
			// The frame is there and drawn.
			for until := time.Now().Add(10 * time.Second); ; time.Sleep(200 * time.Millisecond) {
				if site, page := picture(); site > 1000 && page > 1000 {
					break
				}
				if time.Now().After(until) {
					t.Fatal("the page was never drawn whole")
				}
			}
			if site, page := picture(one.locked); site > 0 || page < 1000 {
				t.Errorf("the picture shows %d pixels of the locked site and %d of the page", site, page)
			}
			if strings.Contains(one.name, "moves") {
				shows, whole := 0, 0
				for range 20 {
					site, page := picture(one.locked)
					if site > 0 {
						shows++
					}
					if page > 1000 {
						whole++
					}
				}
				if shows > 0 || whole < 10 {
					t.Errorf("of 20 pictures %d show the locked site and %d the page around it", shows, whole)
				}
			}
			if site, _ := picture("other.test"); site < 1000 {
				t.Error("a frame nobody locked is covered")
			}

			if one.name == "of the page's own process" {
				for _, locked := range []string{one.locked, "other.test"} {
					hub.takes(t, one.page+"&timed="+locked, locked)
				}
			}

			// A count would tell what the frame says, one guess after another.
			find := func(text string, locked ...string) (map[string]any, string) {
				t.Helper()
				defer hub.call(t, "browser-native.find", with(map[string]any{"stop": true}))
				return hub.ask(t, "browser-native.find", with(map[string]any{"text": text}, locked...))
			}
			for _, text := range []string{"site words", "page words", "nowhere"} {
				if told, refusal := find(text, one.locked); !strings.Contains(refusal, "locked from agents") {
					t.Errorf("a search for %q was not refused: %v %s", text, told, refusal)
				}
			}
			if told, refusal := find("site words", "other.test"); refusal != "" || told["total"] != 1.0 {
				t.Errorf("a frame nobody locked is not searched: %v %s", told, refusal)
			}
			if told, refusal := find("site words"); refusal != "" || told["total"] != 1.0 {
				t.Errorf("the person's own search: %v %s", told, refusal)
			}

			movie := filepath.Join(t.TempDir(), "movie.mp4")
			hub.call(t, "browser-native.record-page", with(map[string]any{"action": "start", "path": movie}, one.locked))
			hub.call(t, "browser-native.act", with(map[string]any{"kind": "scroll", "dy": 40}, one.locked))
			time.Sleep(1500 * time.Millisecond)
			hub.call(t, "browser-native.act", with(map[string]any{"kind": "scroll", "dy": -40}, one.locked))
			time.Sleep(500 * time.Millisecond)
			hub.call(t, "browser-native.record-page", with(map[string]any{"action": "stop"}))
			stills := t.TempDir()
			if said, err := exec.Command("ffmpeg", "-v", "error", "-i", movie, "-vf", "fps=15", filepath.Join(stills, "%04d.png")).CombinedOutput(); err != nil {
				t.Fatalf("ffmpeg: %v %s", err, said)
			}
			taken, _ := filepath.Glob(filepath.Join(stills, "*.png"))
			if len(taken) == 0 {
				t.Error("the recording is empty")
			}
			shows, whole := 0, 0
			for _, still := range taken {
				file, _ := os.Open(still)
				pixels, err := png.Decode(file)
				_ = file.Close()
				if err != nil {
					t.Fatal(err)
				}
				site, page := colours(pixels)
				if site > 0 {
					shows++
				}
				if page > 1000 {
					whole++
				}
			}
			if shows > 0 {
				t.Errorf("%d of the recording's %d pictures show the locked site", shows, len(taken))
			}

			if whole*2 < len(taken) {
				t.Errorf("only %d of the recording's %d pictures show the page around it", whole, len(taken))
			}

			click := map[string]any{"kind": "click", "x": 250, "y": 200}
			pages.reached()
			refused := func(what string, act map[string]any) {
				t.Helper()
				told := hub.call(t, "browser-native.act", with(act, one.locked))
				if problem, _ := told["problem"].(string); !strings.Contains(problem, "locked from agents") {
					t.Errorf("%s was not refused: %v", what, told)
				}
				if hits := pages.reached(); strings.Contains(hits, "site") {
					t.Errorf("%s reached the locked site: %s", what, hits)
				}
			}
			// The page gave its frame the focus.
			refused("typing", map[string]any{"kind": "type", "text": "ab"})
			refused("a key", map[string]any{"kind": "key", "key": "a"})
			refused("paste", map[string]any{"kind": "key", "key": "v", "modifiers": []string{"Meta"}})
			if !strings.Contains(one.name, "moves") {
				refused("a click", click)
				refused("a hover", map[string]any{"kind": "hover", "x": 250, "y": 200})
				if one.lands {
					hub.call(t, "browser-native.act", with(click, "other.test"))
					if hits := pages.reached(); !strings.Contains(hits, "site") {
						t.Errorf("a frame nobody locked cannot be clicked: %q", hits)
					}
				}
			}
			// The page around it is worked as before.
			if told := hub.call(t, "browser-native.act", with(map[string]any{"kind": "click", "x": 30, "y": 400}, one.locked)); told["done"] != true {
				t.Errorf("the page itself was refused: %v", told)
			}
			if hits := pages.reached(); hits != "page" {
				t.Errorf("the page itself was not clicked: %q", hits)
			}
			hub.call(t, "browser-native.act", with(map[string]any{"kind": "type", "text": "a"}, one.locked))
			if hits := pages.reached(); hits != "page" {
				t.Errorf("the page itself got no key: %q", hits)
			}
			// The page turns blue, though not a frame between it and the site: a picture asked for next has
			// what came of the key.
			_, before := picture(one.locked)
			hub.call(t, "browser-native.act", with(map[string]any{"kind": "key", "key": "z"}, one.locked))
			if _, page := picture(one.locked); page > before/2 {
				time.Sleep(time.Second)
				if _, page := picture(one.locked); page > before/2 {
					t.Error("the key did nothing")
				}
				t.Errorf("a picture right after a key is from before it: %d pixels of the page as it was", page)
			}
		})
	}
}
