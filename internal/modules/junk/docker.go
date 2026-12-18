package junk

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/docker"
	"github.com/adzpm/broom/internal/env"
)

// dockerFor gives how an environment reaches its Docker; tests replace
// it.
var dockerFor = docker.For //nolint:gochecknoglobals // the seam tests replace

// The Docker rules. Docker keeps its objects inside its own virtual
// machine, where broom cannot move anything to the Trash: this is the
// one place where broom removes through another program. So broom
// removes only what a build or a pull makes again (records of the
// build cache, images), and only lists the rest (containers, volumes).
// It asks only a daemon of this Mac, over its unix socket, and every
// request names that socket.
const (
	ruleDockerCache      = "docker-build-cache"
	ruleDockerDangling   = "docker-dangling-images"
	ruleDockerImages     = "docker-unused-images"
	ruleDockerContainers = "docker-stopped-containers"
	ruleDockerVolumes    = "docker-volumes"
)

// What a finding of Docker is called for broom: not a path on disk,
// and never taken for one.
const (
	dockerCache      = "docker:build-cache"
	dockerDaemonPath = "docker:daemon"
	dockerImage      = "docker:image/"
	dockerContainer  = "docker:container/"
	dockerVolume     = "docker:volume/"
)

// Words of the badges of what is not taken: what is only listed says
// it as Ollama's models do (stayListed).
const (
	staysNotRunning = "not running"
	staysNotAsked   = "not asked"
)

const dockerGone = "Docker images do not go to the Trash: broom undo cannot bring them back."

// placeOf is the socket a finding of Docker was found at, from its
// Place ("unix:///path").
func placeOf(f core.Finding) string {
	return strings.TrimPrefix(f.Place, "unix://")
}

func (b *builder) docker() {
	runner, _, _ := dockerFor(b.env)
	run := docker.New(runner, "").Run

	b.add(byCommand(safe(ruleDockerCache, "Docker build cache", catDev,
		"Records of the build cache of the Docker daemon of this Mac that no build uses now and no image "+
			"shares, named by their IDs. The next build makes them again."),
		&core.Command{
			Action: "build prune",
			Argv:   cacheArgv,
			Check:  func(ctx context.Context, f core.Finding) error { return recordsThere(ctx, runner, f) },
			Run:    run,
			Repeat: true,
			Verify: func(ctx context.Context, f core.Finding) ([]core.Stayed, error) {
				return recordsStayed(ctx, runner, f)
			},
			Shown: cacheShown,
		}))

	images := &core.Command{
		Action: "image rm",
		Argv:   imageArgv,
		Check:  func(ctx context.Context, f core.Finding) error { return stillUnused(ctx, runner, f) },
		Run:    run,
		Verify: func(ctx context.Context, f core.Finding) ([]core.Stayed, error) {
			return imageStayed(ctx, runner, f)
		},
	}

	b.add(byCommand(safe(ruleDockerDangling, "Dangling Docker images", catDev,
		"Images without a name that no container uses and no other image is built on: left behind when a "+
			"newer build took their name, or when the image built on them went. Nothing refers to them."), images))

	unused := caution(ruleDockerImages, "Unused Docker images", catDev,
		"Images no container uses, running or stopped.",
		"Docker pulls or builds an image again when it is needed, which takes time and a network connection. "+
			dockerGone)
	unused.Separately = true
	b.add(byCommand(unused, images))

	b.add(listedOnly(caution(ruleDockerContainers, "Stopped Docker containers", catDev,
		"Containers that are not running. broom lists them and does not remove them.",
		"What a container wrote into itself goes with it, and nothing makes it again.")))
	b.add(listedOnly(caution(ruleDockerVolumes, "Unused Docker volumes", catDev,
		"Volumes no container uses. broom lists them and does not remove them.",
		"A volume holds data a container wrote, such as a database, and nothing makes it again.")))
}

// listedOnly makes a rule that only lists what it finds, as the rule of
// Ollama's models does (core.DisposalNone): the engine refuses all of
// it, and what it lists counts toward no total.
func listedOnly(s spec) spec {
	s.Disposal = core.DisposalNone

	return s
}

// byCommand makes a rule whose findings another program removes, by
// the command given.
func byCommand(s spec, cmd *core.Command) spec {
	s.Disposal = core.DisposalCommand
	s.Command = cmd

	return s
}

