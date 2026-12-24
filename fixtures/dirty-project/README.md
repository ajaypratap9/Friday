# Synthetic Dirty Project Fixture

Used in Phase 1 drills to verify that temporary project state with uncommitted edits can be simulated and inspected without touching real user repositories or nesting `.git` inside the main workspace.

- `app.txt` holds the baseline committed content.
- `dirty.patch` describes the uncommitted local edit applied inside a temporary test directory during drills.
