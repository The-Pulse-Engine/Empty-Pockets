# Check staged files before committing

This hook reads regular files from the Git index. If you stage a photo and
then edit it, the hook checks the version you staged. It ignores deletions,
symlinks, submodules and unstaged files. Empty Pockets skips formats it
doesn't recognize.

## Install

Put `pockets` on your PATH. From the root of the repository you want to
protect, run these commands in Bash on Linux or Git Bash on Windows.
Adjust the path to your copy of this example.

```bash
hook=$(git rev-parse --git-path hooks/pre-commit)
mkdir -p "$(dirname "$hook")"
cp -i /path/to/Empty-Pockets/examples/pre-commit/pre-commit "$hook"
chmod +x "$hook"
```

Keep the hook's LF line endings. If you already have a hook, decline the
overwrite and call this script from your existing hook, propagating its
exit status.

## When a commit stops

A leak or a failed check blocks the commit. The hook prints a command
such as `pockets empty -- photos/team\ photo.jpg`. It creates a separate
`team photo.clean.jpg` from the **working copy**. Check any unstaged edits
first. Inspect the clean copy, replace the original if appropriate, stage
the replacement and try the commit again. The hook never edits or stages
your files.
