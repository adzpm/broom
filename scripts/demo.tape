# Records docs/broom.gif, the main path through broom, on a sandbox:
#
#   vhs scripts/demo.tape        (from the root of the repository)
#
# The build carries the "demo" tag: it slows the scan and the clean of
# the sandbox down (BROOM_DEMO_PACE), which would be over in a blink
# otherwise. Nothing outside the sandbox is read or changed. The
# recording is in English, whatever language the Mac speaks (BROOM_LANG).

Output docs/broom.gif

Set Shell bash
Set FontSize 14
Set Columns 100
Set Rows 30
Set Padding 16
Set Framerate 24
Set TypingSpeed 0
Env COLORTERM truecolor
Env BROOM_LANG en

Hide
Type "export D=$(mktemp -d) && go build -tags demo -o $D/broom ./cmd/broom && sh scripts/sandbox.sh $D/sandbox >/dev/null && clear"
Enter
Sleep 10s
Type "BROOM_DEMO_PACE=70 BROOM_SANDBOX=$D/sandbox $D/broom"
Enter
Sleep 1s
Show

Sleep 1.8s
Down
Sleep 450ms
Down
Sleep 450ms
Up
Sleep 350ms
Up
Sleep 700ms
Enter
Sleep 3.8s
Down
Sleep 250ms
Down
Sleep 250ms
Down
Sleep 400ms
Space
Sleep 700ms
Down
Sleep 300ms
Space
Sleep 900ms
Type "c"
Sleep 2.4s
Type "y"
Sleep 4.2s
Sleep 2.8s

Hide
Type "q"
Type "chmod -R u+w $D; rm -rf $D"
Enter
