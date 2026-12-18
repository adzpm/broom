# Docker and Xcode simulators

The junk cleanup lists what Docker and Xcode's simulators keep, in the
Developer group, next to the Xcode rules. Developers lose tens of
gigabytes to both, and neither is a folder of caches broom could simply
empty.

| Rule | Risk | Goes | What it is |
|---|---|---|---|
| `docker-build-cache` | safe | by the Docker daemon | One entry: the records of the build cache no build uses now and no image shares, named by their IDs. |
| `docker-dangling-images` | safe | by the Docker daemon | Images without a name that no container uses. |
| `docker-unused-images` | caution | by the Docker daemon | Images no container uses, running or stopped. One by one. |
| `docker-stopped-containers` | listed only | nothing | Containers that are not running. |
| `docker-volumes` | listed only | nothing | Volumes no container uses. |
| `simulator-unavailable` | caution | to Trash | Devices whose runtime is not installed: they cannot boot. One by one. |
| `simulator-devices` | caution | to Trash | Every other device, with when it last booted. One by one. |
| `simulator-runtimes` | listed only | nothing | Runtimes, with the devices that use each and the command to remove one yourself. |

The rules that only list are said and counted as every such rule of
broom is (the rule of Ollama's models too): `listed only` in the list of
rules and on their row, each entry `listed only`, toward no total in the
interface, in `broom scan` or in its JSON, and named with `--rule` they
answer with one line that they only list what they find. The engine
refuses every entry of them before anything else.

`broom clean` without `--rule` takes what the interface preselects: the
build cache and the dangling images. Images and devices are each a
judgment of their own: they are never preselected, a press on their
rule's row in the interface takes none of them, naming their rule on the
command line takes nothing (and says so), and the command line takes
them only when named with `--path`, all of them or none:

```sh
broom scan                                       # docker:image/sha256:..., device folders
broom clean --dry-run --path docker:image/sha256:a1b2...
broom clean --path ~/Library/Developer/CoreSimulator/Devices/9B4E6D12-...
```

What Docker keeps is not a file of this Mac, so broom names it for
itself: `docker:build-cache`, `docker:image/<ID>`,
`docker:container/<ID>`, `docker:volume/<name>`; a runtime is
`simctl:runtime/<ID>`. `broom scan` prints that name with what the entry
is called (`docker:image/sha256:a1b2...  (myapp:1.2, myapp:old · 2026-10-01)`),
and `--path` takes it as it is printed.

**A scan runs neither `docker`, nor `ssh`, nor `simctl`.** It reads
Docker's configuration files, asks a Docker daemon of this Mac over its
unix socket, and reads the simulators from the files CoreSimulator keeps
on disk. `simctl` runs only after you confirmed, and only to make
CoreSimulator forget a device broom already moved to the Trash.

## Docker: the one place broom removes through another program

Docker keeps its objects inside its own virtual machine (`Docker.raw` of
Docker Desktop, OrbStack's or Colima's disk). broom cannot move any of
them to the Trash, and moving the disk file would take everything at
once. So this is the one place where broom has another program remove
something, and the rule that keeps its promise is narrow: **broom
removes only what a build or a pull makes again** (records of the build
cache, images), **and only lists the rest** (stopped containers, whose
writable layer may hold data, and volumes, which hold data). A removed
image or record does not go to the Trash, and `broom undo` cannot bring
it back; the confirmation says so, above the list of the exact requests.

### Which daemon: one of this Mac, over its unix socket

broom does not run the `docker` command line: no program found in `PATH`
or anywhere else, no plugin, no credential helper, no `ssh`. It finds the
endpoint `docker` would use the way `docker` finds it, by reading and
without connecting anywhere:

1. `DOCKER_HOST`, when set;
2. otherwise the context named by `DOCKER_CONTEXT`, or else the current
   context of `config.json` (in `DOCKER_CONFIG`, or `~/.docker`), read
   from the context's own `meta.json`;
3. otherwise the default socket, `/var/run/docker.sock`.

broom goes on only when that endpoint is a **unix socket of this Mac**:
an absolute path that leads (links followed, as Docker follows them) to
a socket on a local volume, not a network one, owned by you or by the
system, in folders no other user may change: each folder on the way,
to the link and to what it leads to, belongs to you or to root, and
others may not write to it unless it keeps each entry to its owner (the
sticky bit, as `/tmp` has); its group may only when that is a group of
system accounts (`/private/var/run`, behind `/var/run/docker.sock`,
belongs to root and the group `daemon`, which may write to it). The
check and the dial are two looks at a path, so the dial asks too: once
connected, broom asks the kernel which user the process at the other
end runs as (`LOCAL_PEERCRED`, through `golang.org/x/sys/unix`, without
cgo), and uses the connection only when that is you or root. That proves
who answers on the socket the dial reached, so it is never another
user's socket; it does not prove that the socket reached is the very
file that was checked. The two together hold: only root or you may
change the path between the two looks (the folders), and whatever it
leads to, no other user answers there (the peer). Then:

- An endpoint of another kind (`ssh://`, `tcp://`, a socket of another
  user or on a network volume) is one listed line, *Docker here points at
  another machine*, with where it points. Nothing is dialed.
- Nothing at the socket, or nothing that answers: one line, *Docker is
  not running*, says on which socket nothing answers. broom never starts
  Docker.
- A configuration that cannot be read, or names a context that is not
  there, a socket in a folder others may change, another user on the
  other end, or a daemon that does not speak the version of the API
  broom speaks: one line, *Docker could not be asked*, with why.
- No configuration and no socket at all: Docker is not installed, and
  nothing of it is listed.

Every request goes to exactly that socket, and names it: the
confirmation, the removal log's lines before and after, and the summary
show each request as the `curl` command that sends the same request
over the same socket, for instance

```sh
curl --unix-socket /Users/me/.docker/run/docker.sock -X DELETE -G --data-urlencode noprune=1 http://localhost/v1.44/images/sha256:a1b2...
```

so that you can run or check it yourself. broom sends the requests
itself over that socket (Go's own HTTP client, dialing that path and
nothing else); it does not run `curl`.

**One version of the API.** Every request names version 1.44 of the
Engine API (Docker 25 and later speak it), so that the fields broom
reads mean what they mean in it, whatever a later Docker adds to or
drops from its newest version. broom asks the daemon once a run which
versions it speaks (`GET /version`, the one request without a version),
and asks nothing else of a daemon that does not speak 1.44.

### Reading, as untrusted

`GET /system/df` gives the images (with how many containers use each),
the containers, the volumes and the records of the build cache, with
the records each is built on (which the daemon names `" Parents"`, a
space before the word, and older ones `"Parent"`; broom reads every
spelling); `GET /images/json` with the filter `dangling=true` the
dangling images; `GET /images/<ID>/json` the references of each image
no container uses (the containerd store lists there a reference by
digest of an image pulled by digest).
What the daemon answers is read as untrusted: bounded in size and count,
decoded field by field, names cut to one line, and an ID or a tag that
is not of the form Docker gives them is never put into a request (such
an image is listed and stays, with why).

Sizes are what the daemon reports: an image's own size, a record's
size. After a record goes, the space freed is what the daemon says it
reclaimed; the daemon does not say it for an image, so an image counts
with the size it was listed with.

### Removing

The requests broom may send are a short list of exact shapes, checked
before anything is sent (`docker.Allowed`); every other request is
refused before a connection is made.

- **The build cache** is one entry: every record no build uses and no
  image shares, those built on others first. It goes by
  `POST /build/prune` with the filter `id` set to the records' IDs as
  alternatives, anchored at both ends: `^(<ID>|<ID>|…)$`, up to 100
  records a request. The daemon hands the filter to BuildKit as a
  regular expression that matches anywhere in an ID, so an ID sent bare
  would also take every record whose ID holds it; anchored, the pattern
  matches the records named and no other. The daemon keeps a record while
  another is built on it, and BuildKit prunes again until nothing more
  goes, so a chain named together goes whole, in one request.
  Tried on this Mac's Docker Desktop 29.10.1 with records made for it:
  one request naming a chain of three records, the last of another chain
  and 395 IDs that were not there took exactly those four records and
  left the first record of the other chain. Replayed on the listing of
  that Mac's own 416 records (read only; they were not pruned), the order
  broom names them in leaves none for a second pass.
  A request that left records it named is sent again once a pass took
  something, until a pass takes nothing (`core.Command.Repeat`): a record
  kept because another stood on it goes then. A record that came after
  the scan is never named. Never `docker builder prune --all`, never a
  prune without a filter.
- **An image of one reference, or none**: `DELETE /images/<ID>`, never
  forced, never pruning (`noprune=1`, below).
- **An image of several references**: `DELETE /images/<reference>`, one
  request a reference, every one you saw: its tags, and a reference by
  digest the containerd store keeps for an image pulled by digest (by
  its ID the daemon refuses such an image: "referenced in multiple
  repositories"). Never forced: Docker removes an image of several
  references by ID only when forced. The image goes with its last
  reference. This is all or nothing as far as the daemon allows: right
  before the first request broom asks again that the image goes by
  exactly the references you saw and that no container uses it. The
  daemon takes a reference off an image that keeps others even while a
  container uses it, and refuses only the last; if it refuses one, the
  summary says how many of the requests ran and what the daemon said.
- **Alone**: every removal of an image names `noprune=1` ("Do not delete
  untagged parent images", API 1.44). Without it, an unforced removal
  also takes the images without a name the image is built on, when no
  other image uses them, and no line names them. An image the legacy
  builder made (`DOCKER_BUILDKIT=0`), or a commit, is built on such
  images, on the classic store and on the containerd store alike. With
  `noprune` they stay; one left without a child and without a name is a
  dangling image, which the next scan lists, so every image is seen
  before it goes. A chain of them goes one a clean: each clean of the
  dangling images takes the last one, and the one below it is dangling
  at the next scan. Tried on a GitHub-hosted runner, Docker Engine
  28.0.4, with images built for it (two chains of `FROM busybox` and
  three `RUN` steps each):
  - on the classic store (`overlay2`), `docker rmi`, which prunes, took
    the image and its two parents without a name (3,000,004 bytes freed,
    where the image's own size was 2 bytes); broom's removal took the
    image alone (2 bytes, its size as broom shows it), and two more
    cleans of the dangling images took the two parents (3,000,000 bytes,
    then 2), each the size broom showed;
  - on the containerd store (`io.containerd.snapshotter.v1`) the same:
    `docker rmi` took three images, broom's removal one, and two cleans
    the other two.
- **The size of an image built on another**: on the containerd store
  the listing (`GET /system/df`) leaves out the images without a name
  that others are built on, so it counts none of their layers as
  shared, and the size it gives an image counts the layers of the images
  below it, which stay (8.3 MB for an image whose removal freed 20 kB).
  For an image that names a parent broom reads both images
  (`GET /images/<ID>/json`, one more read for such an image only) and
  shows its own `Size` less its parent's, never more than the
  listing's figure. Tried on a GitHub-hosted runner, Docker Engine
  28.0.4, with the chains above and one whose middle step writes 3 MB
  of zeros; for each image, the size shown (the daemon does not say
  what a removal frees, so it is also what the summary reports), what
  the daemon's disk usage (`LayersSize`) says went, and what `du` of
  `/var/lib/docker` and `/var/lib/containerd` says went:

  | store | image | shown | `LayersSize` | `du` |
  |---|---|---:|---:|---:|
  | classic | the tagged one (2-byte file) | 2 | 2 | 77,824 |
  | classic | below it (3 MB random) | 3,000,000 | 3,000,000 | 3,072,000 |
  | classic | the bottom one (2-byte file) | 2 | 2 | 73,728 |
  | containerd | the tagged one (2-byte file) | 472 | 20,480 | 57,344 |
  | containerd | below it (3 MB random) | 3,002,513 | 3,018,752 | 6,053,888 |
  | containerd | below it (3 MB of zeros) | 6,359 | 3,018,752 | 3,059,712 |
  | containerd | the bottom one, on `busybox` | 2,244,656 | 36,864 | 73,728 |

  - On the classic store the size shown is what goes, to the byte
    (`du` counts the folders and blocks of a layer too).
  - On the containerd store the difference of the two `Size`s is the
    image's own layer as the store keeps it, compressed; its unpacked
    copy goes too. The size shown is then less than goes: about half
    for data that does not compress, far less for data that does. A
    cleaner showing less than it frees is the safe way round, and such
    an image says in its details that more than its size may be freed
    there.
  - An image built on one that was pulled (`busybox` above) is
    different: the pulled image's `Size` counts more than its layers,
    and is above its child's. broom then shows the listing's figure,
    which counts the parent's layers, and the details say that less
    may be freed. An entry says one of the two, never both. This is
    the bottom image of every chain the legacy builder makes on a
    pulled base (its first step, on `FROM <base>`): once it is
    dangling, its size counts the base's layers, which stay, so the
    larger the base, the more it overstates.
  - The test `TestOnADaemonAnImageGoesAloneAndIsSizedAsWhatGoes`
    (`internal/docker/daemon_test.go`) builds such a chain on the
    runner of the Linux check job (classic store) and checks, level by
    level, that broom's removal leaves the parent, that the parent is
    then listed as dangling, and that the size shown is what went. It
    runs only where `BROOM_DAEMON_TEST=hosted-runner`,
    `GITHUB_ACTIONS=true`, `RUNNER_ENVIRONMENT=github-hosted` and
    `RUNNER_OS=Linux` are set, and skips everywhere else; asked for
    that way, it fails when there is no `docker` command or no daemon
    answers. It names what it builds `broom-daemon-test/…`, and
    removes only those, by name.

Never a prune of images, containers, volumes or the system, never
`force`.

### Looking once more, and after

Right before an image goes, broom asks the daemon again: the image must
still be there, with the references you saw, and no container, running
or stopped, may use it or an image built on it. Right before the build
cache goes, one listing says that the daemon still has records of it;
a record a build started using, or an image started sharing, the daemon
itself keeps.

What the run reports is read from the daemon after it, not from its
answers: the image is read again, and the build cache listed once more.
An image still there is not reported removed: the summary says it is
still there and under which references, and it freed nothing. Records
still there are listed with why each stayed (a build uses it, an image
shares it, a record built on it stays, or the daemon kept it), and the
space reported freed is what the daemon said it reclaimed. A prune
whose answer names any record the request did not name stops the run
there, and says so: the daemon did not hold to the filter.

### What the confirmation shows

Hundreds of records named in a few long requests are not read on a
screen: the confirmation shows the build cache as one entry, with the
form of its request, its first three records and how many more there
are, and `v` opens a page with everything that goes in full: every
record, its size and what it is, and every request whole, scrolled like
the confirmation's list. The dry run (`broom clean --dry-run`) and
`broom scan` list every record, and the removal log holds every request
as it was sent. A command is never shortened; it wraps between its
words, never inside one, quoted or not, unless one word alone is wider
than the screen.

### Logged

Each request is written to the removal log
(`~/Library/Logs/broom/removals.jsonl`) before it is sent and again
after, as a state change (`state-start`, `state-done`) with the exact
command; a request whose first line cannot be written is not sent.

What is only listed shows the command that removes it, for you to run
yourself: `docker container rm <ID>`, `docker volume rm <name>`.

## Simulator devices: to the Trash, then simctl forgets them

### Read from disk

broom reads the device set CoreSimulator keeps in the account's home
folder, `~/Library/Developer/CoreSimulator/Devices`: each device's
`device.plist` (its name, runtime and state) and its folder, measured
like any other. The home folder is the one the user database gives the
account (`/usr/bin/id -P`), not `HOME`: CoreSimulator keeps the device set
there whatever `HOME` says. When `HOME` is not that folder, no device is
listed, and one line says so and why.

- A device is listed with its name, its runtime, its size and when it
  last booted (`lastBootedAt` of Xcode 16, `lastUsedAt` of later
  versions; a device that has neither says nothing about it).
- Its `device.plist` says whether it is shut down (state 1). One that is
  booted, or on its way up or down, is listed and stays; one whose state
  the file does not give is listed and stays too, with why.
- A device whose runtime is not installed is in `simulator-unavailable`.
- A device folder that is not a real folder reached through real
  folders, or that you excluded, is not listed.

Simulators are listed only when Xcode's `simctl` is in the developer
folder in use (`xcode-select`, or `DEVELOPER_DIR`): when the command
line tools are selected instead, nothing of the simulators is listed,
since nothing could be done with them.

### Two steps, after you confirmed

A device's data does not come back by itself (an app under development
keeps its data there), so a device goes to the Trash, and `broom undo`
puts it back. Two steps, in a fixed order:

1. **The folder moves to the Trash**, through the engine, logged before
   and after. Right before it moves, broom looks once more, by means
   that start nothing: its `device.plist` must still say shut down, and
   no simulator may run off it (`/bin/ps -axww -o args=` lists the
   processes, and a `launchd_sim` whose arguments hold the device's data
   folder is the device running). When either cannot be known, the
   device stays. broom never asks `simctl` here: that could start the
   simulator service.
2. **simctl forgets the device**, only once the move is done and logged:
   broom checks `xcodebuild -checkFirstLaunchStatus` (see below), asks
   `xcrun simctl list --json devices`, and runs
   `xcrun simctl delete <UDID>` only when simctl lists that device with
   its data at exactly `<the folder that moved>/data`, and nothing is
   there any more. `simctl delete` deletes the data it finds at that
   place for good: had broom told it to forget a device whose data is
   somewhere else, or still there, it would delete it. Otherwise simctl
   is not run, the device stays in the Trash, and the summary says why.

If simctl is not run, or fails, the device stays in the Trash and the
summary says so: Xcode and simctl may still list it until the simulator
service starts again, which a restart of the Mac does.

What was tested on a Mac with Xcode and the iOS 18.4 runtime, on devices
made for the test:

- Moving a device's folder away alone leaves CoreSimulator listing the
  device as available, and booting it fails ("cannot be located on
  disk"). That is why simctl is told to forget it.
- After `simctl delete` of a device whose folder is in the Trash, the
  device is gone from simctl and Xcode, and the folder in the Trash is
  whole.
- After `broom undo` the folder is back, and the simulator service that
  is running does not know it ("Invalid device") until it starts anew. A
  fresh load of the device set (tried with a copy of a device set of its
  own, `simctl --set`) finds the device again, and it boots. broom says
  so after undo. broom never restarts or stops the simulator service.
- A booted device's `device.plist` says state 3, and its `launchd_sim`
  runs with the device's data folder in its arguments.

A paired phone and watch lose their pairing: `simctl delete` drops the
pair from `device_set.plist`, and `broom undo` puts the device back, not
the pair. The confirmation, and the listing of `broom clean`, say so for
a device in a pair: the scan reads the pairs from the device set's
`device_set.plist` (`DevicePairs`, each pair naming its phone as
`companion` and its watch as `gizmo`), from disk, as it reads the
devices, and starts nothing. When that file is there and cannot be read,
it says that a phone or a watch may be paired.

Tried on a GitHub-hosted runner (macOS 15, Xcode with iOS and watchOS
26.2), with a phone and a watch made and paired for the test: deleting
either drops the pair from `device_set.plist` within two seconds, and
nothing else changes in it (`DefaultDevices` keeps naming a default
device that was deleted). Nothing else under
`~/Library/Developer/CoreSimulator` or `~/Library/Logs` goes: the
device's logs, `~/Library/Logs/CoreSimulator/<UDID>`, stay.

### The device's own stores

iOS keeps two stores of its own in a device that ran: its versions store,
`data/.DocumentRevisions-V100`, made on the first boot, and a photo
library, `data/Library/Photos/Libraries/Syndication.photoslibrary`, made
within a minute of running. broom's engine protects those names
everywhere on the Mac (they are Time Machine's and Photos' stores there),
so it would refuse every device that ever ran. The engine makes two
exceptions for them, and only for them, for a device listed in the
device set on disk in that same scan: see
[How removal is kept safe](SAFETY.md#the-exceptions-for-simulator-devices).
A device that holds anything else the engine protects is listed as
staying, with the reason and the command that removes it by hand
(`xcrun simctl delete <UDID>`, which deletes it for good).

## Simulator runtimes: listed only

A runtime takes several gigabytes. broom lists the runtimes Xcode
installed, read from disk: the disk images
`/Library/Developer/CoreSimulator/Images/images.plist` names, each with
the size of its file, and the runtimes installed the old way, as folders
in `/Library/Developer/CoreSimulator/Profiles/Runtimes`. Each says which
devices of the default device set use it, or that none does; devices of
other sets, such as Xcode Previews, are not counted.

broom does not remove a runtime. Each shows the command to remove it
yourself, `xcrun simctl runtime delete <ID>`, which shuts down the
simulators that use it; Xcode downloads a runtime again when it is
needed (Settings, Components). A runtime installed the old way belongs
to root and shows `sudo rm -rf '<path>'`; broom never uses
administrator rights.

A runtime an Xcode of version 14 or older ships inside itself
(`/Applications/Xcode*.app/Contents/Developer/Platforms/*.platform/Library/Developer/CoreSimulator/Profiles/Runtimes`)
is installed as long as that Xcode is: a device of it is no unavailable
simulator. It is part of Xcode, and is not listed.

## Xcode's first launch

When Xcode was updated and not opened since, the first `xcrun simctl`
installs Xcode's system components (`XcodeSystemResources.pkg`) and
restarts the simulator service. A scan never runs simctl, so it cannot
set that off. Before the one simctl step of a confirmed clean, broom asks
`xcodebuild -checkFirstLaunchStatus`, which installs nothing; while Xcode
has components to install, simctl is not run, and the device stays in
the Trash with that reason.

## In a sandbox

`task sandbox` adds a simulated Docker and a simulated Xcode
(`scripts/sandbox-containers.sh`): `docker.json` in the sandbox says what
the stand-in daemon keeps, and the devices and runtimes are files of the
sandbox, read as on a Mac. The stand-in daemon writes its answers from
answers of a real Docker Desktop 29.10.1, recorded byte for byte on
objects made for the recording (`internal/docker/recorded`): each object
it writes has the keys of the recorded one, `" Parents"` included. A sandbox or a test never reaches a real
Docker daemon or the real CoreSimulator: the senders refuse, inside a
test binary, any socket outside the temporary folder and any real
`xcrun`. What was removed is replayed from the sandbox's own removal log.
The stand-in of simctl deletes a device's data when told to forget a
device whose data is still in place, as the real one does: the tests
hand it `os.RemoveAll` (broom's own code removes files only through the
engine), and without it, it fails rather than pretend.
