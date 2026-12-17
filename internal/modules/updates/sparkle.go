package updates

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
)

// An application that updates itself with Sparkle names its feed (an
// appcast, RSS with Sparkle's own elements) in Info.plist under
// SUFeedURL. broom reads the feed as Sparkle would decide on it: the
// newest item of the default channel, for macOS, that this Mac can run,
// its sparkle:version compared with the application's CFBundleVersion.
// What comes back is untrusted: the reader is bounded in size (by the
// fetch), depth, items and text, does not expand entities, and never
// renders the release notes.

// sparkleNS is the namespace of Sparkle's elements and attributes.
const sparkleNS = "http://www.andymatuschak.org/xml-namespaces/sparkle"

// Limits of what one feed may cost to read.
const (
	maxFeedDepth  = 32
	maxFeedItems  = 2000
	maxFeedTokens = 400_000
	// maxFeedText bounds the text kept of one element.
	maxFeedText = 2048
)

// Why a feed could not be read.
var (
	errFeedLimits = errors.New("the feed is nested too deep or lists too much")
	errNotFeed    = errors.New("the answer is not an appcast")
)

// appcastItem is one release a feed lists, as far as broom reads it.
type appcastItem struct {
	// Version is sparkle:version, the version updaters compare (the
	// counterpart of CFBundleVersion); Short is
	// sparkle:shortVersionString, the one a person reads.
	Version, Short string
	// MinSystem and MaxSystem bound the versions of macOS it runs on.
	MinSystem, MaxSystem string
	// Hardware lists what the Mac must have: "arm64".
	Hardware []string
	// Channel is set for an item of a channel other than the default
	// one (beta, nightly): Sparkle offers it only to who asked for it.
	Channel string
	// OS is the operating system of the download: "macos" or empty for
	// macOS, "windows" for another.
	OS string
	// Notes is the link to the release notes.
	Notes string
}

// parseAppcast reads the items of a feed.
func parseAppcast(data []byte) ([]appcastItem, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	// Strict, without entities of the document's own: an undefined
	// entity is an error, and nothing is fetched from anywhere.
	d.Strict = true
	d.Entity = nil

	var r feedReader

	for tokens := 0; ; tokens++ {
		if tokens >= maxFeedTokens {
			return nil, errFeedLimits
		}

		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return nil, err
		}

		if err := r.take(tok); err != nil {
			return nil, err
		}
	}

	if !r.rss {
		return nil, errNotFeed
	}

	return r.items, nil
}

// feedReader keeps what reading a feed has seen so far.
type feedReader struct {
	items []appcastItem
	item  *appcastItem
	stack []xml.Name
	text  strings.Builder
	rss   bool
}

// take reads one token of the feed.
func (r *feedReader) take(tok xml.Token) error {
	switch t := tok.(type) {
	case xml.StartElement:
		return r.start(t)
	case xml.EndElement:
		return r.end()
	case xml.CharData:
		if r.text.Len()+len(t) <= maxFeedText {
			r.text.Write(t)
		}
	}

	return nil
}

func (r *feedReader) start(t xml.StartElement) error {
	if len(r.stack) >= maxFeedDepth {
		return errFeedLimits
	}

	r.stack = append(r.stack, t.Name)
	r.text.Reset()

	switch {
	case len(r.stack) == 1:
		r.rss = t.Name.Local == "rss"
	case t.Name.Local == "item" && r.item == nil:
		if len(r.items) >= maxFeedItems {
			return errFeedLimits
		}

		r.item = &appcastItem{}
	case r.item != nil && t.Name.Local == "enclosure":
		enclosure(r.item, t.Attr)
	}

	return nil
}

func (r *feedReader) end() error {
	if len(r.stack) == 0 {
		return errNotFeed
	}

	name := r.stack[len(r.stack)-1]
	r.stack = r.stack[:len(r.stack)-1]

	switch {
	case r.item == nil:
	case name.Local == "item":
		r.items = append(r.items, *r.item)
		r.item = nil
	case sparkle(name):
		element(r.item, name.Local, untrusted(r.text.String()))
	}

	r.text.Reset()

	return nil
}

// sparkle reports whether a name is Sparkle's: in its namespace, or
// with its usual prefix where a feed forgot to declare it: the decoder
// leaves a prefix nobody declared in Space.
func sparkle(name xml.Name) bool {
	return name.Space == "sparkle" || name.Space == sparkleNS
}

// element takes one of Sparkle's elements of an item. The elements of
// Sparkle 2 win over the attributes of the enclosure.
func element(item *appcastItem, local, value string) {
	switch local {
	case "version":
		item.Version = value
	case "shortVersionString":
		item.Short = value
	case "minimumSystemVersion":
		item.MinSystem = value
	case "maximumSystemVersion":
		item.MaxSystem = value
	case "hardwareRequirements":
		for h := range strings.SplitSeq(value, ",") {
			if h = strings.TrimSpace(h); h != "" {
				item.Hardware = append(item.Hardware, h)
			}
		}
	case "channel":
		item.Channel = value
	case "releaseNotesLink", "fullReleaseNotesLink":
		if item.Notes == "" {
			item.Notes = value
		}
	}
}

