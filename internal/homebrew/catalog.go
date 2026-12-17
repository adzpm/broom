package homebrew

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
)

// What Homebrew keeps of the casks it could install. Homebrew fetches
// the data of the official casks from its API and keeps it in its
// cache; a cask of another tap is defined by a file in the clone of the
// tap. broom reads both as they are on disk: it does not fetch them
// again, so an answer is only as fresh as Homebrew's last update.
const (
	// cacheVar names Homebrew's cache when it is somewhere else.
	cacheVar = "HOMEBREW_CACHE"
	// envFile is where Homebrew reads settings of its own (brew.env).
	envFile = "brew.env"
	// maxEnvFile bounds how much of a brew.env is read.
	maxEnvFile = 64 << 10
	// maxAPIFile bounds the whole cask data read in one piece: the
	// official casks take about 17 MB today.
	maxAPIFile = 96 << 20
	// maxIndex bounds the index Homebrew keeps next to the data.
	maxIndex = 16 << 20
	// maxCaskEntry bounds the data of one cask read through the index.
	maxCaskEntry = 1 << 20
	// maxHeader bounds the line in front of the data in a .payload file.
	maxHeader = 64 << 10
	// maxTapFile bounds the definition of one cask in a tap.
	maxTapFile = 1 << 20
	// maxVersion bounds the length of a version taken from a file.
	maxVersion = 128
)

// ErrNoData is why nothing could be told: Homebrew has no cask data on
// this Mac, or none broom can read.
var ErrNoData = errors.New("no cask data of Homebrew could be read")

// Offer is what Homebrew would install of a cask today, as far as its
// data on disk says.
type Offer struct {
	// Version is the version of the cask's definition: "1.32.0",
	// "3.9.0,573639681", or "latest".
	Version string
	// AutoUpdates is set when the cask says its application updates
	// itself: brew upgrade then leaves it alone unless asked with
	// --greedy.
	AutoUpdates bool
	// File is where the definition was read.
	File string
	// Updated is when Homebrew last fetched that data.
	Updated time.Time
	// FromTap is set when the definition comes from the clone of a tap
	// rather than from the API data.
	FromTap bool
}

// Catalog is the cask data of the Homebrew on this Mac.
type Catalog struct {
	// API is the file of the API data that was read; Updated is when
	// Homebrew fetched it. Both are empty when there is none.
	API     string
	Updated time.Time
	// Problem says, in English, why the API data could not be read, when
	// there is some and it could not.
	Problem string

	offers map[string]Offer
}

// apiCask is what broom reads of a cask in the API data.
type apiCask struct {
	Token       string `json:"token"`
	Version     string `json:"version"`
	AutoUpdates bool   `json:"auto_updates"`
}

// ReadCatalog reads the API data for the casks named. It reads only
// those (through the index Homebrew keeps next to the data, where there
// is one) and never fetches anything.
func ReadCatalog(e env.Env, tokens []string) *Catalog {
	c := &Catalog{offers: make(map[string]Offer)}

	files := apiFiles(CacheDir(e))
	if len(files) == 0 {
		return c
	}

	var problems []error

	for _, file := range files {
		casks, err := readAPI(file.path, tokens)
		if err != nil {
			problems = append(problems, err)

			continue
		}

		c.API, c.Updated = file.path, file.mtime

		for _, k := range casks {
			c.offers[k.Token] = Offer{
				Version: clip(k.Version), AutoUpdates: k.AutoUpdates, File: file.path, Updated: file.mtime,
			}
		}

		return c
	}

	if len(problems) > 0 {
		c.Problem = "Homebrew's cask data could not be read"
	}

	return c
}

// Offer is what Homebrew would install of an installed cask: from the
// API data for a cask that came from there or from the official tap,
// from the clone of its tap for any other.
func (c *Catalog) Offer(e env.Env, r *Record) (Offer, bool) {
	official := r.FromAPI || r.Tap == "" || r.Tap == "homebrew/cask"

	if official {
		if o, ok := c.offers[r.Token]; ok {
			return o, true
		}
	}

	return tapOffer(e, r)
}

