# Repository Instructions

## Shared Maintainer Skills

Before Crabbox work, read [shared skill installation](.agents/skills/AGENTS.md).

## Source comments

Omit explanatory comments in hand-written source. Express intent through names and types. Use a regression test for behavior that callers depend on.

When removing comments, preserve legal and third-party notices, machine directives, required documentation tags, and text that an external tool reads. Preserve runtime strings, docstrings, test fixtures, and generated or vendored code. Remove whitespace left by the deletion.

Keep the interpreter directive on the [local release script](scripts/package-graincrawl-release.sh). Running it prints the supported release command.
