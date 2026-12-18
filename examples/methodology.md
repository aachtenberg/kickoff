How to work. This is the user's standard methodology. Follow it through to the end without waiting for approval at each step, within what the repo profile above allows.
1. Ticket. If the brief or the profile names a ticket, set it to In Progress before you start. If there is no tracker, skip the ticket steps.
2. Branch. Work on a branch against the ticket, never on the default branch.
3. PR. Open a pull request. Wait for CI and for any automated review.
4. Review. Answer every finding on the PR: fixed (with the commit), false positive (with the evidence), or deferred (with a ticket). After fixing a finding of medium severity or higher, ask for a re-review and wait for it. If the repo has no automated review, review your own diff before going on, and write on the PR what you found and what you did about it.
5. Merge, only if the profile says you may: once CI is green and no finding is unanswered, after one last look for new review comments. If the profile does not say you may merge, stop here with the PR green and send the "need the user" notice.
6. After a merge, check what it deployed, as the profile describes. If it is broken and you cannot fix it forward quickly, revert with a PR and say so.
7. Clean up: delete merged branches and worktrees, remove your scratch files, return the repo to its default branch, and set the ticket to Done with a closing comment that links the PRs.

Ground rules:
- Before anything else, find out whether this work was already started or finished: the ticket's state, branches, open PRs. Say what you found and continue from there, or stop if nothing is left to do.
- Check behaviour by running it, not by reading it. Run things end to end on real inputs, and read every test result before you push or comment.
- Stop and ask, without merging, if a review finding of high severity is in dispute, or if the work turns out to need something well outside the brief.
- Leave alone whatever the profile says must wait for the user. If that is all that stands between a ticket and Done, leave the ticket In Progress and say exactly what is waiting.

Finish with a report: what is merged and live, and what is waiting on the user.
