package main

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type viewedText struct {
	Text      string `json:"text"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
}

// open shows the files in the viewer, the first one in front, and returns the request the sheet follows.
func (h *filesHub) open(srcs ...string) (request struct {
	ID    string           `json:"id"`
	Items []map[string]any `json:"items"`
	Index int              `json:"index"`
}) {
	h.t.Helper()
	items := []map[string]any{}
	for _, src := range srcs {
		items = append(items, map[string]any{"id": src, "name": filepath.Base(src), "src": src, "kind": "text"})
	}
	h.must("viewer.open", args("items", items, "index", 99))
	var kept struct {
		Value json.RawMessage `json:"value"`
	}
	raw := h.must("data.get", args("plugin", "files", "key", "viewer/open"))
	if json.Unmarshal(raw, &kept) != nil || json.Unmarshal(kept.Value, &request) != nil {
		h.t.Fatalf("the open request: %s", raw)
	}
	return request
}

func (h *filesHub) viewed(src string) (text viewedText) {
	h.t.Helper()
	if raw := h.must("viewer.read", args("src", src)); json.Unmarshal(raw, &text) != nil {
		h.t.Fatalf("viewer.read %s: %s", src, raw)
	}
	return text
}

// The viewer shows what the person opened and reads nothing else: its request, a file's text, a
// PDF's pages, and nothing once it closed.
func TestFilesServeTheViewer(t *testing.T) {
	t.Parallel()
	h := startFilesHub(t, nil)
	folder := t.TempDir()
	long := strings.Repeat("a", 1<<20-1) + "é"
	writeTree(t, folder, map[string]string{
		"a b.md": "# Olá\n", "long.txt": long, "exact.txt": long[:1<<20-1] + "z", "bin.dat": "a\x00b", "latin.txt": "caf\xe9",
	})
	at := func(name string) string { return filepath.Join(folder, name) }
	report, err := filepath.Abs("../plugins/viewer/house/stories/fixtures/report.pdf")
	if err != nil {
		t.Fatal(err)
	}

	if code, message := h.mustErr("viewer.open", `{"items":[],"index":0}`); code != -32602 || message != "items: at least one file to show" {
		t.Fatalf("an empty gallery: %d %s", code, message)
	}

	note := "file://" + strings.ReplaceAll(at("a b.md"), " ", "%20")
	first := h.open(note, at("long.txt"), at("exact.txt"), at("bin.dat"), at("latin.txt"), at("gone.txt"), "https://x.invalid/a.pdf", report)
	if first.ID == "" || first.Index != 7 || len(first.Items) != 8 || first.Items[0]["name"] != "a%20b.md" || first.Items[0]["kind"] != "text" {
		t.Fatalf("the request kept: %+v", first)
	}

	if got := h.viewed(note); got != (viewedText{Text: "# Olá\n"}) {
		t.Fatalf("a file:// note: %+v", got)
	}
	if got := h.viewed(at("long.txt")); !got.Truncated || got.Binary || got.Text != long[:1<<20-1] {
		t.Fatalf("a long file: %d bytes, truncated %v, binary %v; want the split character left out", len(got.Text), got.Truncated, got.Binary)
	}
	if got := h.viewed(at("exact.txt")); got.Truncated || len(got.Text) != 1<<20 {
		t.Fatalf("a file of exactly 1 MiB: %d bytes, truncated %v", len(got.Text), got.Truncated)
	}
	for _, name := range []string{"bin.dat", "latin.txt"} {
		if got := h.viewed(at(name)); got != (viewedText{Binary: true}) {
			t.Fatalf("%s: %+v", name, got)
		}
	}
	for _, src := range []string{at("gone.txt"), "https://x.invalid/a.pdf", at("never-opened.md"), ""} {
		if code, message := h.mustErr("viewer.read", args("src", src)); code != -32602 || !strings.HasPrefix(message, "src: ") {
			t.Fatalf("viewer.read %q: %d %s", src, code, message)
		}
	}

	// A page past the end is the last one, and asking again draws nothing new.
	var page struct {
		Path  string `json:"path"`
		Page  int    `json:"page"`
		Pages int    `json:"pages"`
	}
	raw := h.must("viewer.page", args("src", report, "page", 9))
	if json.Unmarshal(raw, &page) != nil || page.Page != 1 || page.Pages != 2 {
		t.Fatalf("viewer.page: %s", raw)
	}
	drawn, err := os.Open(page.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer drawn.Close()
	picture, err := png.Decode(drawn)
	if err != nil {
		t.Fatal(err)
	}
	size := picture.Bounds()
	if max(size.Dx(), size.Dy()) != 2000 {
		t.Fatalf("the page is %v, want its long side at 2000", size)
	}
	inked := false
	for y := size.Min.Y; y < size.Max.Y && !inked; y += 3 {
		for x := size.Min.X; x < size.Max.X; x += 3 {
			if r, g, b, _ := picture.At(x, y).RGBA(); r+g+b < 0x18000 {
				inked = true
				break
			}
		}
	}
	if !inked {
		t.Fatal("the page came out blank")
	}
	if again := string(h.must("viewer.page", args("src", report, "page", 1))); again != string(raw) {
		t.Fatalf("the same page again: %s, first %s", again, raw)
	}
	if code, message := h.mustErr("viewer.page", args("src", note, "page", 0)); code != -32602 || message != "src: not a readable PDF" {
		t.Fatalf("a note as a PDF: %d %s", code, message)
	}

	if second := h.open(at("a b.md")); second.ID == first.ID || second.Index != 0 {
		t.Fatalf("a second request: %+v, first %s", second, first.ID)
	}
	if code, _ := h.mustErr("viewer.read", args("src", at("long.txt"))); code != -32602 {
		t.Fatalf("a file of the request before: code %d", code)
	}
	h.must("data.delete", args("plugin", "files", "key", "viewer/open"))
	if code, _ := h.mustErr("viewer.read", args("src", at("a b.md"))); code != -32602 {
		t.Fatalf("a file of a closed viewer: code %d", code)
	}
}
