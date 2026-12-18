# Repository instructions

## Working on code

- Read [README.md](README.md), then a comparable resource or data source and its
  tests in the affected `vkcs/` package. Follow that package's SDKv2 or Plugin
  Framework conventions; keep unrelated migrations and refactoring out of the diff.
- Confirm the Terraform use case and backend API contract. Reuse existing clients,
  validators, helpers, and libraries; justify new abstractions or departures from
  established patterns.

## Terraform behavior

- In Framework Create/Update, use planned values for desired changes; compare with
  prior state in Update. Read configuration when the operation requires it.
- Distinguish unknown, null, and zero values. Choose Required/Optional/Computed
  deliberately; data source attributes that are outputs only should be Computed.
  Reuse schema validators and validate during planning when values are known.
- Keep API requests and state conversions consistent. Refresh observable remote
  values in Read and avoid unnecessary API mutations, while preserving the API's
  update contract. Check that omitted fields, import, and normalization do not
  cause lost settings or perpetual diffs.
- Reuse existing wait/retry helpers. Prefer `retry.StateChangeConf` for polling
  resource state, including Framework resources; justify custom waiting logic.
  Honor context and timeouts, and retry mutations only when the API makes it safe.
- Preserve configuration and state compatibility. For deprecation/removal, follow
  the [HashiCorp procedure](https://developer.hashicorp.com/terraform/plugin/framework/deprecations#provider-data-source-or-resource-removal)
  and agree migration and release timing with maintainers. Deprecation alone does
  not authorize deleting a resource or disabling its lifecycle.

## Tests and checks

- Use `terraform-plugin-testing` and `vkcs/internal/acctest` for resource/data source
  behavior. Follow neighboring tests and keep HCL configurations readable.
- Test the affected lifecycle, including import and a clean plan after apply where
  applicable. A bug fix should include a regression scenario that exposes the
  original failure and checks the user-visible result.
- Unit-test non-trivial provider-owned logic. Do not recreate the testing framework,
  retest library internals, or add tests that merely repeat schema declarations.
- Run `make lint` and `make test` with `TF_ACC` unset for Go changes; run
  `make check_examples` for example changes. For documentation-only changes, check
  links and consistency with the referenced code and commands.
- Use [GNUmakefile](GNUmakefile) and [.github/workflows](.github/workflows) for
  available checks. Read a target's recipe and scripts before running additional
  build, generation, or validation commands; inspect their resulting changes.
- Run relevant acceptance scenarios only in an authorized cloud project: they can
  create costs and delete resources. Preserve the established test environment
  rather than adapting shared tests to a personal deployment. Document prerequisites.
  For value-dependent example validation, check representative plan inputs there;
  `terraform validate` alone may miss conflicts.

## Preparing a pull request

- Follow [Documenting provider](README.md#documenting-provider) and
  [examples/README.md](examples/README.md). Keep resource/data source examples
  separate as `main.tf` / `main-datasource.tf` where both are provided, and point
  templates to the matching example.
- Change documentation and generated code at their source. Regenerate affected
  outputs using the existing tooling; exclude unrelated generation churn.
- Follow the README changelog requirement and use the current unreleased section.
- Write commit messages, pull request titles, and descriptions in English.
- For an AI-assisted commit, add a standalone exact lowercase line `ai-assisted`
  to the commit body.
- Inspect the full diff, PR text, and attached logs for secrets, internal endpoints,
  real project identifiers, and private configuration. Use public examples and
  placeholders.
- Describe the behavior change, compatibility impact, and checks actually run.
  Report skipped or unavailable checks with reasons; do not imply they passed.
- Address review feedback across all affected parts of the change, rerun relevant
  checks, and inspect the complete diff.
