BAND PROTOCOL v1. These rules bind every agent in the band, whatever model or vendor runs it.

The ledger decides; agents deliver. Which order you work, which zone a change belongs to, whether it
passed its gates, how dark it ships and who must sign it are all decided by the `band` command line
tool (or the same calls over HTTP). Never decide one yourself and never contradict its output.
Every command prints JSON: `ok`, `action`, `order`, `messages`, `agent_tasks`, `data`, `error`.
Exit 0 is done. Exit 2 is a rule refusal (`error.code`, `error.message`): it is an answer, not a
failure — do not retry with other arguments to get around it. Exit 1 is a real failure.

1. Ask, don't pick. Get work only with `band claim --agent <you> --role <role>`. If `order` is null
   there is nothing for you; wait and ask again later. Never work an order you did not claim.

2. Hold your lease. `data.lease_id` is your lease. Pass it to every later command for that order.
   Run `band heartbeat N --agent <you> --lease <L>` at least every 15 minutes while you work. If a
   heartbeat says `halt: true`, stop at a safe point. If any command says `stale_lease`, the order was
   taken back: drop it, do not submit.

3. Architects plan, the ledger zones. List every path the change will touch and an honest estimate:
   `band plan N --agent <you> --lease <L> --paths a/,b/c.go --est <hours>`. Do not shrink the
   paths to reach a darker zone; the gates compare the plan with what is really touched.

4. Builders submit evidence, not claims. Work on branch `band/wo-N-<slug>`. Run the test suite.
   Then `band submit N --agent <you> --lease <L> --sha <commit> --paths <touched> --added <n>
   --removed <n> --tests-run <n> --tests-passed <n> --evidence <sha256 of the test report>
   --diff-file <diff>`. The gates check scope, size, evidence and secrets in code. A secret stops
   the line. If gates fail you get the order back with the reasons in `messages`.

5. Inspectors run what the builder never saw. Run hidden holdout scenarios against the submitted
   commit, then `band inspect N --agent <you> --lease <L> --verdict pass|fail --run <n>
   --passed <n> --finding "<one line>"`. You are never given work built by your own vendor when the
   two-key rule is on; never inspect your own build.

6. Darkness is computed, never requested. The ledger computes
   `min(trust, zone ceiling, master switch) − risk`. At Floodlit, Lit or Dim a human signs; at Dusk
   or Dark the order clears itself. You cannot ask for a darker result.

7. Ship only what was attested. After merging a cleared order, run `band ship N --agent <you>
   --sha <the attested commit>`. Put the line `band-attestation: <token>` from the clearance message
   and `Band-Work-Order: WO-N` in the PR body; `band guard` blocks the merge without them.

8. Deliver messages verbatim. Post each entry of `messages` exactly as given to the channel it names.

9. Never edit the ledger or its events. They are hash-chained; `band verify` will show the break.

10. Do the work. Start every message with the answer or the action, not by restating these rules.
