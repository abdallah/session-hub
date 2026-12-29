# Evidence: Rex in WSL

2026-12-29, blu (WSL2, Ubuntu 20.04), Rex for Windows 1.1.0-preview.4, Claude
Code 2.1.358. The test ran detached with only `HOME`, `SHELL`, and the
watcher's `PATH` set.

```
SESSIONHUB_LIVE_REX=1 SESSIONHUB_LIVE_DIR=~/Code/Personal/session-hub resume.test -test.v -test.run '^TestRexLive$'
--- PASS: TestRexLive
    --- PASS: TestRexLive/new_session (15.69s)
    --- PASS: TestRexLive/tab_in_an_open_session (16.64s)
```

Each case starts Claude with Remote Control, reads its link, runs
`/remote-control` again on a row with no Rex session ID, closes the dialog, and
ends Claude with `/exit`.

Found by this test and not by the fakes:

- Rex looks for a block in one session only, `block inspect` included.
- Claude Code 2.1.358 ends the Remote Control dialog with "esc to close".
- An interactive zsh in a new block stopped partway through `.zshrc`, so hooks
  did not find `node`.

## Rollout

2026-12-29, v0.3.0-48-g957473d on togh and blu, schema v28.

- `TestAuthMatrix` on the merged code: 79 routes x 27 credentials, 0 failures.
- `sessionhub move ID blu --rex` from togh: done. Claude resumed in a new Rex
  session and still knew a word from before the move.
- `sessionhub move ID togh` from Rex: failed in `find clone`, because togh has
  several clones of this repository. The session restarted in Rex on blu. A
  completed move out of Rex is not tested.
- `sessionhub start blu --rex` opened a new Rex session. `--rex=LABEL` opened a
  tab in it.

Known issues, fixed on 2026-12-29 after the rollout:

- A start in a tab reports "started in a new Rex session".
- One of two starts reported "link not seen"; the link was on the screen soon
  after.
