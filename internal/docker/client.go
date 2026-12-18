package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/adzpm/broom/internal/core"
)

// Image is one image as Docker lists it, with all of its references.
type Image struct {
	// ID is the full image ID: "sha256:" and 64 hexadecimal digits.
	ID string
	// Refs are the references the image goes by, in the order Docker
	// lists them: tags ("repository:tag") and, for an image the
	// containerd store keeps as pulled by digest, references by digest
	// ("repository@sha256:..."). A dangling image has none.
	Refs []string
	// Size is what removing the image frees: the layers no other image
	// shares, as Docker counts them. For an image built on another, its
	// own size less its parent's (ownSize): on the containerd store,
	// less than goes.
	Size int64
	// Created is when the image was built or pulled; zero when Docker
	// did not say.
	Created time.Time
	// Containers is how many containers, running or not, use it; -1
	// when Docker did not say.
	Containers int
	// Dangling is set for an image without a tag that no other image
	// is built on.
	Dangling bool
	// Odd is set when a reference of the image is not of a form broom
	// puts into a request: the image is listed, never named.
	Odd bool
	// Parent is the image this one is built on, as the image itself
	// says ("" when it names none): an image the legacy builder made,
	// or a commit, on either image store. broom removes the image
	// alone (noprune), so the parent stays.
	Parent string
	// Unsized says that the image names a parent but its size could not
	// be told from the parent's: Size is then Docker's figure, which on
	// the containerd store counts layers of the parent, and less may go.
	Unsized bool
}

// Container is a container that is not running.
type Container struct {
	ID, Name, Image, State string
	// Size is its writable layer.
	Size int64
}

// Volume is a volume no container uses.
type Volume struct {
	Name string
	Size int64
}

// Record is one record of the daemon's build cache.
type Record struct {
	ID          string
	Type        string
	Description string
	Size        int64
	// Parents are the records this one is built on.
	Parents []string
	// InUse and Shared say that a build uses it, or an image shares it:
	// the daemon keeps it then.
	InUse, Shared bool
}

// Inventory is what Docker keeps, as one look saw it.
type Inventory struct {
	Images []Image
	// Stopped are the containers that are not running.
	Stopped []Container
	// Volumes are the volumes no container uses.
	Volumes []Volume
	// Cache are the records of the build cache a prune may take (no
	// build uses them, no image shares them, and they are neither
	// internal nor frontend records), those built on others first.
	Cache []Record
}

// Client asks one daemon, at the socket of its endpoint, and removes
// there.
type Client struct {
	run    Runner
	socket string
}

// New builds a client of the daemon at a socket.
func New(run Runner, socket string) *Client { return &Client{run: run, socket: socket} }

// errStopRun marks an error after which the run sends nothing more, and
// adds no words to it.
var errStopRun = silent{core.ErrStopRun} //nolint:gochecknoglobals // a mark

// silent wraps an error and says nothing of it.
type silent struct{ err error }

func (s silent) Error() string { return "" }
func (s silent) Unwrap() error { return s.err }

// stateRunning is the state of a container that runs.
const stateRunning = "running"

// Errors of the answers. Compare with errors.Is.
var (
	// ErrGone: the daemon no longer has the image.
	ErrGone = errors.New("no longer there")
)

// Inventory reads what Docker keeps. It changes nothing.
func (c *Client) Inventory(ctx context.Context) (Inventory, error) {
	err := c.speaks(ctx)
	if err != nil {
		return Inventory{}, err
	}

	var df dfAnswer

	err = c.get(ctx, DfRequest(c.socket), &df)
	if err != nil {
		return Inventory{}, err
	}

	if len(df.Images) > maxItems || len(df.Containers) > maxItems || len(df.Volumes) > maxItems ||
		len(df.BuildCache) > maxItems {
		return Inventory{}, fmt.Errorf("%w: too many entries", ErrUnreadable)
	}

	var dangling []struct {
		ID string `json:"Id"` //nolint:tagliatelle // the name the API gives
	}

	err = c.get(ctx, DanglingRequest(c.socket), &dangling)
	if err != nil {
		return Inventory{}, err
	}

	ids := make(map[string]bool, len(dangling))
	for _, d := range dangling {
		ids[d.ID] = true
	}

	imgs, err := c.withRefs(ctx, images(df.Images, ids))
	if err != nil {
		return Inventory{}, err
	}

	return Inventory{
		Images: imgs, Stopped: stopped(df.Containers), Volumes: unused(df.Volumes),
		Cache: prunable(records(df.BuildCache)),
	}, nil
}

