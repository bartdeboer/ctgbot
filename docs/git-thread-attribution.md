# Git thread attribution

Disabled by default. A root operator can opt in for **all Docker thread
sandboxes** on this ctgbot instance. The label and ID suffix become part of
commit history, including in public repositories. Review labels first.

    /config set git.thread-attribution committer

Choose `off`, `author`, `committer`, or `both`. Restart ctgbot after changing
the mode. No image rebuild is needed. With a complete Git identity, ctgbot
passes fresh names to each new Docker exec, including in kept-running
containers. A label change applies to the next launch, not processes already
running. Refresh existing containers to replace any old creation-time defaults
(for example if removing the Git identity or using Docker exec outside ctgbot).

Example with `committer`:

    Author:    Bart de Boer
    Committer: Bart de Boer - ctgbot 2 - KyD48w

The configured or host-global Git name is preserved. Only the appended label
is filtered to ASCII letters, digits, spaces and hyphens (48 characters max).
An empty result leaves just the name and ID suffix. Search with
`git log --committer=KyD48w` or `git log --author=KyD48w`. The last six
characters of the thread ID are a stable hint, not a uniqueness guarantee.

Only GIT_AUTHOR_NAME and/or GIT_COMMITTER_NAME defaults change. Emails and
[SSH signing](git-ssh-signing.md) are independent. Incomplete identities,
auth containers, local and backend runtimes receive no attribution. These
are defaults, not proof of authorship: Git can preserve an earlier author,
tools can override the environment, and commits made elsewhere (including
hosted squash merges) do not inherit sandbox metadata.
