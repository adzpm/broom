package launchd

import (
	"regexp"
	"strconv"
	"strings"
)

// The lines of launchctl print that State reads. They sit one level
// deep in the description of a service; deeper lines of the same
// name belong to its endpoints.
var (
	stateLine    = regexp.MustCompile(`(?m)^\tstate = (.+)$`)
	pidLine      = regexp.MustCompile(`(?m)^\tpid = (\d+)$`)
	lastExitLine = regexp.MustCompile(`(?m)^\tlast exit code = (.+)$`)
	pathLine     = regexp.MustCompile(`(?m)^\tpath = (/.+)$`)
)

// parseState reads what it can from the output of launchctl print
// for a service. The form of that output is not promised by
// launchctl, so a line that is missing is simply not reported.
func parseState(stdout string) State {
	var st State

	if m := pidLine.FindStringSubmatch(stdout); m != nil {
		pid, err := strconv.Atoi(m[1])
		if err == nil && pid > 0 {
			st.PID, st.Running = pid, true
		}
	}

	if m := stateLine.FindStringSubmatch(stdout); m != nil && strings.TrimSpace(m[1]) == "running" {
		st.Running = true
	}

	if m := lastExitLine.FindStringSubmatch(stdout); m != nil {
		st.LastExit = strings.TrimSpace(m[1])
	}

	if m := pathLine.FindStringSubmatch(stdout); m != nil {
		st.Path = m[1]
	}

	return st
}

// disabledLine is one entry of launchctl print-disabled:
//
//	"com.example.agent" => disabled
//
// Older systems print true and false for disabled and enabled.
var disabledLine = regexp.MustCompile(`(?m)^\s*"(.+)" => (\w+)\s*$`)

// parseDisabled returns the labels launchctl print-disabled reports
// as disabled.
func parseDisabled(stdout string) map[string]bool {
	disabled := make(map[string]bool)

	for _, m := range disabledLine.FindAllStringSubmatch(stdout, -1) {
		if m[2] == "disabled" || m[2] == "true" {
			disabled[m[1]] = true
		}
	}

	return disabled
}

// SignStatus tells what codesign said about a path.
type SignStatus int

const (
	// SignUnknown means codesign could not be asked, or said
	// something this package does not understand.
	SignUnknown SignStatus = iota
	// SignSigned means the code carries a signature. Whether it is
	// valid was not checked.
	SignSigned
	// SignUnsigned means the code is not signed at all.
	SignUnsigned
	// SignMissing means there is nothing at the path.
	SignMissing
)

// Signature is what the signature of a program says about who made
// it. codesign -dv displays and verifies nothing: the names are those
// inside the certificates the signer attached, and anybody can make a
// certificate of any name. A name is therefore reported only when the
// chain of certificates is the one Apple issues, ending in Apple's
// root; and even then it is what the signature says, not something
// broom has checked.
type Signature struct {
	Status SignStatus
	// Identifier is the signing identifier, usually the bundle
	// identifier: "com.docker.docker".
	Identifier string
	// TeamID is the developer team: "9BNSXJN65R". Empty for Apple's
	// own code and for ad-hoc signatures.
	TeamID string
	// Authority is the first certificate of the chain:
	// "Developer ID Application: Docker Inc (9BNSXJN65R)".
	Authority string
	// Chain are all certificates of the chain, the signer's first.
	Chain []string
	// Adhoc is a signature made without a certificate: it names
	// nobody.
	Adhoc bool
}

// The certificates of Apple's chains, by the names codesign prints.
const (
	appleRoot       = "Apple Root CA"
	appleCodeCA     = "Apple Code Signing Certification Authority"
	appleSoftware   = "Software Signing"
	appleSoftwareOS = "macOS Software Signing"
)

// Issued reports whether the chain has the shape of one Apple issues:
// a signer, at least one certificate authority, and Apple's root at
// the end. A certificate somebody made alone has no such chain.
func (s Signature) Issued() bool {
	const shortest = 2

	return s.Status == SignSigned && len(s.Chain) >= shortest && s.Chain[len(s.Chain)-1] == appleRoot
}

// Apple reports whether the signature is the one Apple's own software
// carries: Apple's software signing certificate, under Apple's code
// signing authority, under Apple's root.
func (s Signature) Apple() bool {
	const length = 3

	return s.Issued() && len(s.Chain) == length &&
		(s.Chain[0] == appleSoftware || s.Chain[0] == appleSoftwareOS) && s.Chain[1] == appleCodeCA
}

// Developer is the name in the signing certificate: "Docker Inc" for
// "Developer ID Application: Docker Inc (9BNSXJN65R)". Empty when the
// signature names nobody, or names somebody without a chain to Apple.
func (s Signature) Developer() string {
	switch {
	case !s.Issued():
		return ""
	case s.Apple():
		return "Apple"
	}

	_, name, found := strings.Cut(s.Authority, ": ")
	if !found {
		return s.Authority
	}

	if open := strings.LastIndex(name, " ("); open > 0 && strings.HasSuffix(name, ")") {
		name = name[:open]
	}

	return name
}

// Team is the developer team of the signature, when its chain leads
// to Apple; a team in a certificate somebody made alone is only text.
func (s Signature) Team() string {
	if !s.Issued() {
		return ""
	}

	return s.TeamID
}

// parseSignature reads the output of codesign -dv --verbose=2, which
// goes to standard error.
func parseSignature(out Output) Signature {
	text := out.Stderr + "\n" + out.Stdout

	if out.Exit != 0 {
		switch {
		case strings.Contains(text, "not signed at all"):
			return Signature{Status: SignUnsigned}
		case strings.Contains(text, "No such file or directory"):
			return Signature{Status: SignMissing}
		default:
			return Signature{Status: SignUnknown}
		}
	}

	sig := Signature{Status: SignSigned}

	for line := range strings.SplitSeq(text, "\n") {
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}

		switch key {
		case "Identifier":
			sig.Identifier = value
		case "TeamIdentifier":
			if value != "not set" {
				sig.TeamID = value
			}
		case "Authority":
			if sig.Authority == "" {
				sig.Authority = value
			}

			sig.Chain = append(sig.Chain, value)
		case "Signature":
			sig.Adhoc = value == "adhoc"
		}
	}

	return sig
}