// Users lists the containers, running or stopped, that use an image or
// an image built on it. It changes nothing.
func (c *Client) Users(ctx context.Context, id string) (int, error) {
	if !ValidID(id) {
		return 0, ErrNotAllowed
	}

	var users []json.RawMessage

	err := c.get(ctx, UsersRequest(c.socket, id), &users)

	return len(users), err
}

// Refs returns the references an image goes by now, tags and
// references by digest; ErrGone when the image is gone.
func (c *Client) Refs(ctx context.Context, id string) ([]string, error) {
	if !ValidID(id) {
		return nil, ErrNotAllowed
	}

	err := c.speaks(ctx)
	if err != nil {
		return nil, err
	}

	l, err := c.look(ctx, id)

	return l.refs, err
}

// Cache reads every record of the build cache the daemon has now, by
// ID: one listing, whatever the number of records asked about.
func (c *Client) Cache(ctx context.Context) (map[string]Record, error) {
	err := c.speaks(ctx)
	if err != nil {
		return nil, err
	}

	var df dfAnswer

	err = c.get(ctx, DfRequest(c.socket), &df)
	if err != nil {
		return nil, err
	}

	if len(df.BuildCache) > maxItems {
		return nil, fmt.Errorf("%w: too many entries", ErrUnreadable)
	}

	out := make(map[string]Record, len(df.BuildCache))
	for _, r := range records(df.BuildCache) {
		out[r.ID] = r
	}

	return out, nil
}

// Run sends the request a command stands for: a removal of an image or
// of one of its references, or the prune of records named by their
// IDs. The command is the curl form of the request (Request.Argv), and
// the request is read back from it, so that what was shown is what is
// sent. A prune reports what the daemon says it freed and how many
// records went; a record it kept is no failure of the request (what
// stays, and why, is read after the run). One it took that the request
// did not name is: the daemon did not hold to the filter, and the run
// stops there.
func (c *Client) Run(ctx context.Context, argv []string) (core.Ran, error) {
	r, err := ParseArgv(argv)
	if err != nil {
		return core.Ran{}, err
	}

	if !Allowed(r) || r.Method == methodGet {
		return core.Ran{}, ErrNotAllowed
	}

	// The daemon asked is the one at the socket the request names.
	err = New(c.run, r.Socket).speaks(ctx)
	if err != nil {
		return core.Ran{}, err
	}

	resp, err := c.run.Send(ctx, r)
	if err != nil {
		return core.Ran{}, err
	}

	if resp.Status != statusOK {
		return core.Ran{}, refused(resp)
	}

	if r.Method != methodPost {
		return core.Ran{Went: 1}, nil
	}

	var pruned struct {
		CachesDeleted  []string `json:"CachesDeleted"`  //nolint:tagliatelle // the name the API gives
		SpaceReclaimed int64    `json:"SpaceReclaimed"` //nolint:tagliatelle // the name the API gives
	}

	if json.Unmarshal(resp.Body, &pruned) != nil || pruned.SpaceReclaimed < 0 {
		return core.Ran{}, ErrUnreadable
	}

	named := PrunedIDs(r)
	ran := core.Ran{
		Freed: pruned.SpaceReclaimed, Reported: true, Went: len(pruned.CachesDeleted),
		Kept: max(len(named)-len(pruned.CachesDeleted), 0),
	}

	var others []string

	for _, id := range pruned.CachesDeleted {
		if !slices.Contains(named, id) {
			others = append(others, name(id))
		}
	}

	if len(others) > 0 {
		const shown = 5 // a few of them, for the message

		return ran, fmt.Errorf("%w: %s%w", ErrOtherRecords, strings.Join(others[:min(len(others), shown)], ", "),
			errStopRun)
	}

	return ran, nil
}

