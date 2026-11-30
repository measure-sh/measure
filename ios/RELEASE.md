# Release

## Measure SDK

To release the iOS SDK, follow the below steps.

1. Go to **Actions → Prepare iOS Release → Run workflow** and enter the version number (e.g. `0.9.0`).
   - The workflow will run the test suite, bump versions in all relevant files, generate the changelog, and open a PR.
2. Review and merge the PR.
3. Push the release tag:
   ```
   git tag ios-v<version>
   git push origin ios-v<version>
   ```
4. Pushing the tag triggers the **Release iOS SDK** workflow, which creates a draft GitHub release with generated release notes. Review the draft in the releases tab and publish it.