// cacheArgv are the requests that prune the records of the build cache
// of a finding: each names up to docker.MaxPruned of them, those built
// on others first, so that the daemon, which keeps a record while one
// built on it is there, takes each chain in one pass.
func cacheArgv(f core.Finding) [][]string {
	ids := make([]string, 0, len(f.Parts))

	for _, p := range f.Parts {
		if !docker.ValidRecord(p.ID) {
			return nil
		}

		ids = append(ids, p.ID)
	}

	var argvs [][]string

	for chunk := range slices.Chunk(ids, docker.MaxPruned) {
		argvs = append(argvs, docker.PruneRequest(placeOf(f), chunk).Argv())
	}

	return argvs
}

// cacheShown is the form of those requests for a screen: the first one,
// its list of IDs cut after the first.
func cacheShown(f core.Finding) []string {
	argvs := cacheArgv(f)
	if len(argvs) == 0 {
		return nil
	}

	argv := slices.Clone(argvs[0])

	for i, word := range argv {
		if strings.HasPrefix(word, "filters=") && len(f.Parts) > 1 {
			argv[i] = `filters={"id":["^(` + f.Parts[0].ID + `|…)$"]}`
		}
	}

	return argv
}

// imageArgv are the requests that remove the image of a finding: by
// its ID when it goes by one reference or none, otherwise one request
// a reference (each tag, and a reference by digest the containerd store
// keeps), since Docker removes an image of several references by ID
// only when forced, and broom never forces. The image goes with its
// last reference. Nothing is returned for an image that cannot be
// named.
func imageArgv(f core.Finding) [][]string {
	id, refs := imageOf(f)

	switch {
	case !docker.ValidID(id):
		return nil
	case len(refs) <= 1:
		return [][]string{docker.RemoveRequest(placeOf(f), id).Argv()}
	}

	argvs := make([][]string, 0, len(refs))

	for _, ref := range refs {
		if !docker.ValidReference(ref) {
			return nil
		}

		argvs = append(argvs, docker.RemoveRequest(placeOf(f), ref).Argv())
	}

	return argvs
}

// imageOf is the ID and the references a finding of an image was made
// with: the ID from its path, the references from its parts.
func imageOf(f core.Finding) (string, []string) {
	id := strings.TrimPrefix(f.Path, dockerImage)
	if !strings.HasPrefix(f.Path, dockerImage) || !docker.ValidID(id) {
		return "", nil
	}

	refs := make([]string, 0, len(f.Parts))
	for _, p := range f.Parts {
		refs = append(refs, p.ID)
	}

	return id, refs
}

// Why an entry of Docker stays after all, right before it would go.
var (
	errImageUsed     = errors.New("a container uses this image now")
	errImageGone     = errors.New("Docker no longer has this image") //nolint:staticcheck // Docker is a name
	errImageRetagged = errors.New("the references of this image changed since the scan")
	errRecordsGone   = errors.New("Docker no longer has any of these records") //nolint:staticcheck // a name
)

// Why a part of an entry of Docker is still there after the run, as the
// daemon's listing after it shows.
const (
	stayedUsed     = "a build uses it"
	stayedShared   = "an image shares it"
	stayedParent   = "a record built on it stays"
	stayedKept     = "the Docker daemon kept it"
	stayedImageFmt = "the image is still there, under "
)

// stillUnused looks once more, right before an image would go, that
// no container uses it and that its references are the ones the user
// saw: a tag that moved to another image is never removed with this
// one.
func stillUnused(ctx context.Context, runner docker.Runner, f core.Finding) error {
	client := docker.New(runner, placeOf(f))
	id, want := imageOf(f)

	now, err := client.Refs(ctx, id)

	switch {
	case errors.Is(err, docker.ErrGone):
		return errImageGone
	case err != nil:
		return err
	case !sameTags(now, want):
		return errImageRetagged
	}

	users, err := client.Users(ctx, id)

	switch {
	case err != nil:
		return err
	case users > 0:
		return errImageUsed
	}

	return nil
}

// imageStayed reads the image again once its requests ran: gone, or
// still there under the references it goes by now. What the run reports
// is what is true: an image still there is never said to be removed.
func imageStayed(ctx context.Context, runner docker.Runner, f core.Finding) ([]core.Stayed, error) {
	id, _ := imageOf(f)

	refs, err := docker.New(runner, placeOf(f)).Refs(ctx, id)

	switch {
	case errors.Is(err, docker.ErrGone):
		return nil, nil
	case err != nil:
		return nil, err
	}

	under := strings.Join(refs, ", ")
	if under == "" {
		under = id
	}

	return []core.Stayed{{Name: id, Reason: stayedImageFmt + under}}, nil
}

