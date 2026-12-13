package uninstall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"howett.net/plist"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// An Info.plist in the old text form (OpenStep). macOS still reads it;
// broom's reader takes XML and binary only.
const openStepInfo = `{
	CFBundleIdentifier = "com.vintage.painter";
	CFBundleName = Painter;
	CFBundleShortVersionString = "3.1";
}
`

// vintage is a fixture with an application whose Info.plist is in the
// old text form, what it left in the Library under its identifier and
// under its name, another application, and a real orphan.
func vintage(t *testing.T, info string) env.Env {
	t.Helper()

	e := envtest.New(t)

	path := e.SysPath("Applications", "Painter.app")
	envtest.Mkdir(t, filepath.Join(path, "Contents"))
	require.NoError(t, os.WriteFile(filepath.Join(path, "Contents", "Info.plist"), []byte(info), 0o644))
	envtest.Write(t, filepath.Join(path, "Contents", "MacOS", "main"), 64*1024)

	install(t, e, "Applications/Editor.app", bundle{id: "com.example.editor"})

	leave(t, e,
		"Caches/com.vintage.painter", "Application Support/com.vintage.painter", "Application Support/Painter",
		"Caches/com.example.editor",
		"Caches/com.gone.sketcher", "Application Support/com.gone.sketcher",
	)

	return e
}

// The reference library reads the old text form, and it is what the
// uninstaller read Info.plist files with before: the fixture is a real
// property list, with the identifier the leftovers are named after.
func TestTheFixtureIsAPropertyListInTheOldTextForm(t *testing.T) {
	var values map[string]string

	format, err := plist.Unmarshal([]byte(openStepInfo), &values)
	require.NoError(t, err)
	assert.Equal(t, plist.OpenStepFormat, format)
	assert.Equal(t, "com.vintage.painter", values["CFBundleIdentifier"])

	e := vintage(t, openStepInfo)

	_, ok := readPlist(e.SysPath("Applications", "Painter.app", "Contents", "Info.plist"))
	assert.False(t, ok, "broom's reader does not take the form")
}

// An application whose Info.plist cannot be read has an identifier
// that is unknown, not absent. It is listed and left alone, nothing
// is offered as its own, and what is named after its identifier is
// not called the leftover of a removed application.
func TestAnApplicationWhoseInfoCannotBeReadIsLeftAlone(t *testing.T) {
	for name, info := range map[string]string{
		"the old text form":  openStepInfo,
		"a broken file":      "<plist><dict><key>",
		"neither form":       "CFBundleIdentifier=com.vintage.painter\n",
		"an empty file":      "",
		"a binary one cut":   "bplist00\xd1\x01",
		"a text form nested": `{ a = ( { b = c; } ); }`,
	} {
		t.Run(name, func(t *testing.T) {
			e := vintage(t, info)
			r := scan(t, e, &fake{})

			apps := discover(e)
			require.Len(t, apps, 2)

			painter := apps[1]
			require.Equal(t, "Painter", painter.name)
			assert.True(t, painter.unread)
			assert.Empty(t, painter.id)
			assert.False(t, apps[0].unread, "the application that can be read is not touched by this")

			// The application is listed, as staying, and with nothing else.
			const rule = "uninstall-painter"

			require.Equal(t, []string{"Painter.app"}, r.labels(rule))

			f := r.find("Painter.app")
			assert.Equal(t, "Info.plist not read", f.Stays)
			assert.Contains(t, f.Note, "could not read its Info.plist")
			assert.Empty(t, r.covers(rule), "its rule declares nothing")
			require.ErrorIs(t, r.verdict("Painter.app"), safedelete.ErrOutsideRoot, "so the engine refuses the bundle")

			// Its data is not offered with it, by identifier or by name...
			for _, label := range []string{
				"Caches/com.vintage.painter", "Application Support/com.vintage.painter", "Application Support/Painter",
			} {
				assert.False(t, r.has(label), label)
			}

			// ...and nothing is called an orphan while it is installed: not
			// its own data, and not what really is one.
			assert.Empty(t, r.labels(orphansID))

			// The application that can be read is offered as ever.
			assert.Contains(t, r.goes(), "Caches/com.example.editor")
			assert.Contains(t, r.goes(), "Editor.app")
		})
	}
}

// Without the application the same leftovers are orphans: it is the
// unread application that holds them back, nothing else in the fixture.
func TestOrphansAreOfferedAgainOnceTheUnreadApplicationIsGone(t *testing.T) {
	e := vintage(t, openStepInfo)

	require.NoError(t, os.RemoveAll(e.SysPath("Applications", "Painter.app")))

	r := scan(t, e, &fake{})

	assert.ElementsMatch(t, []string{
		"Caches/com.vintage.painter", "Application Support/com.vintage.painter",
		"Caches/com.gone.sketcher", "Application Support/com.gone.sketcher",
	}, r.labels(orphansID))
}

// A bundle without an Info.plist is not one that could not be read:
// it says nothing about itself, and is treated as before.
func TestABundleWithoutInfoIsNotUnread(t *testing.T) {
	e := envtest.New(t)
	envtest.Write(t, e.SysPath("Applications", "Bare.app", "Contents", "MacOS", "main"), 4096)

	apps := discover(e)
	require.Len(t, apps, 1)
	assert.False(t, apps[0].unread)

	r := scan(t, e, &fake{})
	assert.Contains(t, r.goes(), "Bare.app")
}

// The screen says why the application is passed over.
func TestTheListSaysThatAnApplicationWasNotRead(t *testing.T) {
	e := vintage(t, openStepInfo)

	s, err := newSurvey(t.Context(), e, config.Config{}, &fake{}, withTools)
	require.NoError(t, err)

	var painter *app

	for _, a := range s.apps {
		if a.name == "Painter" {
			painter = a
		}
	}

	require.NotNil(t, painter)
	assert.Equal(t, blockUnread, painter.block)
	assert.Equal(t, unreadReason, painter.reason)
	assert.False(t, painter.openable(), "there is nothing of it to show")
}

// On the screen the application is marked in the list, enter opens
// nothing for it, and the key for the leftovers of removed
// applications says why there are none to look at.
func TestTheScreenSaysWhyLeftoversAreHeldBack(t *testing.T) {
	e := vintage(t, openStepInfo)
	d := drive(t, e, &fake{})

	assert.Regexp(t, `Painter .*Info\.plist not read`, d.view())

	d.typed("/Painter")
	d.keys("enter", "enter")
	require.Nil(t, d.s.sub, "there is nothing of it to show")
	assert.Contains(t, oneLine(d.view()), "broom could not read its Info.plist")

	d.keys("o")
	require.Nil(t, d.s.sub, "the orphans are not opened")
	assert.Contains(t, oneLine(d.view()),
		"Leftovers of removed applications are not offered while Painter is installed")
}

// oneLine joins the lines of a view, so that a sentence the screen
// wrapped can be looked for.
func oneLine(view string) string {
	return strings.Join(strings.Fields(view), " ")
}
