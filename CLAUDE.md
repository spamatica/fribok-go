# Git rules for Claude

- Never run `git commit` (including `--amend`) unless the user explicitly asks for a commit in that message.
- Never run `git push` (any remote, any branch, including `--force`) unless the user explicitly asks for a push in that message.
- Permission is per request: an earlier "commit" or "push" does not authorize later ones.
- Finishing a task, passing tests or having a clean diff is not a reason to commit or push. Leave changes in the working tree and say so.
- This applies to subagents and skills too.
- Merges, rebases and history rewrites that create commits also count as commits. Ask first.