// recordsThere looks once, right before the prunes, that the daemon
// still has at least one of the records the user saw: one listing for
// all of them. A record a build started using, or an image started
// sharing, the daemon itself keeps; what stayed, and why, the listing
// after the run tells.
func recordsThere(ctx context.Context, runner docker.Runner, f core.Finding) error {
	now, err := docker.New(runner, placeOf(f)).Cache(ctx)
	if err != nil {
		return err
	}

	for _, p := range f.Parts {
		if _, ok := now[p.ID]; ok {
			return nil
		}
	}

	return errRecordsGone
}

// recordsStayed reads the build cache again once the prunes ran, one
// listing, and says of each record the user saw that is still there why
// it stayed.
func recordsStayed(ctx context.Context, runner docker.Runner, f core.Finding) ([]core.Stayed, error) {
	now, err := docker.New(runner, placeOf(f)).Cache(ctx)
	if err != nil {
		return nil, err
	}

	built := make(map[string]bool)

	for _, r := range now {
		for _, p := range r.Parents {
			built[p] = true
		}
	}

	var out []core.Stayed

	for _, p := range f.Parts {
		r, ok := now[p.ID]

		reason := stayedKept

		switch {
		case !ok:
			continue
		case r.InUse:
			reason = stayedUsed
		case r.Shared:
			reason = stayedShared
		case built[p.ID]:
			reason = stayedParent
		}

		out = append(out, core.Stayed{Name: p.ID + " " + p.Name, Reason: reason})
	}

	return out, nil
}

func sameTags(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}

	for _, tag := range b {
		if !slices.Contains(a, tag) {
			return false
		}
	}

	return true
}

// dockerRules are the rules whose entries Docker keeps.
var dockerRules = []string{ //nolint:gochecknoglobals // a fixed list
	ruleDockerCache, ruleDockerDangling, ruleDockerImages, ruleDockerContainers, ruleDockerVolumes,
}

// dockerFindings lists what Docker keeps. Nothing is listed when there
// is no Docker. One line says why when Docker is set to use another
// machine (nothing is asked then), when its daemon is not running, or
// when it could not be asked: broom never starts Docker, never dials
// anything but a socket of this Mac, and never touches Docker's files.
func dockerFindings(ctx context.Context, e env.Env, enabled func(string) bool) []core.Finding {
	if !slices.ContainsFunc(dockerRules, enabled) {
		return nil
	}

	runner, ep, err := dockerFor(e)
	if err == nil && !e.Sandboxed && e.Root == "/" {
		err = docker.CheckSocket(ep.Socket)
	}

	var inv docker.Inventory
	if err == nil {
		inv, err = docker.New(runner, ep.Socket).Inventory(ctx)
	}

	switch {
	case errors.Is(err, docker.ErrNotInstalled), ctx.Err() != nil:
		return nil
	case err != nil:
		return []core.Finding{dockerDown(ep, err)}
	}

	place := "unix://" + ep.Socket

	var out []core.Finding

	if enabled(ruleDockerCache) && len(inv.Cache) > 0 {
		out = append(out, cacheFinding(inv.Cache, place))
	}

	for _, img := range inv.Images {
		if f, ok := imageFinding(img, enabled); ok {
			f.Place = place
			out = append(out, f)
		}
	}

	return append(out, listedDocker(inv, enabled, place)...)
}

// cacheFinding is the one finding of the build cache: every record a
// prune may take, each a part, named by what Docker says it is, those
// built on others first.
func cacheFinding(records []docker.Record, place string) core.Finding {
	const short = 12 // as Docker shortens an ID

	f := core.Finding{
		Module: ModuleID, RuleID: ruleDockerCache, Path: dockerCache,
		Name: "Records: " + strconv.Itoa(len(records)),
		Risk: core.RiskSafe, Disposal: core.DisposalCommand, Place: place,
	}

	for _, r := range records {
		label := r.Description
		if label == "" {
			label = r.Type + " " + r.ID[:min(len(r.ID), short)]
		}

		f.Parts = append(f.Parts, core.Part{ID: r.ID, Name: label, Size: r.Size})
		f.Size += r.Size
		f.Files++
	}

	return f
}

// listedDocker are the stopped containers and the unused volumes,
// which broom shows and never removes.
func listedDocker(inv docker.Inventory, enabled func(string) bool, place string) []core.Finding {
	var out []core.Finding

	if enabled(ruleDockerContainers) {
		for _, c := range inv.Stopped {
			f := listedFinding(ruleDockerContainers, dockerContainer+c.ID, c.Name+" ("+c.Image+", "+c.State+")",
				c.Size, "docker container rm "+core.ShellWord(c.ID))
			f.Place = place
			out = append(out, f)
		}
	}

	if enabled(ruleDockerVolumes) {
		for _, v := range inv.Volumes {
			f := listedFinding(ruleDockerVolumes, dockerVolume+v.Name, v.Name, v.Size,
				"docker volume rm "+core.ShellWord(v.Name))
			f.Place = place
			out = append(out, f)
		}
	}

	return out
}