// look reads an image: the references it goes by now, and the image it
// is built on ("" when it names none).
func (c *Client) look(ctx context.Context, id string) (looked, error) {
	var image struct {
		RepoTags []string `json:"RepoTags"` //nolint:tagliatelle // the name the API gives
		Parent   string   `json:"Parent"`   //nolint:tagliatelle // the name the API gives
		Size     *int64   `json:"Size"`     //nolint:tagliatelle // the name the API gives
	}

	err := c.get(ctx, ImageRequest(c.socket, id), &image)
	if err != nil {
		return looked{}, err
	}

	l := looked{refs: refs(image.RepoTags), size: -1}

	if ValidID(image.Parent) {
		l.parent = image.Parent
	}

	if image.Size != nil && *image.Size >= 0 {
		l.size = *image.Size
	}

	return l, nil
}

// looked is what an image says of itself.
type looked struct {
	refs []string
	// parent is the image it is built on, "" for none.
	parent string
	// size is the size of the image with every layer it is built on,
	// -1 when it does not say.
	size int64
}

// ownSize is the size of an image built on another: its size less its
// parent's, as each image says of itself (one more read of the same
// kind, for such an image only), and never more than shared, the size
// the listing gave it. On the classic store that is exactly what
// removing it frees. On the containerd store the listing's size counts
// the parent's layers, which stay, and the two images' own sizes
// differ by the image's layer as the store keeps it, compressed; its
// unpacked copy goes too, so more goes than this size (tried on Docker
// Engine 28.0.4; docs/DOCKER-AND-SIMULATORS.md). When the parent's
// size cannot be read (gone between the two reads, an answer without
// one) or is above the image's own (a parent that was pulled counts
// more than its layers), the listing's size stands, and the image is
// unsized.
func (c *Client) ownSize(ctx context.Context, shared int64, img looked) (int64, bool) {
	parent, err := c.look(ctx, img.parent)
	if err != nil || img.size < 0 || parent.size < 0 || img.size < parent.size {
		return shared, true
	}

	return min(shared, img.size-parent.size), false
}

// spoken remembers, for each daemon (a sender and a socket), that it
// was asked once in this run which versions of the API it speaks, and
// the answer.
var spoken sync.Map //nolint:gochecknoglobals // asked once a run, for every client of a daemon

// daemonKey names a daemon for spoken.
type daemonKey struct {
	run    Runner
	socket string
}

// speaks makes sure the daemon speaks APIVersion. It asks once a run,
// a socket: GET /version gives the newest version the daemon speaks
// and the oldest.
func (c *Client) speaks(ctx context.Context) error {
	key := daemonKey{run: c.run, socket: c.socket}

	if known, ok := spoken.Load(key); ok {
		err, _ := known.(error)

		return err
	}

	var version struct {
		APIVersion    string `json:"ApiVersion"`    //nolint:tagliatelle // the name the API gives
		MinAPIVersion string `json:"MinAPIVersion"` //nolint:tagliatelle // the name the API gives
	}

	err := c.get(ctx, VersionRequest(c.socket), &version)
	if err != nil {
		return err // not remembered: the daemon may answer the next time
	}

	newest, oldest := name(version.APIVersion), name(version.MinAPIVersion)
	if oldest == "" {
		oldest = newest // a daemon too old to say speaks one version
	}

	if !atLeast(newest, APIVersion) || !atLeast(APIVersion, oldest) {
		err = fmt.Errorf("%w: it speaks %s to %s, and broom speaks %s", ErrVersion, oldest, newest, APIVersion)
	}

	spoken.Store(key, err)

	return err
}

