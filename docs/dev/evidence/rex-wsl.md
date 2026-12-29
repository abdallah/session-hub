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

Not checked yet: a move from togh, which needs the new server and watchers.