// imageFinding is the finding of an image no container uses, under
// the rule it belongs to.
func imageFinding(img docker.Image, enabled func(string) bool) (core.Finding, bool) {
	if img.Containers != 0 {
		return core.Finding{}, false // used, or Docker did not say
	}

	label := strings.Join(img.Refs, ", ")
	if label == "" {
		const short = len("sha256:") + 12 // as Docker shortens an ID

		label = img.ID[:short]
	}

	if !img.Created.IsZero() {
		label += " · " + img.Created.UTC().Format("2006-01-02")
	}

	f := core.Finding{
		Module: ModuleID, Path: dockerImage + img.ID, Name: label, Size: img.Size, Files: 1,
		Disposal: core.DisposalCommand,
	}

	for _, ref := range img.Refs {
		f.Parts = append(f.Parts, core.Part{ID: ref})
	}

	switch {
	case img.Parent != "" && img.Unsized:
		f.Note = noteParentUnsized
	case img.Parent != "":
		f.Note = noteParent
	}

	switch {
	case img.Dangling && enabled(ruleDockerDangling):
		f.RuleID, f.Risk = ruleDockerDangling, core.RiskSafe
	case len(img.Refs) > 0 && enabled(ruleDockerImages):
		f.RuleID, f.Risk = ruleDockerImages, core.RiskCaution
	default:
		// An image without a name that another image is built on: it
		// stays when that one goes (noprune), and is listed as dangling
		// once nothing is built on it.
		return core.Finding{}, false
	}

	if img.Odd {
		// A name broom does not put into a request: listed, never named.
		f.Stays = stayListed
		f.Note = "Its name has characters broom does not put into a command. To remove it yourself: " +
			"docker image rm --no-prune " + img.ID
	}

	return f, true
}

// noteParent is the note of an image built on another, as the legacy
// builder and a commit make them: broom removes it alone (noprune). Its
// size is its own size less its parent's (docker.Image.Size): what goes
// on the classic store, and less than goes on the containerd store.
const noteParent = "It is built on another image, which stays when it goes; one without a name is then " +
	"listed as a dangling image. On Docker's containerd image store, more than this size may be freed."

// noteParentUnsized is noteParent for an image whose parent's size could
// not be read: its size is then Docker's figure, which on the
// containerd store counts layers of the parent.
const noteParentUnsized = "It is built on another image, which stays when it goes; one without a name is then " +
	"listed as a dangling image. On Docker's containerd image store its size can count layers of the " +
	"image it is built on, so less may be freed."

// listedFinding is a finding of a rule that only lists, with the
// command that removes it, for the user to run.
func listedFinding(rule, path, name string, size int64, command string) core.Finding {
	return core.Finding{
		Module: ModuleID, RuleID: rule, Path: path, Name: name, Size: size, Files: 1,
		Risk: core.RiskCaution, Disposal: core.DisposalNone, Stays: stayListed,
		Note: "broom does not remove this. To remove it yourself: " + command,
	}
}

// dockerDown is the line that says why nothing of Docker is listed,
// with the reason that was established and no other.
func dockerDown(ep docker.Endpoint, err error) core.Finding {
	f := core.Finding{
		Module: ModuleID, RuleID: ruleDockerCache, Path: dockerDaemonPath, Risk: core.RiskCaution,
		Disposal: core.DisposalCommand, Stays: staysNotAsked,
	}

	switch {
	case errors.Is(err, docker.ErrElsewhere):
		f.Name = "Docker here points at another machine"
		f.Note = "Docker is set to use " + core.OneLine(ep.Host) +
			". broom asks only a Docker daemon of this Mac, and asked nothing."
	case errors.Is(err, docker.ErrNotRunning):
		f.Name = "Docker is not running"
		f.Stays = staysNotRunning
		f.Note = "Nothing answers on " + core.OneLine(ep.Socket) + ". broom does not start Docker."
	case errors.Is(err, docker.ErrConfig):
		f.Name = "Docker could not be asked"
		f.Note = "broom could not read Docker's configuration: " + core.OneLine(docker.Reason(err))
	case errors.Is(err, docker.ErrUnsafeSocket), errors.Is(err, docker.ErrVersion):
		f.Name = "Docker could not be asked"
		f.Note = "broom could not ask Docker: " + core.OneLine(docker.Reason(err))
	default:
		f.Name = "Docker did not answer"
		f.Note = "broom could not ask Docker: " + core.OneLine(err.Error())
	}

	return f
}
