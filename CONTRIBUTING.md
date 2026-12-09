# Contributing

Thank you for helping Popcan. This file is the same in every public popcan-app repository.

## Before you write code

Open an issue first for anything larger than a small fix, so nobody works on something that will not be merged. Never put the details of a vulnerability, a password, a key or personal data in a public issue. Report a vulnerability with the private report form of the repository's Security tab; where there is none, open an issue that says nothing more than that you need a private channel.

The rules are in [docs/RULES.md](docs/RULES.md), and what is specific to this repository in [AGENTS.md](AGENTS.md). In short: every change comes with its tests and docs, `make check` passes, and the pull request title is one Conventional Commits line.

## Licence

The licence of this repository is in [LICENSE](LICENSE); read it before you use or change the code. Third-party parts keep their own licences and notices. If you add something that is not yours, say where it comes from and under which licence it is.

## Contributor agreement

A pull request from outside the organization needs your acceptance of the [Contributor License Agreement](CLA.md). You keep your authorship and your copyright. You give the Popcan rights holder, Jonas Danila, a permanent licence to use, change, sell and relicense your contribution under any terms, proprietary ones included. The agreement itself governs; this paragraph is only a summary.

You accept once per repository, in your own first pull request there:

1. Read [CLA.md](CLA.md).
2. Add the file `cla/<login>.md`, where `<login>` is your GitHub login in lower case, with exactly this text:

   ```text
   I have read and agree to the Popcan Contributor License Agreement, version 1 (CLA.md).

   GitHub account: <login>
   ```

3. Commit it in the same pull request, from your own account.

The `Contributor agreement` job of the pull request checks the file and prints the exact text when it is missing or different. Add only your own file: a pull request that adds, changes or removes somebody else's fails. Everyone whose work is in a pull request accepts for themselves, in a pull request of their own. If your employer has rights to what you write, get their permission first (section 5 of the agreement).

Members of the popcan-app organization and Dependabot need no file. A member whose membership is private on GitHub may look like an outsider to the job; they make it public or add the file.
