# Release

```mermaid
graph LR
    A["1. Run Prepare Flutter\nRelease workflow (manual)"]:::manual --> B["2. Review & merge\nPR (manual)"]:::manual
    B --> C["3. Tag & push\n(manual)"]:::manual
    C --> D[Publish to pub.dev]:::auto
    D --> E[Create draft\nGitHub Release]:::auto
    D --> F[Trigger prepare-next\nworkflow]:::auto
    E --> G["4. Publish\nGitHub Release (manual)"]:::manual
    F --> H["5. Review & merge\nprepare-next PR (manual)"]:::manual

    classDef manual fill:#fff3cd,stroke:#856404
    classDef auto fill:#d1e7dd,stroke:#0f5132
```

## Pre-release Checklist

- Ensure Measure Android SDK has been released and is available in Maven Central.
- Ensure Measure iOS SDK has been released and its `ios-v<version>` git tag exists
  (Swift Package Manager resolves `measure_flutter`'s `Package.swift` against that tag).
- Run `flutter/scripts/check-ios-pins.sh` to confirm the tag pinned in `Package.swift`
  exists on GitHub. CI runs the same check.

## Testing the iOS integration

`measure_flutter` supports iOS through Swift Package Manager only. It has no podspec,
so apps must have Swift Package Manager turned on: the default since Flutter 3.44,
opt-in on 3.41 to 3.43. The `flutter-ios-integration` job in `flutter-checks.yml`
builds `packages/measure_flutter/example` on the oldest supported Flutter and on
current stable. Reproduce a client setup locally with:

```bash
cd flutter/packages/measure_flutter/example
flutter build ios --release --no-codesign
```

The build resolves the released native SDK, so a passing build reflects what
clients get.

## Releasing a package

All Flutter packages are released using the same **Prepare Flutter Release** workflow. Select the package from the dropdown and fill in the required inputs.

### measure_flutter

1. Go to GitHub Actions and run the **Prepare Flutter Release** workflow with:
   - `package`: `measure_flutter`
   - `version`: the release version (e.g., `0.5.0`)
   - `next_version`: the next development version (e.g., `0.6.0`)
   - `android_sdk_version`: the Measure Android SDK version (e.g., `0.17.0`)
   - `ios_sdk_version`: the Measure iOS SDK version (e.g., `0.10.0`)
2. Review and merge the automatically created PR.
3. Tag the merge commit and push:
   ```bash
   git tag measure_flutter-vX.Y.Z
   git push origin measure_flutter-vX.Y.Z
   ```
4. The tag push triggers the release workflow which:
   - Publishes to pub.dev
   - Creates a draft GitHub Release with auto-generated changelog
   - Triggers the prepare-next workflow automatically
5. Go to Releases, review the draft, and publish it.
6. Review and merge the prepare-next PR.

### measure_dio

> **Note:** Ensure `measure_flutter` is released and available on pub.dev first.

1. Go to GitHub Actions and run the **Prepare Flutter Release** workflow with:
   - `package`: `measure_dio`
   - `version`: the release version (e.g., `0.5.0`)
   - `next_version`: the next development version (e.g., `0.6.0`)
   - `measure_flutter_version`: the measure_flutter version to depend on (e.g., `0.5.0`)
2. Review and merge the automatically created PR.
3. Tag the merge commit and push:
   ```bash
   git tag measure_dio-vX.Y.Z
   git push origin measure_dio-vX.Y.Z
   ```
4. The tag push triggers the release workflow which:
   - Publishes to pub.dev
   - Creates a draft GitHub Release with auto-generated changelog
   - Triggers the prepare-next workflow automatically
5. Go to Releases, review the draft, and publish it.
6. Review and merge the prepare-next PR.

### measure_build

1. Go to GitHub Actions and run the **Prepare Flutter Release** workflow with:
   - `package`: `measure_build`
   - `version`: the release version (e.g., `0.2.0`)
   - `next_version`: the next development version (e.g., `0.3.0`)
2. Review and merge the automatically created PR.
3. Tag the merge commit and push:
   ```bash
   git tag measure_build-vX.Y.Z
   git push origin measure_build-vX.Y.Z
   ```
4. The tag push triggers the release workflow which:
   - Publishes to pub.dev
   - Creates a draft GitHub Release with auto-generated changelog
   - Triggers the prepare-next workflow automatically
5. Go to Releases, review the draft, and publish it.
6. Review and merge the prepare-next PR.
