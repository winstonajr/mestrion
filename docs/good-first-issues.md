# Good first issues

These starter issues are open on GitHub and labeled `good first issue`:

- [#84 test(backup): add focused exclusion-rule test](https://github.com/winstonajr/mestrion/issues/84)
- [#85 test(backup): verify restore dry-run accounting](https://github.com/winstonajr/mestrion/issues/85)
- [#86 feat(cli): add context-aware restore and backup completion](https://github.com/winstonajr/mestrion/issues/86)
- [#87 docs(skills): add skill preset examples](https://github.com/winstonajr/mestrion/issues/87)

More draft ideas for maintainers to refine and create when needed:

1. **Improve the missing-agent help hint** — include the adapter package or official installation URL for the selected agent; keep both locales consistent.
2. **Document one agent's archive format** — add a concise example of what is included and excluded to `docs/backup.md`.
3. **Add a new ACP agent profile** — follow the steps in `CONTRIBUTING.md`, including model normalization and backup tests.
4. **Translate a small set of CLI messages to a new locale** — add locale selection coverage and document the supported language name.
5. **Add a test for symlink validation edge cases** — cover a relative link within the home and one whose normalized target escapes it.
6. **Add a regression test for `--force` conflicts** — prove a non-force restore preserves existing file contents and force restore replaces them.
