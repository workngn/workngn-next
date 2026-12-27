# Contributing

Start with an [issue](https://github.com/workngn/workngn-next/issues). Include the user journey, the observed problem and how to verify a fix. For a large change, agree on scope with a maintainer before implementation.

Fork the repository, work on a short-lived branch and open a draft pull request linked to its issue. Use one pull request per independently reviewable change. Include the following information.

- What a user can do after the change
- How you verified it and what remains untested
- Any impact on stored work, permissions, costs or compatibility
- Desktop and phone evidence for visible changes, using invented data

Use disposable repositories and simulated providers in automated tests. Never submit local workspaces, personal paths, credentials, private prompts or logs. Keep real model requests out of CI.

Maintainers review the diff and test evidence, resolve failed checks and squash approved changes into main. Automation may assist with reviews and integration. The project owner makes release decisions. Changes to release behavior must include matching documentation.

By submitting a change, you agree to contribute it under the repository's [license](LICENSE).
