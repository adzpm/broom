package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/safedelete"
)

// SimFile is the file in a sandbox root that says what the simulated
// Docker keeps there, next to processes.json. Without it there is no
// Docker in the sandbox at all.
const SimFile = "docker.json"

// For returns how an environment reaches its Docker: the real daemon
// at the endpoint docker would use on the real machine, a simulated
// one everywhere else. A sandbox or a test never reaches a real
// Docker: what it would remove there has nothing to do with the
// fixtures. The endpoint is found without connecting anywhere.
func For(e env.Env) (Runner, Endpoint, error) {
	if e.Sandboxed || e.Root != "/" {
		sim := SandboxSim(e)

		ep, err := sim.Endpoint()

		return sim, ep, err
	}

	ep, err := Resolve(e.Home, os.Getenv)

	return System{}, ep, err
}

// SimImage is one image of a Sim.
type SimImage struct {
	ID string `json:"id"`
	// Tags are the references the image goes by: "repository:tag", and
	// a reference by digest ("repository@sha256:...") where the
	// containerd image store lists one, as it does among the tags.
	Tags []string `json:"tags,omitempty"`
	Size int64    `json:"size"`
	// Created is "2006-01-02T15:04:05Z".
	Created string `json:"created"`
	// Dangling is an image without a tag that no image is built on.
	Dangling bool `json:"dangling,omitempty"`
	// Parent is the image it is built on, as an image the legacy
	// builder made names one; "" otherwise.
	Parent string `json:"parent,omitempty"`
}

// SimContainer is one container of a Sim.
type SimContainer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"` // an image ID
	State string `json:"state"`
	Size  int64  `json:"size"`
}

// SimVolume is one volume of a Sim.
type SimVolume struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Links int    `json:"links"`
}

// SimCache is one record of the build cache of a Sim.
type SimCache struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Size        int64    `json:"size"`
	Parents     []string `json:"parents,omitempty"`
	InUse       bool     `json:"in_use,omitempty"`
	Shared      bool     `json:"shared,omitempty"`
}

// SimState is what a Sim keeps: the content of SimFile.
type SimState struct {
	// Host is the endpoint docker is set to use; a unix socket by
	// default.
	Host string `json:"host,omitempty"`
	// Stopped means nobody listens on the socket.
	Stopped bool `json:"stopped,omitempty"`
	// APIVersions are the newest and the oldest version of the API the
	// daemon speaks: those of Docker 29.10.1 when not given.
	APIVersions []string       `json:"api_versions,omitempty"`
	Images      []SimImage     `json:"images,omitempty"`
	Containers  []SimContainer `json:"containers,omitempty"`
	Volumes     []SimVolume    `json:"volumes,omitempty"`
	Cache       []SimCache     `json:"build_cache,omitempty"`
}

// simHost is the endpoint of a Sim that names none.
const simHost = "unix:///var/run/docker.sock"

// Sim is a stand-in for a Docker daemon. It answers the requests broom
// sends as the Engine API of Docker 29.10.1 does, refusals included,
// each answer written from the recorded answers of that daemon (see
// recorded/README.md), and keeps its state in memory.
type Sim struct {
	mu        sync.Mutex
	state     SimState
	missing   bool
	sent      []Request
	beforeRun func(r Request)
	t         templates
}

// NewSim returns a simulated daemon with the given state.
func NewSim(state SimState) *Sim {
	t, err := loadTemplates()
	if err != nil {
		panic("the recorded answers of the stand-in daemon cannot be read: " + err.Error())
	}

	return &Sim{state: state, t: t}
}

// Missing returns a Sim of a Mac without Docker.
func Missing() *Sim { return &Sim{missing: true} }

// SandboxSim builds the simulated daemon of a sandbox: what it keeps at
// first comes from SimFile in the sandbox root, and what broom did
// since from the sandbox's own removal log, replayed. A sandbox
// without SimFile has no Docker.
func SandboxSim(e env.Env) *Sim {
	data, err := os.ReadFile(filepath.Join(e.Root, SimFile))
	if err != nil {
		return Missing()
	}

	var state SimState

	if json.Unmarshal(data, &state) != nil {
		return Missing()
	}

	sim := NewSim(state)
	sim.replay(safedelete.LogPath(e))

	return sim
}

// Endpoint is the endpoint docker is set to use in the simulated Mac.
func (s *Sim) Endpoint() (Endpoint, error) {
	if s.missing {
		return Endpoint{}, ErrNotInstalled
	}

	host := s.State().Host
	if host == "" {
		host = simHost
	}

	return endpoint(host)
}

// Sent returns the requests sent so far, in their curl form.
func (s *Sim) Sent() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([][]string, 0, len(s.sent))
	for _, r := range s.sent {
		out = append(out, r.Argv())
	}

	return out
}

// BeforeSend sets a function called with every request before it is
// answered: a test changes the state at the worst moment with it.
func (s *Sim) BeforeSend(fn func(r Request)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.beforeRun = fn
}

// Update changes the state.
func (s *Sim) Update(fn func(state *SimState)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn(&s.state)
}

