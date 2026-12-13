package large

import (
	"path/filepath"
	"strings"
)

// Kind is the type of a file, by its extension.
type Kind int

// Kinds, in display order.
const (
	KindVideo Kind = iota
	KindArchive
	KindDiskImage
	KindInstaller
	KindOther
)

// Kinds lists every kind in display order.
var Kinds = []Kind{KindVideo, KindArchive, KindDiskImage, KindInstaller, KindOther}

// String names the kind for the user.
func (k Kind) String() string {
	switch k {
	case KindVideo:
		return "Video"
	case KindArchive:
		return "Archive"
	case KindDiskImage:
		return "Disk image"
	case KindInstaller:
		return "Installer"
	case KindOther:
		return "Other"
	default:
		return "Other"
	}
}

// Short names the kind for a narrow column.
func (k Kind) Short() string {
	switch k {
	case KindVideo:
		return "video"
	case KindArchive:
		return "archive"
	case KindDiskImage:
		return "image"
	case KindInstaller:
		return "install"
	case KindOther:
		return "other"
	default:
		return "other"
	}
}

var kindByExt = func() map[string]Kind {
	m := make(map[string]Kind)

	add := func(k Kind, exts ...string) {
		for _, e := range exts {
			m["."+e] = k
		}
	}

	add(KindVideo, "mp4", "m4v", "mov", "mkv", "avi", "wmv", "webm", "mpg", "mpeg", "flv", "3gp", "mts",
		"m2ts", "ts", "vob", "ogv", "hevc", "braw", "r3d", "insv", "lrv")
	add(KindArchive, "zip", "tar", "gz", "tgz", "bz2", "tbz", "tbz2", "xz", "txz", "7z", "rar", "zst",
		"lz4", "lzma", "cpio", "xar", "jar", "war", "aar")
	add(KindDiskImage, "dmg", "iso", "img", "toast", "cdr", "sparseimage", "vmdk", "vdi", "vhd", "vhdx",
		"qcow2", "raw", "ova", "ovf", "ipsw")
	add(KindInstaller, "pkg", "mpkg", "xip", "ipa", "apk", "aab", "exe", "msi", "deb", "rpm", "appimage",
		"msix", "snap")

	return m
}()

// kindOf classifies a file name.
func kindOf(name string) Kind {
	ext := strings.ToLower(filepath.Ext(name))

	// "archive.tar.gz" and the like are archives whatever the last part.
	if k, ok := kindByExt[ext]; ok {
		return k
	}

	return KindOther
}