// atLeast reports whether version a is b or newer: "1.57" over "1.44".
func atLeast(a, b string) bool {
	am, an, okA := splitVersion(a)
	bm, bn, okB := splitVersion(b)

	return okA && okB && (am > bm || am == bm && an >= bn)
}

func splitVersion(v string) (int, int, bool) {
	major, minor, ok := strings.Cut(v, ".")
	m, errM := strconv.Atoi(major)
	n, errN := strconv.Atoi(minor)

	return m, n, ok && errM == nil && errN == nil
}

// withRefs reads the references of every image no container uses from
// the image itself (GET /images/{id}/json): the containerd store lists
// a reference by digest there, and it is one the image goes by.
func (c *Client) withRefs(ctx context.Context, imgs []Image) ([]Image, error) {
	for i, img := range imgs {
		if img.Containers != 0 {
			continue
		}

		seen, err := c.look(ctx, img.ID)

		switch {
		case errors.Is(err, ErrGone):
			continue // gone between the two looks: listed as the listing said
		case err != nil:
			return nil, err
		}

		refs := seen.refs
		imgs[i].Refs, imgs[i].Odd, imgs[i].Parent = nil, false, seen.parent

		if seen.parent != "" {
			imgs[i].Size, imgs[i].Unsized = c.ownSize(ctx, img.Size, seen)
		}

		for _, ref := range refs {
			if !ValidReference(ref) {
				imgs[i].Odd = true
				ref = name(ref)
			}

			imgs[i].Refs = append(imgs[i].Refs, ref)
		}
	}

	return imgs, nil
}

// get sends a read and decodes its answer.
func (c *Client) get(ctx context.Context, r Request, into any) error {
	resp, err := c.run.Send(ctx, r)
	if err != nil {
		return err
	}

	switch {
	case resp.Status == statusNotFound && strings.HasPrefix(r.Path, "/images/sha256:") && r.Method == methodGet:
		return ErrGone
	case resp.Status != statusOK:
		return refused(resp)
	}

	err = json.Unmarshal(resp.Body, into)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrUnreadable, detail(err.Error()))
	}

	return nil
}

// The answer of GET /system/df, under the API's names.
//
//nolint:tagliatelle // the names the API gives
type (
	dfAnswer struct {
		Images     []dfImage     `json:"Images"`
		Containers []dfContainer `json:"Containers"`
		Volumes    []dfVolume    `json:"Volumes"`
		BuildCache []dfRecord    `json:"BuildCache"`
	}
	dfImage struct {
		ID         string   `json:"Id"`
		RepoTags   []string `json:"RepoTags"`
		Created    int64    `json:"Created"`
		Size       int64    `json:"Size"`
		SharedSize int64    `json:"SharedSize"`
		Containers int64    `json:"Containers"`
	}
	dfContainer struct {
		ID     string   `json:"Id"`
		Names  []string `json:"Names"`
		Image  string   `json:"Image"`
		State  string   `json:"State"`
		SizeRw int64    `json:"SizeRw"`
	}
	dfVolume struct {
		Name      string `json:"Name"`
		UsageData *struct {
			Size     int64 `json:"Size"`
			RefCount int64 `json:"RefCount"`
		} `json:"UsageData"`
	}
	// A record names the records it is built on under " Parents", with
	// a space before the word (Docker 29.10.1 at API 1.41, 1.44 and
	// 1.57: the tag of the field in Docker's own types carries it), and
	// in older versions under "Parent", one of them. "Parents" is read
	// too, should a later Docker drop the space.
	dfRecord struct {
		ID            string   `json:"ID"`
		Type          string   `json:"Type"`
		Description   string   `json:"Description"`
		InUse         bool     `json:"InUse"`
		Shared        bool     `json:"Shared"`
		Size          int64    `json:"Size"`
		Parent        string   `json:"Parent"`
		Parents       []string `json:"Parents"`
		ParentsSpaced []string `json:" Parents"`
	}
)

