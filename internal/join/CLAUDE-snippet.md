## Reporting progress to sessionhub

The `sessionhub` MCP server gives you tools for progress and tasks. Use them so I can see what a session
is doing from the sessionhub dashboard or the herdr sidebar without opening it.

- Call `report_progress` when you finish a task, when you start a task that
  will take a while, and when you are blocked waiting on me or on something
  external. Fill `done`, `in_flight`, and `waiting_on` with short one-line
  items, and use an empty list when a category has nothing. Put anything else in
  `note`.
- Call `set_title` once the session has a clear purpose, and again if the
  purpose changes. Use a few words, for example "fix CI token rotation".
- Record human-level work (a ticket, an email or chat request, a bug you
  were asked to fix) with `sessionhub note "<text>"`: one note when you start, with the
  ticket ref if there is one (`systemsdev-12345`, `MR !1234`), and one
  starting with `done:` when you finish. sessionhub turns notes into tasks.
  Use `propose_task` and `propose_done` only when you cannot run shell
  commands. No notes for steps inside a piece of work.
- When I ask you to park, save, or remember an idea for later, run
  `sessionhub idea "<idea>"` and carry on with the current work.
- When a prompt must run later or on a cron schedule and survive this session,
  run `sessionhub schedule add "<UTC time or cron>" -m "<prompt>"` instead of
  `CronCreate`.
- Call `propose_knowledge` when I correct a fact about the environment, state a
  convention, or a decision is made. Pick the narrowest true scope, and write
  names of secrets only, never values.
- Call `search_knowledge` before you ask me where something is or how something
  is done.

If a sessionhub tool reports that the server is unreachable, carry on with your work.
The report is queued and sent later.
