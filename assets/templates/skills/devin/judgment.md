## When to reach for wip

Reach for `wip` whenever you are tracking real work — a Matter, a Stage, a
Step — rather than narrating it in chat. Use it to see what is unblocked
(`wip plumbing next`), to check where things stand (`wip plumbing status`), and to record a
write (create, amend, gate) through a verb rather than by editing a file
directly: every write through a verb becomes an event for free, and every
file under `.wip/generated/` is a snapshot from the last `wip plumbing refresh`,
not live state. If a command below refuses with a permission-denied
message pointing at `.wip/generated/`, that is the snapshot saying so —
the fix is a verb call followed by `wip plumbing refresh`, never a file edit.

## Devin invocation

In Devin, this skill is exposed as `/wip` for both user and model invocation.
