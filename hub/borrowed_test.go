package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const browserSet = "browser"

const delegateHeader = "X-Intra-Delegate"
const currentLink = "current"

func flip(deliveries, version string) error {
	tmp := filepath.Join(deliveries, fmt.Sprintf(".%s.%d", currentLink, os.Getpid()))
	_ = os.Remove(tmp)
	if err := os.Symlink(version, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(deliveries, currentLink))
}

const filesList = "files.sha256.gz"

type digests struct {
	Engine  string            `json:"engine"`
	Plugins map[string]string `json:"plugins"`
}

type device struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Digest    string `json:"digest"`
	CreatedMs int64  `json:"createdMs"`
}

type devicesFile struct {
	Devices []device `json:"devices"`
}

const (
	ndjson         = "application/x-ndjson"
	maxMessage     = 16 << 20
	methodNotFound = -32601
	invalidRequest = -32600
	parseError     = -32700
	unavailable    = -32004
	forbidden      = -32003
	internalError  = -32603
)

type envelope struct {
	ID          json.RawMessage `json:"id"`
	Method      string          `json:"method"`
	Params      json.RawMessage `json:"params"`
	Traceparent string          `json:"traceparent"`
}

var errLineTooLong = errors.New("one streamed line is too long")

func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		frag, err := r.ReadSlice('\n')
		line = append(line, frag...)
		if len(line) > maxMessage {
			return nil, errLineTooLong
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		return line, err
	}
}

func topKey(msg []byte) string {
	depth, inString, escaped, key := 0, false, false, -1
	for i, b := range msg {
		switch {
		case inString:
			if escaped {
				escaped = false
			} else if b == '\\' {
				escaped = true
			} else if b == '"' {
				inString = false
				if key >= 0 {
					switch name := string(msg[key:i]); name {
					case "result", "error", "method":
						return name
					}
					key = -1
				}
			}
		case b == '"':
			inString = true
			if depth == 1 && expectsKey(msg[:i]) {
				key = i + 1
			}
		case b == '{' || b == '[':
			depth++
		case b == '}' || b == ']':
			depth--
		}
	}
	return ""
}

func expectsKey(before []byte) bool {
	for i := len(before) - 1; i >= 0; i-- {
		switch before[i] {
		case ' ', '\t', '\n', '\r':
			continue
		case '{', ',':
			return true
		default:
			return false
		}
	}
	return false
}
func loginPath() string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	shell := cmp.Or(os.Getenv("SHELL"), "/bin/zsh")
	pathCmd := exec.CommandContext(ctx, shell, "-l", "-c", `printf %s "$PATH"`)
	pathCmd.WaitDelay = time.Second
	out, err := pathCmd.Output()
	if path := strings.TrimSpace(string(out)); err == nil && path != "" {
		return path
	}
	return os.Getenv("PATH")
}
func toolName(route string) string { return strings.ReplaceAll(route, ".", "_") }

func finalAnswer(body io.Reader) ([]byte, error) {
	reader := bufio.NewReaderSize(body, 64<<10)
	var last []byte
	for {
		line, err := readLine(reader)
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 && topKey(trimmed) != "method" {
			last = slices.Clone(trimmed)
		}
		if err == io.EOF {
			if last == nil {
				return nil, fmt.Errorf("the route answered nothing")
			}
			return last, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

type spanKind uint8

const (
	spanWait spanKind = iota
	spanPermission
	spanHandler
	spanProgram
	spanStorage
	spanCall
	spanEncode
	spanKinds
)

const (
	sampleEvery = 64
	ringSize    = 4096
	shards      = 64
)

const histBuckets = 16 + 8*48

type histogram struct {
	counts [histBuckets]atomic.Uint64
}

type routeStats struct {
	calls, errors, overBudget, bytesIn, bytesOut, maxNanos atomic.Int64
	spanNanos                                              [spanKinds]atomic.Int64
	hist                                                   histogram
}

const invalidParams = -32602

type pluginSet struct {
	cat servedSet

	raw    json.RawMessage
	routes []Route
}
type Route struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Access      string `json:"access"`
	Agents      bool   `json:"agents"`

	Devices bool `json:"devices"`

	HubOnly    bool   `json:"hubOnly"`
	Permission string `json:"permission"`
	BudgetMs   int    `json:"budgetMs"`
	List       bool   `json:"list"`

	Local   bool `json:"local,omitempty"`
	Streams bool `json:"streams"`

	Input  json.RawMessage `json:"input"`
	Output json.RawMessage `json:"output"`
	Set    string          `json:"-"`

	webText bool
	stats   *routeStats
}

type catalogue struct {
	Set          string  `json:"set"`
	Version      string  `json:"version"`
	Description  string  `json:"description"`
	Instructions string  `json:"instructions"`
	WebText      bool    `json:"webText"`
	Routes       []Route `json:"routes"`
}

type Registry struct {
	routes   map[string]*Route
	versions map[string]string

	instructions map[string]string
	catalogues   []json.RawMessage

	sets servedSets

	mu      sync.RWMutex
	plugins map[string]*pluginSet
	byName  map[string]*Route
}

func LoadRegistry(dir string) (*Registry, []string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*", "catalogue.json"))
	if err != nil {
		return nil, nil, err
	}
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("no catalogue.json under %s", dir)
	}
	sort.Strings(files)
	reg := &Registry{routes: map[string]*Route{}, versions: map[string]string{}, instructions: map[string]string{}, sets: servedSets{}}
	var problems []string
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		var cat catalogue
		if err := json.Unmarshal(raw, &cat); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", file, err)
		}
		reg.versions[cat.Set] = cat.Version
		if cat.Instructions != "" {
			reg.instructions[cat.Set] = cat.Instructions
		}
		reg.catalogues = append(reg.catalogues, raw)
		set := servedSet{Version: cat.Version, Streams: map[string]bool{}}
		for i := range cat.Routes {
			route := cat.Routes[i]
			set.Routes = append(set.Routes, route.Name)
			set.Streams[route.Name] = route.Streams
			route.Set = cat.Set
			route.webText = cat.WebText
			route.stats = &routeStats{}
			switch {
			case route.Description == "":
				problems = append(problems, fmt.Sprintf("%s: %s has no description and does not register", cat.Set, route.Name))
			case reg.routes[route.Name] != nil:
				problems = append(problems, fmt.Sprintf("%s: %s is already registered by %s", cat.Set, route.Name, reg.routes[route.Name].Set))
			default:
				reg.routes[route.Name] = &route
			}
		}
		reg.sets[cat.Set] = set
	}
	return reg, problems, nil
}

func (reg *Registry) Contract() servedSets { return reg.sets }

func (reg *Registry) Route(name string) *Route {
	if route := reg.routes[name]; route != nil {
		return route
	}
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	return reg.byName[name]
}

func (reg *Registry) all() []*Route {
	reg.mu.RLock()
	routes := make([]*Route, 0, len(reg.routes)+len(reg.byName))
	for _, route := range reg.byName {
		routes = append(routes, route)
	}
	reg.mu.RUnlock()
	for _, route := range reg.routes {
		routes = append(routes, route)
	}
	sort.Slice(routes, func(i, j int) bool { return routes[i].Name < routes[j].Name })
	return routes
}

const (
	pairCodeLength = 6
	pairCodeTries  = 5
	pairCodeLife   = 5 * time.Minute

	defaultRemoteListen = "0.0.0.0:7443"

	deviceBreathe = 250 * time.Millisecond
)

func fingerprintOf(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

type address struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}
