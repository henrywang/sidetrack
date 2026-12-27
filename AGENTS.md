# Working on Sidetrack

If `docs/PLAN.md` exists, read it first: what this is for, what's decided, what's next. It is a private file, so never commit it or copy its personal details into tracked files.

- Put rules in `internal/store`, never only in the page or the command, so both agree.
- Database changes go in a new entry at the end of `migrations`. Never edit an old one: people have data.
- Messages say what happened and what to do next, in plain words.
- In the design, pink means "needs you" and nothing else. Labels have no colors.
- Hollow dots are agents, filled dots are the person.
- While testing, set `SIDETRACK_HOME` to a temporary folder. The real tasks are in the default one.
- Before you finish: `just build && just test`, run `just e2e` after page changes, and commit `web/dist` with them.
