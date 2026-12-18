Work issue #123: the nightly export fails when a customer has no orders.

Before you build:
1. Read the issue and the last three failed runs of the `export` workflow.
2. Reproduce the failure locally with a customer that has no orders.

What to build:
a. A fix that makes the export write an empty file for such a customer.
b. A test that fails without the fix.

In your report, say which run first showed the failure.
