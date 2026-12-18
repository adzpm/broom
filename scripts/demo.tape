# Records docs/broom.gif, the main path through broom, on a sandbox:
#
#   vhs scripts/demo.tape        (from the root of the repository)
#
# The home screen with its modules, a scan of the junk cleanup, the
# Developer group with an unavailable simulator's device ticked, the
# confirmation that names what goes and how, the clean, and what was
# freed. Then, hidden, four stills for the README's list of modules
# (docs/screenshots): uninstall, disk usage with a snapshot selected,
# project artifacts, application updates.
#
# The build carries the "demo" tag (see docs/DEVELOPMENT.md): it slows
# the scan and the clean of the sandbox down (BROOM_DEMO_PACE), shows a
# fixed disk instead of this Mac's, and leaves out the sandbox chip. The
# sandbox has the simulated Docker and Xcode of
# scripts/sandbox-containers.sh: nothing outside it is read or changed,
# and no real Docker or simctl is asked. The recording is in English,
# whatever language the Mac speaks (BROOM_LANG). VHS records headless.
# An interrupted recording leaves its /tmp/broom-demo.* folder behind.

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

# Build, make the sandbox, and start broom in one command: broom starts
# only once the build and the sandbox are ready.
Hide
Type "export D=$(mktemp -d /tmp/broom-demo.XXXXXX) && go build -tags demo -o $D/broom ./cmd/broom && sh scripts/sandbox.sh $D/sandbox >/dev/null && sh scripts/sandbox-more-junk.sh $D/sandbox >/dev/null && sh scripts/sandbox-containers.sh $D/sandbox >/dev/null && clear && BROOM_DEMO_PACE=55 BROOM_SANDBOX=$D/sandbox $D/broom"
Enter
Wait+Screen@180s /Application updates/
Wait+Screen@30s /163 GB free of 494 GB/
Sleep 300ms
Show

# The home screen: every module in one list.
Sleep 1.8s

# The junk cleanup: the scan, then every entry with its size.
Enter
Wait+Screen@30s /3\.7 GB +SELECTED 24 OF/
Sleep 600ms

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
Wait+Screen@10s /SELECTED 25 OF/
Sleep 1s

# The confirmation names what goes, then the clean and its result: the
# freed space counts up for about two seconds, then stays on screen to
# be read, about three seconds. Each screen is shown once its figures
# have settled (the free space of the main screen counts up from zero
# too).
Type "c"
Sleep 2.8s
Type "y"
Wait+Screen@30s /DONE/
Sleep 5.2s

# Stills for the README, from the same sandbox, not in the GIF.
Hide
Escape
Sleep 800ms
Down
Sleep 300ms
Enter
Sleep 3s
Down 8
Sleep 800ms
Screenshot "docs/screenshots/uninstall.png"
Escape
Sleep 800ms
Down
Sleep 200ms
Down
Sleep 200ms
Down
Sleep 200ms
Down
Sleep 300ms
Enter
Sleep 3s
Type "v"
Sleep 2s
Down
Sleep 300ms
Space
Sleep 300ms
Down 3
Sleep 800ms
Screenshot "docs/screenshots/disk-usage.png"
Escape
Sleep 800ms
Escape
Sleep 800ms
Down
Sleep 300ms
Enter
Sleep 3s
Screenshot "docs/screenshots/project-artifacts.png"
Escape
Sleep 800ms
Down
Sleep 300ms
Enter
Sleep 3s
Screenshot "docs/screenshots/application-updates.png"
Type "q"
Sleep 1s
Type "chmod -R u+w $D; rm -rf $D"
Enter
Sleep 3s
