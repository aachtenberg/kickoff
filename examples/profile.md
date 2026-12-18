About this repo (my-app):
- Tracker: GitHub issues on example/my-app. "In Progress" is the label `in progress`; closing the issue is Done.
- Review: every PR gets an automated review as a PR comment within a few minutes. To run it again after a fix, comment /review on the PR.
- Merge: you may merge (squash).
- After a merge, check the `deploy` workflow run and that https://my-app.example.com/health answers 200.
- Waits for the user: database migrations, releases, and anything done to production by hand.