// CacheDir is Homebrew's cache: HOMEBREW_CACHE as Homebrew takes it
// (from brew.env, and on the real machine from the environment, which
// wins), or ~/Library/Caches/Homebrew.
func CacheDir(e env.Env) string {
	dir := e.HomePath("Library", "Caches", "Homebrew")

	files := []string{e.SysPath("etc", "homebrew", envFile)}
	for _, prefix := range Prefixes(e) {
		files = append(files, filepath.Join(prefix, "etc", "homebrew", envFile))
	}

	files = append(files, e.HomePath(".homebrew", envFile))

	onMachine := !e.Sandboxed && e.Root == "/"
	if xdg := os.Getenv("XDG_CONFIG_HOME"); onMachine && filepath.IsAbs(xdg) {
		files = append(files, filepath.Join(filepath.Clean(xdg), "homebrew", envFile))
	}

	for _, file := range files {
		if v, ok := envValue(file, cacheVar); ok {
			if p, ok := homebrewPath(e, v); ok {
				dir = p
			}
		}
	}

	if v := os.Getenv(cacheVar); onMachine && v != "" {
		if p, ok := homebrewPath(e, v); ok {
			dir = p
		}
	}

	return dir
}

// homebrewPath takes a path from Homebrew's settings: absolute, or
// below the home folder with a tilde.
func homebrewPath(e env.Env, v string) (string, bool) {
	if strings.HasPrefix(v, "~/") || filepath.IsAbs(v) {
		return RealPath(e, v), true
	}

	return "", false
}

// envValue reads one setting of a brew.env: lines of NAME=value, the
// value as it stands or in quotes, and # for a comment.
func envValue(file, name string) (string, bool) {
	data, err := plist.ReadRegular(file, maxEnvFile)
	if err != nil {
		return "", false
	}

	var (
		value string
		found bool
	)

	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))

		key, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != name {
			continue
		}

		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}

		value, found = v, true
	}

	return value, found
}

// apiFile is a file of cask data and when Homebrew wrote it.
type apiFile struct {
	path  string
	mtime time.Time
}

// apiFiles lists the files of API data in Homebrew's cache, newest
// first: the packages of Homebrew 7, the internal cask data of the
// versions before, and the public cask data of older ones.
func apiFiles(cache string) []apiFile {
	api := filepath.Join(cache, "api")

	var files []apiFile

	for _, pattern := range []string{
		filepath.Join(globEscape(api), "internal", "packages.*.jws.json"),
		filepath.Join(globEscape(api), "internal", "cask.*.jws.json"),
		filepath.Join(globEscape(api), "cask.jws.json"),
	} {
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			if st, err := os.Lstat(m); err == nil && st.Mode().IsRegular() {
				files = append(files, apiFile{path: m, mtime: st.ModTime()})
			}
		}
	}

	slices.SortStableFunc(files, func(a, b apiFile) int { return b.mtime.Compare(a.mtime) })

	return files
}

var globMeta = regexp.MustCompile(`[\\*?\[\]]`)

func globEscape(name string) string { return globMeta.ReplaceAllString(name, `\$0`) }

// readAPI reads the casks named from one file of API data: through its
// index when Homebrew keeps one that matches the file, in one piece
// otherwise.
func readAPI(path string, tokens []string) ([]apiCask, error) {
	if casks, ok := readIndexed(path, tokens); ok {
		return casks, nil
	}

	data, err := plist.ReadRegular(path, maxAPIFile)
	if err != nil {
		return nil, err
	}

	var signed struct {
		Payload string `json:"payload"`
	}

	if err := json.Unmarshal(data, &signed); err != nil || signed.Payload == "" {
		return nil, ErrNoData
	}

	return casksOf([]byte(signed.Payload), tokens)
}