// enclosure takes Sparkle's attributes of the download.
func enclosure(item *appcastItem, attrs []xml.Attr) {
	for _, a := range attrs {
		if !sparkle(a.Name) {
			continue
		}

		value := untrusted(a.Value)
		if len(value) > maxFeedText {
			continue
		}

		switch a.Name.Local {
		case "version":
			if item.Version == "" {
				item.Version = value
			}
		case "shortVersionString":
			if item.Short == "" {
				item.Short = value
			}
		case "os":
			item.OS = value
		}
	}
}

// fits reports whether this Mac can run what an item offers: the
// default channel, macOS, the versions of macOS it names, and the
// hardware. What the Mac is not known to be is not held against an
// item: an unknown version of macOS passes. It also says the version
// of macOS an item needs when that alone holds it back.
func (it appcastItem) fits(m machine) (bool, string) {
	switch {
	case it.Channel != "", it.OS != "" && !strings.EqualFold(it.OS, "macos"):
		return false, ""
	case older(m.system, it.MinSystem):
		return false, it.MinSystem
	case older(it.MaxSystem, m.system):
		return false, ""
	case slices.ContainsFunc(it.Hardware, func(h string) bool { return strings.EqualFold(h, "arm64") }) &&
		m.arch != "" && m.arch != "arm64":
		return false, ""
	default:
		return true, ""
	}
}

// older reports whether version a is known to be older than b.
func older(a, b string) bool {
	return a != "" && b != "" && numbered(a) && numbered(b) && compareVersions(a, b) < 0
}

// shown is the version of an item as a person reads it.
func (it appcastItem) shown() string {
	if it.Short != "" {
		return it.Short
	}

	return it.Version
}

// sparkleVerdict is what a feed says about one installed application.
type sparkleVerdict struct {
	// best is the newest item this Mac can run; nil when there is none.
	best *appcastItem
	// newer is set when the best is newer than what is installed.
	newer bool
	// needs is the version of macOS a newer item than the best asks
	// for, when one is held back for that.
	needs string
	// needsShown is that newer item's version.
	needsShown string
	// compared is false when nothing in the feed could be compared with
	// the application: the feed and the application number their
	// versions in ways that cannot be put side by side.
	compared bool
}

// judge compares the items of a feed with an installed application,
// like with like: sparkle:version with CFBundleVersion when the feed
// numbers its items so, and only when none of its items has a
// sparkle:version, the short version with CFBundleShortVersionString.
// Items are ordered among themselves by the same version, so that a
// build number never outranks a marketing version.
func judge(items []appcastItem, build, short string, m machine) sparkleVerdict {
	var (
		v    sparkleVerdict
		held *appcastItem
		key  = likeWithLike(items, build, short)
	)

	for i := range items {
		it := &items[i]
		if _, _, ok := key(*it); !ok {
			continue
		}

		v.compared = true

		switch fit, needs := it.fits(m); {
		case fit:
			v.best = newest(v.best, it, key)
		case needs != "":
			held = newest(held, it, key)
		}
	}

	if v.best != nil {
		mine, installed, _ := key(*v.best)
		v.newer = compareVersions(mine, installed) > 0
	}

	v.needs, v.needsShown = heldBack(held, v.best, key)

	return v
}

// versionKey gives the version an item is compared by, and the
// installed version it is compared with; false for an item that has no
// such version.
type versionKey func(it appcastItem) (string, string, bool)

// likeWithLike chooses what a feed is compared by: sparkle:version
// against CFBundleVersion when the application has one and an item of
// the feed has one, the short versions otherwise.
func likeWithLike(items []appcastItem, build, short string) versionKey {
	byBuild := numbered(build) && slices.ContainsFunc(items, func(it appcastItem) bool { return numbered(it.Version) })

	return func(it appcastItem) (string, string, bool) {
		switch {
		case byBuild && numbered(it.Version):
			return it.Version, build, true
		case !byBuild && numbered(it.Short) && numbered(short):
			return it.Short, short, true
		default:
			return "", "", false
		}
	}
}

// newest is the newer of two items, either of which may be nil.
func newest(a, b *appcastItem, key versionKey) *appcastItem {
	if a == nil {
		return b
	}

	kb, _, _ := key(*b)
	ka, _, _ := key(*a)

	if compareVersions(kb, ka) > 0 {
		return b
	}

	return a
}

// heldBack names the newest item this Mac cannot run for its version of
// macOS, when it is newer than both the best item and the installed
// copy: the version of macOS it needs, and its version.
func heldBack(held, best *appcastItem, key versionKey) (string, string) {
	if held == nil {
		return "", ""
	}

	kh, installed, _ := key(*held)

	if best != nil {
		if kb, _, _ := key(*best); compareVersions(kh, kb) <= 0 {
			return "", ""
		}
	}

	if compareVersions(kh, installed) > 0 {
		return held.MinSystem, held.shown()
	}

	return "", ""
}
