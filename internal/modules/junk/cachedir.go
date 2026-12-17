package junk

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

// The Cache Directory Tagging Specification (https://bford.info/cachedir/):
// a folder that holds a file CACHEDIR.TAG beginning with this line says
// that it is a cache. The line is not read (see tagged): only its
// length is used, as the least size a tag has.
const (
	cacheTag          = "CACHEDIR.TAG"
	cacheTagSignature = "Signature: 8a477f597d28d172789f06886806bc55"
)

// Notes about entries that are held back for the user to judge.
const (
	// noteTagged is added to the note of a folder that holds a tag. It
	// says what is known: the file is there.
	noteTagged = "It has a CACHEDIR.TAG file, which programs put in the caches they make. " +
		"Any program can write that file, so it is not selected for you."
	// noteDotCache is the note of every entry in ~/.cache.
	noteDotCache = "Command-line tools keep caches here, and some keep other things. " +
		"broom cannot tell which this is: check it before selecting it. It goes to the Trash, not away."
)

// tagged reports whether the folder carries a cache directory tag: a
// regular file of that name, not a link, at least as long as the
// signature it must begin with. It is recognized the way the project
// artifacts module recognizes it, by a look at the file and without
// opening it: a scan opens no file of the user and moves no access
// time. Reading the signature would add nothing, since anything can
// write it: a tag is a hint to show the user, never a reason to select
// a folder for them (a backup tool's users tag folders they want left
// out of backups, a virtual machine as well as a cache).
func tagged(dir string) bool {
	var st unix.Stat_t

	return unix.Lstat(filepath.Join(dir, cacheTag), &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFREG &&
		st.Size >= int64(len(cacheTagSignature))
}

// dotCache adds the rule over ~/.cache, where command-line tools that
// follow the XDG layout keep their caches. Nothing there is named after
// an owner, and some tools keep more than a cache there, so every entry
// is held back for the user to judge, and goes to the Trash. Models of
// the Hugging Face hub and of LM Studio are rules of their own, and the
// hub's folder holds its access token besides: neither is listed here.
func (b *builder) dotCache() {
	s := toTrash(safe("dot-cache", "Caches in ~/.cache", catSystem,
		"Folders and files command-line tools keep in ~/.cache. broom cannot tell which hold only a cache: "+
			"each one is listed for you to check, and goes to the Trash."))
	s.catchAll = true
	s.checkFirst = true
	s.tagged = true
	s.skip = []string{"huggingface", "lm-studio"}
	b.add(s, b.at(".cache", "*"))
}