// images reads the images; only those of an ID of the form Docker gives
// are listed at all.
func images(rows []dfImage, dangling map[string]bool) []Image {
	var out []Image

	for _, row := range rows {
		if !ValidID(row.ID) {
			continue
		}

		img := Image{ID: row.ID, Size: max(row.Size, 0), Containers: -1}

		if row.SharedSize >= 0 && row.SharedSize <= row.Size {
			img.Size = row.Size - row.SharedSize // what no other image shares
		}

		if row.Containers >= 0 {
			img.Containers = int(row.Containers)
		}

		if row.Created > 0 {
			img.Created = time.Unix(row.Created, 0).UTC()
		}

		for _, ref := range refs(row.RepoTags) {
			if !ValidReference(ref) {
				img.Odd = true
				ref = name(ref)
			}

			img.Refs = append(img.Refs, ref)
		}

		img.Dangling = len(img.Refs) == 0 && dangling[row.ID]
		out = append(out, img)
	}

	return out
}

// refs are the references an image goes by, as Docker lists them in
// RepoTags: tags, and the references by digest the containerd image
// store lists there for an image pulled by digest. Not the
// "<none>:<none>" of an image without one, nor "<none>@<none>".
func refs(listed []string) []string {
	var out []string

	for _, ref := range listed {
		if ref == "" || strings.HasPrefix(ref, "<none>") || slices.Contains(out, ref) {
			continue
		}

		out = append(out, ref)
	}

	return out
}

// stopped are the containers that are not running.
func stopped(rows []dfContainer) []Container {
	var out []Container

	for _, c := range rows {
		if c.State == stateRunning || c.State == "paused" || c.State == "restarting" {
			continue
		}

		label := ""
		if len(c.Names) > 0 {
			label = strings.TrimPrefix(c.Names[0], "/")
		}

		out = append(out, Container{
			ID: name(c.ID), Name: name(label), Image: name(c.Image), State: name(c.State), Size: max(c.SizeRw, 0),
		})
	}

	return out
}

// unused are the volumes no container uses.
func unused(rows []dfVolume) []Volume {
	var out []Volume

	for _, v := range rows {
		if v.UsageData == nil || v.UsageData.RefCount != 0 {
			continue // used, or nobody says: not junk to point at
		}

		out = append(out, Volume{Name: name(v.Name), Size: max(v.UsageData.Size, 0)})
	}

	return out
}

// records are the records of the build cache as the daemon lists them,
// with their parents under whichever name the daemon gives them; only
// those of an ID of the form the daemon gives are read at all.
func records(rows []dfRecord) []Record {
	out := make([]Record, 0, len(rows))

	for _, r := range rows {
		if !ValidRecord(r.ID) {
			continue
		}

		var parents []string

		for _, p := range slices.Concat(r.ParentsSpaced, r.Parents, []string{r.Parent}) {
			if ValidRecord(p) && !slices.Contains(parents, p) {
				parents = append(parents, p)
			}
		}

		out = append(out, Record{
			ID: r.ID, Type: name(r.Type), Description: name(r.Description), Size: max(r.Size, 0), Parents: parents,
			InUse: r.InUse, Shared: r.Shared,
		})
	}

	return out
}

// prunable are the records a prune may take, each that others are
// built on after those built on it: the daemon keeps a record while a
// record built on it is there.
func prunable(all []Record) []Record {
	var out []Record

	for _, r := range all {
		if r.InUse || r.Shared || r.Type == "internal" || r.Type == "frontend" {
			continue
		}

		out = append(out, r)
	}

	depth := depths(out)

	slices.SortStableFunc(out, func(a, b Record) int { return depth[a.ID] - depth[b.ID] })

	return out
}

// depths counts, for each record, how many records stand on it in a
// chain above: the ones nothing stands on come first.
func depths(records []Record) map[string]int {
	depth := make(map[string]int, len(records))

	for range records { // a chain is never longer than all of them
		changed := false

		for _, r := range records {
			for _, p := range r.Parents {
				if depth[p] < depth[r.ID]+1 {
					depth[p] = depth[r.ID] + 1
					changed = true
				}
			}
		}

		if !changed {
			break
		}
	}

	return depth
}