// casksOf takes the casks named out of the payload of the API data:
// a list of casks (the public data), or an object whose "casks" is a
// list or a table by token (the internal data).
func casksOf(payload []byte, tokens []string) ([]apiCask, error) {
	payload = bytes.TrimSpace(payload)

	if len(payload) > 0 && payload[0] == '{' {
		var whole struct {
			Casks json.RawMessage `json:"casks"`
		}

		if json.Unmarshal(payload, &whole) != nil || len(whole.Casks) == 0 {
			return nil, ErrNoData
		}

		payload = bytes.TrimSpace(whole.Casks)
		if len(payload) > 0 && payload[0] == '{' {
			return casksOfTable(payload, tokens)
		}
	}

	return casksOfList(payload, tokens)
}

// casksOfTable reads the casks named from a table by token.
func casksOfTable(table []byte, tokens []string) ([]apiCask, error) {
	var byToken map[string]json.RawMessage
	if json.Unmarshal(table, &byToken) != nil {
		return nil, ErrNoData
	}

	var out []apiCask

	for _, t := range tokens {
		if raw, ok := byToken[t]; ok {
			if k, ok := decodeCask(raw, t); ok {
				out = append(out, k)
			}
		}
	}

	return out, nil
}

// casksOfList reads the casks named from a list of casks.
func casksOfList(list []byte, tokens []string) ([]apiCask, error) {
	var casks []json.RawMessage
	if len(list) == 0 || list[0] != '[' || json.Unmarshal(list, &casks) != nil {
		return nil, ErrNoData
	}

	var out []apiCask

	for _, raw := range casks {
		var k apiCask
		if json.Unmarshal(raw, &k) == nil && slices.Contains(tokens, k.Token) && k.Version != "" {
			out = append(out, k)
		}
	}

	return out, nil
}

// decodeCask reads one cask of the internal data, which is keyed by
// token and does not repeat it.
func decodeCask(raw json.RawMessage, name string) (apiCask, bool) {
	var k apiCask
	if json.Unmarshal(raw, &k) != nil || k.Version == "" {
		return apiCask{}, false
	}

	k.Token = name

	return k, true
}

// index is what Homebrew 7 keeps next to its packages: where each
// package lies in the .payload file, and which file it was made from.
type index struct {
	Version     int                 `json:"version"`
	SourceSize  int64               `json:"source_size"`
	SourceMtime int64               `json:"source_mtime_ns"`
	PayloadSize int64               `json:"payload_bytesize"`
	Casks       map[string][2]int64 `json:"casks"`
}

// payloadHeader is the line in front of the data in a .payload file.
type payloadHeader struct {
	SourceSize  int64 `json:"source_size"`
	SourceMtime int64 `json:"source_mtime_ns"`
}

// readIndexed reads the casks named through the index of a file of
// packages. It reports false when there is no index, or one that does
// not match the file: the file is then read in one piece.
func readIndexed(path string, tokens []string) ([]apiCask, bool) {
	idx, ok := readIndex(path)
	if !ok {
		return nil, false
	}

	f, start, ok := openPayload(path, idx)
	if !ok {
		return nil, false
	}

	defer func() { _ = f.Close() }()

	var out []apiCask

	for _, t := range tokens {
		at, listed := idx.Casks[t]
		if !listed {
			continue
		}

		k, ok := readEntry(f, start, idx.PayloadSize, at, t)
		if !ok {
			return nil, false
		}

		out = append(out, k)
	}

	return out, true
}

// readIndex reads the index next to a file of packages, when it was
// made from that very file.
func readIndex(path string) (index, bool) {
	st, err := os.Lstat(path)
	if err != nil {
		return index{}, false
	}

	raw, err := plist.ReadRegular(path+".payload.index", maxIndex)
	if err != nil {
		return index{}, false
	}

	var idx index
	if json.Unmarshal(raw, &idx) != nil || idx.Version != 1 || idx.Casks == nil ||
		idx.SourceSize != st.Size() || idx.SourceMtime != st.ModTime().UnixNano() {
		return index{}, false
	}

	return idx, true
}

