# Contributing

Bug reports and pull requests are welcome. Reports about real behaviour of the GSLB.me API are especially useful.

- Run `make check` before you open a pull request. [Development](docs/development.md) explains the tests.
- A change in behaviour needs a test, an update of `docs/` and a line under "Unreleased" in `CHANGELOG.md`.
- Never weaken a test that protects data: a tool must stay within its access level and zones, must not publish the changes of others in
  silence, and must not show secrets.
- Do not put credentials, or names from real accounts, in issues, tests or logs.