// State returns a copy of the state.
func (s *Sim) State() SimState {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.state
}

// Send answers one request.
func (s *Sim) Send(_ context.Context, r Request) (Response, error) {
	s.mu.Lock()
	before := s.beforeRun
	s.mu.Unlock()

	if before != nil {
		before(r)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.missing {
		return Response{}, fmt.Errorf("%w: no socket", ErrNotRunning)
	}

	if !Allowed(r) {
		return Response{}, ErrNotAllowed
	}

	s.sent = append(s.sent, r)

	if s.state.Stopped {
		return Response{}, fmt.Errorf("%w: connection refused", ErrNotRunning)
	}

	return s.answer(r), nil
}

func (s *Sim) answer(r Request) Response {
	switch {
	case r.Path == pathVersion:
		return s.version()
	case r.Path == pathDf:
		return s.json(s.df())
	case r.Path == pathImages:
		return s.json(s.dangling())
	case r.Path == pathContainers:
		return s.json(s.usersOf(firstFilter(r.Query, "ancestor")))
	case r.Method == methodGet:
		return s.inspect(strings.TrimSuffix(strings.TrimPrefix(r.Path, "/images/"), "/json"))
	case r.Method == methodDelete:
		return s.remove(strings.TrimPrefix(r.Path, "/images/"))
	default:
		return s.prune(firstFilter(r.Query, "id"))
	}
}

func (s *Sim) json(v any) Response {
	data, err := json.Marshal(v)
	if err != nil {
		return Response{Status: statusServerError}
	}

	return Response{Status: statusOK, Body: data}
}

func (s *Sim) version() Response {
	v := s.t.version
	if len(s.state.APIVersions) == 2 { //nolint:mnd // the newest and the oldest
		v = v.with(map[string]any{"ApiVersion": s.state.APIVersions[0], "MinAPIVersion": s.state.APIVersions[1]})
	}

	return s.json(v)
}

// Names the API gives.
const (
	keySize       = "Size"
	keyRepoTags   = "RepoTags"
	keyContainers = "Containers"
	keyImageID    = "ImageID"
	// keyParents is the key of the parents of a record, with the space
	// the daemon writes before the word.
	keyParents = " Parents"
)

func (s *Sim) df() object {
	imgs := make([]object, 0, len(s.state.Images))

	for _, img := range s.state.Images {
		created, _ := time.Parse(time.RFC3339, img.Created)
		refs := img.Tags
		digests := []string{}

		for _, ref := range refs {
			if repo, _, ok := strings.Cut(ref, ":"); ok && !strings.Contains(ref, "@") {
				digests = append(digests, repo+"@"+img.ID)
			}
		}

		if refs == nil {
			refs = []string{}
		}

		imgs = append(imgs, s.t.image.with(map[string]any{
			keyContainers: len(s.usersOf(img.ID)), "Created": created.Unix(), "Id": img.ID,
			"Descriptor": s.descriptor(img.ID), "RepoDigests": digests, keyRepoTags: refs,
			"SharedSize": 0, keySize: img.Size,
		}))
	}

	containers := make([]object, 0, len(s.state.Containers))

	for _, c := range s.state.Containers {
		image := c.Image
		if i := s.find(c.Image); i >= 0 && len(s.state.Images[i].Tags) > 0 {
			image = s.state.Images[i].Tags[0] // as it was given: by its tag
		}

		containers = append(containers, s.t.container.with(map[string]any{
			"Id": c.ID, "Names": []string{"/" + c.Name}, "Image": image, keyImageID: c.Image,
			"State": c.State, "SizeRw": c.Size,
		}))
	}

	volumes := make([]object, 0, len(s.state.Volumes))
	for _, v := range s.state.Volumes {
		volumes = append(volumes, s.t.volume.with(map[string]any{
			"Name": v.Name, "Mountpoint": "/var/lib/docker/volumes/" + v.Name + "/_data",
			"UsageData": map[string]any{"RefCount": v.Links, keySize: v.Size},
		}))
	}

	records := make([]object, 0, len(s.state.Cache))
	for _, r := range s.state.Cache {
		o := s.t.record.with(map[string]any{
			"ID": r.ID, keyParents: r.Parents, "Type": r.Type, "Description": r.Description,
			"InUse": r.InUse, "Shared": r.Shared, keySize: r.Size,
		})
		if len(r.Parents) == 0 {
			o = o.without(keyParents) // as the daemon leaves it out
		}

		records = append(records, o)
	}

	return s.t.dfTop.with(map[string]any{"Images": imgs, keyContainers: containers, "Volumes": volumes,
		"BuildCache": records})
}

// descriptor is the Descriptor of an image, as the recorded one with
// this image's digest.
func (s *Sim) descriptor(id string) json.RawMessage {
	for _, f := range s.t.image {
		if f.key != "Descriptor" {
			continue
		}

		o, err := parseObject(f.value)
		if err != nil {
			return f.value
		}

		data, err := o.with(map[string]any{"digest": id}).MarshalJSON()
		if err != nil {
			return f.value
		}

		return data
	}

	return nil
}

func (s *Sim) dangling() []object {
	out := []object{}

	for _, img := range s.state.Images {
		if img.Dangling && len(img.Tags) == 0 {
			out = append(out, s.t.image.with(map[string]any{"Id": img.ID, keyRepoTags: []string{}, keySize: img.Size}))
		}
	}

	return out
}

func (s *Sim) usersOf(id string) []object {
	out := []object{}

	for _, c := range s.state.Containers {
		if c.Image == id {
			out = append(out, s.t.container.with(map[string]any{"Id": c.ID, keyImageID: c.Image, "State": c.State}))
		}
	}

	return out
}

func (s *Sim) inspect(id string) Response {
	i := s.find(id)
	if i < 0 {
		return conflict(statusNotFound, "No such image: "+id)
	}

	refs := s.state.Images[i].Tags
	if refs == nil {
		refs = []string{}
	}

	return s.json(s.t.inspect.with(map[string]any{
		"Id": s.state.Images[i].ID, keyRepoTags: refs, "Parent": s.state.Images[i].Parent,
		keySize: s.state.Images[i].Size,
	}))
}

// remove answers DELETE /images/{ref} as the daemon does, never forced:
// a reference the image has others besides is taken off the image; the
// image itself goes with its last reference, or by its ID when it has
// one reference or none, and not while a container uses it.
func (s *Sim) remove(ref string) Response {
	i := s.find(ref)
	if i < 0 {
		return conflict(statusNotFound, "No such image: "+ref)
	}

	img := &s.state.Images[i]

	if !ValidID(ref) && len(img.Tags) > 1 {
		img.Tags = slices.DeleteFunc(img.Tags, func(t string) bool { return t == ref })

		return s.json([]map[string]string{{"Untagged": ref}})
	}

	if users := s.usersOf(img.ID); len(users) > 0 {
		var c struct {
			ID    string `json:"Id"`    //nolint:tagliatelle // the name the API gives
			State string `json:"State"` //nolint:tagliatelle // the name the API gives
		}

		data, _ := users[0].MarshalJSON()
		_ = json.Unmarshal(data, &c)

		state := "stopped"
		if c.State == stateRunning {
			state = stateRunning
		}

		return conflict(statusConflict, "conflict: unable to delete "+short(img.ID)+
			" (must be forced) - image is being used by "+state+" container "+short(c.ID))
	}

	if ValidID(ref) && len(img.Tags) > 1 {
		return conflict(statusConflict, "conflict: unable to delete "+short(ref)+
			" (must be forced) - image is referenced in multiple repositories")
	}

	var out []map[string]string

	if !ValidID(ref) {
		out = append(out, map[string]string{"Untagged": ref})
	}

	out = append(out, map[string]string{"Deleted": img.ID})
	s.state.Images = slices.Delete(s.state.Images, i, i+1)

	return s.json(out)
}

// prune answers POST /build/prune as the daemon does: its id filter
// goes to BuildKit as "id~=<value>", a regular expression that matches
// anywhere in an ID, and every record it matches is taken when no build
// uses it, no image shares it, and no record is built on it; BuildKit
// prunes again until nothing more goes, so a chain named together goes
// whole. "CachesDeleted" is null when nothing went, as the daemon
// writes it.
func (s *Sim) prune(pattern string) Response {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return conflict(statusBadRequest, "invalid filter: "+err.Error())
	}

	var (
		freed   int64
		deleted []string
	)

	for {
		went := false

		for i := 0; i < len(s.state.Cache); i++ {
			r := s.state.Cache[i]
			child := slices.ContainsFunc(s.state.Cache, func(c SimCache) bool { return slices.Contains(c.Parents, r.ID) })

			if re.MatchString(r.ID) && !r.InUse && !r.Shared && !child {
				freed += r.Size
				deleted = append(deleted, r.ID)
				s.state.Cache = slices.Delete(s.state.Cache, i, i+1)
				went = true
				i--
			}
		}

		if !went {
			break
		}
	}

	return s.json(map[string]any{"CachesDeleted": deleted, "SpaceReclaimed": freed})
}

func conflict(status int, message string) Response {
	data, err := json.Marshal(map[string]string{"message": message})
	if err != nil {
		return Response{Status: status}
	}

	return Response{Status: status, Body: data}
}

func (s *Sim) find(ref string) int {
	return slices.IndexFunc(s.state.Images, func(img SimImage) bool {
		return img.ID == ref || slices.Contains(img.Tags, ref)
	})
}

func short(id string) string {
	const digits = 12

	id = strings.TrimPrefix(id, "sha256:")

	return id[:min(len(id), digits)]
}

// replay applies what the removal log says was sent and done.
func (s *Sim) replay(logPath string) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return
	}

	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, len(data)+1)

	for lines.Scan() {
		var rec safedelete.LogRecord

		if json.Unmarshal(lines.Bytes(), &rec) != nil || rec.Event != safedelete.EventStateDone ||
			rec.Result != safedelete.StateApplied {
			continue
		}

		r, err := ParseArgv(rec.Command)
		if err != nil || !Allowed(r) || r.Method == methodGet {
			continue
		}

		s.answer(r)
	}
}
