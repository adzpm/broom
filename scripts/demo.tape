# Records docs/broom.gif, the main path through broom, on a sandbox:
#
#   vhs scripts/demo.tape        (from the root of the repository)
#
# The home screen with its modules, a scan of the junk cleanup, the
# Developer group with an unavailable simulator ticked, the confirmation
# that names what goes and how (for good, by Docker, to the Trash), and
# what was freed. Then, hidden, four stills for the README's list of
# modules (docs/screenshots): uninstall, disk usage with a snapshot
# selected, project artifacts, application updates.
#
# The build carries the "demo" tag: it slows the scan and the clean of
# the sandbox down (BROOM_DEMO_PACE), which would be over in a blink
# otherwise. The sandbox has the simulated Docker and Xcode of
# scripts/sandbox-containers.sh: nothing outside it is read or changed,
# and no real Docker or simctl is asked. The recording is in English,
# whatever language the Mac speaks (BROOM_LANG). VHS records headless.

Output docs/broom.gif

Set Shell bash
Set FontSize 14
Set Columns 100
Set Rows 30
Set Padding 16
Set Framerate 16
Set TypingSpeed 0
Env COLORTERM truecolor
Env BROOM_LANG en

Hide
Type "export D=$(mktemp -d /tmp/broom-demo.XXXXXX) && go build -tags demo -o $D/broom ./cmd/broom && sh scripts/sandbox.sh $D/sandbox >/dev/null && sh scripts/sandbox-more-junk.sh $D/sandbox >/dev/null && sh scripts/sandbox-containers.sh $D/sandbox >/dev/null && clear"
Enter
Sleep 15s
Type "BROOM_DEMO_PACE=70 BROOM_SANDBOX=$D/sandbox $D/broom"
Enter
Sleep 1s
Show

# The home screen: every module in one list.
Sleep 2.2s

# The junk cleanup: the scan, then every entry with its size.
Enter
Sleep 5.4s

# Fold System junk and Browsers, open Developer, tick the device of
# an unavailable simulator (a device rule's own row takes none).
Left
Sleep 350ms
Down
Sleep 350ms
Left
Sleep 350ms
Down
Sleep 900ms
Down
Sleep 250ms
Down
Sleep 250ms
Down
Sleep 250ms
Down
Sleep 400ms
Right
Sleep 400ms
Down
Sleep 400ms
Space
Sleep 1.2s

# The confirmation names what goes, then the result.
Type "c"
Sleep 3.2s
Type "y"
Sleep 4s

# Stills for the README, from the same sandbox, not in the GIF.
Hide
Escape
Sleep 500ms
Down
Enter
Sleep 3s
Down
Down
Sleep 500ms
Screenshot "docs/screenshots/uninstall.png"
Escape
Sleep 500ms
Down
Down
Down
Down
Enter
Sleep 3s
Type "v"
Sleep 2s
Down
Space
Sleep 600ms
Screenshot "docs/screenshots/disk-usage.png"
Escape
Sleep 300ms
Escape
Sleep 500ms
Down
Enter
Sleep 3s
Screenshot "docs/screenshots/project-artifacts.png"
Escape
Sleep 500ms
Down
Enter
Sleep 3s
Screenshot "docs/screenshots/application-updates.png"
Type "q"
Sleep 1s
Type "chmod -R u+w $D; rm -rf $D"
Enter
Sleep 3s