// openPayload opens the .payload file of an index, when its first line
// names the same file and the rest has the size the index says. It
// returns where the data starts.
func openPayload(path string, idx index) (*os.File, int64, bool) {
	f, size, err := openRegular(path + ".payload")
	if err != nil {
		return nil, 0, false
	}

	line, err := bufio.NewReaderSize(io.LimitReader(f, maxHeader), maxHeader).ReadSlice('\n')

	var head payloadHeader
	if err != nil || json.Unmarshal(line, &head) != nil ||
		head.SourceSize != idx.SourceSize || head.SourceMtime != idx.SourceMtime ||
		size-int64(len(line)) != idx.PayloadSize {
		_ = f.Close()

		return nil, 0, false
	}

	return f, int64(len(line)), true
}

// readEntry reads one cask where the index says it lies.
func readEntry(f *os.File, start, size int64, at [2]int64, name string) (apiCask, bool) {
	off, n := at[0], at[1]
	if off < 0 || n <= 0 || n > maxCaskEntry || off > size-n {
		return apiCask{}, false
	}

	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, start+off); err != nil {
		return apiCask{}, false
	}

	return decodeCask(buf, name)
}

// openRegular opens a regular file for reading, without following a
// link and without waiting, and returns its size.
func openRegular(path string) (*os.File, int64, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, 0, &fs.PathError{Op: "open", Path: path, Err: err}
	}

	f := os.NewFile(uintptr(fd), path)

	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		_ = f.Close()

		return nil, 0, plist.ErrNotRegular
	}

	return f, st.Size(), nil
}

// tapDepth is how deep a clone lies below Taps: <user>/<repository>.
const tapDepth = 2

// tapVersion finds the version stanza of a cask written in Ruby:
// version "1.2.3", or version :latest.
var (
	tapVersion = regexp.MustCompile(`(?m)^[ \t]*version[ \t]+"([^"#{}\\\n]{1,128})"[ \t]*(?:#.*)?$`)
	tapLatest  = regexp.MustCompile(`(?m)^[ \t]*version[ \t]+:latest\b`)
)

// tapOffer reads the version a cask of a tap is at from the clone of the
// tap Homebrew keeps. broom does not run Ruby: a definition that gives
// more than one version (one per processor, say) or builds it from
// something else tells nothing.
func tapOffer(e env.Env, r *Record) (Offer, bool) {
	if r.TapFile == "" || !strings.HasSuffix(r.TapFile, ".rb") {
		return Offer{}, false
	}

	taps := filepath.Join(r.Prefix, "Library", "Taps")
	file := RealPath(e, r.TapFile)

	rel, err := filepath.Rel(taps, file)
	if err != nil || !Inside(file, taps) || strings.HasPrefix(rel, "..") {
		return Offer{}, false
	}

	data, err := plist.ReadFollowing(file, maxTapFile)
	if err != nil {
		return Offer{}, false
	}

	var versions []string

	for _, m := range tapVersion.FindAllSubmatch(data, -1) {
		if v := string(m[1]); !slices.Contains(versions, v) {
			versions = append(versions, v)
		}
	}

	if tapLatest.Match(data) {
		versions = append(versions, "latest")
	}

	if len(versions) != 1 {
		return Offer{}, false
	}

	updated := time.Time{}
	if st, err := os.Stat(file); err == nil {
		updated = st.ModTime()
	}

	// When Homebrew last fetched the tap: the clone's FETCH_HEAD.
	if parts := strings.Split(filepath.ToSlash(rel), "/"); len(parts) > tapDepth {
		head := filepath.Join(taps, parts[0], parts[1], ".git", "FETCH_HEAD")
		if st, err := os.Lstat(head); err == nil && st.Mode().IsRegular() {
			updated = st.ModTime()
		}
	}

	return Offer{Version: clip(versions[0]), File: file, Updated: updated, FromTap: true}, true
}

// clip bounds a version read from a file, and makes it printable.
func clip(v string) string {
	if len(v) > maxVersion {
		return ""
	}

	return Printable(v)
}
